package batch

import (
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/orca"
)

// The verb `launch`: it starts one agent for each pull request of a wave, and then checks that each agent
// took its prompt. It is a port of the script's promptName, launch and confirmPickup.

// confirmPoll is the time between two polls of the check that each agent picked its prompt up.
const confirmPoll = 15 * time.Second

// promptUnsafe matches each run of characters that a prompt file's name does not keep.
var promptUnsafe = regexp.MustCompile(`[^\w.-]+`)

// promptName names the prompt file of a pull request. The name is made from the tab label, and not from the
// pull request's number: two repositories' #37 in one wave would otherwise read one `pr37.md`, the test that
// the file exists would pass, and the second agent would run against the right diff with the first pull
// request's instructions. This is the one thing that reads the label as a key. The Orca card only shows it.
func promptName(pr planEntry) string {
	label := pr.TabLabel
	if label == "" {
		label = "pr" + strconv.Itoa(pr.Number)
	}
	return promptUnsafe.ReplaceAllString(label, "-") + ".md"
}

// launch starts one agent for each pull request of the wave, from the fields that the plan already carries,
// and records each launch back into the plan, which is what `wait` reads.
func (r *run) launch(planPath string, wave float64, o options) error {
	if o.promptDir == "" {
		return fail("launch needs --prompt-dir <dir> holding <tabLabel>.md per PR")
	}
	plan, err := r.loadPlan(planPath)
	if err != nil {
		return err
	}
	wanted := launchWave(plan, wave)
	if len(wanted) == 0 {
		return fail("no PRs in wave %s of %s", jscompat.Number(wave), planPath)
	}

	// Two repositories whose labels agree, which is a collision that the flavor's label table lacks, give
	// one prompt name to two pull requests, and the test below that the file exists would pass on both.
	// Nothing else sees it, so the collision has to be refused here. The prompts of every wave are written
	// before the first wave launches, so a pull request of a later wave can take this wave's file.
	byName := map[string]string{}
	for _, pr := range plan.Launch {
		name := promptName(pr)
		if other, taken := byName[name]; taken {
			// The label goes into the table that is in effect: the one of the first flavor that has one. A
			// new table in a flavor above it would take the place of that table whole, and drop its labels.
			// With no flavor there is no place for a table yet.
			where := "set a flavor with `gadfly settings set flavor <folder>`, and give one of them its own label in that folder's batch/abbrev.json"
			if chain, err := r.flavorChain(); err == nil && len(chain) > 0 {
				dirs := make([]string, len(chain))
				for i, layer := range chain {
					dirs[i] = layer.Dir
				}
				where = "give one of them its own label in " + labelTable(dirs)
			}
			return fail("%s and %s both want %s — their repos abbreviate alike, so %s, as { \"<repo-name>\": \"<label>\" }", pr.Ref, other, name, where)
		}
		byName[name] = pr.Ref
	}

	// The prompt files are checked for the whole wave before anything opens, because half a wave that is
	// launched is worse than none: the tabs that did start are real spend, and there is no undo.
	prompts := map[string]string{}
	for _, pr := range wanted {
		prompts[pr.Ref] = filepath.Join(o.promptDir, promptName(pr))
	}
	var missingRefs, missingFiles []string
	for _, pr := range wanted {
		if !exists(prompts[pr.Ref]) {
			missingRefs, missingFiles = append(missingRefs, pr.Ref), append(missingFiles, prompts[pr.Ref])
		}
	}
	if len(missingRefs) > 0 {
		return fail("no prompt file for %s — expected %s", strings.Join(missingRefs, ", "), strings.Join(missingFiles, ", "))
	}

	// The launches that are on record: this plan's, and those of every other plan file of this user. A pull
	// request that another batch launched is as much under review as one that this batch launched.
	records := append(slices.Clone(plan.Launched), r.recordedLaunches(planPath)...)
	var worktrees []orcaWorktree
	listed := false
	var opened []launchRecord
	// againFailed counts the launches of a review that was launched before and that failed this time.
	againFailed := 0
	for _, pr := range wanted {
		// A second run of a wave, after one launch failed part of the way, must not open a second tab on the
		// pull requests that already started. So the newest launch of the pull request, at whatever head,
		// holds this one back while it can still be at work: while its agent is on its way, while its
		// terminal is open, and while an agent is in the review's worktree. Once the terminal is gone the
		// review is started again, or it would wait for good.
		attempt := 1
		st, err := r.standingOf(records, pr, plan.ReviewCmd)
		if err != nil {
			return err
		}
		if st.last != nil {
			if st.was == pastOpen {
				r.say("%s: already launched — skipping (its terminal %s is still open; close that tab to launch the review again)\n", pr.Ref, st.last.TerminalHandle)
				continue
			}
			held := st.was == pastStarting
			if !held {
				// Orca is asked once, and only for a wave that has such a pull request.
				if !listed {
					if worktrees, err = r.planWorktrees(); err != nil {
						return err
					}
					listed = true
				}
				held = findLiveTab(findReviewWorktree(worktrees, pr.RepoID, pr.Number, pr.WorktreeName)) != nil
			}
			if held {
				r.say("%s: already launched — skipping\n", pr.Ref)
				continue
			}
		}
		// A launch at this very head that is gone makes this one a second launch of the head. One at an
		// older head is history: the pull request moved on, and this is the first launch of its new head.
		if st.same != nil {
			attempt = attemptOf(st.same) + 1
			when := ""
			if at := launchedWhen(st.same); at != "" {
				when = " at " + at
			}
			r.say("%s: launched before%s, and its terminal is gone — launching again\n", pr.Ref, when)
		}
		req := launchRequest{
			RepoRoot:     pr.RepoRoot,
			RepoID:       pr.RepoID,
			WorktreeName: pr.WorktreeName,
			PR:           strconv.Itoa(pr.Number),
			Base:         pr.BaseRefName,
			Ref:          pr.Ref,
			Wave:         strconv.Itoa(pr.Wave),
			PromptFile:   prompts[pr.Ref],
			TabLabel:     pr.TabLabel,
			DryRun:       o.dryRun,
		}
		launchFlags(&req, append(stackArgs(pr), trustArgs(pr)...))
		res, err := r.launchTab(req)
		// The launch counts among the launches of the head that it fetched, which the agent reviews. A push
		// after the plan makes that head newer than the plan's, and a record of the plan's head would have the
		// sweep plan the review of the newer head again.
		head := pr.HeadSHA
		if pr.HeadSHA != "" && res.Head != "" && res.Head != pr.HeadSHA {
			head = res.Head
			fetched := pr
			fetched.HeadSHA = head
			attempt = 1
			if same := earlierLaunch(records, fetched, plan.ReviewCmd); same != nil {
				attempt = attemptOf(same) + 1
			}
		}
		if err != nil && attempt > 1 && !o.dryRun {
			// A second launch of a head that fails is recorded, so that it counts: the sweep would
			// otherwise plan the review again every hour, and fail on it every hour. The rest of the wave
			// is launched all the same, and the status says that a launch failed.
			failed := launchRecord{Ref: pr.Ref, Wave: pr.Wave, LaunchedAt: r.e.now().UTC().Format("2006-01-02T15:04:05Z"),
				Attempt: attempt, Failed: err.Error()}
			if head != "" {
				failed.HeadSHA = &head
			}
			if plan.ReviewCmd != "" {
				failed.ReviewCmd = &plan.ReviewCmd
			}
			if recErr := plan.record(planPath, failed); recErr != nil {
				return recErr
			}
			r.say("%s: the launch failed — %s\n", pr.Ref, err.Error())
			againFailed++
			continue
		}
		if err != nil {
			return fail("launch failed for %s — %s", pr.Ref, err.Error())
		}
		if o.dryRun {
			r.say("%s\n", res.DryRun)
			continue
		}
		rec := res.Record
		// A plan from before these two members carries neither, and its records then carry neither, as the
		// script's did.
		if head != "" {
			rec.HeadSHA = &head
		}
		if plan.ReviewCmd != "" {
			rec.ReviewCmd = &plan.ReviewCmd
		}
		rec.Untrusted = !pr.Trusted
		rec.Attempt = attempt
		// The plan is written after every launch, and not once at the end: a failure on the next pull request
		// must still leave `wait` able to see this one.
		if err := plan.record(planPath, rec); err != nil {
			return err
		}
		untrusted := ""
		if rec.Untrusted {
			untrusted = " — untrusted (" + shown(pr.TrustReason, "unknown") + "): no setup, no project settings"
		}
		r.say("%s: %s (%s, %s)%s\n", pr.Ref, rec.TerminalHandle, rec.TabLabel, rec.Worktree, untrusted)
		opened = append(opened, rec)
	}
	unconfirmed := 0
	if len(opened) > 0 && !o.noConfirm {
		if unconfirmed, err = r.confirmPickup(opened); err != nil {
			return err
		}
	}
	if unconfirmed > 0 || againFailed > 0 {
		return errStopped
	}
	return nil
}

// launchWave returns the pull requests of a plan that are of a wave, in the plan's order. An entry that names
// no wave is of none: the script read the number of a member that is not there, which equals nothing.
func launchWave(plan *planDoc, wave float64) []planEntry {
	entries, _ := member(plan.whole, "launch").([]any)
	var wanted []planEntry
	for i, pr := range plan.Launch {
		if i < len(entries) {
			if entry, isObject := entries[i].(jscompat.Object); !isObject || !launchHas(entry, "wave") {
				continue
			}
		}
		if float64(pr.Wave) == wave {
			wanted = append(wanted, pr)
		}
	}
	return wanted
}

// launchHas reports whether an object has a member, with any value.
func launchHas(o jscompat.Object, key string) bool {
	for _, m := range o {
		if m.Key == key {
			return true
		}
	}
	return false
}

// launchFlags reads into a request the flags that the script's launch passed on for a stack and for trust,
// as stackArgs and trustArgs return them.
func launchFlags(req *launchRequest, args []string) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--stack-pr":
			if i+1 < len(args) {
				i++
				req.StackPRs = append(req.StackPRs, args[i])
			}
		case "--stack-base":
			if i+1 < len(args) {
				i++
				req.StackBase = args[i]
			}
		case "--untrusted":
			req.Untrusted = true
		}
	}
}

// confirmPickup checks that each agent that was just launched took its prompt, and returns how many did not.
// A sweep of one wave never runs `wait`, so without this check a setup that died leaves its pull request with
// no review, and nothing says so.
func (r *run) confirmPickup(lines []launchRecord) (int, error) {
	// The agents are kept by their terminal's handle, in the order of the launches, as the script's map kept
	// them: a second record with one handle takes the first one's place.
	var pending []launchRecord
	for _, l := range lines {
		at := -1
		for i := range pending {
			if pending[i].TerminalHandle == l.TerminalHandle {
				at = i
			}
		}
		if at < 0 {
			pending = append(pending, l)
		} else {
			pending[at] = l
		}
	}
	startedAt := r.e.nowMs()
	failed := 0
	for {
		result, err := r.orca("worktree ps", orca.With("limit", "10000"))
		if err != nil {
			return 0, err
		}
		worktrees := waitWorktrees(result)
		var undecided []launchRecord
		for _, l := range pending {
			status := "unknown"
			if pane := orcaPane(worktrees, l.WorktreeID, l.PaneKey); pane != nil {
				status = pane.AgentStatus
			}
			out := pickupOutcome(status, nil)
			if out == nil {
				// The terminal is read only for an agent that has not started, for the line that a setup
				// prints when it fails.
				var read struct {
					Terminal struct {
						Tail []string `json:"tail"`
					} `json:"terminal"`
				}
				result, err := r.orca("terminal read", orca.With("terminal", l.TerminalHandle))
				if err != nil {
					return 0, err
				}
				decoded(result, &read)
				out = pickupOutcome(status, read.Terminal.Tail)
			}
			switch {
			case out == nil:
				undecided = append(undecided, l)
			case out.Started:
				r.say("%s: started\n", l.Ref)
			default:
				failed++
				r.say("%s: setup failed: %s\n", l.Ref, out.SetupFailed)
			}
		}
		pending = undecided
		if len(pending) == 0 {
			return failed, nil
		}
		// The seconds are rounded as the script's Math.round rounds them, with a half going up.
		elapsed := math.Floor((r.e.nowMs()-startedAt)/1000 + 0.5)
		if elapsed >= r.cfg.confirm.Seconds() {
			for _, l := range pending {
				r.say("%s: not confirmed after %ss (%s)\n", l.Ref, jscompat.Number(elapsed), l.TerminalHandle)
			}
			return failed + len(pending), nil
		}
		r.e.sleep(confirmPoll)
	}
}

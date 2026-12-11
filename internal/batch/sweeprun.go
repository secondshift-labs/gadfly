package batch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/ghcli"
	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/orca"
	"github.com/secondshift-labs/gadfly/internal/proc"
)

// The sweep: the verb `sweep` of the batch script, and the housekeeping that it does before it plans. Each
// function that the script has is here under the script's name. The decisions are in the modules: sweep.go,
// stall.go, cleanup.go, retire.go and closer.go. This file gathers the facts for them, makes the calls, and
// keeps the order of the calls as the script has it.

// sweepLoupeLimit is the longest that the housekeeping's one read of loupe may take. The script set no limit.
const sweepLoupeLimit = 2 * time.Minute

// sweepMs writes a time of the settings as the script's numbers of milliseconds.
func sweepMs(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// sweep reads the queue of the pull requests that wait on the viewer's review, tidies up after the earlier
// reviews, plans what the queue holds, and prints the report. It takes the sweep's lock first and gives it
// back on every path, also with --dry-run, which still writes plan files and which nudges, closes and removes
// nothing.
func (r *run) sweep(o options) error {
	taken, err := r.takeSweepLock()
	if err != nil {
		return err
	}
	// The script gave its lock back when the process ended, on every path.
	defer r.releaseSweepLock(taken)
	state, err := r.readSweepState()
	if err != nil {
		return err
	}
	state.listen(o.quietRepeats, sweepDay(r.e.now()))
	return r.sweepFault(o, state, r.sweepLocked(o, state))
}

// sweepFault is the end of a sweep with --quiet-repeats that stopped on a fault. A fault that lasts, such as
// a login that has expired, stops every sweep of the day with the same line. The line is printed the first
// time, and a later sweep of that day ends with the same status and prints nothing. A new fault is printed
// at once. Without the flag, and for a sweep that did not stop, this changes nothing.
func (r *run) sweepFault(o options, state *sweepState, err error) error {
	var stopped *Failure
	if !state.quiet || !errors.As(err, &stopped) {
		return err
	}
	line := "review-batch: " + stopped.Msg
	repeated := state.repeated(line)
	state.note(line)
	// A sweep that stops here saves no state, as in the script. What it said is the one thing to keep.
	if state.unsaved && !o.dryRun {
		if err := r.recordSaid(state); err != nil {
			r.warn("could not record what this sweep said, so the next one says it again — %s", err.Error())
		}
	}
	if repeated {
		return errStopped
	}
	return err
}

// sweepWarn prints a line on stderr and goes on, as the script did. With --quiet-repeats, a line that a
// sweep already printed today is left out: a warning lasts as long as its cause does, which can be days.
func (r *run) sweepWarn(state *sweepState, format string, a ...any) {
	line := "review-batch: " + fmt.Sprintf(format, a...)
	if state.repeated(line) {
		return
	}
	r.warn(format, a...)
	state.note(line)
}

// sweepLocked is the sweep itself, once it holds the lock and has read its state.
func (r *run) sweepLocked(o options, state *sweepState) error {
	// The time is taken before the queue is read, so that the hourly check asks GitHub for what changed
	// from this moment on, and misses nothing that changed while the sweep ran.
	queueAt := sweepISO(r.e.nowMs())
	reviews, err := r.sweepQueue()
	if err != nil {
		return err
	}
	worktrees, err := r.sweepWorktrees()
	if err != nil {
		return err
	}
	nudged, err := r.nudgeStalled(worktrees, state, o, r.e.nowMs())
	// A nudge that was sent and not recorded is one that the next sweep sends again, so it is saved before
	// any later step can stop the sweep, and also when a read stopped the nudges part of the way.
	if len(nudged.Nudged) > 0 && !o.dryRun {
		if saveErr := r.writeSweepState(state); saveErr != nil {
			err = errors.Join(err, saveErr)
		}
	}
	if err != nil {
		return err
	}
	// Before planning: a finished review's live tab would otherwise read as a review in progress and keep
	// the planner from relaunching a PR that changed since.
	loupe := r.housekeepingLoupeRuns()
	woken := sweepWokenBy(nudged)
	tabCloses, err := r.closeFinishedTabs(worktrees, loupe, woken, o)
	if err != nil {
		return err
	}
	retired, lasting, err := r.retireClosedReviews(worktrees, loupe, woken, tabCloses, o)
	if err != nil {
		return err
	}
	// The reviews kept for a person are saved before anything below can die: the hourly check reads them to
	// name each one once a day.
	if !o.dryRun {
		state.kept = lasting
		if err := r.writeSweepState(state); err != nil {
			return err
		}
	}
	previous, err := state.lastQueue(r.statePath())
	if err != nil {
		return err
	}

	// pending holds the lasting lines of this report. They count as said once the report is printed.
	var pending []string
	nudged, said := state.freshNudges(nudged, o.dryRun)
	pending = append(pending, said...)
	tabCloses, said = state.freshHouse(tabCloses, renderTabCloses, o.dryRun)
	pending = append(pending, said...)
	retired, said = state.freshHouse(retired, renderRetired, o.dryRun)
	pending = append(pending, said...)

	var sections []string
	for _, section := range []string{
		renderLeft(leftQueue(previous, reviews)), renderNudges(nudged, o.dryRun),
		renderTabCloses(tabCloses, o.dryRun), renderRetired(retired, o.dryRun),
	} {
		if section != "" {
			sections = append(sections, section)
		}
	}
	// waiting counts the reviews that this sweep could have started with no pick and did not.
	waiting := 0
	finish := func(text string) error {
		r.say("%s", text)
		for _, line := range pending {
			state.note(line)
		}
		if o.dryRun {
			return nil
		}
		state.setQueue(reviews)
		state.queueAt, state.waiting, state.hasWaiting = queueAt, waiting, true
		return r.writeSweepState(state)
	}

	if len(reviews) == 0 {
		text := "Nothing is waiting on your review."
		for _, section := range sections {
			text += "\n\n" + section
		}
		return finish(text + "\n")
	}

	// `plan` dies on a repo it cannot host, which is right for refs typed by hand but would let one
	// uncloned repo in the queue block every sweep.
	orcaRepos, err := r.orcaRepos()
	if err != nil {
		return err
	}
	orcaIDByPath := map[string]string{}
	for _, repo := range orcaRepos {
		// A repository on another host has no folder on this machine, and is the host of nothing here.
		if repo.Path != "" {
			orcaIDByPath[realpathOr(repo.Path)] = repo.ID
		}
	}
	var hostSkips []planEntry
	var hosts []sweepHost
	hostAt := map[string]int{}
	var hostable []queueReview
	for _, review := range reviews {
		// `findClone` dies on two Orca clones of one repo, which is right for `plan` but would stop every
		// hourly sweep over one repo.
		tracked, err := r.orcaRepoClones()
		if err != nil {
			return err
		}
		if dupes := clonesOf(tracked, review.Repo); len(dupes) > 1 {
			hostSkips = append(hostSkips, planEntry{Ref: refOf(review), machine: true,
				SkipReason: "Orca tracks " + strconv.Itoa(len(dupes)) + " clones of it (" + strings.Join(dupes, ", ") + ")"})
			continue
		}
		root, err := r.findClone(review.Repo)
		if err != nil {
			return err
		}
		if root == "" {
			hostSkips = append(hostSkips, planEntry{Ref: refOf(review), machine: true, SkipReason: "no local clone"})
			continue
		}
		repoID, tracks := orcaIDByPath[realpathOr(root)]
		if !tracks {
			hostSkips = append(hostSkips, planEntry{Ref: refOf(review), machine: true, SkipReason: "Orca does not track " + root})
			continue
		}
		host := sweepHost{repo: review.Repo, root: root, repoID: repoID}
		if at, seen := hostAt[review.Repo]; seen {
			hosts[at] = host
		} else {
			hostAt[review.Repo] = len(hosts)
			hosts = append(hosts, host)
		}
		hostable = append(hostable, review)
	}
	cleanup, err := r.cleanupSubagentTrees(hosts, worktrees, o)
	if err != nil {
		return err
	}
	cleanup, said = state.freshCleanup(cleanup, o.dryRun)
	pending = append(pending, said...)
	if section := renderCleanup(cleanup, o.dryRun); section != "" {
		sections = append(sections, section)
	}

	full := planFile{}
	if len(hostable) > 0 {
		planPath, err := r.plan(queueRefs(hostable), o)
		if err != nil {
			return err
		}
		if full, err = sweepPlan(planPath); err != nil {
			return err
		}
	}
	full.Skipped = append(full.Skipped, hostSkips...)
	// A review that an earlier launch holds back leaves the launch list here, before the places of the
	// reviews that launch with no pick are given out, so that it takes none of them.
	auto := map[string]bool{}
	for _, review := range reviews {
		if autoLaunches(review) {
			auto[keyOf(refOf(review))] = true
		}
	}
	given, err := r.settleLaunches(&full, auto, o)
	if err != nil {
		return err
	}
	settled := map[string]bool{}
	for _, g := range given {
		// A review that was launched twice is settled until a person names it. One whose terminal is
		// still open is not: a closed tab frees it, and GitHub sees nothing of that.
		if !g.Open {
			settled[keyOf(g.Ref)] = true
		}
		// It is on the record of what only a person can clear, with its head and no worktree: the hourly
		// check then leaves it alone for the day, and the report names it once on each day.
		if !o.dryRun {
			state.kept = append(state.kept, sweepKept{Ref: g.Ref, Head: g.Head, Reason: g.reason(), Day: sweepDay(r.e.now())})
		}
	}
	given, said = state.freshGaveUp(given)
	pending = append(pending, said...)
	if section := renderGaveUp(given); section != "" {
		sections = append(sections, section)
	}
	result := classifySweep(reviews, full, o.max)
	// What is left to start, as far as this sweep can tell: each review that launches by itself, but for the
	// ones that are settled. A review is settled when it was reviewed at its head, which only a push
	// undoes, and when the sweep launched it twice and holds it back until a person names it. Every other
	// one can start with no change on GitHub: the ones that this sweep plans, because only a later `launch`
	// starts them, and that launch can fail or never run. The ones past the number that runs at one time.
	// The ones that an unread draft holds back. The ones with an agent at work, which can end with no
	// round. The ones whose earlier terminal is still open, which a closed tab frees. And the ones with no
	// clone or no Orca repository on this machine. While any is left, the hourly check reads the whole
	// queue, and does not trust that nothing changed.
	for _, entry := range full.Skipped {
		if entry.PublishedRun != nil || entry.GithubReview != nil {
			settled[keyOf(entry.Ref)] = true
		}
	}
	for _, review := range reviews {
		if autoLaunches(review) && !settled[keyOf(refOf(review))] {
			waiting++
		}
	}
	report := sweepReport{Reviews: reviews, Sections: sections}
	// The auto set gets a plan of its own so `launch --wave 1` opens exactly it, and so a re-sweep lands on
	// the same file and keeps its `launched` guard. The rest of the queue rides along as neighbors, or the
	// ticket edges the full plan saw across repos would drop out of the agents' prompts.
	if len(result.Unread) == 0 && len(result.Auto) > 0 {
		auto := o
		auto.neighbors = sweepNeighbors(o.neighbors, reviews)
		autoPlan, err := r.plan(queueRefs(result.Auto), auto)
		if err != nil {
			return err
		}
		sub, err := sweepPlan(autoPlan)
		if err != nil {
			return err
		}
		report.Launched, report.LateSkips = sub.Launch, sub.Skipped
		if len(sub.Launch) > 0 {
			report.AutoPlan = autoPlan
		}
	}
	text, said, err := state.report(result, report)
	if err != nil {
		return err
	}
	pending = append(pending, said...)
	return finish(text)
}

// sweepHost is a repository of the queue that the sweep can host a review of: its clone, and Orca's id for
// that clone.
type sweepHost struct {
	repo, root, repoID string
}

// sweepNeighbors returns a sweep's neighbors and then each repository of the queue, each once, in the order
// that they are first named.
func sweepNeighbors(neighbors []string, reviews []queueReview) []string {
	all := []string{}
	seen := map[string]bool{}
	add := func(repo string) {
		if !seen[repo] {
			seen[repo] = true
			all = append(all, repo)
		}
	}
	for _, repo := range neighbors {
		add(repo)
	}
	for _, review := range reviews {
		add(review.Repo)
	}
	return all
}

// sweepPlan reads the two lists of a plan that a sweep just wrote.
//
// The script did not catch a plan that is missing or is no JSON, and stopped with Node's trace. This stops
// with one line.
func sweepPlan(planPath string) (planFile, error) {
	text, err := os.ReadFile(planPath)
	if err != nil {
		return planFile{}, fail("cannot read the plan at %s — %s", planPath, err.Error())
	}
	var plan planFile
	if err := json.Unmarshal(text, &plan); err != nil {
		return planFile{}, fail("the plan at %s is not a plan that can be read (%s)", planPath, err.Error())
	}
	return plan, nil
}

// report writes the sweep's report. With --quiet-repeats, an unread review that the sweep already named
// today is left out, and the heading counts the ones that are named. When every unread review was named
// today, the whole block goes, with the line that says to read them first: nothing is launched all the
// same, and what is left to say is the housekeeping, or nothing. The lines that it returns are the ones to
// record once the report is printed.
//
// The script let renderSweep's refusal of a plan's entry that the queue does not hold escape with Node's
// trace. This stops with that refusal as its one line.
func (s *sweepState) report(result sweepClasses, report sweepReport) (text string, said []string, err error) {
	if s.quiet && len(result.Unread) > 0 {
		unread := result.Unread
		result.Unread = nil
		for _, entry := range unread {
			// The line that names the run is the review's own: a later round of one pull request is a new
			// review to read.
			line := "`loupe review " + entry.OpenRun.Ref + "`"
			if !s.repeated(line) {
				result.Unread, said = append(result.Unread, entry), append(said, line)
			}
		}
		if len(result.Unread) == 0 {
			if len(report.Sections) == 0 {
				return "", nil, nil
			}
			var sections []string
			for _, section := range report.Sections {
				sections = append(sections, strings.TrimRight(section, "\n"))
			}
			return strings.Join(sections, "\n\n") + "\n", nil, nil
		}
	}
	if s.quiet {
		// A review that this machine cannot host is skipped until somebody clones its repository or adds
		// the clone to Orca. That lasts, so its line is printed once on a day, as a kept worktree's is.
		// Every other skip is the plan's answer for this hour, and stays.
		skipped := []planEntry{}
		for _, entry := range result.Skipped {
			line := skipLine(entry)
			if entry.machine && s.repeated(line) {
				continue
			}
			if entry.machine {
				said = append(said, line)
			}
			skipped = append(skipped, entry)
		}
		result.Skipped = skipped
	}
	text, err = renderSweep(result, report)
	return text, said, failure(err)
}

// skipLine is the line of the report's section Skipped for one pull request.
func skipLine(entry planEntry) string {
	return "- " + shortRepo(entry.Ref) + " — " + entry.SkipReason
}

// sweepItem returns a section's text below its heading, which is the text of its one item where the section
// was written for one item alone. An item is more than one line when its error is: git's words for a ref
// that it could not lock are seven lines. The whole of it is the item, so that two items whose errors end
// alike are still two.
func sweepItem(section string) string {
	_, item, _ := strings.Cut(section, "\n\n")
	return strings.TrimRight(item, "\n")
}

// freshHouse is for --quiet-repeats. It leaves out of a step's result each thing that was kept, and each
// failure, whose line the sweep already printed today, and returns the lines of the ones that stay. A
// failure lasts as long as its cause does, and so does a reason to keep a tab or a worktree, and the same
// line every hour says nothing new. A reason that changed is a new line. Each line is taken from the
// section's own writer, so that it is the line that the report prints. What the step did is never left out.
func (s *sweepState) freshHouse(result housekeeping, render func(housekeeping, bool) string, dryRun bool) (housekeeping, []string) {
	if !s.quiet {
		return result, nil
	}
	var kept, failed []houseItem
	var lines []string
	for _, k := range result.Kept {
		if line := sweepItem(render(housekeeping{Kept: []houseItem{k}}, dryRun)); !s.repeated(line) {
			kept, lines = append(kept, k), append(lines, line)
		}
	}
	result.Kept = kept
	for _, f := range result.Failed {
		if line := sweepItem(render(housekeeping{Failed: []houseItem{f}}, dryRun)); !s.repeated(line) {
			failed, lines = append(failed, f), append(lines, line)
		}
	}
	result.Failed = failed
	return result, lines
}

// freshNudges does for the nudges that could not be sent, and for the agents that are held for a session
// limit, what freshHouse does for a step's failures and for what it kept.
func (s *sweepState) freshNudges(result nudges, dryRun bool) (nudges, []string) {
	if !s.quiet {
		return result, nil
	}
	var nudged []nudge
	var held []hold
	var lines []string
	for _, n := range result.Nudged {
		if n.Error == "" {
			nudged = append(nudged, n)
			continue
		}
		if line := sweepItem(renderNudges(nudges{Nudged: []nudge{n}}, dryRun)); !s.repeated(line) {
			nudged, lines = append(nudged, n), append(lines, line)
		}
	}
	result.Nudged = nudged
	for _, h := range result.Held {
		if line := sweepItem(renderNudges(nudges{Held: []hold{h}}, dryRun)); !s.repeated(line) {
			held, lines = append(held, h), append(lines, line)
		}
	}
	result.Held = held
	return result, lines
}

// freshCleanup does the same for the subagent trees that were kept, and for the ones that could not be
// removed.
func (s *sweepState) freshCleanup(result cleanupResult, dryRun bool) (cleanupResult, []string) {
	if !s.quiet {
		return result, nil
	}
	var kept []keptPath
	var failed []failedPath
	var lines []string
	for _, k := range result.Kept {
		if line := sweepItem(renderCleanup(cleanupResult{Kept: []keptPath{k}}, dryRun)); !s.repeated(line) {
			kept, lines = append(kept, k), append(lines, line)
		}
	}
	result.Kept = kept
	for _, f := range result.Failed {
		if line := sweepItem(renderCleanup(cleanupResult{Failed: []failedPath{f}}, dryRun)); !s.repeated(line) {
			failed, lines = append(failed, f), append(lines, line)
		}
	}
	result.Failed = failed
	return result, lines
}

// sweepQueue reads the queue of the pull requests that wait on the viewer's review. The script started
// `gadfly queue requested --format json` for it. The binary holds the queue, so this calls it, and keeps the
// script's three checks of the answer.
func (r *run) sweepQueue() ([]queueReview, error) {
	if r.e.Queue == nil {
		return nil, fail("the queue failed: no queue was given")
	}
	out, err := r.e.Queue(r.ctx)
	if err != nil {
		return nil, fail("the queue failed: %s", jscompat.TrimSpace(err.Error()))
	}
	value, err := jscompat.Parse(out)
	if err == nil && value == nil {
		// The script read a member of null there, which JavaScript refuses.
		err = errors.New("the answer is null")
	}
	if err != nil {
		return nil, fail("the queue returned unparseable JSON: %s", err.Error())
	}
	doc, _ := value.(jscompat.Object)
	list, isList := member(doc, "reviews").([]any)
	if !isList {
		return nil, fail("the queue printed no `reviews` array")
	}
	for _, item := range list {
		entry, _ := item.(jscompat.Object)
		repo, _ := member(entry, "repo").(string)
		number, isNumber := member(entry, "number").(float64)
		if repo == "" || !isNumber || number != math.Trunc(number) || math.Abs(number) > math.MaxInt32 {
			return nil, fail("the queue has an entry with no repo or number: %s", jscompat.Cut16(string(jscompat.Compact(item)), 200))
		}
	}
	var queue struct {
		Reviews []queueReview `json:"reviews"`
	}
	if err := json.Unmarshal(out, &queue); err != nil {
		return nil, fail("the queue returned unparseable JSON: %s", err.Error())
	}
	return queue.Reviews, nil
}

// sweepTruthy reports whether JavaScript counts a value that was read from JSON as true.
func sweepTruthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0 && !math.IsNaN(v)
	}
	return true
}

// sweepText writes a value that was read from JSON as JavaScript writes it inside a text. A list or an
// object is written as JSON, which JavaScript does not do, and which no message here is given.
func sweepText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return jscompat.Number(v)
	case bool:
		return strconv.FormatBool(v)
	case nil:
		return "null"
	}
	return string(jscompat.Compact(value))
}

// sweepWorktrees asks Orca for every worktree and its agents. Orca has to answer: an empty list from a
// runtime that is down would read as "no agent is anywhere", and the housekeeping would remove the worktree
// of a review that is at work. A list that was cut short has the same holes in it.
//
// For the same reason an answer that cannot be read stops the sweep. The script read each member alone, and
// took a `worktrees` that is no list of worktrees for no worktree at all.
func (r *run) sweepWorktrees() ([]orcaWorktree, error) {
	result, err := r.orcaOrDie("worktree ps", orca.With("limit", "10000"))
	if err != nil {
		return nil, err
	}
	var ps struct {
		Truncated  json.RawMessage `json:"truncated"`
		Worktrees  json.RawMessage `json:"worktrees"`
		TotalCount json.RawMessage `json:"totalCount"`
	}
	unreadable := func(err error) error {
		return fail("orca worktree ps --limit 10000 gave an answer that cannot be read (%s) — check `orca status`", err.Error())
	}
	if err := json.Unmarshal(result, &ps); err != nil {
		return nil, unreadable(err)
	}
	worktrees := []orcaWorktree{}
	listed := "undefined"
	if len(ps.Worktrees) > 0 && string(ps.Worktrees) != "null" {
		if err := json.Unmarshal(ps.Worktrees, &worktrees); err != nil {
			return nil, unreadable(err)
		}
		listed = strconv.Itoa(len(worktrees))
	}
	if truncated, _ := jscompat.Parse(ps.Truncated); sweepTruthy(truncated) {
		total := "undefined"
		if len(ps.TotalCount) > 0 {
			count, _ := jscompat.Parse(ps.TotalCount)
			total = sweepText(count)
		}
		return nil, fail("orca worktree ps truncated at %s of %s — raise its --limit here", listed, total)
	}
	return worktrees, nil
}

// sweepAgent is one agent that an earlier run launched, as a plan file records it.
type sweepAgent struct {
	// ref is the pull request, and reviewCmd the review command that the agent was given.
	ref, reviewCmd string
	// terminal, paneKey and worktreeID name the agent's terminal and its pane in Orca.
	terminal, paneKey, worktreeID string
	// headSHA is the head that the agent reviews, or no text for a record from before that field.
	headSHA string
	// launchedAt is when the agent was launched, in milliseconds, and NaN for a time that cannot be read.
	launchedAt float64
}

var (
	sweepPlanName = regexp.MustCompile(`^review-batch-plan-[0-9a-f]+\.json$`)
	// The nudge sends `<review_cmd> <number>`: nothing else may ride along.
	sweepBareCommand = regexp.MustCompile(`^/[\w:-]+$`)
	sweepNudgeRef    = regexp.MustCompile(`^[\w.-]+/[\w.-]+#\d+$`)
)

// earlierAgents returns the agents that earlier runs launched. They are read from the `launched` entries of
// the plan files, and not from Orca's review worktrees: only the plan records the review command, the pull
// request and the head that each agent was given. Only the newest launch of a pull request counts: an older
// terminal of a pull request that was launched again is superseded, and not stalled.
//
// The script read the folder's names through Node, which gives them in the order of their names, as
// os.ReadDir does. It let three things escape with Node's trace, and each is one line here: a plan folder
// that cannot be read, a `launched` that is neither a list nor a text, and a null among the launches.
func (r *run) earlierAgents(state *sweepState) ([]sweepAgent, error) {
	dir := r.planDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fail("cannot read the plans in %s for the stall check — %s", dir, err.Error())
	}
	agents := []sweepAgent{}
	newest := map[string]int{}
	for _, entry := range entries {
		if !sweepPlanName.MatchString(entry.Name()) {
			continue
		}
		planPath := filepath.Join(dir, entry.Name())
		// /tmp is shared, and what these files name gets typed into an agent's terminal, so only this
		// user's own regular, unshared files count.
		info, err := os.Lstat(planPath)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fail("cannot read the plan at %s for the stall check — %s", planPath, err.Error())
		}
		if !planFileIsOwn(info) {
			r.sweepWarn(state, "skipping the plan at %s for the stall check — not a regular file only you can write", planPath)
			continue
		}
		var doc any
		text, err := os.ReadFile(planPath)
		if err == nil {
			doc, err = jscompat.Parse(text)
		}
		if err == nil && doc == nil {
			// The script read a member of null there, which JavaScript refuses.
			err = errors.New("the file holds null")
		}
		if err != nil {
			// Warned, not fatal: one bad file in /tmp would otherwise stop every sweep.
			r.sweepWarn(state, "skipping the plan at %s for the stall check — not readable JSON (%s)", planPath, err.Error())
			continue
		}
		whole, _ := doc.(jscompat.Object)
		var launched []any
		switch found := member(whole, "launched").(type) {
		case nil, string:
			// A text is a list of its letters to JavaScript, and no letter is a launch.
		case []any:
			launched = found
		default:
			return nil, fail("the plan at %s holds a `launched` that is no list, so the stall check cannot read it — check it by hand, then delete it", planPath)
		}
		for _, item := range launched {
			if item == nil {
				return nil, fail("the plan at %s holds a launch that is null, so the stall check cannot read it — check it by hand, then delete it", planPath)
			}
			l, _ := item.(jscompat.Object)
			ref, terminal, paneKey := member(l, "ref"), member(l, "terminal_handle"), member(l, "pane_key")
			worktreeID, reviewCmd := member(l, "worktree_id"), member(l, "review_cmd")
			if !sweepTruthy(ref) || !sweepTruthy(terminal) || !sweepTruthy(paneKey) || !sweepTruthy(worktreeID) || !sweepTruthy(reviewCmd) {
				continue
			}
			refText, refIsText := ref.(string)
			cmdText, cmdIsText := reviewCmd.(string)
			if !refIsText || !cmdIsText || !sweepBareCommand.MatchString(cmdText) || !sweepNudgeRef.MatchString(refText) {
				r.sweepWarn(state, "not nudging %s — its review command '%s' is not a bare slash command", sweepText(ref), sweepText(reviewCmd))
				continue
			}
			agent := sweepAgent{
				ref: refText, reviewCmd: cmdText,
				terminal: sweepText(terminal), paneKey: sweepText(paneKey), worktreeID: sweepText(worktreeID),
				launchedAt: math.NaN(),
			}
			if head := member(l, "head_sha"); head != nil {
				agent.headSHA = sweepText(head)
			}
			if at, isText := member(l, "launched_at").(string); isText {
				agent.launchedAt = dateParse(at)
			}
			key := strings.ToLower(refText)
			at, seen := newest[key]
			switch {
			case !seen:
				newest[key] = len(agents)
				agents = append(agents, agent)
			case agent.launchedAt > agents[at].launchedAt:
				agents[at] = agent
			}
		}
	}
	return agents, nil
}

// sweepWithout removes a member from an object, as JavaScript's delete does: the others keep their places.
func sweepWithout(o jscompat.Object, key string) jscompat.Object {
	kept := jscompat.Object{}
	for _, m := range o {
		if m.Key != key {
			kept = append(kept, m)
		}
	}
	return kept
}

// nudgeStalled sends one message, once, to an earlier review agent that is at rest on an API error, or on a
// session limit whose reset has passed. Nothing else is ever sent: an agent that is working, asking, or
// parked on a hand-off belongs to the user.
//
// With --dry-run it sends nothing, and says what it would send.
func (r *run) nudgeStalled(worktrees []orcaWorktree, state *sweepState, o options, nowMs float64) (nudges, error) {
	out := nudges{}
	agents, err := r.earlierAgents(state)
	if err != nil {
		return out, err
	}
	live := map[string]bool{}
	for _, a := range agents {
		live[nudgeKey(a.terminal, a.headSHA)] = true
	}
	// Keys of terminals no plan names any more can never match again.
	for _, book := range []*jscompat.Object{&state.nudges, &state.held} {
		kept := jscompat.Object{}
		for _, m := range *book {
			if live[m.Key] {
				kept = append(kept, m)
			}
		}
		*book = kept
	}

	for _, a := range agents {
		key := nudgeKey(a.terminal, a.headSHA)
		if sweepTruthy(member(state.nudges, key)) {
			continue
		}
		// Only a pane at rest: mid-turn, monitoring and blocked all MUST NOT be sent anything, and no
		// agent row means the terminal holds a bare shell.
		pane := orcaPane(worktrees, a.worktreeID, a.paneKey)
		if pane == nil || (pane.AgentStatus != "idle" && pane.AgentStatus != "interrupted") {
			continue
		}
		result, err := r.orca("terminal read", orca.With("terminal", a.terminal), orca.On("screen"))
		if err != nil {
			return out, err
		}
		var read struct {
			Terminal *struct {
				Status string    `json:"status"`
				Tail   *[]string `json:"tail"`
			} `json:"terminal"`
		}
		if !decoded(result, &read) || read.Terminal == nil || read.Terminal.Status != "running" || read.Terminal.Tail == nil {
			continue
		}
		stalled := classifyStall(strings.Join(*read.Terminal.Tail, "\n"))
		if stalled == nil {
			state.held = sweepWithout(state.held, key)
			continue
		}
		why := "stopped on an API error (" + stalled.Line + ")"
		if stalled.Kind == stallLimit {
			until, known := sweepHeldUntil(state.held, key)
			if !known {
				stoppedAt := nowMs
				if agent := sweepAgentRow(worktrees, a.worktreeID, a.paneKey); agent != nil && agent.StateStartedAt != nil {
					stoppedAt = *agent.StateStartedAt
				}
				// No time on screen: one session window after the stop, rather than holding the PR
				// forever.
				reset, err := stoppedAt+sweepMs(r.cfg.limitHold), error(nil)
				if stalled.Reset != nil {
					reset, err = resetInstant(*stalled.Reset, stoppedAt)
				}
				if err != nil {
					r.sweepWarn(state, "cannot read the reset time on %s ('%s') — %s; holding it", a.terminal, stalled.Line, err.Error())
				} else {
					until, known = reset, true
					state.held = withMember(state.held, key, jscompat.Object{{Key: "ref", Value: a.ref}, {Key: "reset_at", Value: sweepISO(reset)}})
				}
			}
			if !known || nowMs < until {
				held := hold{Ref: a.ref, Terminal: a.terminal}
				if known {
					held.Until = sweepTime(until)
				}
				out.Held = append(out.Held, held)
				continue
			}
			why = "session limit reset at " + sweepTime(until) + " has passed"
		}
		text := a.reviewCmd + " " + a.ref[strings.LastIndexByte(a.ref, '#')+1:]
		if o.dryRun {
			out.Nudged = append(out.Nudged, nudge{Ref: a.ref, Terminal: a.terminal, Why: why, Text: text})
			continue
		}
		_, refused, err := r.orcaCall(false, "terminal send", orca.With("terminal", a.terminal), orca.With("text", text), orca.On("enter"))
		if err != nil {
			return out, err
		}
		if refused != "" {
			out.Nudged = append(out.Nudged, nudge{Ref: a.ref, Terminal: a.terminal, Error: refused})
			continue
		}
		state.nudges = withMember(state.nudges, key, jscompat.Object{
			{Key: "ref", Value: a.ref}, {Key: "sent_at", Value: sweepISO(nowMs)}, {Key: "why", Value: why}, {Key: "text", Value: text},
		})
		state.held = sweepWithout(state.held, key)
		out.Nudged = append(out.Nudged, nudge{Ref: a.ref, Terminal: a.terminal, Why: why, Text: text})
	}
	return out, nil
}

// sweepHeldUntil returns when the session limit of a held agent ends, as the state recorded it at an earlier
// sweep. known is false for an agent that the state does not hold. A time that cannot be read is NaN, which
// no time is before, as in the script.
func sweepHeldUntil(held jscompat.Object, key string) (until float64, known bool) {
	entry, _ := member(held, key).(jscompat.Object)
	resetAt := member(entry, "reset_at")
	if !sweepTruthy(resetAt) {
		return 0, false
	}
	text, isText := resetAt.(string)
	if !isText {
		return math.NaN(), true
	}
	return dateParse(text), true
}

// sweepAgentRow returns the row of an agent in Orca's list, or nil.
func sweepAgentRow(worktrees []orcaWorktree, worktreeID, paneKey string) *orcaAgent {
	for _, w := range worktrees {
		if w.WorktreeID != worktreeID {
			continue
		}
		for i, agent := range w.Agents {
			if agent.PaneKey == paneKey {
				return &w.Agents[i]
			}
		}
		return nil
	}
	return nil
}

// sweepTime writes a time of the report: the day and the minute in the machine's own zone, with the zone's
// name. The script's form came from the machine's locale, which cannot be reproduced. A time that is no
// time is written as the script writes one.
func sweepTime(ms float64) string {
	if math.IsNaN(ms) || math.Abs(ms) > maxDateMs {
		return "Invalid Date"
	}
	return time.UnixMilli(int64(ms)).Local().Format("2006-01-02 15:04 MST")
}

// sweepWoken names the agents that this sweep nudged, or would nudge: their terminals, and their pull
// requests in small letters. The list of Orca's worktrees was read before the nudge, which woke them.
type sweepWoken struct {
	terminals, refs map[string]bool
}

func sweepWokenBy(result nudges) sweepWoken {
	woken := sweepWoken{terminals: map[string]bool{}, refs: map[string]bool{}}
	for _, n := range result.Nudged {
		if n.Error == "" {
			woken.terminals[n.Terminal] = true
			woken.refs[strings.ToLower(n.Ref)] = true
		}
	}
	return woken
}

// cleanupSubagentTrees removes the detached `agent-<hex>` trees that the reviewers and the verifiers of a
// review leave behind, each only when keepReason finds nothing to lose. A failure is reported and never
// stops the sweep.
//
// The script stopped with Node's trace when Orca's list of a repository's worktrees came back with no
// result and no reason. That is a failure of the list here, as a refusal is.
func (r *run) cleanupSubagentTrees(hosts []sweepHost, worktrees []orcaWorktree, o options) (cleanupResult, error) {
	out := cleanupResult{}
	lsof := r.cwdListing()
	nowMs := r.e.nowMs()
	for _, host := range hosts {
		trees, err := r.gitTrees(host.root)
		if err != nil {
			out.Failed = append(out.Failed, failedPath{Path: host.root, Error: err.Error()})
			continue
		}
		_, name, _ := strings.Cut(host.repo, "/")
		name, _, _ = strings.Cut(name, "/")
		candidates := subagentTrees(trees, name)
		if len(candidates) == 0 {
			continue
		}
		reviewWorking := ""
		for _, w := range worktrees {
			if w.RepoID == host.repoID && strings.HasPrefix(basename(w.Path), "review-") && sweepAnyWorking(w.Agents) {
				reviewWorking = basename(w.Path)
				break
			}
		}
		type orcaTree struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}
		var orcaTrees []orcaTree
		listed, removedHere := false, 0
	trees:
		for _, t := range candidates {
			if reason := keepReason(r.treeFacts(t, host.root, lsof), nowMs, sweepMs(r.cfg.cleanupIdle), reviewWorking); reason != "" {
				out.Kept = append(out.Kept, keptPath{Path: t.Path, Reason: reason})
				continue
			}
			if o.dryRun {
				out.Removed = append(out.Removed, t.Path)
				continue
			}
			if !listed {
				result, refused, err := r.orcaCall(true, "worktree list", orca.With("repo", "id:"+host.repoID))
				if err != nil {
					return out, err
				}
				if result == nil {
					if refused == "" {
						refused = "no result"
					}
					out.Failed = append(out.Failed, failedPath{Path: t.Path, Error: "orca worktree list failed: " + refused})
					break trees
				}
				var answer struct {
					Worktrees []orcaTree `json:"worktrees"`
				}
				decoded(result, &answer)
				orcaTrees, listed = answer.Worktrees, true
			}
			var tracked *orcaTree
			for i, w := range orcaTrees {
				if w.Path != "" && realpathOr(w.Path) == realpathOr(t.Path) {
					tracked = &orcaTrees[i]
					break
				}
			}
			fault := ""
			if tracked != nil {
				_, refused, err := r.orcaCall(true, "worktree rm", orca.With("worktree", "id:"+tracked.ID), orca.On("force"))
				if err != nil {
					return out, err
				}
				fault = refused
			} else if err := r.gitRemoveTree(host.root, t.Path); err != nil {
				fault = err.Error()
			}
			// An exit 0 is not a removal: the directory has been seen to survive one.
			if fault == "" && exists(t.Path) {
				fault = "it survived the removal"
			}
			if fault != "" {
				out.Failed = append(out.Failed, failedPath{Path: t.Path, Error: fault})
				continue
			}
			out.Removed = append(out.Removed, t.Path)
			removedHere++
		}
		if removedHere > 0 {
			if err := r.gitPruneTrees(host.root); err != nil {
				out.Failed = append(out.Failed, failedPath{Path: host.root, Error: err.Error()})
			}
		}
	}
	return out, nil
}

func sweepAnyWorking(agents []orcaAgent) bool {
	for _, agent := range agents {
		if is(agent.State, "working") {
			return true
		}
	}
	return false
}

// sweepLoupe is loupe's runs for the housekeeping, or why there are none.
type sweepLoupe struct {
	runs []loupeRun
	// err has text when the runs could not be read. Every review is kept then.
	err string
}

// housekeepingLoupeRuns reads loupe's runs for the housekeeping. With loupe absent or failing, it keeps
// every review, because a round might be unpublished, and a scheduled sweep with a thin PATH would otherwise
// read every pull request as having none.
//
// This is not the read that a plan makes, which stops the verb on any failure and asks for loupe's own
// envelope. Any status other than 0 keeps every review here, whatever loupe printed, and a list of runs is
// taken with the envelope or without it. So the call is made here, through the run's runner.
func (r *run) housekeepingLoupeRuns() sweepLoupe {
	res, err := r.e.Run.Capture(r.ctx, proc.Cmd{Name: "loupe", Args: []string{"list", "--json"}, Limit: sweepLoupeLimit})
	if errors.Is(err, proc.ErrNotFound) {
		return sweepLoupe{err: "loupe is not on PATH, so unpublished rounds are unknown"}
	}
	if err != nil {
		return sweepLoupe{err: "loupe list failed: " + err.Error()}
	}
	if res.Status != 0 {
		detail := jscompat.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = "loupe list --json exited with status " + strconv.Itoa(res.Status)
		}
		return sweepLoupe{err: "loupe list failed: " + detail}
	}
	parsed, err := jscompat.Parse([]byte(jscompat.TrimSpace(string(res.Stdout))))
	if err == nil && parsed == nil {
		// The script read a member of null there, which JavaScript refuses.
		err = errors.New("the answer is null")
	}
	if err != nil {
		return sweepLoupe{err: "loupe list returned unparseable JSON (" + err.Error() + ")"}
	}
	doc, _ := parsed.(jscompat.Object)
	found := member(doc, "runs")
	if found == nil {
		result, _ := member(doc, "result").(jscompat.Object)
		found = member(result, "runs")
	}
	list, isList := found.([]any)
	if !isList {
		return sweepLoupe{err: "loupe list printed no runs array"}
	}
	// Only the ref and the state of a run are read, and a run that has neither is no round of any pull
	// request.
	runs := []loupeRun{}
	for _, item := range list {
		entry, _ := item.(jscompat.Object)
		round := loupeRun{}
		round.Ref, _ = member(entry, "ref").(string)
		round.State, _ = member(entry, "state").(string)
		runs = append(runs, round)
	}
	return sweepLoupe{runs: runs}
}

// sweepPR is the state of a pull request, or why it could not be read.
type sweepPR struct {
	state, err string
}

// prStateOf reads the state of a pull request, softly, so that one failed lookup keeps one review and stops
// nothing.
func (r *run) prStateOf(slug string, number int) sweepPR {
	state, err := r.gh().PullState(r.ctx, slug, number)
	if err != nil {
		detail := err.Error()
		var call *ghcli.CallError
		if errors.As(err, &call) {
			detail = call.Detail
		}
		return sweepPR{err: "gh pr view failed: " + detail}
	}
	return sweepPR{state: state}
}

// sweepTree is one entry of reviewTrees. An entry with review set is one review worktree. The other kind,
// one for each clone, stands for the clone itself, and holds every linked worktree of it.
type sweepTree struct {
	// root is the clone, and slug its owner/name.
	root, slug string
	review     bool
	// number is the pull request of a review worktree, tree the worktree as git lists it, and row its
	// row in Orca's list, or nil when Orca does not track it.
	number int
	tree   gitTree
	row    *orcaWorktree
	// trees holds the linked worktrees of the clone, for the entry that stands for the clone.
	trees []gitTree
}

// reviewTrees lists every `review-<abbrev>-<n>` worktree of every local Orca clone, with its Orca row when
// Orca tracks it. Not only the queued repos: a merged PR has left the queue. failed holds the clones whose
// worktrees git could not list.
func (r *run) reviewTrees(worktrees []orcaWorktree) (items []sweepTree, failed []houseItem, err error) {
	clones, err := r.orcaRepoClones()
	if err != nil {
		return nil, nil, err
	}
	// Orca and git can spell one folder in two ways. A row with no folder is the row of no worktree.
	real := make([]string, len(worktrees))
	for i, w := range worktrees {
		if w.Path != "" {
			real[i] = realpathOr(w.Path)
		}
	}
	for _, c := range clones {
		if c.Slug == "" {
			continue
		}
		all, err := r.gitTrees(c.Dir)
		if err != nil {
			failed = append(failed, houseItem{What: c.Dir, Error: err.Error()})
			continue
		}
		// The first tree of the list is the clone's own.
		trees := all[min(1, len(all)):]
		for _, t := range trees {
			number, isReview := prOfReviewName(basename(t.Path))
			if !isReview {
				continue
			}
			item := sweepTree{root: c.Dir, slug: c.Slug, review: true, number: number, tree: t}
			at := realpathOr(t.Path)
			for i := range worktrees {
				if real[i] != "" && real[i] == at {
					item.row = &worktrees[i]
					break
				}
			}
			items = append(items, item)
		}
		items = append(items, sweepTree{root: c.Dir, slug: c.Slug, trees: trees})
	}
	return items, failed, nil
}

// closeFinishedTabs closes the tab of each review agent whose PR's rounds are all published and that has
// rested an hour, and the loupe tab of each published round. The worktree stays for the next round.
func (r *run) closeFinishedTabs(worktrees []orcaWorktree, loupe sweepLoupe, woken sweepWoken, o options) (housekeeping, error) {
	out := housekeeping{}
	nowMs := r.e.nowMs()
	items, _, err := r.reviewTrees(worktrees)
	if err != nil {
		return out, err
	}
	var reviews map[string]string
	psFailure, psRead := "", false
	for _, item := range items {
		if !item.review || item.row == nil {
			continue
		}
		ref := item.slug + "#" + strconv.Itoa(item.number)
		state := ""
		if loupe.err == "" {
			state = loupeState(loupe.runs, item.slug, item.number)
		}
		var terminals []orcaTerminal
		listed, truncated, listFailure := false, false, ""
		list := func() error {
			if listed {
				return nil
			}
			listed = true
			result, refused, err := r.orcaCall(true, "terminal list", orca.With("worktree", "id:"+item.row.WorktreeID))
			if err != nil {
				return err
			}
			if result == nil {
				if listFailure = refused; listFailure == "" {
					listFailure = "no result"
				}
				return nil
			}
			var answer struct {
				Terminals []orcaTerminal `json:"terminals"`
				Truncated any            `json:"truncated"`
			}
			decoded(result, &answer)
			terminals = answer.Terminals
			truncated, _ = answer.Truncated.(bool)
			return nil
		}
		closed := map[string]bool{}
		closeTerminal := func(what string, terminal orcaTerminal, among []orcaTerminal) error {
			// Orca closes the recorded tab of an orphaned pane, so --tab is judged by that tab.
			panes, _ := livePanes(among, truncated)
			tabID, _, _ := strings.Cut(panes[terminal.Handle], ":")
			command, flags := fromArgs(closeArgs(among, terminal.Handle, tabID, truncated))
			_, refused, err := r.orcaCall(true, command, flags...)
			if err != nil {
				return err
			}
			if refused != "" {
				out.Failed = append(out.Failed, houseItem{What: what, Error: "orca terminal close failed: " + refused})
				return nil
			}
			closed[terminal.Handle] = true
			out.Done = append(out.Done, houseItem{What: what})
			return nil
		}
		agentPanes := map[string]bool{}
		for _, agent := range item.row.Agents {
			tabID, leafID, _ := strings.Cut(agent.PaneKey, ":")
			leafID, _, _ = strings.Cut(leafID, ":")
			agentPanes[tabID+":"+leafID] = true
			what := ref + " review tab (" + basename(item.tree.Path) + ")"
			reason := loupe.err
			if reason == "" {
				reason = tabKeepReason(agent, state, nowMs, sweepMs(r.cfg.cleanupIdle))
			}
			if reason != "" {
				out.Kept = append(out.Kept, houseItem{What: what, Reason: reason})
				continue
			}
			if err := list(); err != nil {
				return out, err
			}
			if listFailure != "" {
				out.Failed = append(out.Failed, houseItem{What: what, Error: "orca terminal list failed: " + listFailure})
				continue
			}
			var terminal *orcaTerminal
			panes, unplaced := livePanes(terminals, truncated)
			for i, t := range terminals {
				if panes[t.Handle] == tabID+":"+leafID {
					terminal = &terminals[i]
					break
				}
			}
			unclear := false
			for _, pane := range unplaced {
				unclear = unclear || pane == tabID+":"+leafID
			}
			if terminal == nil && unclear {
				out.Kept = append(out.Kept, houseItem{What: what, Reason: "Orca cannot tell which terminal is in its pane"})
				continue
			}
			if terminal == nil {
				continue
			}
			// The snapshot predates the nudge, which woke this agent.
			if woken.terminals[terminal.Handle] {
				out.Kept = append(out.Kept, houseItem{What: what, Reason: "nudged in this sweep"})
				continue
			}
			if o.dryRun {
				out.Done = append(out.Done, houseItem{What: what})
				continue
			}
			if err := closeTerminal(what, *terminal, terminals); err != nil {
				return out, err
			}
		}

		// The loupe tabs. With no round in loupe there is none, and with loupe unread none can be closed.
		if state == "" || state == loupeNone {
			continue
		}
		where := " loupe tab (" + basename(item.tree.Path) + ")"
		if !psRead {
			psRead = true
			reviews, psFailure = r.loupeReviewPanes()
		}
		if psFailure != "" {
			out.Failed = append(out.Failed, houseItem{What: ref + where, Error: psFailure})
			continue
		}
		prefix := strings.ToLower(ref) + "@"
		running := false
		for _, round := range reviews {
			running = running || strings.HasPrefix(strings.ToLower(round), prefix)
		}
		if !running {
			continue
		}
		reported := listed && listFailure != ""
		if err := list(); err != nil {
			return out, err
		}
		if listFailure != "" {
			if !reported {
				out.Failed = append(out.Failed, houseItem{What: ref + where, Error: "orca terminal list failed: " + listFailure})
			}
			continue
		}
		// A pane that this sweep closed is no other pane of its tab, so the loupe pane can take the tab.
		left := []orcaTerminal{}
		for _, t := range terminals {
			if !closed[t.Handle] {
				left = append(left, t)
			}
		}
		panes, unplaced := livePanes(left, truncated)
		for _, t := range left {
			round, found := reviews[t.Handle]
			if !found || !strings.HasPrefix(strings.ToLower(round), prefix) {
				continue
			}
			what := round + where
			if _, unclear := unplaced[t.Handle]; unclear {
				out.Kept = append(out.Kept, houseItem{What: what, Reason: "Orca cannot tell which pane it is in"})
				continue
			}
			if pane := panes[t.Handle]; pane == "" || agentPanes[pane] {
				continue
			}
			if reason := roundKeepReason(loupe.runs, round); reason != "" {
				out.Kept = append(out.Kept, houseItem{What: what, Reason: reason})
				continue
			}
			if o.dryRun {
				out.Done = append(out.Done, houseItem{What: what})
				continue
			}
			if err := closeTerminal(what, t, left); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// loupeReviewPanes maps the Orca terminal of each running `loupe review <run>` to its run, or returns why it
// could not. loupe handoff starts review in a split of the agent's pane, and the process inherits that split's
// ORCA_TERMINAL_HANDLE. Orca's own list cannot tell that pane from a shell.
func (r *run) loupeReviewPanes() (map[string]string, string) {
	res, err := r.e.Run.Capture(r.ctx, proc.Cmd{Name: "ps", Args: []string{"xeww", "-o", "pid=,ppid=,command="}, Limit: lsofLimit})
	if err != nil {
		return nil, "ps failed: " + err.Error()
	}
	if res.Status != 0 {
		detail := jscompat.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = "ps exited with status " + strconv.Itoa(res.Status)
		}
		return nil, "ps failed: " + detail
	}
	return loupeReviewsIn(string(res.Stdout), r.loupeRoot()), ""
}

// loupeRoot is the store that the sweep's `loupe list` reads, found as loupe finds it.
func (r *run) loupeRoot() string {
	if root, _ := r.e.variable("LOUPE_HOME"); root != "" {
		return filepath.Clean(root)
	}
	if data, _ := r.e.variable("XDG_DATA_HOME"); data != "" {
		return filepath.Join(data, "loupe")
	}
	return filepath.Join(r.e.Settings.Home, ".local", "share", "loupe")
}

var sweepReviewRef = regexp.MustCompile(`^refs/review-batch/pr(\d+)$`)

// retireClosedReviews removes the worktree, folder, branch and private ref of each review whose PR is merged
// or closed, and each private ref left without a worktree. Each guard keeps the item and says why. A failure
// is reported and never stops the sweep.
//
// lasting holds the reviews that were kept for a reason that only a person can clear, which the sweep's
// state records for the hourly check.
//
// closed is what the step before this one did, which closed the tabs of the finished reviews.
func (r *run) retireClosedReviews(worktrees []orcaWorktree, loupe sweepLoupe, woken sweepWoken, closed housekeeping, o options) (out housekeeping, lasting []sweepKept, err error) {
	// A tab that this sweep closed leaves a process that is on its way out.
	closedHere := map[string]bool{}
	for _, tab := range closed.Done {
		closedHere[strings.ToLower(tab.What)] = true
		if round, where, found := strings.Cut(tab.What, " loupe tab ("); found {
			pr, _, _ := strings.Cut(round, "@")
			closedHere[strings.ToLower(pr+" review tab ("+where)] = true
		}
	}
	nowMs := r.e.nowMs()
	lsof := r.cwdListing()
	states := map[string]sweepPR{}
	prState := func(slug string, number int) sweepPR {
		key := strings.ToLower(slug + "#" + strconv.Itoa(number))
		if _, known := states[key]; !known {
			states[key] = r.prStateOf(slug, number)
		}
		return states[key]
	}
	deleteRef := func(root, ref, what string) {
		if o.dryRun {
			out.Done = append(out.Done, houseItem{What: what})
			return
		}
		if err := r.gitDeleteRef(root, ref); err != nil {
			out.Failed = append(out.Failed, houseItem{What: what, Error: err.Error()})
			return
		}
		out.Done = append(out.Done, houseItem{What: what})
	}
	today := sweepDay(r.e.now())

	items, failed, err := r.reviewTrees(worktrees)
	if err != nil {
		return out, nil, err
	}
	out.Failed = append(out.Failed, failed...)
	for _, item := range items {
		if !item.review {
			// Private refs whose worktree is already gone.
			live := map[int]bool{}
			for _, t := range item.trees {
				if number, isReview := prOfReviewName(basename(t.Path)); isReview {
					live[number] = true
				}
			}
			for _, ref := range r.gitRefsUnder(item.root, "refs/review-batch/") {
				m := sweepReviewRef.FindStringSubmatch(ref)
				if m == nil {
					continue
				}
				// A number that is too large for an int is the number of no pull request.
				number, err := strconv.Atoi(m[1])
				if err != nil || live[number] {
					continue
				}
				what := "ref " + ref + " in " + item.root
				pr := prState(item.slug, number)
				switch {
				case loupe.err != "":
					out.Kept = append(out.Kept, houseItem{What: what, Reason: loupe.err})
				case loupeState(loupe.runs, item.slug, number) == loupeUnpublished:
					out.Kept = append(out.Kept, houseItem{What: what, Reason: "an unpublished loupe round"})
				case pr.err != "":
					out.Failed = append(out.Failed, houseItem{What: what, Error: pr.err})
				case pr.state == "OPEN":
					out.Kept = append(out.Kept, houseItem{What: what, Reason: "the PR is open"})
				case pr.state != "MERGED" && pr.state != "CLOSED":
					out.Kept = append(out.Kept, houseItem{What: what, Reason: "the PR is in state '" + pr.state + "'"})
				default:
					deleteRef(item.root, ref, what)
				}
			}
			continue
		}
		ref := item.slug + "#" + strconv.Itoa(item.number)
		what := ref + " worktree " + item.tree.Path
		pr := prState(item.slug, item.number)
		if pr.err != "" {
			out.Failed = append(out.Failed, houseItem{What: what, Error: pr.err})
			continue
		}
		if pr.state == "OPEN" {
			continue
		}
		reason, inside := loupe.err, false
		if reason == "" && woken.refs[strings.ToLower(ref)] {
			reason = "its agent was nudged in this sweep"
		}
		if reason == "" {
			check := retireCheck{PRState: pr.state, Loupe: loupeState(loupe.runs, item.slug, item.number),
				Facts: r.treeFacts(item.tree, item.root, lsof), NowMs: nowMs, MinIdleMs: sweepMs(r.cfg.cleanupIdle)}
			if item.row != nil {
				check.Agents = item.row.Agents
			}
			reason = retireKeepReason(check)
			// A lock and uncommitted work are the tree's own, and no hour clears either: a person has to.
			// So it is with a process that works inside the tree: mostly it is the review's own agent,
			// whose tab stays open while loupe has no round of the pull request, until a person closes it.
			// Two things can be gone by the next hour, and neither is recorded, so that the hourly check
			// counts the review again: a check that could not run, such as an lsof that ran out of time,
			// and the process of a tab that this very sweep closed.
			switch {
			case check.Facts.Error != "":
			case reason == "locked" && check.Facts.Locked, reason == "uncommitted changes" && check.Facts.Dirty:
				inside = true
			case check.Facts.InUse != "" && strings.HasPrefix(reason, "a process has its cwd inside it"):
				inside = !closedHere[strings.ToLower(ref+" review tab ("+basename(item.tree.Path)+")")]
			}
		}
		if reason != "" {
			out.Kept = append(out.Kept, houseItem{What: what, Reason: reason})
			if inside {
				lasting = append(lasting, sweepKept{Ref: ref, Worktree: item.tree.Path, Reason: reason, Day: today})
			}
			continue
		}
		// Judged before the worktree goes, while its branch and the PR ref both exist. A detached worktree
		// has no branch to keep its commits, so a commit found nowhere else keeps the worktree itself.
		branch := strings.TrimPrefix(item.tree.Branch, "refs/heads/")
		prSHA := r.gitCommit(item.root, "refs/review-batch/pr"+strconv.Itoa(item.number))
		tip := item.tree.Head
		if branch != "" {
			tip = r.gitCommit(item.root, "refs/heads/"+branch)
		}
		commitReason := "its commit could not be read"
		if tip != "" {
			onPrRef := prSHA != "" && r.gitIsAncestor(item.root, tip, prSHA)
			// The script wrote the worktree's own branch into a text, and a worktree with no branch gave
			// the word null there. So a branch that is named null does not count for such a worktree.
			own := "refs/heads/null"
			if branch != "" {
				own = "refs/heads/" + branch
			}
			onOtherRef := false
			for _, holder := range r.gitRefsWith(item.root, tip) {
				// The review-batch refs do not count: this sweep may delete any of them.
				if holder != own && !strings.HasPrefix(holder, "refs/review-batch/") {
					onOtherRef = true
					break
				}
			}
			commitReason = branchKeepReason(onPrRef, onOtherRef)
		}
		if branch == "" && commitReason != "" {
			out.Kept = append(out.Kept, houseItem{What: what, Reason: commitReason})
			lasting = append(lasting, sweepKept{Ref: ref, Worktree: item.tree.Path, Reason: commitReason, Day: today})
			continue
		}
		if o.dryRun {
			out.Done = append(out.Done, houseItem{What: what})
		} else {
			fault := ""
			if item.row != nil {
				_, refused, err := r.orcaCall(true, "worktree rm", orca.With("worktree", "id:"+item.row.WorktreeID), orca.On("force"))
				if err != nil {
					return out, lasting, err
				}
				fault = refused
			} else if err := r.gitRemoveTree(item.root, item.tree.Path); err != nil {
				fault = err.Error()
			}
			// An exit 0 is not a removal: the directory has been seen to survive one.
			if fault == "" && exists(item.tree.Path) {
				fault = "it survived the removal"
			}
			if fault != "" {
				out.Failed = append(out.Failed, houseItem{What: what, Error: fault})
				continue
			}
			out.Done = append(out.Done, houseItem{What: what})
			if err := r.gitPruneTrees(item.root); err != nil {
				out.Failed = append(out.Failed, houseItem{What: item.root, Error: err.Error()})
			}
		}
		if branch != "" {
			branchWhat := "branch " + branch + " in " + item.root
			switch {
			case commitReason != "":
				out.Kept = append(out.Kept, houseItem{What: branchWhat, Reason: commitReason})
			case o.dryRun:
				out.Done = append(out.Done, houseItem{What: branchWhat})
			default:
				if err := r.gitDeleteBranch(item.root, branch); err != nil {
					out.Failed = append(out.Failed, houseItem{What: branchWhat, Error: err.Error()})
				} else {
					out.Done = append(out.Done, houseItem{What: branchWhat})
				}
			}
		}
		if prSHA != "" {
			privateRef := "refs/review-batch/pr" + strconv.Itoa(item.number)
			deleteRef(item.root, privateRef, "ref "+privateRef+" in "+item.root)
		}
	}
	return out, lasting, nil
}

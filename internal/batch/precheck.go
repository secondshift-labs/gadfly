package batch

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
)

// The check of `gadfly sweep --check`: whether a sweep has work. An automation runs it before each hourly
// sweep, and starts the agent only when the check ends with status 0. So the check answers "nothing to do",
// status 1, only when it has established that: any fault, and the end of its time, is status 0, and the
// sweep then runs and meets the same fault where a person reads it.
//
// Work is a review that the sweep would start, or housekeeping that is due: a stalled agent to nudge, a
// finished review's tab to close, or a merged or closed pull request's review to retire. The check decides
// each with the sweep's own functions, on what Orca, loupe and GitHub answer and on what the plan files
// record. It takes no lock and writes no file, and it does not look inside a worktree for uncommitted work
// or for a process: the sweep records each review that it kept for such a reason, and the check does not
// count that review again on the same day. Leftover trees of subagents are not counted. The next sweep that
// runs removes them.

// checker is one run of the check: a copy of the run that prints no warning and that ends with the check's
// time, and what the check measures for --timing.
type checker struct {
	r     *run
	o     options
	times *checkTimes
}

// The parts of the check that --timing names, in the order that it prints them.
const (
	partQueue   = "the queue"
	partChanged = "what changed since the last sweep"
	partOrca    = "orca"
	partLoupe   = "loupe"
	partLookups = "lookups"
)

// checkPart is the time that one part of the check took. A part that never began was not asked. A part that
// is still open when the times are printed, or that ended only once the check's time was over, is one that
// the check was in when its time ran out.
type checkPart struct {
	asked bool
	// cut is true for a part that the end of the check's time stopped.
	cut bool
	// open counts the spans that began and have not ended, and since is when the first of them began.
	open  int
	since time.Time
	// took is the time of the spans that ended, and count is what they counted: calls, or pull requests.
	took  time.Duration
	count int
}

// checkTimes holds the time of each part. The lookups of pull requests run side by side, and so do their
// calls to loupe, so every change is made under the lock.
type checkTimes struct {
	// ctx ends with the check's time.
	ctx   context.Context
	mu    sync.Mutex
	parts map[string]*checkPart
}

// begin starts a span of a part, and returns the function that ends it with what the span counted.
func (t *checkTimes) begin(name string) (end func(count int)) {
	start := time.Now()
	t.mu.Lock()
	part := t.parts[name]
	if part == nil {
		part = &checkPart{}
		t.parts[name] = part
	}
	part.asked = true
	if part.open == 0 {
		part.since = start
	}
	part.open++
	t.mu.Unlock()
	return func(count int) {
		t.mu.Lock()
		part.open--
		part.took += time.Since(start)
		part.count += count
		// A call that the end of the check's time stopped returns a moment after it. Whether that moment is
		// before the times are printed or after them is chance, and the line has to be the same.
		part.cut = part.cut || t.ctx.Err() != nil
		t.mu.Unlock()
	}
}

// checkClock is a runner that times each call to Orca and to loupe, for --timing.
type checkClock struct {
	proc.Runner
	times *checkTimes
}

// Capture implements proc.Runner.
func (c *checkClock) Capture(ctx context.Context, cmd proc.Cmd) (proc.Result, error) {
	if cmd.Name != partOrca && cmd.Name != partLoupe {
		return c.Runner.Capture(ctx, cmd)
	}
	end := c.times.begin(cmd.Name)
	defer end(1)
	return c.Runner.Capture(ctx, cmd)
}

// precheck answers whether a sweep has work. It returns nil for work, errStopped for nothing to do, and any
// other error for a check that could not tell, which Main turns into status 0.
func (r *run) precheck(o options) error {
	ctx, cancel := context.WithTimeout(r.ctx, r.cfg.checkLimit)
	defer cancel()
	inner := *r
	inner.ctx = ctx
	times := &checkTimes{ctx: ctx, parts: map[string]*checkPart{}}
	inner.e.Run = &checkClock{Runner: r.e.Run, times: times}
	// The housekeeping's warnings are the sweep's to print. Each would come back every hour here.
	inner.e.Stderr = io.Discard
	c := &checker{r: &inner, o: o, times: times}

	type answer struct {
		work bool
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		work, err := c.decide()
		done <- answer{work, err}
	}()
	var got answer
	select {
	case got = <-done:
		// A call that the end of the check's time stopped fails in its own words. The line names the cause.
		if got.err != nil && ctx.Err() != nil {
			got.err = c.outOfTime()
		}
	case <-ctx.Done():
		got = answer{err: c.outOfTime()}
	}
	if o.timing {
		c.printTiming()
	}
	switch {
	case got.err != nil:
		return got.err
	case got.work:
		return nil
	}
	return errStopped
}

// outOfTime is the fault of a check that did not finish inside its time.
func (c *checker) outOfTime() error {
	return fail("the check did not finish within %ss, so the sweep runs — raise the setting sweep.checkSeconds if this lasts", seconds(c.r.cfg.checkLimit))
}

// printTiming prints one line for each part of the check: the queue, Orca, loupe and the lookups of pull
// requests, and the question of what changed when it was asked. A part that the check never reached says so,
// because the check stops at the first work that it finds. A part that was still running when the check's
// time ran out says that, with the time that it had taken: it is the part to look at.
func (c *checker) printTiming() {
	took := func(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', 2, 64) + "s" }
	count := func(n int, one, many string) string {
		if n == 1 {
			return ", 1 " + one
		}
		return ", " + strconv.Itoa(n) + " " + many
	}
	c.times.mu.Lock()
	defer c.times.mu.Unlock()
	for _, name := range []string{partQueue, partChanged, partOrca, partLoupe, partLookups} {
		part := c.times.parts[name]
		switch {
		case part == nil || !part.asked:
			switch name {
			case partChanged:
				// The question is asked only with the setting sweep.checkChangedOnly.
			case partLookups:
				c.r.say("timing: no pull request was looked up\n")
			default:
				c.r.say("timing: %s was not asked\n", name)
			}
		case part.open > 0:
			c.r.say("timing: %s still ran after %s, when the check gave up\n", name, took(part.took+time.Since(part.since)))
		case part.cut:
			c.r.say("timing: %s still ran after %s, when the check gave up\n", name, took(part.took))
		case name == partOrca || name == partLoupe:
			c.r.say("timing: %s %s%s\n", name, took(part.took), count(part.count, "call", "calls"))
		case name == partLookups:
			c.r.say("timing: %s %s%s\n", name, took(part.took), count(part.count, "pull request", "pull requests"))
		default:
			c.r.say("timing: %s %s\n", name, took(part.took))
		}
	}
}

// decide runs the parts of the check, the cheap ones first, and stops at the first work that it finds.
func (c *checker) decide() (work bool, err error) {
	r := c.r
	state, err := r.readSweepState()
	if err != nil {
		return false, err
	}
	state.listen(false, sweepDay(r.e.now()))
	worktrees, err := r.sweepWorktrees()
	if err != nil {
		return false, err
	}
	loupe := r.housekeepingLoupeRuns()

	// The housekeeping, as the sweep does it with --dry-run: it says what it would do, and does none of it.
	dry := c.o
	dry.dryRun = true
	recorded := map[string]bool{}
	for _, hold := range state.held {
		recorded[hold.Key] = true
	}
	nudged, err := r.nudgeStalled(worktrees, state, dry, r.e.nowMs())
	if err != nil {
		return false, err
	}
	if len(nudged.Nudged) > 0 {
		return true, nil
	}
	// An agent that stopped on a session limit, and whose hold no sweep has recorded yet. The sweep records
	// when the limit ends, once, and nudges after that time. The check writes nothing, so without that
	// record it would work the time out anew each hour: from the present, where Orca gives no time for the
	// stop, and then the time never comes. So one sweep has to run.
	for _, hold := range state.held {
		if !recorded[hold.Key] {
			return true, nil
		}
	}
	tabs, err := r.closeFinishedTabs(worktrees, loupe, sweepWokenBy(nudges{}), dry)
	if err != nil {
		return false, err
	}
	if len(tabs.Done) > 0 {
		return true, nil
	}
	if len(tabs.Failed) > 0 {
		return false, fail("the check cannot tell whether %s is due to close — %s", tabs.Failed[0].What, tabs.Failed[0].Error)
	}
	if work, err = c.retireDue(worktrees, loupe, state); work || err != nil {
		return work, err
	}

	// The reviews. With the setting sweep.checkChangedOnly, GitHub is first asked one small question.
	if c.unchanged(state) {
		return false, nil
	}
	end := c.times.begin(partQueue)
	reviews, err := r.sweepQueue()
	end(0)
	if err != nil {
		return false, err
	}
	return c.launchDue(reviews, worktrees)
}

// checkMargin is how far before the last sweep's read of its queue the question of what changed reaches.
// GitHub's search learns of a change a little after it happened, so a pull request that changed just before
// that read can be missing from the queue that the sweep saw. Asking from a few minutes earlier counts it.
const checkMargin = 5 * time.Minute

// unchanged reports whether the check may answer without the queue: the setting sweep.checkChangedOnly is on,
// the last sweep left no review to start, and no pull request in the queue's scope was updated since that
// sweep read its queue. Anything that is not certain gives false, and the full check then runs: no time of a
// last sweep, no count of what it left, and a question that failed.
func (c *checker) unchanged(state *sweepState) bool {
	r := c.r
	if !r.cfg.checkChangedOnly || r.e.QueueChanged == nil || !state.hasWaiting || state.waiting != 0 {
		return false
	}
	since, err := time.Parse(time.RFC3339, state.queueAt)
	if err != nil {
		return false
	}
	end := c.times.begin(partChanged)
	changed, err := r.e.QueueChanged(r.ctx, since.Add(-checkMargin))
	end(0)
	return err == nil && !changed
}

// firstOf runs the jobs, as many at one time as the setting sweep.checkParallel gives, and reports whether
// one of them found what is looked for. Once one has, or one has failed, no further job is started. Each job
// looks up one pull request.
func (c *checker) firstOf(jobs []func() (bool, error)) (found bool, err error) {
	if len(jobs) == 0 {
		return false, nil
	}
	end := c.times.begin(partLookups)
	var stop atomic.Bool
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(1, c.r.cfg.checkParallel))
	started := 0
	for _, job := range jobs {
		slots <- struct{}{}
		if stop.Load() {
			<-slots
			break
		}
		started++
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			hit, jobErr := job()
			if !hit && jobErr == nil {
				return
			}
			stop.Store(true)
			mu.Lock()
			// A failure outranks a find: the check then cannot tell, which is the answer that lets the sweep run.
			if jobErr != nil && err == nil {
				err = jobErr
			}
			found = found || hit
			mu.Unlock()
		}()
	}
	wg.Wait()
	end(started)
	if err != nil {
		return false, err
	}
	return found, nil
}

// retireDue reports whether the sweep would retire a review: the worktree of a pull request that is merged
// or closed, or a private ref that such a pull request left with no worktree. It asks GitHub for the state of
// each pull request that has one, and judges the rest from Orca's rows and loupe's runs, as the sweep does.
//
// What only a look inside the worktree shows is not judged: uncommitted work, a lock, a process that works
// there, a commit that no other ref holds, and how long ago it was touched. A review that the sweep kept
// today for one of those is left out. One that was touched within the hour counts as due, and the sweep that
// then runs keeps it for that hour.
func (c *checker) retireDue(worktrees []orcaWorktree, loupe sweepLoupe, state *sweepState) (bool, error) {
	r := c.r
	// With no runs of loupe to read, the sweep keeps every review, so none is due.
	if loupe.err != "" {
		return false, nil
	}
	items, failed, err := r.reviewTrees(worktrees)
	if err != nil {
		return false, err
	}
	if len(failed) > 0 {
		return false, fail("the check cannot list the worktrees of %s — %s", failed[0].What, failed[0].Error)
	}
	kept := map[string]bool{}
	for _, k := range state.keptToday(r.e.now()) {
		kept[strings.ToLower(k.Ref)+"\x00"+k.Worktree] = true
	}
	nowMs := r.e.nowMs()
	var jobs []func() (bool, error)
	asked := map[string]bool{}
	// closed looks one pull request up, and reports whether it is merged or closed.
	closed := func(slug string, number int) (bool, error) {
		pr := r.prStateOf(slug, number)
		if pr.err != "" {
			return false, fail("the check cannot read the state of %s#%d — %s", slug, number, pr.err)
		}
		return pr.state == "MERGED" || pr.state == "CLOSED", nil
	}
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
				number, err := strconv.Atoi(m[1])
				key := strings.ToLower(item.slug + "#" + m[1])
				if err != nil || live[number] || asked[key] || loupeState(loupe.runs, item.slug, number) == loupeUnpublished {
					continue
				}
				asked[key] = true
				jobs = append(jobs, func() (bool, error) { return closed(item.slug, number) })
			}
			continue
		}
		ref := item.slug + "#" + strconv.Itoa(item.number)
		if kept[strings.ToLower(ref)+"\x00"+item.tree.Path] {
			continue
		}
		// The sweep's own rule, with the facts of a worktree that has nothing to lose and that rested long
		// ago. What is left to decide it is loupe's rounds and the agents that Orca lists.
		check := retireCheck{PRState: "CLOSED", Loupe: loupeState(loupe.runs, item.slug, item.number),
			Facts: keepFacts{Reachable: true, MtimeMs: math.Inf(-1)}, NowMs: nowMs, MinIdleMs: sweepMs(r.cfg.cleanupIdle)}
		if item.row != nil {
			check.Agents = item.row.Agents
		}
		if retireKeepReason(check) != "" {
			continue
		}
		asked[strings.ToLower(ref)] = true
		jobs = append(jobs, func() (bool, error) { return closed(item.slug, item.number) })
	}
	return c.firstOf(jobs)
}

// checkHost is a review of the queue that the sweep can host: its clone is on this machine, and Orca tracks
// that clone under an id.
type checkHost struct {
	review queueReview
	repoID string
}

// checkCandidate is a review of the queue that launches by itself and that no agent works on, with the
// worktree that an earlier round of it left, or nil.
type checkCandidate struct {
	review   queueReview
	existing *orcaWorktree
}

// launchedRefs returns the pull requests that a plan file in the plan folder records a launch of, each by
// keyOf. certain is false when the folder or one of its plans cannot be read as a plan: a record may then be
// there that this did not see.
func (r *run) launchedRefs() (refs map[string]bool, certain bool) {
	dir := r.planDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	refs = map[string]bool{}
	for _, entry := range entries {
		if !sweepPlanName.MatchString(entry.Name()) {
			continue
		}
		text, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, false
		}
		var plan struct {
			Launched []struct {
				Ref string `json:"ref"`
			} `json:"launched"`
		}
		if json.Unmarshal(text, &plan) != nil {
			return nil, false
		}
		for _, launch := range plan.Launched {
			refs[keyOf(launch.Ref)] = true
		}
	}
	return refs, true
}

// launchDue reports whether the sweep would start a review with no pick by the user. The sweep starts none
// while a finished draft waits for a read, so the drafts are judged first. Then each review that launches by
// itself is judged with the plan's own rules, in the order of the queue: an agent that already works on it,
// and a review that already ran at its head, are the two that hold one back.
//
// A pull request is looked up on GitHub only where the answer depends on its head. A review with no round in
// loupe, and no agent in its worktree, is work without a lookup.
//
// One more thing holds a review back, and it is the launch's rule and not the plan's: `launch` opens no
// second terminal on a pull request that its plan file already records at the same head, for the same review
// command. A review whose agent ended before it left a round is in that state: each sweep plans it, and each
// launch passes it over. So when a plan file records a launch of one of these reviews, the check works out
// the plan that the sweep would hand to the launch, and reads the records of that plan's file.
func (c *checker) launchDue(reviews []queueReview, worktrees []orcaWorktree) (bool, error) {
	r, o := c.r, c.o
	candidates := false
	for _, review := range reviews {
		candidates = candidates || autoLaunches(review)
	}
	if !candidates {
		return false, nil
	}
	labels, err := abbrevOverrides(r.e.variable)
	if err != nil {
		return false, failure(err)
	}
	// The same reads as the plan's, which stop on a loupe that the review command needs and that is not
	// there, or is too old, or cannot list its runs. The sweep would stop on each of them too.
	withLoupe, err := r.loupeMode(o.reviewCmd)
	if err != nil {
		return false, err
	}
	var list struct {
		Runs []loupeRun `json:"runs"`
	}
	if withLoupe != "" {
		if err := r.loupeList(&list); err != nil {
			return false, err
		}
	}
	runs := list.Runs

	// The reviews that the sweep can host, as the sweep finds them.
	orcaRepos, err := r.orcaRepos()
	if err != nil {
		return false, err
	}
	idByPath := map[string]string{}
	for _, repo := range orcaRepos {
		if repo.Path != "" {
			idByPath[realpathOr(repo.Path)] = repo.ID
		}
	}
	tracked, err := r.orcaRepoClones()
	if err != nil {
		return false, err
	}
	var hosts []checkHost
	for _, review := range reviews {
		if len(clonesOf(tracked, review.Repo)) > 1 {
			continue
		}
		root, err := r.findClone(review.Repo)
		if err != nil {
			return false, err
		}
		if repoID, tracks := idByPath[realpathOr(root)]; root != "" && tracks {
			hosts = append(hosts, checkHost{review: review, repoID: repoID})
		}
	}

	// head looks one pull request up, and returns the commit of its head.
	head := func(review queueReview) (string, error) {
		var view *planView
		if err := r.gh().PullView(r.ctx, review.Repo, review.Number, &view); err != nil {
			return "", failure(err)
		}
		if view == nil || view.HeadRefOid == "" {
			return "", fail("gh pr view %d gave no head for %s", review.Number, review.Repo)
		}
		return view.HeadRefOid, nil
	}
	// facts reads the rounds of one pull request that are not published, and its newest published round, as
	// the plan does.
	facts := func(review queueReview) (map[string]*loupeFacts, error) {
		factsByRef := map[string]*loupeFacts{}
		var published []loupeRun
		for _, round := range roundsOf(runs, review.Repo, review.Number) {
			if round.State == "published" {
				published = append(published, round)
				continue
			}
			var err error
			if factsByRef[round.Ref], err = r.planRoundFacts(round.Ref); err != nil {
				return nil, err
			}
		}
		if newest := newestRound(published); newest != nil {
			var err error
			if factsByRef[newest.Ref], err = r.planRoundFacts(newest.Ref); err != nil {
				return nil, err
			}
		}
		return factsByRef, nil
	}

	// A finished draft that nobody has read stops every launch. Only a pull request with a round that is
	// not published can have one.
	var drafts []func() (bool, error)
	for _, host := range hosts {
		review := host.review
		unpublished := false
		for _, round := range roundsOf(runs, review.Repo, review.Number) {
			unpublished = unpublished || round.State != "published"
		}
		if !unpublished {
			continue
		}
		drafts = append(drafts, func() (bool, error) {
			at, err := head(review)
			if err != nil {
				return false, err
			}
			factsByRef, err := facts(review)
			if err != nil {
				return false, err
			}
			return runCollision(runs, review.Repo, review.Number, factsByRef, at) != nil, nil
		})
	}
	if unread, err := c.firstOf(drafts); unread || err != nil {
		return false, err
	}

	// The reviews that launch by themselves and that no agent works on, in the order of the queue.
	var open []checkCandidate
	for _, host := range hosts {
		review := host.review
		if !autoLaunches(review) {
			continue
		}
		existing := findReviewWorktree(worktrees, host.repoID, review.Number, worktreeNameFor(review.Repo, review.Number, labels))
		if findLiveTab(existing) == nil {
			open = append(open, checkCandidate{review: review, existing: existing})
		}
	}
	if len(open) == 0 {
		return false, nil
	}
	// The viewer's login decides which reviews on GitHub are the viewer's own. Only a plan without loupe
	// reads them, and --force lifts what they decide.
	me := ""
	if withLoupe == "" && !o.force {
		if me, err = r.gh().User(r.ctx); err != nil {
			return false, failure(err)
		}
	}
	// settled reports whether the plan launches a review whatever its head is. --force lifts every skip but
	// the live agent and the draft, which were both judged above. With loupe, a review that has no published
	// round has nothing else that could hold it back.
	settled := func(cand checkCandidate) bool {
		if o.force {
			return true
		}
		if withLoupe == "" {
			return false
		}
		for _, round := range roundsOf(runs, cand.review.Repo, cand.review.Number) {
			if round.State == "published" {
				return false
			}
		}
		return true
	}
	// launches looks one pull request up, and reports whether the plan launches it, with its head.
	launches := func(cand checkCandidate) (launch bool, at string, err error) {
		review := cand.review
		if at, err = head(review); err != nil {
			return false, "", err
		}
		if withLoupe != "" {
			factsByRef, err := facts(review)
			if err != nil {
				return false, "", err
			}
			return publishedCollision(runs, review.Repo, review.Number, factsByRef, at) == nil, at, nil
		}
		onGitHub, err := r.githubReviews(review.Repo, review.Number)
		if err != nil {
			return false, "", err
		}
		if githubReviewAtHead(onGitHub, me, at) != nil {
			return false, at, nil
		}
		if cand.existing != nil && cand.existing.Path != "" {
			if treeAt, ok := r.tryGit(inTree(cand.existing.Path, "rev-parse", "HEAD")...); ok && treeAt == at {
				return false, at, nil
			}
		}
		return true, at, nil
	}

	recorded, certain := r.launchedRefs()
	mayBeRecorded := !certain
	for _, cand := range open {
		mayBeRecorded = mayBeRecorded || recorded[keyOf(refOf(cand.review))]
	}
	if !mayBeRecorded {
		// No plan records a launch of any of them, so the first that the plan launches is work.
		var lookups []func() (bool, error)
		for _, cand := range open {
			if settled(cand) {
				return true, nil
			}
			lookups = append(lookups, func() (bool, error) {
				launch, _, err := launches(cand)
				return launch, err
			})
		}
		return c.firstOf(lookups)
	}

	// The sweep's own steps. The first reviews that the plan launches, as many as run at one time, get a plan
	// of their own, whose file is named from them. So every one of them has to be judged, and not only the
	// first that launches.
	type verdict struct {
		launch bool
		head   string
	}
	verdicts := make([]verdict, len(open))
	var lookups []func() (bool, error)
	for i, cand := range open {
		if settled(cand) {
			verdicts[i].launch = true
			continue
		}
		lookups = append(lookups, func() (bool, error) {
			launch, at, err := launches(cand)
			verdicts[i] = verdict{launch: launch, head: at}
			return false, err
		})
	}
	if _, err := c.firstOf(lookups); err != nil {
		return false, err
	}
	var auto []int
	for i := range open {
		if verdicts[i].launch && len(auto) < o.max {
			auto = append(auto, i)
		}
	}
	if len(auto) == 0 {
		return false, nil
	}
	refs := make([]string, len(auto))
	for i, at := range auto {
		refs[i] = refOf(open[at].review)
	}
	planPath := r.planPath(batchId(refs))
	text, err := os.ReadFile(planPath)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fail("the check cannot read the plan at %s — %s", planPath, err.Error())
	}
	plan, err := readPlan(text)
	if err != nil {
		return false, fail("the check cannot read the plan at %s (%s)", planPath, err.Error())
	}
	for _, at := range auto {
		review := open[at].review
		ref, sha := refOf(review), verdicts[at].head
		// A record that names a head needs the pull request's head, which a settled review was not asked for.
		if sha == "" && slices.ContainsFunc(plan.Launched, func(l launchRecord) bool { return l.Ref == ref }) {
			end := c.times.begin(partLookups)
			sha, err = head(review)
			end(1)
			if err != nil {
				return false, err
			}
		}
		if launchedFor(plan.Launched, planEntry{Ref: ref, HeadSHA: sha}, o.reviewCmd) == nil {
			return true, nil
		}
	}
	// Every review that the sweep would hand to the launch is one that the launch passes over.
	return false, nil
}

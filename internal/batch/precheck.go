package batch

import (
	"context"
	"io"
	"math"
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
// each with the sweep's own functions, on what Orca, loupe and GitHub answer. It takes no lock and writes no
// file, and it does not look inside a worktree for uncommitted work or for a process: the sweep records each
// review that it kept for such a reason, and the check does not count that review again on the same day.
// Leftover trees of subagents are not counted. The next sweep that runs removes them.

// checker is one run of the check: a copy of the run that prints no warning and that ends with the check's
// time, and what the check measures for --timing.
type checker struct {
	r     *run
	o     options
	clock *checkClock

	mu sync.Mutex
	// queue and lookups are how long the queue and the lookups of pull requests took. A time below zero
	// marks a part that the check never reached.
	queue, lookups time.Duration
	// pulls counts the pull requests that were looked up.
	pulls int
}

// checkClock is a runner that adds up the time of each program's calls, for --timing.
type checkClock struct {
	proc.Runner
	mu    sync.Mutex
	took  map[string]time.Duration
	calls map[string]int
}

// Capture implements proc.Runner.
func (c *checkClock) Capture(ctx context.Context, cmd proc.Cmd) (proc.Result, error) {
	start := time.Now()
	res, err := c.Runner.Capture(ctx, cmd)
	c.mu.Lock()
	c.took[cmd.Name] += time.Since(start)
	c.calls[cmd.Name]++
	c.mu.Unlock()
	return res, err
}

// of returns the time and the count of one program's calls.
func (c *checkClock) of(name string) (time.Duration, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.took[name], c.calls[name]
}

// precheck answers whether a sweep has work. It returns nil for work, errStopped for nothing to do, and any
// other error for a check that could not tell, which Main turns into status 0.
func (r *run) precheck(o options) error {
	ctx, cancel := context.WithTimeout(r.ctx, r.cfg.checkLimit)
	defer cancel()
	inner := *r
	inner.ctx = ctx
	clock := &checkClock{Runner: r.e.Run, took: map[string]time.Duration{}, calls: map[string]int{}}
	inner.e.Run = clock
	// The housekeeping's warnings are the sweep's to print. Each would come back every hour here.
	inner.e.Stderr = io.Discard
	c := &checker{r: &inner, o: o, clock: clock, queue: -1, lookups: -1}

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
// requests. A part that the check never reached says so, because the check stops at the first work that it
// finds.
func (c *checker) printTiming() {
	c.mu.Lock()
	queue, lookups, pulls := c.queue, c.lookups, c.pulls
	c.mu.Unlock()
	took := func(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', 2, 64) + "s" }
	count := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + many
	}
	if queue < 0 {
		c.r.say("timing: the queue was not asked\n")
	} else {
		c.r.say("timing: the queue %s\n", took(queue))
	}
	for _, program := range []string{"orca", "loupe"} {
		if d, calls := c.clock.of(program); calls == 0 {
			c.r.say("timing: %s was not asked\n", program)
		} else {
			c.r.say("timing: %s %s, %s\n", program, took(d), count(calls, "call", "calls"))
		}
	}
	if lookups < 0 {
		c.r.say("timing: no pull request was looked up\n")
	} else {
		c.r.say("timing: lookups %s, %s\n", took(lookups), count(pulls, "pull request", "pull requests"))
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
	nudged, err := r.nudgeStalled(worktrees, state, dry, r.e.nowMs())
	if err != nil {
		return false, err
	}
	if len(nudged.Nudged) > 0 {
		return true, nil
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
	start := time.Now()
	reviews, err := r.sweepQueue()
	c.mu.Lock()
	c.queue = time.Since(start)
	c.mu.Unlock()
	if err != nil {
		return false, err
	}
	return c.launchDue(reviews, worktrees)
}

// unchanged reports whether the check may answer without the queue: the setting sweep.checkChangedOnly is on,
// the last sweep left no review that it could have started, and no pull request in the queue's scope was
// updated since that sweep. Anything that is not certain gives false, and the full check then runs: no time
// of a last sweep, no count of what it left, and a question that failed.
func (c *checker) unchanged(state *sweepState) bool {
	r := c.r
	if !r.cfg.checkChangedOnly || r.e.QueueChanged == nil || !state.hasWaiting || state.waiting != 0 {
		return false
	}
	since, err := time.Parse(time.RFC3339, state.queueAt)
	if err != nil {
		return false
	}
	start := time.Now()
	changed, err := r.e.QueueChanged(r.ctx, since)
	c.mu.Lock()
	c.queue = time.Since(start)
	c.mu.Unlock()
	return err == nil && !changed
}

// firstOf runs the jobs, as many at one time as the setting sweep.checkParallel gives, and reports whether
// one of them found what is looked for. Once one has, or one has failed, no further job is started. Each job
// looks up one pull request.
func (c *checker) firstOf(jobs []func() (bool, error)) (found bool, err error) {
	if len(jobs) == 0 {
		return false, nil
	}
	start := time.Now()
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
	c.mu.Lock()
	c.lookups = max(c.lookups, 0) + time.Since(start)
	c.pulls += started
	c.mu.Unlock()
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

// launchDue reports whether the sweep would start a review with no pick by the user. The sweep starts none
// while a finished draft waits for a read, so the drafts are judged first. Then each review that launches by
// itself is judged with the plan's own rules, in the order of the queue: an agent that already works on it,
// and a review that already ran at its head, are the two that hold one back.
//
// A pull request is looked up on GitHub only where the answer depends on its head. A review with no round in
// loupe, and no agent in its worktree, is work without a lookup.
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

	// The viewer's login decides which reviews on GitHub are the viewer's own. Only a plan without loupe
	// reads them.
	me := ""
	var lookups []func() (bool, error)
	for _, host := range hosts {
		review := host.review
		if !autoLaunches(review) {
			continue
		}
		existing := findReviewWorktree(worktrees, host.repoID, review.Number, worktreeNameFor(review.Repo, review.Number, labels))
		if findLiveTab(existing) != nil {
			continue
		}
		// --force lifts every skip but the live agent and the draft, which were both judged above.
		if o.force {
			return true, nil
		}
		if withLoupe != "" {
			published := false
			for _, round := range roundsOf(runs, review.Repo, review.Number) {
				published = published || round.State == "published"
			}
			if !published {
				return true, nil
			}
			lookups = append(lookups, func() (bool, error) {
				at, err := head(review)
				if err != nil {
					return false, err
				}
				factsByRef, err := facts(review)
				if err != nil {
					return false, err
				}
				return publishedCollision(runs, review.Repo, review.Number, factsByRef, at) == nil, nil
			})
			continue
		}
		if me == "" {
			if me, err = r.gh().User(r.ctx); err != nil {
				return false, failure(err)
			}
		}
		lookups = append(lookups, func() (bool, error) {
			at, err := head(review)
			if err != nil {
				return false, err
			}
			onGitHub, err := r.githubReviews(review.Repo, review.Number)
			if err != nil {
				return false, err
			}
			if githubReviewAtHead(onGitHub, me, at) != nil {
				return false, nil
			}
			if existing != nil && existing.Path != "" {
				if at2, ok := r.tryGit("-C", existing.Path, "rev-parse", "HEAD"); ok && at2 == at {
					return false, nil
				}
			}
			return true, nil
		})
	}
	return c.firstOf(lookups)
}

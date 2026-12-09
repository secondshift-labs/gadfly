package batch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The check of `gadfly sweep --check`. It ends with 1 when it established that a sweep has nothing to do, and
// with 0 for work and for everything that it could not tell.

// checkRun runs the check and returns its status, with what it printed.
func checkRun(b *box, flags ...string) (status int, stdout, stderr string) {
	b.t.Helper()
	b.reset()
	status = b.run(append([]string{"sweep", "--check"}, flags...)...)
	return status, b.Out.String(), b.Err.String()
}

// checkFiles lists every file below the box's state folder and its plan folder, which is all that a sweep
// writes.
func checkFiles(t *testing.T, b *box) []string {
	t.Helper()
	var files []string
	for _, dir := range []string{b.stateDir(), b.Env.PlanDir} {
		_ = filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
			if err == nil && path != dir {
				files = append(files, path)
			}
			return nil
		})
	}
	return files
}

// checkCalled reports whether a stand-in got a call that starts with these words.
func checkCalled(b *box, program string, words ...string) bool {
	for _, call := range b.Stand.Calls(program) {
		if len(call) >= len(words) && strings.Join(call[:len(words)], " ") == strings.Join(words, " ") {
			return true
		}
	}
	return false
}

// standinState lists the files of a stand-in's own folder with what each holds: the calls that it recorded,
// its counter, and the answers that were taken.
func standinState(dir, name string) string {
	var b strings.Builder
	root := filepath.Join(dir, ".standin", name)
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		text, _ := os.ReadFile(path)
		rel, _ := filepath.Rel(root, path)
		b.WriteString("  " + rel + ": " + strconv.Quote(string(text)) + "\n")
		return nil
	})
	return b.String()
}

func TestTheCheckEndsWithOneWhenNothingWaitsAndNothingIsDue(t *testing.T) {
	// Nothing at all: no worktree, no loupe, an empty queue.
	b := sweepBare(t)
	if status, out, errOut := checkRun(b); status != 1 || out != "" || errOut != "" {
		t.Errorf("status %d, stdout %q, stderr %q, want 1 and nothing", status, out, errOut)
	}
	// It takes no lock and writes no file, not even its state folder.
	if files := checkFiles(t, b); len(files) != 0 || exists(b.stateDir()) {
		t.Errorf("the check wrote %q", files)
	}

	// A review at work, and one whose draft is not published, are no housekeeping. Neither pull request is
	// looked up: loupe and Orca decide both.
	s := sweepScenario(t, map[int]sweepCase{
		7: {state: "MERGED", runs: []string{"draft"}},
		8: {state: "OPEN", runs: []string{"published"}, agentState: "working"},
		9: {state: "CLOSED", runs: []string{"published"}, agentState: "working"},
	})
	if status, out, errOut := checkRun(s.box); status != 1 || out != "" || errOut != "" {
		t.Errorf("status %d, stdout %q, stderr %q, want 1 and nothing", status, out, errOut)
	}
	if calls := s.Stand.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was asked: %q", calls)
	}
	if files := checkFiles(t, s.box); len(files) != 0 {
		t.Errorf("the check wrote %q", files)
	}
	for _, n := range []int{7, 8, 9} {
		if !s.treeExists(n) {
			t.Errorf("the worktree of pull request %d is gone", n)
		}
	}
	// A loupe tab whose round is not published is no housekeeping either.
	s = sweepLoupeScene(t, sweepCase{state: "OPEN", runs: []string{"published", "ready"}}, sweepPS("acme/widget#7@2"))
	if status, out, errOut := checkRun(s.box); status != 1 || out != "" || errOut != "" {
		t.Errorf("an unpublished round's loupe tab: status %d, stdout %q, stderr %q, want 1 and nothing", status, out, errOut)
	}
}

func TestTheCheckEndsWithZeroForHousekeepingThatIsDue(t *testing.T) {
	asked := 0
	queue := func(s *sweepScene) {
		asked = 0
		s.Env.Queue = func(context.Context) ([]byte, error) {
			asked++
			return []byte(`{"reviews":[]}`), nil
		}
	}
	// same requires that the check changed nothing: no call that writes, no file, and every worktree there.
	same := func(t *testing.T, s *sweepScene, numbers ...int) {
		t.Helper()
		for _, word := range []string{"rm", "close", "send", "set", "create"} {
			if strings.Contains(s.orcaLog(), " "+word+" ") {
				t.Errorf("the check called orca to %s:\n%s", word, s.orcaLog())
			}
		}
		if files := checkFiles(t, s.box); len(files) != 0 {
			t.Errorf("the check wrote %q", files)
		}
		for _, n := range numbers {
			if !s.treeExists(n) || !s.refExists("refs/review-batch/pr"+strconv.Itoa(n)) {
				t.Errorf("the worktree or the ref of pull request %d is gone", n)
			}
		}
	}

	t.Run("a finished review's tab to close", func(t *testing.T) {
		s := sweepScenario(t, map[int]sweepCase{7: {state: "OPEN", runs: []string{"published"}}})
		queue(s)
		if status, out, errOut := checkRun(s.box); status != 0 || out != "" || errOut != "" {
			t.Errorf("status %d, stdout %q, stderr %q, want 0 and nothing", status, out, errOut)
		}
		// The first work that is found ends the check: GitHub and the queue are not asked.
		if calls := s.Stand.Calls("gh"); len(calls) != 0 || asked != 0 {
			t.Errorf("gh was asked %q, and the queue %d times", calls, asked)
		}
		same(t, s, 7)
	})

	t.Run("a published round's loupe tab to close", func(t *testing.T) {
		s := sweepLoupeScene(t, sweepCase{state: "OPEN", runs: []string{"published"}, agentState: "working"}, sweepPS("acme/widget#7@1"))
		queue(s)
		if status, out, errOut := checkRun(s.box); status != 0 || out != "" || errOut != "" {
			t.Errorf("status %d, stdout %q, stderr %q, want 0 and nothing", status, out, errOut)
		}
		same(t, s, 7)
	})

	t.Run("a merged pull request's review to retire", func(t *testing.T) {
		// With no round in loupe the tab stays, and the worktree of a merged pull request goes.
		s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED"}, 8: {state: "OPEN"}})
		queue(s)
		if status, out, errOut := checkRun(s.box); status != 0 || out != "" || errOut != "" {
			t.Errorf("status %d, stdout %q, stderr %q, want 0 and nothing", status, out, errOut)
		}
		if !checkCalled(s.box, "gh", "pr", "view", "7") || asked != 0 {
			// This failed on the Linux of CI alone, some runs out of ten, with only the call for 8 on
			// record. The two lookups run at one time, both got the number 1 from the stand-in, and the
			// record of the second took the place of the first. The stand-in now names a record by its
			// process too. Should it fail again, this prints what the stand-in holds and what git lists.
			t.Errorf("gh was asked %q, and the queue %d times\nthe stand-in gh holds:\n%sgit lists the worktrees:\n%s\norca was called:\n%s",
				s.Stand.Calls("gh"), asked, standinState(s.Stand.Path(), "gh"), git(t, s.repo, "worktree", "list"), s.orcaLog())
		}
		same(t, s, 7, 8)
		// The sweep that then runs does retire it, so the check told the truth.
		s.sweep()
		if s.treeExists(7) || !s.treeExists(8) {
			t.Errorf("after the sweep: the worktree of 7 is there (%v), and of 8 (%v)", s.treeExists(7), s.treeExists(8))
		}
	})

	t.Run("a private ref that a closed pull request left", func(t *testing.T) {
		s := sweepScenario(t, map[int]sweepCase{7: {state: "CLOSED", noWorktree: true}, 8: {state: "OPEN", noWorktree: true}})
		queue(s)
		if status, _, errOut := checkRun(s.box); status != 0 || errOut != "" {
			t.Errorf("status %d, stderr %q, want 0", status, errOut)
		}
		// One that an open pull request left is nothing to do.
		s = sweepScenario(t, map[int]sweepCase{8: {state: "OPEN", noWorktree: true}})
		queue(s)
		if status, _, errOut := checkRun(s.box); status != 1 || errOut != "" || asked != 1 {
			t.Errorf("status %d, stderr %q, the queue asked %d times; want 1", status, errOut, asked)
		}
	})

	t.Run("a stalled agent to nudge", func(t *testing.T) {
		s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN", runs: []string{"draft"}}})
		queue(s)
		sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
		s.screen(20, sweepAPIError...)
		before := readFile(t, filepath.Join(s.Env.PlanDir, "review-batch-plan-aaaaaa.json"))
		if status, out, errOut := checkRun(s.box); status != 0 || out != "" || errOut != "" {
			t.Errorf("status %d, stdout %q, stderr %q, want 0 and nothing", status, out, errOut)
		}
		// The screen was read, and nothing was sent.
		if !checkCalled(s.box, "orca", "terminal", "read") || checkCalled(s.box, "orca", "terminal", "send") || asked != 0 {
			t.Errorf("the calls to orca:\n%s", s.orcaLog())
		}
		if after := readFile(t, filepath.Join(s.Env.PlanDir, "review-batch-plan-aaaaaa.json")); after != before || exists(s.stateDir()) {
			t.Error("the check changed the plan file, or made the state folder")
		}
	})
}

func TestAReviewThatTheSweepKeptTodayIsNotDueAgainOnThatDay(t *testing.T) {
	// The check does not look inside a worktree. Uncommitted work keeps the review of a merged pull request,
	// and only the sweep sees it.
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED"}})
	writeFile(t, filepath.Join(s.ws, "review-wi-7", "scratch"), "work of the reviewer's own\n")
	if status, _, _ := checkRun(s.box); status != 0 {
		t.Fatalf("status %d, want 0 before any sweep has looked", status)
	}
	// The sweep keeps it, says why, and records that.
	s.sweep()
	if !strings.Contains(s.Out.String(), "uncommitted changes") || !s.treeExists(7) {
		t.Fatalf("the sweep printed:\n%s", s.Out)
	}
	if status, out, errOut := checkRun(s.box); status != 1 || out != "" || errOut != "" {
		t.Errorf("after the sweep: status %d, stdout %q, stderr %q, want 1 and nothing", status, out, errOut)
	}
	// On the next day it is due again: a person may have dealt with it, and the report says so once a day.
	s.Now = s.Now.Add(24 * time.Hour)
	if status, _, _ := checkRun(s.box); status != 0 {
		t.Errorf("on the next day: status %d, want 0", status)
	}
}

func TestTheCheckEndsWithZeroWhenItCannotTell(t *testing.T) {
	line := func(stderr string) string {
		return strings.TrimSuffix(strings.TrimPrefix(stderr, "review-batch: "), "\n")
	}

	// A call to gh that fails.
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", ghFails: "gh: the login has expired\n"}})
	status, out, errOut := checkRun(s.box)
	if status != 0 || out != "" || line(errOut) != "the check cannot read the state of acme/widget#7 — gh pr view failed: gh: the login has expired" {
		t.Errorf("a gh that fails: status %d, stdout %q, stderr %q", status, out, errOut)
	}

	// An Orca that is down.
	b := newBox(t)
	b.Stand.Add("orca", standin.Answer{Stdout: orcaRefusal("runtime_unavailable", "the runtime is down"), Status: 1})
	b.Env.Queue = func(context.Context) ([]byte, error) { return []byte(`{"reviews":[]}`), nil }
	if status, _, errOut := checkRun(b); status != 0 || !strings.HasPrefix(line(errOut), "orca worktree ps --limit 10000 failed (the runtime is down)") {
		t.Errorf("an Orca that is down: status %d, stderr %q", status, errOut)
	}

	// A queue that fails.
	b = sweepBare(t)
	sweepQueueOf(b, "", "pr-queue: no organizations are set")
	if status, _, errOut := checkRun(b); status != 0 || line(errOut) != "the queue failed: pr-queue: no organizations are set" {
		t.Errorf("a queue that fails: status %d, stderr %q", status, errOut)
	}

	// A state file that cannot be read, a settings file that cannot be read, and a flag that no verb knows.
	// None of them can make an hour's sweep vanish.
	b = sweepBare(t)
	writeFile(t, sweepStatePath(b), "{")
	if status, _, errOut := checkRun(b); status != 0 || !strings.HasPrefix(line(errOut), "the sweep state at "+sweepStatePath(b)+" is not valid JSON") {
		t.Errorf("a broken state file: status %d, stderr %q", status, errOut)
	}
	b = sweepBare(t)
	writeFile(t, settings.FilePath(b.Env.Settings), "{")
	if status, _, errOut := checkRun(b); status != 0 || errOut == "" {
		t.Errorf("a broken settings file: status %d, stderr %q", status, errOut)
	}
	b = sweepBare(t)
	if status, _, errOut := checkRun(b, "--chek"); status != 0 || line(errOut) != "unknown flag '--chek'" {
		t.Errorf("a wrong flag: status %d, stderr %q", status, errOut)
	}
	// The same faults stop a sweep that is no check with status 1.
	if status := b.run("sweep", "--chek"); status != 1 {
		t.Errorf("a sweep with a wrong flag: status %d, want 1", status)
	}
}

func TestTheCheckGivesUpWhenItsTimeRunsOut(t *testing.T) {
	b := newBox(t)
	writeFile(t, settings.FilePath(b.Env.Settings), `{"sweep": {"checkSeconds": 1}}`)
	b.Stand.Add("orca", standin.Answer{Run: "/bin/sleep 20"})
	b.Env.Queue = func(context.Context) ([]byte, error) { return []byte(`{"reviews":[]}`), nil }
	start := time.Now()
	status, out, errOut := checkRun(b)
	want := "review-batch: the check did not finish within 1s, so the sweep runs — raise the setting sweep.checkSeconds if this lasts\n"
	if status != 0 || out != "" || errOut != want {
		t.Errorf("status %d, stdout %q, stderr %q, want 0 and %q", status, out, errOut, want)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the check took %s, with a limit of one second", took)
	}

	// With --timing, the part that the check was in when its time ran out says so. It is the part to look at,
	// and it is the same line whether the stopped call came back before the times were printed or after.
	status, out, errOut = checkRun(b, "--timing")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if status != 0 || errOut != want || len(lines) != 4 {
		t.Fatalf("with --timing: status %d, stderr %q, stdout:\n%s", status, errOut, out)
	}
	for i, pattern := range []string{
		`^timing: the queue was not asked$`,
		`^timing: orca still ran after \d+\.\d\ds, when the check gave up$`,
		`^timing: loupe was not asked$`,
		`^timing: no pull request was looked up$`,
	} {
		sweepMatch(t, "line "+strconv.Itoa(i+1), lines[i], pattern)
	}
}

func TestAnAgentOnALimitThatNoSweepHasRecordedIsWorkOnce(t *testing.T) {
	// The agent stopped on a session limit that ends at 15:00 UTC, three hours after the box's time. The pull
	// request is open and has no round in loupe, so nothing else is due.
	s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN"}})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	s.screen(20, "⏺ Reading the diff.", "  ⎿  You've hit your session limit · resets 3pm (UTC)", "", "│ >  │")
	s.send("")

	// No sweep has recorded the hold. The check writes nothing, so it cannot keep the time itself: a sweep
	// has to run once, and record when the limit ends.
	if status, out, errOut := checkRun(s.box); status != 0 || out != "" || errOut != "" {
		t.Errorf("before any sweep: status %d, stdout %q, stderr %q, want 0 and nothing", status, out, errOut)
	}
	if exists(s.stateDir()) || checkCalled(s.box, "orca", "terminal", "send") {
		t.Errorf("the check made the state folder, or sent a message:\n%s", s.orcaLog())
	}
	s.sweep()
	if held := sweepStateOf(t, s.box).held; len(held) != 1 {
		t.Fatalf("the sweep recorded the holds %+v, want one", held)
	}
	// With the hold on record, the agent is no work until its limit ends.
	if status, _, errOut := checkRun(s.box); status != 1 || errOut != "" {
		t.Errorf("after the sweep: status %d, stderr %q, want 1", status, errOut)
	}
	s.Now = time.Date(2026, 8, 28, 14, 59, 0, 0, time.UTC)
	if status, _, errOut := checkRun(s.box); status != 1 || errOut != "" {
		t.Errorf("a minute before the reset: status %d, stderr %q, want 1", status, errOut)
	}
	// Once it has ended, the nudge is due.
	s.Now = time.Date(2026, 8, 28, 15, 0, 1, 0, time.UTC)
	if status, _, errOut := checkRun(s.box); status != 0 || errOut != "" {
		t.Errorf("after the reset: status %d, stderr %q, want 0", status, errOut)
	}
	if checkCalled(s.box, "orca", "terminal", "send") {
		t.Errorf("the check sent a message:\n%s", s.orcaLog())
	}
}

func TestTimingPrintsOneLineForEachPartOfTheCheck(t *testing.T) {
	// Every part is asked: a worktree whose pull request is open, and a queue.
	s := sweepScenario(t, map[int]sweepCase{7: {state: "OPEN"}})
	status, out, errOut := checkRun(s.box, "--timing")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if status != 1 || errOut != "" || len(lines) != 4 {
		t.Fatalf("status %d, stderr %q, stdout:\n%s", status, errOut, out)
	}
	for i, pattern := range []string{
		`^timing: the queue \d+\.\d\ds$`,
		`^timing: orca \d+\.\d\ds, 2 calls$`,
		`^timing: loupe \d+\.\d\ds, 1 call$`,
		`^timing: lookups \d+\.\d\ds, 1 pull request$`,
	} {
		sweepMatch(t, "line "+strconv.Itoa(i+1), lines[i], pattern)
	}
	// A check that stops at the first work says which parts it never reached.
	s = sweepScenario(t, map[int]sweepCase{7: {state: "OPEN", runs: []string{"published"}}})
	status, out, _ = checkRun(s.box, "--timing")
	if status != 0 || !strings.Contains(out, "timing: the queue was not asked\n") || !strings.Contains(out, "timing: no pull request was looked up\n") {
		t.Errorf("status %d, stdout:\n%s", status, out)
	}
}

// checkScene is a machine for the reviews that a sweep would start: one clone of acme/widget, which Orca
// tracks as r1, a loupe that answers as loupe 0.26 does, and a queue.
type checkScene struct {
	*box
	repo string
	// asked counts how often the queue was read, and changedAsked how often GitHub was asked what changed.
	asked, changedAsked int
}

// checkReview is one entry of the queue.
func checkReview(number int, bucket, assignment string, nonMerge int) string {
	n := strconv.Itoa(number)
	return `{"repo":"acme/widget","number":` + n + `,"title":"Pull request ` + n + `","url":"https://github.com/acme/widget/pull/` + n +
		`","author":"octo-author","bucket":"` + bucket + `","assignment":"` + assignment +
		`","size":{"additions":3,"deletions":1,"files":1},"non_merge_count":` + strconv.Itoa(nonMerge) + `}`
}

// checkLaunch makes the scene. rows holds the rows of Orca's worktrees as JSON, and runs loupe's runs.
func checkLaunch(t *testing.T, reviews []string, rows, runs string) *checkScene {
	t.Helper()
	sweepIsolated(t)
	b := newBox(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &checkScene{box: b, repo: gitRepo(t, root, "widget", "git@github.com:acme/widget.git")}
	if rows == "" {
		rows = "[]"
	}
	b.Stand.Add("orca",
		standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"worktrees":` + rows + `,"truncated":false}`)},
		standin.Answer{When: []string{"repo", "list"}, Stdout: orcaOK(`{"repos":[{"id":"r1","path":"` + c.repo + `"}]}`)},
	)
	if runs == "" {
		runs = "[]"
	}
	b.Stand.Add("loupe",
		standin.Answer{When: []string{"--version"}, Stdout: `{"loupe":1,"ok":true,"loupeVersion":"0.26.3"}` + "\n"},
		standin.Answer{When: []string{"list"}, Stdout: `{"loupe":1,"ok":true,"runs":` + runs + `}` + "\n"},
	)
	b.Env.Queue = func(context.Context) ([]byte, error) {
		c.asked++
		return []byte(`{"reviews":[` + strings.Join(reviews, ",") + `]}`), nil
	}
	return c
}

// head makes gh answer the lookup of a pull request with this head, and show makes loupe answer the read of
// a round with the head that it was captured at. A round with a summary and no open note is finished.
func (c *checkScene) head(number int, sha string) {
	c.Stand.Add("gh", standin.Answer{When: []string{"pr", "view", strconv.Itoa(number)}, Stdout: `{"number":` + strconv.Itoa(number) + `,"headRefOid":"` + sha + `"}` + "\n"})
}

// plannable makes gh answer what a plan asks of these pull requests, each at the head aaaa, so that a sweep
// of the scene can plan them.
func (c *checkScene) plannable(numbers ...int) {
	for _, n := range numbers {
		number := strconv.Itoa(n)
		c.head(n, "aaaa")
		c.Stand.Add("gh",
			standin.Answer{When: []string{"api", "repos/acme/widget/pulls/" + number + "/files"}, Stdout: "README.md\n"},
			standin.Answer{When: []string{"api", "repos/acme/widget/pulls/" + number}, Stdout: `{"author_association":"MEMBER","head":{"repo":{"full_name":"acme/widget"}},"base":{"repo":{"full_name":"acme/widget"}}}` + "\n"},
		)
	}
	c.Stand.Add("gh",
		standin.Answer{When: []string{"api", "user"}, Stdout: "octo\n"},
		standin.Answer{When: []string{"repo", "view"}, Stdout: "main\n"},
		standin.Answer{When: []string{"pr", "list"}, Stdout: "[]\n"},
	)
	c.Stand.Add("lsof", standin.Answer{})
}

func (c *checkScene) show(ref, sha, summary string) {
	c.Stand.Add("loupe", standin.Answer{When: []string{"show", "--run", ref},
		Stdout: `{"loupe":1,"ok":true,"target":{"headSha":"` + sha + `"},"summary":"` + summary + `","notes":[],"replies":[]}` + "\n"})
}

func TestTheCheckEndsWithZeroForAReviewThatTheSweepWouldStart(t *testing.T) {
	never := checkReview(40, "never_reviewed", "direct", 0)

	// A pull request that was never reviewed, with no round in loupe and no agent on it. It is work without
	// a lookup.
	c := checkLaunch(t, []string{never}, "", "")
	if status, out, errOut := checkRun(c.box); status != 0 || out != "" || errOut != "" {
		t.Errorf("status %d, stdout %q, stderr %q, want 0 and nothing", status, out, errOut)
	}
	if calls := c.Stand.Calls("gh"); len(calls) != 0 || c.asked != 1 {
		t.Errorf("gh was asked %q, and the queue %d times", calls, c.asked)
	}
	if files := checkFiles(t, c.box); len(files) != 0 {
		t.Errorf("the check wrote %q", files)
	}

	// A second review of a head that changed is as clear a call, when the viewer was asked and a commit
	// other than a merge landed. One that the viewer only commented on, or that only merged its base, is the
	// user's pick, and no work for a sweep.
	for name, c := range map[string]struct {
		review string
		want   int
	}{
		"changed since the review, asked directly":  {checkReview(41, "changed_since_review", "direct", 2), 0},
		"changed since the review, asked as a team": {checkReview(41, "changed_since_review", "team", 2), 1},
		"only a merge of the base landed":           {checkReview(41, "changed_since_review", "direct", 0), 1},
		"nothing changed since the review":          {checkReview(41, "clear", "direct", 0), 1},
		"blocked on its author":                     {checkReview(41, "blocked_on_author", "direct", 0), 1},
	} {
		scene := checkLaunch(t, []string{c.review}, "", "")
		if status, _, errOut := checkRun(scene.box); status != c.want || errOut != "" {
			t.Errorf("%s: status %d, stderr %q, want %d", name, status, errOut, c.want)
		}
	}

	// A repository with no clone on this machine cannot host a review, so its pull request is no work.
	other := strings.ReplaceAll(never, "acme/widget", "acme/elsewhere")
	c = checkLaunch(t, []string{other}, "", "")
	if status, _, errOut := checkRun(c.box); status != 1 || errOut != "" {
		t.Errorf("no clone: status %d, stderr %q, want 1", status, errOut)
	}
}

func TestTheCheckJudgesAReviewAsThePlanDoes(t *testing.T) {
	never := checkReview(40, "never_reviewed", "direct", 0)
	row := func(path, state string) string {
		return `[{"worktreeId":"r1::` + path + `","repoId":"r1","path":"` + path + `","liveTerminalCount":1,` +
			`"agents":[{"paneKey":"tab40:leaf40","state":"` + state + `","interrupted":false}]}]`
	}

	// An agent already runs in the review's worktree: a second one would fight it over one index.
	c := checkLaunch(t, []string{never}, row(filepath.Join(t.TempDir(), "ws", "review-wi-40"), "working"), "")
	if status, _, errOut := checkRun(c.box); status != 1 || errOut != "" {
		t.Errorf("a live agent: status %d, stderr %q, want 1", status, errOut)
	}

	// A published review at the pull request's head: it was reviewed where it now stands.
	published := `[{"ref":"acme/widget#40@1","state":"published","round":1}]`
	c = checkLaunch(t, []string{never}, "", published)
	c.head(40, "aaaa")
	c.show("acme/widget#40@1", "aaaa", "done")
	if status, _, errOut := checkRun(c.box); status != 1 || errOut != "" {
		t.Errorf("reviewed at its head: status %d, stderr %q, want 1", status, errOut)
	}
	if !checkCalled(c.box, "gh", "pr", "view", "40") || !checkCalled(c.box, "loupe", "show", "--run", "acme/widget#40@1") {
		t.Errorf("the lookups: gh %q, loupe %q", c.Stand.Calls("gh"), c.Stand.Calls("loupe"))
	}
	// The same review, with --force, is launched again.
	if status, _, _ := checkRun(c.box, "--force"); status != 0 {
		t.Errorf("reviewed at its head, with --force: status %d, want 0", status)
	}
	// A push since that review makes it work.
	c = checkLaunch(t, []string{never}, "", published)
	c.head(40, "bbbb")
	c.show("acme/widget#40@1", "aaaa", "done")
	if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
		t.Errorf("a new head since the review: status %d, stderr %q, want 0", status, errOut)
	}

	// A finished draft that nobody has read stops every launch, of the pull request that has it and of
	// every other one in the queue.
	draft := `[{"ref":"acme/widget#41@1","state":"draft","round":1}]`
	second := checkReview(41, "changed_since_review", "team", 1)
	c = checkLaunch(t, []string{never, second}, "", draft)
	c.head(41, "cccc")
	c.show("acme/widget#41@1", "cccc", "done")
	if status, _, errOut := checkRun(c.box); status != 1 || errOut != "" {
		t.Errorf("an unread draft: status %d, stderr %q, want 1", status, errOut)
	}
	// The draft of a pull request that the queue holds as clear stops no launch, as in the sweep, and that
	// pull request is not looked up.
	c = checkLaunch(t, []string{never, checkReview(41, "clear", "direct", 0)}, "", draft)
	c.head(41, "cccc")
	c.show("acme/widget#41@1", "cccc", "done")
	if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
		t.Errorf("an unread draft of a clear pull request: status %d, stderr %q, want 0", status, errOut)
	}
	if checkCalled(c.box, "gh", "pr", "view", "41") {
		t.Errorf("the clear pull request was looked up: %q", c.Stand.Calls("gh"))
	}
	// A draft that is not finished stops nothing: the review of its pull request goes on in it.
	c = checkLaunch(t, []string{never, second}, "", draft)
	c.head(41, "cccc")
	c.show("acme/widget#41@1", "cccc", "")
	if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
		t.Errorf("a draft with no summary: status %d, stderr %q, want 0", status, errOut)
	}

	// A lookup that fails is a check that cannot tell.
	c = checkLaunch(t, []string{never}, "", published)
	c.Stand.Add("gh", standin.Answer{Stderr: "gh: rate limited\n", Status: 1})
	if status, _, errOut := checkRun(c.box); status != 0 || !strings.Contains(errOut, "rate limited") {
		t.Errorf("a lookup that fails: status %d, stderr %q, want 0 and gh's words", status, errOut)
	}
	// So is a review command that needs loupe on a machine that has none, which stops the sweep too.
	c = checkLaunch(t, []string{never}, "", "")
	if err := os.Remove(filepath.Join(c.Stand.Path(), "loupe")); err != nil {
		t.Fatal(err)
	}
	if status, _, errOut := checkRun(c.box); status != 0 || !strings.Contains(errOut, "needs loupe") {
		t.Errorf("no loupe: status %d, stderr %q, want 0 and the line that names loupe", status, errOut)
	}
}

func TestTheCheckWithoutLoupeReadsTheViewersReviewsOnGitHub(t *testing.T) {
	never := checkReview(40, "never_reviewed", "direct", 0)
	scene := func(reviews string) *checkScene {
		c := checkLaunch(t, []string{never}, "", "")
		c.head(40, "aaaa")
		c.Stand.Add("gh",
			standin.Answer{When: []string{"api", "user"}, Stdout: "octo\n"},
			standin.Answer{When: []string{"api", "repos/acme/widget/pulls/40/reviews"}, Stdout: reviews},
		)
		return c
	}
	// The viewer approved this head on GitHub: the pull request was reviewed where it stands.
	c := scene(`{"id":7,"login":"octo","commit":"aaaa","state":"APPROVED","submittedAt":"2026-08-27T10:00:00Z"}` + "\n")
	if status, _, errOut := checkRun(c.box, "--review-cmd", "/code-review"); status != 1 || errOut != "" {
		t.Errorf("reviewed on GitHub at its head: status %d, stderr %q, want 1", status, errOut)
	}
	// loupe is not asked for a review command that writes no loupe runs, but for the housekeeping's one read.
	if checkCalled(c.box, "loupe", "--version") || checkCalled(c.box, "loupe", "show") {
		t.Errorf("loupe was asked: %q", c.Stand.Calls("loupe"))
	}
	// Somebody else's review, and the viewer's review of an older head, are no review at this head.
	for name, reviews := range map[string]string{
		"no review":              "",
		"another person's":       `{"id":7,"login":"someone","commit":"aaaa","state":"APPROVED","submittedAt":"2026-08-27T10:00:00Z"}` + "\n",
		"the viewer's, older":    `{"id":7,"login":"octo","commit":"0000","state":"APPROVED","submittedAt":"2026-08-27T10:00:00Z"}` + "\n",
		"the viewer's a comment": `{"id":7,"login":"octo","commit":"aaaa","state":"COMMENTED","submittedAt":"2026-08-27T10:00:00Z"}` + "\n",
	} {
		c = scene(reviews)
		if status, _, errOut := checkRun(c.box, "--review-cmd", "/code-review"); status != 0 || errOut != "" {
			t.Errorf("%s: status %d, stderr %q, want 0", name, status, errOut)
		}
	}
}

func TestWithChangedOnlyTheCheckFirstAsksWhetherAnythingChanged(t *testing.T) {
	never := checkReview(40, "never_reviewed", "direct", 0)
	// scene makes a machine whose last sweep read its queue at 11:00 and left this many reviews waiting.
	scene := func(state string, changed bool, fault error) *checkScene {
		c := checkLaunch(t, []string{never}, "", "")
		writeFile(t, settings.FilePath(c.Env.Settings), `{"sweep": {"checkChangedOnly": true}}`)
		if state != "" {
			writeFile(t, sweepStatePath(c.box), state)
		}
		c.Env.QueueChanged = func(_ context.Context, since time.Time) (bool, error) {
			c.changedAsked++
			// Five minutes before that read: GitHub's search learns of a change a little after it happened,
			// so a pull request that changed just before the read can be missing from the queue that was read.
			if want := time.Date(2026, 8, 28, 10, 55, 0, 0, time.UTC); !since.Equal(want) {
				t.Errorf("GitHub was asked what changed since %s, want %s", since, want)
			}
			return changed, fault
		}
		return c
	}
	swept := `{"queue": [], "queue_at": "2026-08-28T11:00:00.000Z", "waiting": 0}`

	// Nothing changed since the last sweep, which left nothing waiting: nothing to do, and the queue is not
	// read. The full check of the same machine finds the review, which is what this way gives up.
	c := scene(swept, false, nil)
	if status, _, errOut := checkRun(c.box); status != 1 || errOut != "" || c.asked != 0 || c.changedAsked != 1 {
		t.Errorf("nothing changed: status %d, stderr %q, the queue read %d times, the question asked %d times", status, errOut, c.asked, c.changedAsked)
	}
	// Something changed: the full check runs, and gives the full check's answer.
	c = scene(swept, true, nil)
	if status, _, _ := checkRun(c.box); status != 0 || c.asked != 1 || c.changedAsked != 1 {
		t.Errorf("something changed: status %d, the queue read %d times", status, c.asked)
	}
	// It falls back to the full check when its answer is not certain: the question failed, the last sweep
	// left a review that it could have started, the file gives no count or no time, or there is no file.
	for name, c := range map[string]*checkScene{
		"the question failed":     scene(swept, false, errors.New("gh: rate limited")),
		"a review was left":       scene(`{"queue": [], "queue_at": "2026-08-28T11:00:00.000Z", "waiting": 2}`, false, nil),
		"no count in the file":    scene(`{"queue": [], "queue_at": "2026-08-28T11:00:00.000Z"}`, false, nil),
		"no time in the file":     scene(`{"queue": [], "waiting": 0}`, false, nil),
		"a time that is no time":  scene(`{"queue": [], "queue_at": "yesterday", "waiting": 0}`, false, nil),
		"no state file":           scene("", false, nil),
		"the script's state file": scene(`{"queue": [], "nudges": {}, "held": {}, "updated_at": "2026-08-28T11:00:00.000Z"}`, false, nil),
	} {
		if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" || c.asked != 1 {
			t.Errorf("%s: status %d, stderr %q, the queue read %d times; want the full check, which finds the review", name, status, errOut, c.asked)
		}
	}
	// A review that the last sweep held back for a person is named once on each day. On the day of that
	// sweep the shortcut holds. On a later day the full check runs, whatever changed on GitHub.
	held := func(day string) string {
		return `{"queue": [], "queue_at": "2026-08-28T11:00:00.000Z", "waiting": 0, "kept": [{"ref": "acme/widget#40", "worktree": "", "reason": "x", "day": "` + day + `", "head": "aaaa"}]}`
	}
	c = scene(held(sweepDay(time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC))), false, nil)
	if status, _, errOut := checkRun(c.box); status != 1 || errOut != "" || c.asked != 0 {
		t.Errorf("a review that was named today: status %d, stderr %q, the queue read %d times; want 1 with no read", status, errOut, c.asked)
	}
	c = scene(held("2026-08-27"), false, nil)
	if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" || c.asked != 1 || c.changedAsked != 0 {
		t.Errorf("a review that was named on an earlier day: status %d, stderr %q, the queue read %d times, the question asked %d times; want the full check", status, errOut, c.asked, c.changedAsked)
	}
	// With no way to ask, the check reads the queue.
	c = scene(swept, false, nil)
	c.Env.QueueChanged = nil
	if status, _, _ := checkRun(c.box); status != 0 || c.asked != 1 {
		t.Errorf("no way to ask: status %d, the queue read %d times", status, c.asked)
	}
	// Housekeeping that is due is found before the question is asked.
	s := sweepScenario(t, map[int]sweepCase{7: {state: "OPEN", runs: []string{"published"}}})
	writeFile(t, settings.FilePath(s.Env.Settings), `{"sweep": {"checkChangedOnly": true}}`)
	writeFile(t, sweepStatePath(s.box), swept)
	asked := 0
	s.Env.QueueChanged = func(context.Context, time.Time) (bool, error) { asked++; return false, nil }
	if status, _, _ := checkRun(s.box); status != 0 || asked != 0 {
		t.Errorf("housekeeping with the setting on: status %d, the question asked %d times", status, asked)
	}
	// Without the setting, the question is never asked.
	c = scene(swept, false, nil)
	writeFile(t, settings.FilePath(c.Env.Settings), `{}`)
	if status, _, _ := checkRun(c.box); status != 0 || c.changedAsked != 0 {
		t.Errorf("the setting off: status %d, the question asked %d times", status, c.changedAsked)
	}
}

func TestASweepRecordsWhenItReadItsQueueAndWhatItLeftWaiting(t *testing.T) {
	// Two reviews that launch by themselves, and room for one at a time.
	reviews := []string{checkReview(40, "never_reviewed", "direct", 0), checkReview(41, "never_reviewed", "direct", 0)}
	c := checkLaunch(t, reviews, "", "")
	c.plannable(40, 41)
	if status := c.run("sweep", "--max", "1"); status != 0 {
		t.Fatalf("the sweep ended with status %d: %s", status, c.Err)
	}
	state := sweepStateOf(t, c.box)
	// Both reviews are left to start: the one past the number that runs at one time, and the one that the
	// sweep planned, which only a later launch starts.
	if state.queueAt != "2026-08-28T12:00:00.000Z" || !state.hasWaiting || state.waiting != 2 {
		t.Errorf("queue_at %q, waiting %d (there: %v), want the time of the sweep and two reviews", state.queueAt, state.waiting, state.hasWaiting)
	}
	// A review that was reviewed at its head is settled: only a push makes it one to start again. A review
	// whose agent is at work is not settled, because that agent can end with no round, which GitHub does
	// not see.
	row := `[{"worktreeId":"r1::/ws/review-wi-41","repoId":"r1","path":"/ws/review-wi-41","liveTerminalCount":1,` +
		`"agents":[{"paneKey":"tab41:leaf41","state":"working","interrupted":false}]}]`
	c = checkLaunch(t, reviews, row, `[{"ref":"acme/widget#40@1","state":"published","round":1}]`)
	c.plannable(40, 41)
	c.show("acme/widget#40@1", "aaaa", "done")
	if status := c.run("sweep"); status != 0 {
		t.Fatalf("the sweep ended with status %d: %s", status, c.Err)
	}
	sweepMatch(t, "stdout", c.Out.String(), `(?m)^- widget#40 — already reviewed at this head — loupe run acme/widget#40@1$`)
	sweepMatch(t, "stdout", c.Out.String(), `(?m)^- widget#41 — live agent tab41:leaf41 \(working\) in /ws/review-wi-41$`)
	if state := sweepStateOf(t, c.box); !state.hasWaiting || state.waiting != 1 {
		t.Errorf("waiting %d (there: %v), want the one review whose agent is at work", state.waiting, state.hasWaiting)
	}
	// A dry run records nothing.
	c = checkLaunch(t, nil, "", "")
	if status := c.run("sweep", "--dry-run"); status != 0 || exists(sweepStatePath(c.box)) {
		t.Errorf("a dry run: status %d, and the state file is there: %v", status, exists(sweepStatePath(c.box)))
	}
}

func TestAQuietSweepNamesAReviewThatThisMachineCannotHostOnceOnADay(t *testing.T) {
	// The queue holds a pull request of a repository that has no clone on this machine. Only a person
	// clears that, so its line lasts, and an hourly sweep prints it once on a day.
	gizmo := strings.ReplaceAll(checkReview(50, "never_reviewed", "direct", 0), "acme/widget", "acme/gizmo")
	c := checkLaunch(t, []string{gizmo}, "", "")
	c.Stand.Add("gh", standin.Answer{When: []string{"api", "user"}, Stdout: "octo\n"})
	line := "## Skipped (1)\n\n- gizmo#50 — no local clone\n"
	sweep := func(flags ...string) string {
		t.Helper()
		c.reset()
		if status := c.run(append([]string{"sweep"}, flags...)...); status != 0 {
			t.Fatalf("the sweep ended with status %d: %s", status, c.Err)
		}
		return c.Out.String()
	}
	if out := sweep("--quiet-repeats"); !strings.Contains(out, line) {
		t.Errorf("the first quiet sweep printed\n%s\nwant the line of the skipped review", out)
	}
	if out := sweep("--quiet-repeats"); strings.Contains(out, "no local clone") || strings.Contains(out, "## Skipped") {
		t.Errorf("the second quiet sweep of the day printed\n%s", out)
	}
	// A sweep that a person runs prints it every time, and uses up nothing of what the hourly one says.
	if out := sweep(); !strings.Contains(out, line) {
		t.Errorf("a sweep with no flag printed\n%s", out)
	}
	// On the next day the hourly sweep says it again.
	c.Now = c.Now.Add(24 * time.Hour)
	if out := sweep("--quiet-repeats"); !strings.Contains(out, line) {
		t.Errorf("the first quiet sweep of the next day printed\n%s", out)
	}
}

// checkRecord is the record of a launch of pull request 40, as a plan file holds it: at a head, at a time,
// and as which launch of that head. The first launch of a head carries no such member.
func checkRecord(head any, at string, attempt int) jscompat.Object {
	record := jscompat.Object{
		{Key: "ref", Value: "acme/widget#40"}, {Key: "wave", Value: 1.0},
		{Key: "terminal_handle", Value: "term-40"}, {Key: "pane_key", Value: "tab40:leaf40"},
		{Key: "launched_at", Value: at}, {Key: "worktree_id", Value: "r1::/ws/review-wi-40"},
		{Key: "worktree", Value: "/ws/review-wi-40"}, {Key: "tab_label", Value: "wi#40"},
		{Key: "head_sha", Value: head}, {Key: "review_cmd", Value: "/gadfly:gadfly-review-pr"}, {Key: "untrusted", Value: false},
	}
	if attempt > 1 {
		record = append(record, jscompat.Member{Key: "attempt", Value: float64(attempt)})
	}
	return record
}

// checkFailed is the record of a second launch of pull request 40 that failed: it has no terminal, and says
// why the launch failed.
func checkFailed(at string) jscompat.Object {
	record := checkRecord("aaaa", at, 2)
	for i := range record {
		switch record[i].Key {
		case "terminal_handle", "pane_key", "worktree_id", "worktree", "tab_label":
			record[i].Value = ""
		}
	}
	return append(record, jscompat.Member{Key: "failed", Value: "/ws/review-wi-40 has uncommitted changes"})
}

// terminals makes the stand-in Orca answer the list of the terminals of pull request 40's review worktree
// with these handles. The terminal of checkRecord is term-40.
func (c *checkScene) terminals(handles ...string) {
	list := make([]string, len(handles))
	for i, handle := range handles {
		list[i] = `{"handle":"` + handle + `","tabId":"tab40","leafId":"leaf40","orphaned":false}`
	}
	c.Stand.Add("orca", standin.Answer{When: []string{"terminal", "list", "--worktree", "id:r1::/ws/review-wi-40"},
		Stdout: orcaOK(`{"terminals":[` + strings.Join(list, ",") + `]}`)})
}

// checkTold writes the state of a sweep that named pull request 40 on a day as held back for a person, at a
// head.
func checkTold(t *testing.T, c *checkScene, day time.Time, head string) {
	t.Helper()
	writeFile(t, sweepStatePath(c.box), `{"queue": [], "kept": [{"ref": "acme/widget#40", "worktree": "", "reason": "`+gaveUpReason+`", "day": "`+sweepDay(day)+`", "head": "`+head+`"}]}`)
}

func TestAnEarlierLaunchDecidesWhetherAReviewIsWork(t *testing.T) {
	// The box's time is 12:00. Pull request 40 was never reviewed, has no round in loupe, and no agent is in
	// its worktree. Its head is aaaa.
	const hourAgo, justNow = "2026-08-28T11:00:00.000Z", "2026-08-28T11:55:00.000Z"
	first, second := checkReview(40, "never_reviewed", "direct", 0), checkReview(41, "never_reviewed", "direct", 0)
	// scene is a machine with these reviews in its queue and one record of a launch. open says that the
	// launch's terminal is still open.
	scene := func(reviews []string, record jscompat.Object, open bool) *checkScene {
		c := checkLaunch(t, reviews, "", "")
		c.head(40, "aaaa")
		if open {
			c.terminals("term-other", "term-40")
		} else {
			c.terminals("term-other")
		}
		sweepPlanOf(t, c.box, "abcdef", record)
		return c
	}
	otherCommand := checkRecord("aaaa", hourAgo, 2)
	for i := range otherCommand {
		if otherCommand[i].Key == "review_cmd" {
			otherCommand[i].Value = "/code-review"
		}
	}

	// In each case the last sweep has named pull request 40 today as held back at this head. So a review
	// that the sweep holds back is no work, and each other answer shows that the record does not hold it.
	for name, c := range map[string]struct {
		record jscompat.Object
		open   bool
		flags  []string
		want   int
	}{
		// The terminal of the one launch is gone: the launch starts the review once more.
		"launched an hour ago, and its terminal is gone": {checkRecord("aaaa", hourAgo, 1), false, nil, 0},
		// The agent of a launch that is minutes old can still be on its way, behind the repository's setup.
		"launched five minutes ago":               {checkRecord("aaaa", justNow, 1), false, nil, 1},
		"launched a second time five minutes ago": {checkRecord("aaaa", justNow, 2), false, nil, 1},
		// The launch's terminal is still open, with no agent in it: a second one would share its worktree.
		// The sweep holds the review back, and --force does not lift that.
		"launched an hour ago, and its terminal is still open": {checkRecord("aaaa", hourAgo, 1), true, nil, 1},
		"its terminal is still open, and the sweep is forced":  {checkRecord("aaaa", hourAgo, 1), true, []string{"--force"}, 1},
		// Launched twice: the sweep does not plan it a third time.
		"launched twice, and its terminal is gone": {checkRecord("aaaa", hourAgo, 2), false, nil, 1},
		"the second launch failed":                 {checkFailed(hourAgo), false, nil, 1},
		// How often a review was launched counts at the present head, for the review command of this sweep.
		"launched twice at an older head":         {checkRecord("0000", hourAgo, 2), false, nil, 0},
		"launched twice for another command":      {otherCommand, false, nil, 0},
		"launched twice, and the sweep is forced": {checkRecord("aaaa", hourAgo, 2), false, []string{"--force"}, 0},
		// A launch that can still be at work holds the review back whatever its head and its command were:
		// the worktree is the pull request's, and a second terminal would share it.
		"launched five minutes ago at an older head":                   {checkRecord("0000", justNow, 1), false, nil, 1},
		"launched at an older head, and its terminal is still open":    {checkRecord("0000", hourAgo, 1), true, nil, 1},
		"launched for another command, and its terminal is still open": {otherCommand, true, nil, 1},
		// A record with no head is from before that member, and counts for every head.
		"a record from before the head was kept": {checkRecord(nil, justNow, 1), false, nil, 1},
		// A time that cannot be read is no reason to think that the agent is on its way.
		"a record whose time cannot be read": {checkRecord("aaaa", "then", 1), false, nil, 0},
	} {
		scene := scene([]string{first}, c.record, c.open)
		checkTold(t, scene, scene.Now, "aaaa")
		before := checkFiles(t, scene.box)
		if status, out, errOut := checkRun(scene.box, c.flags...); status != c.want || out != "" || errOut != "" {
			t.Errorf("%s: status %d, stdout %q, stderr %q, want %d and nothing", name, status, out, errOut, c.want)
		}
		if files := checkFiles(t, scene.box); !reflect.DeepEqual(files, before) {
			t.Errorf("%s: the check wrote a file: %q", name, files)
		}
	}

	// A review that the sweep holds back for a person is work once on a day, so that the sweep's report
	// names it. Once the sweep has, the review is left alone for that day.
	for name, c := range map[string]struct {
		record jscompat.Object
		open   bool
	}{
		"launched twice":             {checkRecord("aaaa", hourAgo, 2), false},
		"its terminal is still open": {checkRecord("aaaa", hourAgo, 1), true},
		"the second launch failed":   {checkFailed(hourAgo), false},
		// The sweep names the review at its present head, whatever head the open terminal was launched at.
		"the terminal of a launch at an older head is still open": {checkRecord("0000", hourAgo, 1), true},
	} {
		c := scene([]string{first}, c.record, c.open)
		if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
			t.Errorf("%s, and no sweep has said so: status %d, stderr %q, want 0", name, status, errOut)
		}
		checkTold(t, c, c.Now, "aaaa")
		if status, out, errOut := checkRun(c.box); status != 1 || out != "" || errOut != "" {
			t.Errorf("%s, and said today: status %d, stdout %q, stderr %q, want 1 and nothing", name, status, out, errOut)
		}
		// What was said of an older head is not said of this one.
		checkTold(t, c, c.Now, "0000")
		if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
			t.Errorf("%s, and said today of another head: status %d, stderr %q, want 0", name, status, errOut)
		}
		checkTold(t, c, c.Now, "aaaa")
		c.Now = c.Now.Add(24 * time.Hour)
		if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
			t.Errorf("%s, on the next day: status %d, stderr %q, want 0", name, status, errOut)
		}
	}
	// A launch that failed minutes ago is held like any launch of minutes ago: one that failed after its
	// terminal was created has an agent on its way all the same. No sweep has named it, so the answer is
	// the launch's and not the day's.
	fresh := scene([]string{first}, checkFailed(justNow), false)
	if status, _, errOut := checkRun(fresh.box); status != 1 || errOut != "" {
		t.Errorf("a second launch that failed five minutes ago: status %d, stderr %q, want 1", status, errOut)
	}
	// It takes no place: the review behind it is work, and nothing is looked up for that one.
	c := scene([]string{first, second}, checkRecord("aaaa", hourAgo, 2), false)
	checkTold(t, c, c.Now, "aaaa")
	if status, _, errOut := checkRun(c.box, "--max", "1"); status != 0 || errOut != "" {
		t.Errorf("a review behind one that is held back: status %d, stderr %q, want 0", status, errOut)
	}

	// An unread draft of another pull request stops every launch, and it stops no line of the report. So a
	// review that the sweep would name is work until the sweep has named it, and a review that the launch
	// would start again is none.
	draft := `[{"ref":"acme/widget#41@1","state":"draft","round":1}]`
	unread := func(record jscompat.Object) *checkScene {
		c := checkLaunch(t, []string{first, checkReview(41, "changed_since_review", "team", 1)}, "", draft)
		c.head(40, "aaaa")
		c.head(41, "cccc")
		c.show("acme/widget#41@1", "cccc", "done")
		c.terminals()
		sweepPlanOf(t, c.box, "abcdef", record)
		return c
	}
	c = unread(checkRecord("aaaa", hourAgo, 2))
	if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
		t.Errorf("held back, with an unread draft elsewhere: status %d, stderr %q, want 0", status, errOut)
	}
	checkTold(t, c, c.Now, "aaaa")
	if status, _, errOut := checkRun(c.box); status != 1 || errOut != "" {
		t.Errorf("held back and said today, with an unread draft elsewhere: status %d, stderr %q, want 1", status, errOut)
	}
	c = unread(checkRecord("aaaa", hourAgo, 1))
	if status, _, errOut := checkRun(c.box); status != 1 || errOut != "" {
		t.Errorf("to launch again, with an unread draft elsewhere: status %d, stderr %q, want 1", status, errOut)
	}

	// A finished draft of the review's own that nobody has read comes first in the plan. The sweep skips the
	// review for it, so it never names the review as held back, and the review is no work on any hour.
	own := func(record jscompat.Object, open bool, draftAt string) *checkScene {
		c := checkLaunch(t, []string{first}, "", `[{"ref":"acme/widget#40@1","state":"draft","round":1}]`)
		c.head(40, "aaaa")
		c.show("acme/widget#40@1", draftAt, "done")
		if open {
			c.terminals("term-40")
		} else {
			c.terminals()
		}
		sweepPlanOf(t, c.box, "abcdef", record)
		return c
	}
	for name, c := range map[string]*checkScene{
		"launched twice":             own(checkRecord("aaaa", hourAgo, 2), false, "aaaa"),
		"its terminal is still open": own(checkRecord("aaaa", hourAgo, 1), true, "aaaa"),
		"the second launch failed":   own(checkFailed(hourAgo), false, "aaaa"),
	} {
		if status, out, errOut := checkRun(c.box); status != 1 || out != "" || errOut != "" {
			t.Errorf("%s, with an unread draft of its own: status %d, stdout %q, stderr %q, want 1 and nothing", name, status, out, errOut)
		}
	}
	// A draft that was captured at an older head is no draft of this head. The plan does not skip the
	// review for it, so the sweep names the review as held back, and it is work until the sweep has.
	c = own(checkRecord("aaaa", hourAgo, 2), false, "0000")
	if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
		t.Errorf("launched twice, with a draft of its own at an older head: status %d, stderr %q, want 0", status, errOut)
	}

	// An Orca that cannot say whether the terminal is open is a check that cannot tell.
	c = checkLaunch(t, []string{first}, "", "")
	c.head(40, "aaaa")
	sweepPlanOf(t, c.box, "abcdef", checkRecord("aaaa", hourAgo, 1))
	if status, _, errOut := checkRun(c.box); status != 0 || !strings.Contains(errOut, "the terminal of the earlier launch of acme/widget#40 cannot be looked for") {
		t.Errorf("an Orca that cannot list the terminals: status %d, stderr %q", status, errOut)
	}
	// A worktree that Orca no longer has holds no terminal.
	c = checkLaunch(t, []string{first}, "", "")
	c.head(40, "aaaa")
	c.Stand.Add("orca", standin.Answer{When: []string{"terminal", "list"}, Stdout: orcaRefusal("selector_not_found", "no worktree has that id"), Status: 1})
	sweepPlanOf(t, c.box, "abcdef", checkRecord("aaaa", hourAgo, 1))
	if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
		t.Errorf("a worktree that is gone: status %d, stderr %q, want 0 and nothing", status, errOut)
	}
	// A plan file that somebody else can write is no record of a launch.
	c = scene([]string{first}, checkRecord("aaaa", justNow, 1), false)
	if err := os.Chmod(filepath.Join(c.Env.PlanDir, "review-batch-plan-abcdef.json"), 0o664); err != nil {
		t.Fatal(err)
	}
	if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" {
		t.Errorf("a record in a file that others can write: status %d, stderr %q, want 0", status, errOut)
	}
	// With no record of the review, the first that the plan launches is work, and nothing is looked up.
	c = checkLaunch(t, []string{first}, "", "")
	if status, _, errOut := checkRun(c.box); status != 0 || errOut != "" || len(c.Stand.Calls("gh")) != 0 {
		t.Errorf("no record: status %d, stderr %q, gh asked %q", status, errOut, c.Stand.Calls("gh"))
	}
}

func TestTheSweepLaunchesAReviewOnceMoreAndThenHoldsItBack(t *testing.T) {
	const hourAgo, justNow = "2026-08-28T11:00:00.000Z", "2026-08-28T11:55:00.000Z"
	reviews := []string{checkReview(40, "never_reviewed", "direct", 0), checkReview(41, "never_reviewed", "direct", 0)}
	// sweep runs a sweep with room for one review at a time, on a machine with one record of a launch of
	// pull request 40. open says that the launch's terminal is still open.
	sweep := func(queue []string, record jscompat.Object, open bool, flags ...string) *checkScene {
		c := checkLaunch(t, queue, "", "")
		c.plannable(40, 41)
		if open {
			c.terminals("term-40")
		} else {
			c.terminals()
		}
		sweepPlanOf(t, c.box, "abcdef", record)
		if status := c.run(append([]string{"sweep", "--max", "1"}, flags...)...); status != 0 {
			t.Fatalf("the sweep ended with status %d: %s", status, c.Err)
		}
		return c
	}
	launching := func(n string) string {
		return "## Launching (1)\n\n- [**widget#" + n + "**](https://github.com/acme/widget/pull/" + n + ")"
	}
	at := sweepTime(dateParse(hourAgo))
	heading := "## Launched before, and no agent is left (1)\n\n"

	// The first launch's terminal is gone: the review keeps its place, and the launch of the sweep's plan
	// starts it again.
	c := sweep(reviews, checkRecord("aaaa", hourAgo, 1), false)
	if out := c.Out.String(); !strings.HasPrefix(out, launching("40")) || strings.Contains(out, "no agent is left") {
		t.Errorf("after one launch the sweep printed\n%s", out)
	}
	if kept := sweepStateOf(t, c.box).kept; len(kept) != 0 {
		t.Errorf("after one launch the state keeps %+v", kept)
	}

	// Each of the three states that the sweep holds a review back in until a person acts. The review takes
	// no place, so the one behind it launches, and the report names it in a section of its own.
	stillOpen := "- widget#40 — launched at " + at + " in term-40, which is still open with no agent in it. Close that tab, and the next sweep launches it again.\n"
	for name, held := range map[string]struct {
		record  jscompat.Object
		open    bool
		line    string
		reason  string
		waiting int
	}{
		"launched twice": {checkRecord("aaaa", hourAgo, 2), false,
			"- widget#40 — launched 2 times at this head, last at " + at + " in term-40, and not planned again. Name it to launch it once more.\n", gaveUpReason, 1},
		"its terminal is still open": {checkRecord("aaaa", hourAgo, 1), true, stillOpen, openReason, 2},
		// The open terminal is in the pull request's worktree, whatever head it was launched at.
		"the terminal of a launch at an older head is still open": {checkRecord("0000", hourAgo, 1), true, stillOpen, openReason, 2},
		"the second launch failed": {checkFailed(hourAgo), false,
			"- widget#40 — launched 2 times at this head, and the last launch failed (/ws/review-wi-40 has uncommitted changes). It is not planned again. Name it to launch it once more.\n", gaveUpReason, 1},
	} {
		c = sweep(reviews, held.record, held.open)
		out := c.Out.String()
		section := heading + held.line
		if !strings.HasPrefix(out, launching("41")) || !strings.Contains(out, section) || strings.Contains(out, "## Skipped") {
			t.Errorf("%s: the sweep printed\n%s\nwant pull request 41 to launch, and the section\n%s", name, out, section)
		}
		if strings.Contains(strings.Split(out, "## Launched before")[0], "widget#40") {
			t.Errorf("%s: pull request 40 is still among the reviews to launch or to pick:\n%s", name, out)
		}
		state := sweepStateOf(t, c.box)
		if want := []sweepKept{{Ref: "acme/widget#40", Head: "aaaa", Reason: held.reason, Day: sweepDay(c.Now)}}; !reflect.DeepEqual(state.kept, want) {
			t.Errorf("%s: the state keeps %+v, want %+v", name, state.kept, want)
		}
		// Pull request 41 is left for the launch to start. Pull request 40 is not, once it was launched
		// twice: only a person who names it starts it. One whose tab is open is left too: closing the tab
		// frees it, and GitHub sees nothing of that.
		if !state.hasWaiting || state.waiting != held.waiting {
			t.Errorf("%s: waiting %d (there: %v), want %d", name, state.waiting, state.hasWaiting, held.waiting)
		}
		// The check that follows agrees: pull request 41 is planned and not launched, which is work.
		if status, _, errOut := checkRun(c.box, "--max", "1"); status != 0 || errOut != "" {
			t.Errorf("%s: the check after the sweep: status %d, stderr %q, want 0", name, status, errOut)
		}
		// With --quiet-repeats the section is printed once on a day.
		c.reset()
		if status := c.run("sweep", "--max", "1", "--quiet-repeats"); status != 0 || !strings.Contains(c.Out.String(), section) {
			t.Fatalf("%s: the first quiet sweep: status %d\n%s", name, status, c.Out)
		}
		c.reset()
		if status := c.run("sweep", "--max", "1", "--quiet-repeats"); status != 0 || strings.Contains(c.Out.String(), "no agent is left") {
			t.Errorf("%s: the second quiet sweep: status %d\n%s", name, status, c.Out)
		}
	}
	// With pull request 40 alone in the queue, the sweep that named it leaves nothing to do for the day.
	c = sweep(reviews[:1], checkRecord("aaaa", hourAgo, 2), false)
	if status, out, errOut := checkRun(c.box, "--max", "1"); status != 1 || out != "" || errOut != "" {
		t.Errorf("the check after the sweep that named it: status %d, stdout %q, stderr %q, want 1 and nothing", status, out, errOut)
	}

	// With sweep.checkChangedOnly the check first asks GitHub whether anything changed. A tab that a
	// person closes changes nothing there, so a review whose tab is open counts as one that waits, and the
	// check looks at it on each hour: no work while the tab is open, and work once it is closed.
	c = sweep(reviews[:1], checkRecord("aaaa", hourAgo, 1), true)
	writeFile(t, settings.FilePath(c.Env.Settings), `{"sweep": {"checkChangedOnly": true}}`)
	c.Env.QueueChanged = func(context.Context, time.Time) (bool, error) { return false, nil }
	if status, out, errOut := checkRun(c.box, "--max", "1"); status != 1 || out != "" || errOut != "" {
		t.Errorf("the tab is open, and nothing changed on GitHub: status %d, stdout %q, stderr %q, want 1 and nothing", status, out, errOut)
	}
	c.terminals()
	if status, _, errOut := checkRun(c.box, "--max", "1"); status != 0 || errOut != "" {
		t.Errorf("the tab is closed, and nothing changed on GitHub: status %d, stderr %q, want 0", status, errOut)
	}
	// A review that was launched twice is settled: only naming it starts it, so nothing wakes the check.
	c = sweep(reviews[:1], checkRecord("aaaa", hourAgo, 2), false)
	writeFile(t, settings.FilePath(c.Env.Settings), `{"sweep": {"checkChangedOnly": true}}`)
	asked := 0
	c.Env.Queue = func(context.Context) ([]byte, error) {
		asked++
		return []byte(`{"reviews":[` + reviews[0] + `]}`), nil
	}
	c.Env.QueueChanged = func(context.Context, time.Time) (bool, error) { return false, nil }
	if status, _, errOut := checkRun(c.box, "--max", "1"); status != 1 || errOut != "" || asked != 0 {
		t.Errorf("launched twice, and nothing changed on GitHub: status %d, stderr %q, the queue read %d times; want 1 with no read", status, errOut, asked)
	}

	// A sweep that is forced plans a review that was launched twice. It does not plan one whose terminal
	// is still open.
	c = sweep(reviews, checkRecord("aaaa", hourAgo, 2), false, "--force")
	if out := c.Out.String(); !strings.HasPrefix(out, launching("40")) || strings.Contains(out, "no agent is left") {
		t.Errorf("a forced sweep printed\n%s", out)
	}
	c = sweep(reviews, checkRecord("aaaa", hourAgo, 1), true, "--force")
	if out := c.Out.String(); !strings.HasPrefix(out, launching("41")) || !strings.Contains(out, "which is still open with no agent in it") {
		t.Errorf("a forced sweep with the terminal open printed\n%s", out)
	}

	// A launch that is minutes old holds the review back, and its place goes to the next one.
	c = sweep(reviews, checkRecord("aaaa", justNow, 1), false)
	skipped := "## Skipped (1)\n\n- widget#40 — launched at " + sweepTime(dateParse(justNow)) + ", and its agent is still on its way\n"
	if out := c.Out.String(); !strings.HasPrefix(out, launching("41")) || !strings.Contains(out, skipped) {
		t.Errorf("after a launch of five minutes ago the sweep printed\n%s\nwant\n%s", out, skipped)
	}
	// Both are left to start: the agent that is on its way can end before it leaves a round.
	if state := sweepStateOf(t, c.box); state.waiting != 2 {
		t.Errorf("waiting %d, want 2", state.waiting)
	}

	// A review that the sweep does not launch by itself is the user's to start, and stays where it was.
	pick := []string{checkReview(40, "changed_since_review", "team", 1), reviews[1]}
	c = sweep(pick, checkRecord("aaaa", hourAgo, 2), false)
	if out := c.Out.String(); !strings.HasPrefix(out, launching("41")) || strings.Contains(out, "no agent is left") || !strings.Contains(out, "## Your pick (1)\n\n- [**widget#40**]") {
		t.Errorf("with a review that is the user's pick, the sweep printed\n%s", out)
	}
	if kept := sweepStateOf(t, c.box).kept; len(kept) != 0 {
		t.Errorf("the state keeps %+v, want none", kept)
	}
}

func TestAPartThatTheEndOfTheChecksTimeStoppedSaysSoWheneverItCameBack(t *testing.T) {
	// The call that the end of the check's time stops comes back a moment later: before the times are
	// printed, or after them. The first is the case here, and the line is the one of a call that is still out.
	ctx, cancel := context.WithCancel(context.Background())
	times := &checkTimes{ctx: ctx, parts: map[string]*checkPart{}}
	inTime := times.begin(partLoupe)
	inTime(1)
	stopped := times.begin(partOrca)
	cancel()
	stopped(1)
	b := newBox(t)
	(&checker{r: b.verbs(), times: times}).printTiming()
	lines := strings.Split(strings.TrimSuffix(b.Out.String(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("the times:\n%s", b.Out)
	}
	for i, pattern := range []string{
		`^timing: the queue was not asked$`,
		`^timing: orca still ran after \d+\.\d\ds, when the check gave up$`,
		`^timing: loupe \d+\.\d\ds, 1 call$`,
		`^timing: no pull request was looked up$`,
	} {
		sweepMatch(t, "line "+strconv.Itoa(i+1), lines[i], pattern)
	}
}

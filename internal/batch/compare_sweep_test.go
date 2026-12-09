package batch

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The recorded comparison of the sweep. testdata/sweep holds what the batch script printed for four sweeps
// against the stand-ins in testdata/sweep/bin, at a fixed time: three dry runs, and one sweep that is no dry
// run. These tests require the same bytes from the Go verb against the same stand-ins and at the same time.
// testdata/sweep/README.md says how the files were recorded, and has the table of the pull requests that
// sweepRecorded builds.

// sweepRecordedPlan is the plan file that holds the earlier launches of the recording.
const sweepRecordedPlan = "review-batch-plan-5eed5eed5eed.json"

// sweepGolden returns a file of the recording.
func sweepGolden(t *testing.T, name string) string {
	t.Helper()
	return readFile(t, filepath.Join("testdata", "sweep", name))
}

// sweepRecorded builds the machine of the recording, as testdata/sweep/record.sh builds it: the clones, the
// review worktrees of acme/widget and the leftover trees of subagents, each last touched at the time that the
// recording set, the state that the last sweep left, the plan that holds the earlier launches, and the
// recording's own stand-ins as orca, gh and loupe. queue names the file of the recording's queues that the
// sweep reads. The box's time is the recording's, 2026-08-28T12:00:00Z.
func sweepRecorded(t *testing.T, queue string) *sweepScene {
	t.Helper()
	sweepIsolated(t)
	b := newBox(t, "lsof")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &sweepScene{box: b, root: root, ws: filepath.Join(root, "ws")}
	if want := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC); !b.Now.Equal(want) {
		t.Fatalf("the box's time is %s, and the recording's is %s", b.Now, want)
	}

	// The clones that Orca tracks: acme/widget and acme/gadget, two of acme/duo, and one with no origin,
	// which the sweep passes over. Orca does not track the clone of acme/sprocket, which GADFLY_CLONE_ROOT
	// leads to.
	home, clones, tools := filepath.Join(root, "home"), filepath.Join(root, "clones"), filepath.Join(root, "tools")
	for _, dir := range []string{s.ws, home, clones, tools} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.repo = gitRepo(t, root, "widget", "git@github.com:acme/widget.git")
	gadget := gitRepo(t, root, "gadget", "https://github.com/acme/gadget.git")
	gitRepo(t, root, "duo-a", "git@github.com:acme/duo.git")
	gitRepo(t, root, "duo-b", "https://github.com/acme/duo")
	gitRepo(t, clones, "sprocket", "git@github.com:acme/sprocket.git")
	git(t, tools, "init", "-q", "-b", "main")

	tree := func(number int) string { return filepath.Join(s.ws, "review-wi-"+strconv.Itoa(number)) }
	for _, n := range []int{7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 27, 28, 29, 30, 31, 32} {
		sweepHead(t, s.repo, n)
	}
	// Pull requests 9, 10 and 25 have the private ref and no worktree.
	for _, n := range []int{7, 8, 11, 12, 13, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 27, 28, 29, 30, 31, 32} {
		sweepReviewTree(t, s.repo, s.ws, n, false)
	}
	sweepReviewTree(t, s.repo, s.ws, 14, true)
	sweepLocalCommit(t, tree(13))
	sweepLocalCommit(t, tree(14))
	// Uncommitted work, and a worktree that git holds for a process.
	writeFile(t, filepath.Join(tree(15), "scratch"), "scratch\n")
	git(t, s.repo, "worktree", "lock", tree(27))
	// A worktree that is no review: a branch of the person's own.
	git(t, s.repo, "worktree", "add", "-q", "-b", "feature-x", filepath.Join(s.ws, "feature-x"), "main")
	// The leftover trees of subagents. Three of acme/widget: one with nothing to lose, one with uncommitted
	// work, and one with a commit that no ref holds. Two of acme/gadget with nothing to lose, of which Orca
	// tracks the second.
	leftovers := filepath.Join(s.repo, ".claude", "worktrees")
	beside, dirty, ahead := filepath.Join(root, "widget-agent-0123abcd"), filepath.Join(leftovers, "agent-beef01"), filepath.Join(leftovers, "agent-cafe02")
	ofGadget, tracked := filepath.Join(root, "gadget-agent-00ff"), filepath.Join(root, "gadget-agent-11aa")
	for _, leftover := range []string{beside, dirty, ahead} {
		git(t, s.repo, "worktree", "add", "-q", "--detach", leftover, "main")
	}
	writeFile(t, filepath.Join(dirty, "scratch"), "scratch\n")
	sweepLocalCommit(t, ahead)
	for _, leftover := range []string{ofGadget, tracked} {
		git(t, gadget, "worktree", "add", "-q", "--detach", leftover, "main")
	}

	// Every worktree was last touched two hours before the recording's time, and pull request 16's half an
	// hour before it.
	trees, err := filepath.Glob(filepath.Join(s.ws, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range append(trees, beside, dirty, ahead, ofGadget, tracked) {
		sweepAged(t, dir, b.Now.Add(-2*time.Hour))
	}
	sweepAged(t, tree(16), b.Now.Add(-30*time.Minute))

	// The state that the last sweep left, and the plan that holds the earlier launches.
	writeFile(t, filepath.Join(b.stateDir(), stateName), sweepGolden(t, filepath.Join("state", stateName)))
	writeFile(t, filepath.Join(b.Env.PlanDir, sweepRecordedPlan), sweepGolden(t, filepath.Join("plans", sweepRecordedPlan)))

	// The recording's stand-ins. Each finds its answers beside its own folder, so the box's folder gets a
	// program that starts the stand-in where it is. It starts it with sh, so that a checkout that lost the
	// mark of a program on the stand-in's file still runs it.
	bin, err := filepath.Abs(filepath.Join("testdata", "sweep", "bin"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"orca", "gh", "loupe"} {
		path := filepath.Join(b.Stand.Path(), name)
		writeFile(t, path, "#!/bin/sh\nexec /bin/sh "+sweepQuoted(filepath.Join(bin, name))+" \"$@\"\n")
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The script read no process list, and no loupe review runs on the recording's machine.
	b.Stand.Add("ps", standin.Answer{})
	t.Setenv("SWEEP_ROOT", root)
	t.Setenv("SWEEP_CALLS", filepath.Join(root, "calls"))
	// What the script had in its environment and as its working folder.
	b.Vars["GADFLY_CLONE_ROOT"] = clones
	b.Env.Dir = home
	answer := sweepGolden(t, filepath.Join("answers", "gadfly", queue))
	b.Env.Queue = func(context.Context) ([]byte, error) { return []byte(answer), nil }
	return s
}

// sweepTimeForm matches a time as the Go sweep prints one.
var sweepTimeForm = regexp.MustCompile(`\d{4}-\d{2}-\d{2} \d{2}:\d{2} \S+`)

// marked replaces what differs from one run to the next by the markers of the recording: the folder of the
// run, the folder of the plans, and each time, whose form the script took from the machine's locale.
func (s *sweepScene) marked(text string) string {
	text = strings.ReplaceAll(text, s.root, "<root>")
	text = strings.ReplaceAll(text, filepath.Join(s.Env.PlanDir, "review-batch-plan-"), "<plans>/review-batch-plan-")
	return sweepTimeForm.ReplaceAllString(text, "<time>")
}

// sweepSame fails with the first line where two texts differ, because a whole report is too long to read.
func sweepSame(t *testing.T, name, got, want string) {
	t.Helper()
	if got == want {
		return
	}
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(gotLines) || i < len(wantLines); i++ {
		g, w := "(no line)", "(no line)"
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if g != w {
			t.Errorf("%s differs from the script's at line %d:\n  go:     %q\n  script: %q", name, i+1, g, w)
			return
		}
	}
}

// recorded runs a sweep as the recording did, and requires what the script printed, its warnings and its
// calls to Orca, gh and loupe in their order. The script's own call for the queue is not among them: the Go
// sweep starts no program for the queue. It requires, too, that the sweep gave its lock back.
func (s *sweepScene) recorded(golden string, flags ...string) {
	s.t.Helper()
	if status := s.run(append([]string{"sweep"}, flags...)...); status != 0 {
		s.t.Fatalf("the sweep ended with status %d: %s", status, s.Err)
	}
	sweepSame(s.t, "the report", s.marked(s.Out.String()), sweepGolden(s.t, golden+".golden"))
	sweepSame(s.t, "stderr", s.marked(s.Err.String()), sweepGolden(s.t, golden+".stderr.golden"))
	sweepSame(s.t, "the calls", s.marked(readFile(s.t, filepath.Join(s.root, "calls"))), sweepGolden(s.t, golden+".calls.golden"))
	if exists(filepath.Join(s.stateDir(), "sweep.lock")) {
		s.t.Error("the sweep left its lock")
	}
}

// dryRun runs the sweep's dry run as the recording did, and requires, beside what recorded requires, that it
// wrote no state.
func (s *sweepScene) dryRun(golden string, flags ...string) {
	s.t.Helper()
	state := readFile(s.t, filepath.Join(s.stateDir(), stateName))
	s.recorded(golden, append([]string{"--dry-run"}, flags...)...)
	if got := readFile(s.t, filepath.Join(s.stateDir(), stateName)); got != state {
		s.t.Errorf("the dry run changed the state file:\n%s", got)
	}
}

// The two plans that a sweep of the recording's queue writes: the plan of every pull request of the queue
// that the sweep can host, and the plan of the ones that it launches with no pick.
var (
	sweepFullPlan = basename(planPathFor(batchId([]string{"acme/widget#40", "acme/widget#41", "acme/widget#42", "acme/widget#12", "acme/gadget#3"})))
	sweepAutoPlan = basename(planPathFor(batchId([]string{"acme/widget#40", "acme/widget#41"})))
)

// queuePlans requires the two plans of the recording's queue, as the script wrote them. The second names
// every repository of the queue as a neighbor.
func (s *sweepScene) queuePlans() {
	s.t.Helper()
	s.holdsPlans(sweepRecordedPlan, sweepAutoPlan, sweepFullPlan)
	sweepSame(s.t, "the plan of the queue", s.marked(readFile(s.t, filepath.Join(s.Env.PlanDir, sweepFullPlan))), sweepGolden(s.t, "sweep_full_plan.golden.json"))
	sweepSame(s.t, "the plan of the launches", s.marked(readFile(s.t, filepath.Join(s.Env.PlanDir, sweepAutoPlan))), sweepGolden(s.t, "sweep_auto_plan.golden.json"))
}

// holdsPlans requires that the plan folder holds these files and no other.
func (s *sweepScene) holdsPlans(want ...string) {
	s.t.Helper()
	entries, err := os.ReadDir(s.Env.PlanDir)
	if err != nil {
		s.t.Fatal(err)
	}
	got := []string{}
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	sort.Strings(want)
	if strings.Join(got, " ") != strings.Join(want, " ") {
		s.t.Fatalf("the plan folder holds %q, want %q", got, want)
	}
}

func TestTheSweepsDryRunPrintsTheScriptsBytes(t *testing.T) {
	s := sweepRecorded(t, "queue.json")
	s.dryRun("sweep_dry_run", "--max", "2")
	// A dry run still writes its plans.
	s.queuePlans()
}

func TestTheSweepsDryRunThatAnUnreadReviewHoldsBackPrintsTheScriptsBytes(t *testing.T) {
	s := sweepRecorded(t, "unread.json")
	s.dryRun("sweep_dry_run_unread")
	// The one plan of the queue is written, and no plan of launches, because nothing launches.
	unread := basename(planPathFor(batchId([]string{"acme/widget#43", "acme/widget#40"})))
	s.holdsPlans(sweepRecordedPlan, unread)
}

func TestTheSweepsDryRunOfAnEmptyQueuePrintsTheScriptsBytes(t *testing.T) {
	s := sweepRecorded(t, "empty.json")
	s.dryRun("sweep_dry_run_empty")
	// An empty queue ends the sweep after the housekeeping, so it writes no plan.
	s.holdsPlans(sweepRecordedPlan)
}

// sweepWorktreeLines returns the `worktree` lines of a clone's list of worktrees, each with a newline after
// it.
func sweepWorktreeLines(t *testing.T, repo string) string {
	t.Helper()
	var lines strings.Builder
	for _, line := range strings.Split(git(t, repo, "worktree", "list", "--porcelain"), "\n") {
		if strings.HasPrefix(line, "worktree ") {
			lines.WriteString(line + "\n")
		}
	}
	return lines.String()
}

func TestTheSweepPrintsTheScriptsBytesAndLeavesWhatTheScriptLeft(t *testing.T) {
	s := sweepRecorded(t, "queue.json")
	// The stand-in orca answers a nudge, a close and a removal only for a sweep that is no dry run.
	t.Setenv("SWEEP_REAL", "1")
	s.recorded("sweep", "--max", "2")
	s.queuePlans()

	// What the sweep left of the clones: the worktrees and the refs of acme/widget, and the worktrees of
	// acme/gadget.
	left := sweepWorktreeLines(t, s.repo) + git(t, s.repo, "for-each-ref", "--format=%(refname)") + "\n" +
		sweepWorktreeLines(t, filepath.Join(s.root, "gadget"))
	sweepSame(t, "what is left of the clones", s.marked(left), sweepGolden(t, "sweep.left.golden"))

	// The state file. The script's four keys come first, as the script wrote them, and the four that the Go
	// sweep adds come after them: the reviews that it kept for a reason that only a person can clear, what a
	// sweep with --quiet-repeats said, which this one is not, when it read its queue, and how many reviews
	// it left to start. That is seven: the two that it planned, which only a later launch starts, gadget#3, which
	// is past the two that run at one time, the three that have no clone or no Orca repository here, and
	// widget#12, whose agent is at work and can end with no round.
	script := sweepGolden(t, "sweep.state.golden.json")
	day := sweepDay(s.Now)
	kept := func(number int, reason string) string {
		n := strconv.Itoa(number)
		return `    {
      "ref": "acme/widget#` + n + `",
      "worktree": "<root>/ws/review-wi-` + n + `",
      "reason": "` + reason + `",
      "day": "` + day + `"
    }`
	}
	want := strings.TrimSuffix(script, "\n}\n") + `,
  "kept": [
` + kept(14, "it holds commits found on no other ref, so deleting it would lose them") + `,
` + kept(15, "uncommitted changes") + `,
` + kept(27, "locked") + `
  ],
  "said": {
    "day": null,
    "lines": []
  },
  "queue_at": "` + sweepISO(float64(s.Now.UnixMilli())) + `",
  "waiting": 7
}
`
	sweepSame(t, "the state file", s.marked(readFile(t, filepath.Join(s.stateDir(), stateName))), want)
}

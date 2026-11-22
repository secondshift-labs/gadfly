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

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The cases of the script's retire-sweep.test.js. Each runs `sweep` with an empty queue against a real
// temporary git repository and stand-ins for `orca`, `gh` and `loupe` on PATH, so that the tab and retire
// housekeeping is tested through the git and Orca calls that it makes.
//
// The three cases at the end of that file test how the script starts `gadfly queue`. The Go sweep reads the
// queue through Env.Queue and starts no program for it, so they are not here. sweeprun_test.go holds what is
// left of them: a queue that fails stops the sweep with the queue's own line.

// sweepCase is one pull request of a scenario, as the node test's scenario takes one.
type sweepCase struct {
	// state is GitHub's state of the pull request, and runs holds the loupe state of each of its rounds.
	state string
	runs  []string
	// extraCommit adds a commit of the reviewer's own to the worktree. noWorktree leaves the private ref
	// with no worktree. detached makes the worktree with no branch.
	extraCommit bool
	noWorktree  bool
	detached    bool
	// agentState is the state of the review's agent, which is done when none is given.
	agentState string

	// The two below are for the tests that are no port of a node case. ghFails is what gh prints on stderr
	// when it is asked for the pull request's state, and then gh ends with status 1. listRun is sh text
	// that the stand-in orca runs for the list of the worktree's terminals, in place of its answer.
	ghFails string
	listRun string
}

// sweepSetup holds what a test that is no port of a node case changes in a scenario's stand-in orca.
type sweepSetup struct {
	// rm is sh text that the stand-in runs for `orca worktree rm`, in place of the removal.
	rm string
	// extra holds answers that come before the scenario's own.
	extra []standin.Answer
}

// sweepScene is the machine of a scenario: the box, the clone of acme/widget, and the folder that holds the
// review worktrees.
type sweepScene struct {
	*box
	root, repo, ws string
}

// sweepOld is how long before the box's time every worktree of a scenario was last touched, and every agent
// came to rest.
const sweepOld = 2 * time.Hour

// sweepAged sets the three times that say when a worktree was last touched: its folder, its index and its
// HEAD.
func sweepAged(t *testing.T, tree string, at time.Time) {
	t.Helper()
	gitDir := git(t, tree, "rev-parse", "--absolute-git-dir")
	for _, path := range []string{tree, filepath.Join(gitDir, "index"), filepath.Join(gitDir, "HEAD")} {
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

// sweepHead makes the head of a pull request in a clone: one commit that only the private ref
// refs/review-batch/pr<N> holds.
func sweepHead(t *testing.T, repo string, number int) {
	t.Helper()
	n := strconv.Itoa(number)
	git(t, repo, "checkout", "-q", "-b", "pr"+n, "main")
	writeFile(t, filepath.Join(repo, "pr"+n), n+"\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "pr "+n)
	git(t, repo, "update-ref", "refs/review-batch/pr"+n, "HEAD")
	git(t, repo, "checkout", "-q", "main")
	git(t, repo, "branch", "-q", "-D", "pr"+n)
}

// sweepReviewTree makes the review worktree of a pull request, on a branch of its own at the pull request's
// head, or with no branch. It returns the worktree's folder.
func sweepReviewTree(t *testing.T, repo, ws string, number int, detached bool) string {
	t.Helper()
	n := strconv.Itoa(number)
	path := filepath.Join(ws, "review-wi-"+n)
	if detached {
		git(t, repo, "worktree", "add", "-q", "--detach", path, "refs/review-batch/pr"+n)
	} else {
		git(t, repo, "worktree", "add", "-q", "-b", "t/review-wi-"+n, path, "refs/review-batch/pr"+n)
	}
	return path
}

// sweepLocalCommit adds a commit to a review worktree, which no other ref holds.
func sweepLocalCommit(t *testing.T, tree string) {
	t.Helper()
	writeFile(t, filepath.Join(tree, "local"), "mine\n")
	git(t, tree, "add", "-A")
	git(t, tree, "commit", "-q", "-m", "local work")
}

// sweepIsolated keeps the git settings of the person who runs the tests away from the git that a sweep
// starts, as the helper git does for its own calls.
func sweepIsolated(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
}

// sweepQuoted wraps a value in single quotes for the sh text of a stand-in.
func sweepQuoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// sweepScenario makes one repository, acme/widget, with a review worktree for each pull request, and the
// stand-ins that the node test's scenario has. The queue is empty. The stand-in loupe fails while a file
// named loupe-fails is in the scenario's folder.
func sweepScenario(t *testing.T, prs map[int]sweepCase) *sweepScene {
	t.Helper()
	return sweepScenarioWith(t, prs, sweepSetup{})
}

// sweepScenarioWith is sweepScenario with a change to the stand-in orca.
func sweepScenarioWith(t *testing.T, prs map[int]sweepCase, setup sweepSetup) *sweepScene {
	t.Helper()
	sweepIsolated(t)
	b := newBox(t, "lsof")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &sweepScene{box: b, root: root, ws: filepath.Join(root, "ws")}
	s.repo = gitRepo(t, root, "widget", "git@github.com:acme/widget.git")
	if err := os.Mkdir(s.ws, 0o755); err != nil {
		t.Fatal(err)
	}
	b.Env.Queue = func(context.Context) ([]byte, error) { return []byte(`{"reviews":[]}`), nil }
	if len(setup.extra) > 0 {
		b.Stand.Add("orca", setup.extra...)
	}

	numbers := make([]int, 0, len(prs))
	for n := range prs {
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	old := b.Now.Add(-sweepOld)
	rows, runs := []any{}, []any{}
	for _, n := range numbers {
		pr, number := prs[n], strconv.Itoa(n)
		for i, state := range pr.runs {
			runs = append(runs, jscompat.Object{
				{Key: "ref", Value: "acme/widget#" + number + "@" + strconv.Itoa(i+1)}, {Key: "state", Value: state},
			})
		}
		sweepHead(t, s.repo, n)
		if pr.ghFails != "" {
			b.Stand.Add("gh", standin.Answer{When: []string{"pr", "view", number}, Stderr: pr.ghFails, Status: 1})
		} else {
			b.Stand.Add("gh", standin.Answer{When: []string{"pr", "view", number}, Stdout: pr.state + "\n"})
		}
		if pr.noWorktree {
			continue
		}
		tree := sweepReviewTree(t, s.repo, s.ws, n, pr.detached)
		if pr.extraCommit {
			sweepLocalCommit(t, tree)
		}
		sweepAged(t, tree, old)
		agentState := pr.agentState
		if agentState == "" {
			agentState = "done"
		}
		worktreeID := "r1::" + tree
		rows = append(rows, jscompat.Object{
			{Key: "worktreeId", Value: worktreeID}, {Key: "repoId", Value: "r1"}, {Key: "path", Value: tree},
			{Key: "agents", Value: []any{jscompat.Object{
				{Key: "paneKey", Value: "tab" + number + ":leaf" + number}, {Key: "state", Value: agentState},
				{Key: "interrupted", Value: false}, {Key: "stateStartedAt", Value: float64(old.UnixMilli())},
			}}},
		})
		terminals := standin.Answer{
			When: []string{"terminal", "list", "--worktree", "id:" + worktreeID},
			Stdout: orcaOK(string(jscompat.Compact(jscompat.Object{{Key: "terminals", Value: []any{jscompat.Object{
				{Key: "handle", Value: "term-tab" + number + ":leaf" + number},
				{Key: "tabId", Value: "tab" + number}, {Key: "leafId", Value: "leaf" + number}, {Key: "orphaned", Value: false},
			}}}}))),
		}
		if pr.listRun != "" {
			terminals.Stdout, terminals.Run = "", pr.listRun
		}
		b.Stand.Add("orca", terminals)
	}
	writeFile(t, filepath.Join(root, "runs.json"), string(jscompat.Compact(jscompat.Object{{Key: "runs", Value: runs}})))

	// Orca removes the worktree of the id that it is given, which holds the worktree's folder here.
	rm := `git -C ` + sweepQuoted(s.repo) + ` worktree remove --force "${4#id:r1::}" && printf '{"ok":true,"result":{}}'`
	if setup.rm != "" {
		rm = setup.rm
	}
	b.Stand.Add("orca",
		standin.Answer{When: []string{"repo", "list"}, Stdout: orcaOK(`{"repos":[{"id":"r1","path":` + string(jscompat.Compact(s.repo)) + `}]}`)},
		standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"worktrees":` + string(jscompat.Compact(rows)) + `,"truncated":false}`)},
		standin.Answer{When: []string{"worktree", "rm"}, Run: rm},
		standin.Answer{When: []string{"terminal", "close"}, Stdout: orcaOK(`{}`)},
	)
	b.Stand.Add("loupe", standin.Answer{Run: `
if [ -e ` + sweepQuoted(filepath.Join(root, "loupe-fails")) + ` ]; then printf '{"runs":[]}'; exit 1; fi
if [ "$1" = list ]; then /bin/cat ` + sweepQuoted(filepath.Join(root, "runs.json")) + `; else echo "unexpected loupe $*" >&2; exit 1; fi
`})
	return s
}

// sweep runs the sweep, as the node test's sweep did. A status other than 0 fails the test, with what the
// sweep printed on stderr.
func (s *sweepScene) sweep(flags ...string) {
	s.t.Helper()
	s.reset()
	if status := s.run(append([]string{"sweep"}, flags...)...); status != 0 {
		s.t.Fatalf("the sweep ended with status %d: %s", status, s.Err)
	}
}

// orcaLog returns the calls that the stand-in orca got, one to a line, as the node test's orca.log held them.
func (s *sweepScene) orcaLog() string {
	var log strings.Builder
	for _, call := range s.Stand.Calls("orca") {
		log.WriteString(strings.Join(call, " ") + "\n")
	}
	return log.String()
}

// refExists reports whether the clone holds a ref.
func (s *sweepScene) refExists(ref string) bool {
	return git(s.t, s.repo, "for-each-ref", "--format=%(refname)", ref) == ref
}

// treeExists reports whether the review worktree of a pull request is still there.
func (s *sweepScene) treeExists(number int) bool {
	return exists(filepath.Join(s.ws, "review-wi-"+strconv.Itoa(number)))
}

// sweepMatch requires that a text matches a pattern, and sweepNoMatch that it does not.
func sweepMatch(t *testing.T, what, text, pattern string) {
	t.Helper()
	if !regexp.MustCompile(pattern).MatchString(text) {
		t.Errorf("%s does not match %s:\n%s", what, pattern, text)
	}
}

func sweepNoMatch(t *testing.T, what, text, pattern string) {
	t.Helper()
	if regexp.MustCompile(pattern).MatchString(text) {
		t.Errorf("%s matches %s:\n%s", what, pattern, text)
	}
}

func TestAMergedPRsPublishedReviewLosesItsWorktreeFolderBranchAndRef(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}})
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `## Retired merged or closed reviews — 3 removed, 0 kept`)
	if s.treeExists(7) {
		t.Error("the worktree is still there")
	}
	if s.refExists("refs/heads/t/review-wi-7") {
		t.Error("the branch is still there")
	}
	if s.refExists("refs/review-batch/pr7") {
		t.Error("the private ref is still there")
	}
	sweepMatch(t, "the orca log", s.orcaLog(), `worktree rm --worktree id:r1::.*review-wi-7 --force`)
}

func TestADryRunReportsTheRetirementAndRemovesNothing(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}})
	s.sweep("--dry-run")
	sweepMatch(t, "stdout", s.Out.String(), `3 would be removed`)
	if !s.treeExists(7) {
		t.Error("the worktree is gone")
	}
	if !s.refExists("refs/heads/t/review-wi-7") {
		t.Error("the branch is gone")
	}
	sweepNoMatch(t, "the orca log", s.orcaLog(), `worktree rm|terminal close`)
}

func TestAMergedPRWithAnUnpublishedRoundKeepsEverything(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published", "ready"}}})
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `kept acme/widget#7 worktree .*review-wi-7 — an unpublished loupe round`)
	if !s.treeExists(7) {
		t.Error("the worktree is gone")
	}
	if !s.refExists("refs/review-batch/pr7") {
		t.Error("the private ref is gone")
	}
}

func TestAnOpenPRsPublishedReviewHasItsTabClosedAndKeepsItsWorktree(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "OPEN", runs: []string{"published"}}})
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `## Closed finished review tabs — 1 closed, 0 kept`)
	sweepMatch(t, "the orca log", s.orcaLog(), `terminal close --terminal term-tab7:leaf7 --tab`)
	if !s.treeExists(7) {
		t.Error("the worktree is gone")
	}
	sweepNoMatch(t, "stdout", s.Out.String(), `Retired`)
}

func TestAWorkingAgentKeepsItsTabOpen(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "OPEN", runs: []string{"published"}, agentState: "working"}})
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `kept acme/widget#7 review tab \(review-wi-7\) — the agent is working`)
	sweepNoMatch(t, "the orca log", s.orcaLog(), `terminal close`)
}

func TestABranchWithALocalCommitIsKeptWhenItsWorktreeGoes(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "CLOSED", runs: []string{"published"}, extraCommit: true}})
	s.sweep()
	if s.treeExists(7) {
		t.Error("the worktree is still there")
	}
	if !s.refExists("refs/heads/t/review-wi-7") {
		t.Error("the branch is gone")
	}
	sweepMatch(t, "stdout", s.Out.String(), `kept branch t/review-wi-7 .* holds commits found on no other ref`)
	if s.refExists("refs/review-batch/pr7") {
		t.Error("the private ref is still there")
	}
}

func TestALeftoverRefGoesWhenItsPRIsClosedAndStaysWhileItIsOpen(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{9: {state: "CLOSED", noWorktree: true}, 10: {state: "OPEN", noWorktree: true}})
	s.sweep()
	if s.refExists("refs/review-batch/pr9") {
		t.Error("the ref of the closed pull request is still there")
	}
	if !s.refExists("refs/review-batch/pr10") {
		t.Error("the ref of the open pull request is gone")
	}
	sweepMatch(t, "stdout", s.Out.String(), `kept ref refs/review-batch/pr10 .* — the PR is open`)
}

func TestAFailingLoupeKeepsTheReviewEvenWhenItPrintsAnEmptyRunList(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}})
	writeFile(t, filepath.Join(s.root, "loupe-fails"), "")
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `kept acme/widget#7 worktree .* — loupe list failed`)
	if !s.treeExists(7) {
		t.Error("the worktree is gone")
	}
}

func TestASweepWithoutLoupeOnPATHKeepsTheReview(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}})
	if err := os.Remove(filepath.Join(s.Stand.Path(), "loupe")); err != nil {
		t.Fatal(err)
	}
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `kept acme/widget#7 worktree .* — loupe is not on PATH`)
	if !s.treeExists(7) {
		t.Error("the worktree is gone")
	}
}

func TestADetachedReviewWorktreeWithALocalCommitIsKept(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}, detached: true, extraCommit: true}})
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `kept acme/widget#7 worktree .* holds commits found on no other ref`)
	if !s.treeExists(7) {
		t.Error("the worktree is gone")
	}
}

func TestADetachedReviewWorktreeAtThePRHeadIsRemoved(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}, detached: true}})
	s.sweep()
	if s.treeExists(7) {
		t.Error("the worktree is still there")
	}
	if s.refExists("refs/review-batch/pr7") {
		t.Error("the private ref is still there")
	}
}

func TestAnotherReviewRefDoesNotProtectABranchSinceTheSweepMayDeleteIt(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{
		7: {state: "CLOSED", runs: []string{"published"}, extraCommit: true},
		8: {state: "CLOSED", noWorktree: true},
	})
	git(t, s.repo, "update-ref", "refs/review-batch/pr8", "refs/heads/t/review-wi-7")
	s.sweep()
	if s.refExists("refs/review-batch/pr8") {
		t.Error("the ref of pull request 8 is still there")
	}
	if !s.refExists("refs/heads/t/review-wi-7") {
		t.Error("the branch is gone")
	}
	sweepMatch(t, "stdout", s.Out.String(), `kept branch t/review-wi-7 .* holds commits found on no other ref`)
}

func TestALeftoverRefIsKeptWhileLoupeFailsOrItsPRHasAnUnpublishedRound(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{
		9:  {state: "CLOSED", noWorktree: true, runs: []string{"ready"}},
		11: {state: "CLOSED", noWorktree: true},
	})
	s.sweep()
	if !s.refExists("refs/review-batch/pr9") {
		t.Error("the ref of the pull request with an unpublished round is gone")
	}
	if s.refExists("refs/review-batch/pr11") {
		t.Error("the ref of pull request 11 is still there")
	}
	git(t, s.repo, "update-ref", "refs/review-batch/pr11", "main")
	writeFile(t, filepath.Join(s.root, "loupe-fails"), "")
	// The node test did not require a status of this second sweep. It ends with 0 as the first does.
	s.sweep()
	if !s.refExists("refs/review-batch/pr11") {
		t.Error("the ref of pull request 11 is gone, though loupe failed")
	}
	sweepMatch(t, "stdout", s.Out.String(), `kept ref refs/review-batch/pr11 .* — loupe list failed`)
}

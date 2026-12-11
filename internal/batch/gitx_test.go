package batch

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The git and lsof calls of the sweep's housekeeping, against real git in a temporary repository and a
// stand-in lsof. The script has no test of them alone.

func TestCwdListingKeepsTheScriptsRuleForAnLsofThatFails(t *testing.T) {
	for name, c := range map[string]struct {
		answer *standin.Answer
		want   cwdList
	}{
		// What lsof printed, without the space around it.
		"lsof ends with 0":                  {&standin.Answer{Stdout: "p41\nn/a/tree\n\n"}, cwdList{Out: "p41\nn/a/tree"}},
		"it prints nothing and ends with 0": {&standin.Answer{}, cwdList{}},
		// lsof ends with a status other than 0 over the processes that it may not inspect, and still prints
		// the rest. That list is used, as it was printed.
		"it ends with 1 and a list": {&standin.Answer{Stdout: "p41\nn/a/tree\n", Stderr: "lsof: no access\n", Status: 1}, cwdList{Out: "p41\nn/a/tree\n"}},
		// No output at all means that the check could not run, and keeps every tree.
		"it ends with 1 and no list":      {&standin.Answer{Stderr: " lsof: cannot open the process table \n", Status: 1}, cwdList{Error: "lsof failed: lsof: cannot open the process table"}},
		"it ends with 2 and says nothing": {&standin.Answer{Status: 2}, cwdList{Error: "lsof failed: lsof exited with status 2"}},
		"it is not on PATH":               {nil, cwdList{Error: "lsof failed: lsof: program not found"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			if c.answer != nil {
				b.Stand.Add("lsof", *c.answer)
			}
			if got := b.verbs().cwdListing(); got != c.want {
				t.Errorf("cwdListing() = %+v, want %+v", got, c.want)
			}
			if c.answer != nil {
				if calls := b.Stand.Calls("lsof"); len(calls) != 1 || !reflect.DeepEqual(calls[0], []string{"-a", "-d", "cwd", "-Fn"}) {
					t.Errorf("the calls to lsof = %q", calls)
				}
			}
		})
	}
}

// sweepGitScene is a clone with one worktree beside it, detached at main, that was last touched two hours before
// the box's time.
type sweepGitScene struct {
	*box
	r          *run
	repo, path string
	tree       gitTree
}

func sweepGitScenario(t *testing.T) *sweepGitScene {
	t.Helper()
	sweepIsolated(t)
	b := newBox(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := &sweepGitScene{box: b, r: b.verbs(), path: filepath.Join(root, "widget-agent-0a1b")}
	g.repo = gitRepo(t, root, "widget", "git@github.com:acme/widget.git")
	git(t, g.repo, "worktree", "add", "-q", "--detach", g.path, "main")
	sweepAged(t, g.path, b.Now.Add(-sweepOld))
	g.tree = g.listed(t)
	return g
}

// listed returns the worktree as git lists it now.
func (g *sweepGitScene) listed(t *testing.T) gitTree {
	t.Helper()
	trees, err := g.r.gitTrees(g.repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, tree := range trees {
		if tree.Path == g.path {
			return tree
		}
	}
	t.Fatalf("git does not list %s among %+v", g.path, trees)
	return gitTree{}
}

func TestTreeFactsGathersWhatKeepReasonDecidesOn(t *testing.T) {
	g := sweepGitScenario(t)
	old := float64(g.Now.Add(-sweepOld).UnixMilli())

	got := g.r.treeFacts(g.tree, g.repo, cwdList{})
	if want := (keepFacts{Reachable: true, MtimeMs: old}); got != want {
		t.Errorf("the facts of a tree with nothing to lose = %+v, want %+v", got, want)
	}
	// The time is read before `git status`, which writes the index. Read after it, every tree would have
	// been touched a moment ago.
	if again := g.r.treeFacts(g.tree, g.repo, cwdList{}); again.MtimeMs < old {
		t.Errorf("the time went back: %v", again.MtimeMs)
	}

	// A list of lsof that could not be made keeps the tree, with lsof's words, and no git is asked.
	if got := g.r.treeFacts(g.tree, g.repo, cwdList{Error: "lsof failed: no access"}); got != (keepFacts{Error: "lsof failed: no access"}) {
		t.Errorf("the facts with no list of lsof = %+v", got)
	}

	// A process whose working folder is the tree, or below it. A folder beside it that starts with the same
	// letters is no match.
	for lsof, want := range map[string]string{
		"p41\nn" + g.path + "\n":                       "41",
		"p41\nn/elsewhere\np57\nn" + g.path + "/src\n": "57",
		"p41\nn" + g.path + "-more\n":                  "",
	} {
		if got := g.r.treeFacts(g.tree, g.repo, cwdList{Out: lsof}); got.InUse != want {
			t.Errorf("in use for %q = %q, want %q", lsof, got.InUse, want)
		}
	}

	// Uncommitted work.
	writeFile(t, filepath.Join(g.path, "scratch"), "scratch\n")
	if got := g.r.treeFacts(g.tree, g.repo, cwdList{}); !got.Dirty || !got.Reachable {
		t.Errorf("the facts of a tree with uncommitted work = %+v", got)
	}
	// A commit that no ref holds, and a lock.
	sweepLocalCommit(t, g.path)
	git(t, g.repo, "worktree", "lock", g.path)
	if got := g.r.treeFacts(g.listed(t), g.repo, cwdList{}); got.Dirty || got.Reachable || !got.Locked {
		t.Errorf("the facts of a locked tree with a commit of its own = %+v", got)
	}
}

// A person can tell git to hide untracked files from `status`. The sweep's guard still sees them, or a
// remove would delete them.
func TestTreeFactsSeeAnUntrackedFileThatGitIsSetToHide(t *testing.T) {
	g := sweepGitScenario(t)
	git(t, g.repo, "config", "status.showUntrackedFiles", "no")
	writeFile(t, filepath.Join(g.path, "notes"), "mine\n")
	if got := g.r.treeFacts(g.tree, g.repo, cwdList{}); !got.Dirty {
		t.Errorf("the facts of a tree with a hidden untracked file = %+v, want it dirty", got)
	}
}

func TestTreeFactsFindsAProcessUnderEitherSpellingOfTheFolder(t *testing.T) {
	// git may name a worktree through a link, and lsof names a folder with its links followed.
	g := sweepGitScenario(t)
	link := filepath.Join(filepath.Dir(g.path), "link")
	if err := os.Symlink(g.path, link); err != nil {
		t.Fatal(err)
	}
	spelled := g.tree
	spelled.Path = link
	if got := g.r.treeFacts(spelled, g.repo, cwdList{Out: "p41\nn" + g.path + "\n"}); got.InUse != "41" {
		t.Errorf("in use by the real folder = %q, want 41", got.InUse)
	}
	if got := g.r.treeFacts(spelled, g.repo, cwdList{Out: "p57\nn" + link + "/src\n"}); got.InUse != "57" {
		t.Errorf("in use by the folder as it is spelled = %q, want 57", got.InUse)
	}
}

func TestATreeWhoseFactsCannotBeGatheredIsKept(t *testing.T) {
	// Any git call that fails keeps the tree, with git's own words.
	g := sweepGitScenario(t)
	gone := g.tree
	gone.Path = filepath.Join(filepath.Dir(g.path), "no-such-tree")
	got := g.r.treeFacts(gone, g.repo, cwdList{})
	if got.Error == "" || got.Reachable || got.MtimeMs != 0 {
		t.Errorf("the facts of a folder that is gone = %+v, want an error alone", got)
	}
	if reason := keepReason(got, g.r.e.nowMs(), float64(time.Hour.Milliseconds()), ""); !strings.HasPrefix(reason, "could not check it: ") {
		t.Errorf("the reason = %q", reason)
	}
	// A tree with no HEAD in git's list has no commit to look for.
	headless := g.tree
	headless.Head = ""
	if got := g.r.treeFacts(headless, g.repo, cwdList{}); got.Error == "" {
		t.Errorf("the facts of a tree with no HEAD = %+v, want an error", got)
	}
}

func TestGitTreesListsTheMainWorktreeFirst(t *testing.T) {
	g := sweepGitScenario(t)
	trees, err := g.r.gitTrees(g.repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(trees) != 2 || trees[0].Path != g.repo || trees[0].Branch != "refs/heads/main" || trees[1].Path != g.path || !trees[1].Detached {
		t.Errorf("the trees = %+v", trees)
	}
	_, err = g.r.gitTrees(filepath.Join(g.repo, "no-such-clone"))
	if err == nil || !strings.HasPrefix(err.Error(), "git worktree list failed: ") {
		t.Errorf("the error for a folder that is no clone = %v", err)
	}
}

func TestTheRemovalOfAWorktreeABranchAndARef(t *testing.T) {
	g := sweepGitScenario(t)
	branched := filepath.Join(filepath.Dir(g.path), "review-wi-7")
	git(t, g.repo, "worktree", "add", "-q", "-b", "t/review-wi-7", branched, "main")
	git(t, g.repo, "update-ref", "refs/review-batch/pr7", "main")
	main := git(t, g.repo, "rev-parse", "main")

	// What a retirement asks before it removes a thing.
	if got := g.r.gitCommit(g.repo, "refs/review-batch/pr7"); got != main {
		t.Errorf("the commit of the private ref = %q, want %q", got, main)
	}
	if got := g.r.gitCommit(g.repo, "refs/review-batch/pr8"); got != "" {
		t.Errorf("the commit of a ref that is not there = %q", got)
	}
	if got, want := g.r.gitRefsUnder(g.repo, "refs/review-batch/"), []string{"refs/review-batch/pr7"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the private refs = %q, want %q", got, want)
	}
	if got, want := g.r.gitRefsWith(g.repo, main), []string{"refs/heads/main", "refs/heads/t/review-wi-7", "refs/review-batch/pr7"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the refs that hold main = %q, want %q", got, want)
	}
	sweepLocalCommit(t, branched)
	tip := git(t, branched, "rev-parse", "HEAD")
	if !g.r.gitIsAncestor(g.repo, main, tip) || g.r.gitIsAncestor(g.repo, tip, main) || g.r.gitIsAncestor(g.repo, "no-such-commit", main) {
		t.Error("gitIsAncestor does not tell an ancestor from a descendant")
	}

	// git refuses to remove a worktree with uncommitted work, and removes one with none.
	writeFile(t, filepath.Join(g.path, "scratch"), "scratch\n")
	if err := g.r.gitRemoveTree(g.repo, g.path); err == nil || !exists(g.path) {
		t.Errorf("a worktree with uncommitted work was removed, err = %v", err)
	}
	if err := g.r.gitRemoveTree(g.repo, branched); err != nil || exists(branched) {
		t.Errorf("a clean worktree was not removed, err = %v", err)
	}
	if err := g.r.gitPruneTrees(g.repo); err != nil {
		t.Errorf("prune: %v", err)
	}
	if err := g.r.gitPruneTrees(filepath.Join(g.repo, "no-such-clone")); err == nil || !strings.HasPrefix(err.Error(), "git worktree prune failed: ") {
		t.Errorf("the error of a prune in a folder that is no clone = %v", err)
	}

	// The branch goes though its commit is on no other ref: the caller judged that first.
	if err := g.r.gitDeleteBranch(g.repo, "t/review-wi-7"); err != nil {
		t.Errorf("delete the branch: %v", err)
	}
	if err := g.r.gitDeleteBranch(g.repo, "t/review-wi-7"); err == nil {
		t.Error("a branch that is gone was deleted a second time with no error")
	}
	if err := g.r.gitDeleteRef(g.repo, "refs/review-batch/pr7"); err != nil {
		t.Errorf("delete the ref: %v", err)
	}
	if got := git(t, g.repo, "for-each-ref", "--format=%(refname)"); got != "refs/heads/main" {
		t.Errorf("the refs that are left = %q, want main alone", got)
	}
}

func TestNoHookRunsInATreeThatTheSweepLooksAtOrRemoves(t *testing.T) {
	// A review's tree, and a subagent's tree, can hold an untrusted pull request's files, and a repository's
	// hooks can call tracked scripts. `git status` writes the index, which runs the post-index-change hook
	// in the tree, and `git worktree remove` runs a status of its own there.
	g := sweepGitScenario(t)
	log := filepath.Join(filepath.Dir(g.path), "hooks.log")
	hook := filepath.Join(g.repo, ".git", "hooks", "post-index-change")
	writeFile(t, hook, "#!/bin/sh\npwd >> '"+log+"'\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	// stale makes git read the file again at the next status, which then writes the index.
	stale := func(tree string) {
		t.Helper()
		later := time.Now().Add(time.Hour)
		if err := os.Chtimes(filepath.Join(tree, "README.md"), later, later); err != nil {
			t.Fatal(err)
		}
	}
	ran := func() []string {
		t.Helper()
		if !exists(log) {
			return nil
		}
		return strings.Split(strings.TrimSpace(readFile(t, log)), "\n")
	}

	stale(g.path)
	if got := g.r.treeFacts(g.tree, g.repo, cwdList{}); got.Error != "" || got.Dirty {
		t.Fatalf("the facts = %+v", got)
	}
	if lines := ran(); len(lines) != 0 {
		t.Errorf("a hook ran in the tree while its facts were gathered: %q", lines)
	}
	stale(g.path)
	if err := g.r.gitRemoveTree(g.repo, g.path); err != nil || exists(g.path) {
		t.Fatalf("the tree was not removed: %v", err)
	}
	if lines := ran(); len(lines) != 0 {
		t.Errorf("a hook ran in the tree while it was removed: %q", lines)
	}

	// The hook is live: the same two commands with hooks on run it, in the tree.
	for _, plain := range [][]string{{"status", "--porcelain"}, {"worktree", "remove", "."}} {
		tree := filepath.Join(filepath.Dir(g.path), "widget-agent-live")
		git(t, g.repo, "worktree", "add", "-q", "--detach", tree, "main")
		before := len(ran())
		stale(tree)
		git(t, tree, plain...)
		if lines := ran(); len(lines) != before+1 || lines[before] != tree {
			t.Errorf("git %s with hooks on recorded %q, want one run in %s", strings.Join(plain, " "), lines[before:], tree)
		}
		if exists(tree) {
			git(t, g.repo, "worktree", "remove", "--force", tree)
		}
	}
}

package batch

import (
	"reflect"
	"strings"
	"testing"
)

// These are the cases of the batch script's cleanup.test.js, with the same worktree list and the same
// expected values.

var porcelain = strings.Join([]string{
	"worktree /home/me/projects/platform-v2",
	"HEAD 1111111111111111111111111111111111111111",
	"branch refs/heads/main",
	"",
	"worktree /home/me/projects/platform-v2/.claude/worktrees/agent-a3f9c1",
	"HEAD 2222222222222222222222222222222222222222",
	"detached",
	"",
	"worktree /home/me/worktrees/platform-v2-agent-0b7e",
	"HEAD 3333333333333333333333333333333333333333",
	"detached",
	"locked claude agent agent-0b7e (pid 4242)",
	"",
	"worktree /home/me/orca/workspaces/platform-v2/review-wa-1084",
	"HEAD 4444444444444444444444444444444444444444",
	"branch refs/heads/review-wa-1084",
	"",
	"worktree /home/me/orca/workspaces/platform-v2/review-wa-1090",
	"HEAD 5555555555555555555555555555555555555555",
	"detached",
	"",
	"worktree /home/me/projects/platform-v2/.claude/worktrees/agent-feature",
	"HEAD 6666666666666666666666666666666666666666",
	"detached",
	"",
	"worktree /home/me/projects/platform-v2/.claude/worktrees/agent-77aa",
	"HEAD 7777777777777777777777777777777777777777",
	"branch refs/heads/worktree-agent-77aa",
	"",
	"worktree /home/me/projects/platform-v2/.claude/worktrees/agent-88bb",
	"HEAD 8888888888888888888888888888888888888888",
	"detached",
	"prunable gitdir file points to non-existent location",
	"",
}, "\n")

func TestParsePorcelainReadsDetachedBranchLockedAndPrunable(t *testing.T) {
	trees := parsePorcelain(porcelain)
	if len(trees) != 8 {
		t.Fatalf("%d trees, want 8", len(trees))
	}
	// The script's tree has a branch of null, which is no text here.
	want := gitTree{
		Path:     "/home/me/projects/platform-v2/.claude/worktrees/agent-a3f9c1",
		Head:     "2222222222222222222222222222222222222222",
		Detached: true,
	}
	if trees[1] != want {
		t.Errorf("the second tree is %+v, want %+v", trees[1], want)
	}
	if !trees[2].Locked {
		t.Error("the third tree is not locked")
	}
	if !trees[7].Prunable {
		t.Error("the last tree is not prunable")
	}
}

func TestOnlyDetachedAgentHexAndRepoAgentHexTreesAreCandidates(t *testing.T) {
	got := []string{}
	for _, tree := range subagentTrees(parsePorcelain(porcelain), "platform-v2") {
		got = append(got, tree.Path)
	}
	want := []string{
		"/home/me/projects/platform-v2/.claude/worktrees/agent-a3f9c1",
		"/home/me/worktrees/platform-v2-agent-0b7e",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the candidates are %q, want %q", got, want)
	}
}

func TestTheMainWorktreeIsNeverACandidateEvenWhenItIsDetachedAndNamedLikeOne(t *testing.T) {
	trees := parsePorcelain("worktree /x/agent-abc\nHEAD 1\ndetached\n")
	if got := subagentTrees(trees, "x"); len(got) != 0 {
		t.Errorf("the candidates are %+v, want none", got)
	}
}

const hourMs = 3600_000

// cleanTree and the three values after it are the script's tree with nothing to lose and its context: two
// hours after the tree's last change, with an idle time of one hour and no review at work.
var cleanTree = keepFacts{Reachable: true}

const (
	cleanNowMs  = 2 * hourMs
	cleanIdleMs = hourMs
)

func TestACleanReachableUnusedIdleTreeGoes(t *testing.T) {
	if got := keepReason(cleanTree, cleanNowMs, cleanIdleMs, ""); got != "" {
		t.Errorf("keepReason = %q, want none", got)
	}
}

func TestEachGuardKeepsTheTreeAndSaysWhy(t *testing.T) {
	with := func(change func(f *keepFacts)) keepFacts {
		f := cleanTree
		change(&f)
		return f
	}
	keep := func(f keepFacts) string { return keepReason(f, cleanNowMs, cleanIdleMs, "") }

	if got := keep(with(func(f *keepFacts) { f.Error = "git status failed" })); !strings.Contains(got, "could not check it: git status failed") {
		t.Errorf("an error: %q", got)
	}
	if got := keep(with(func(f *keepFacts) { f.Locked = true })); got != "locked" {
		t.Errorf("a lock: %q", got)
	}
	if got := keep(with(func(f *keepFacts) { f.Dirty = true })); got != "uncommitted changes" {
		t.Errorf("changes: %q", got)
	}
	if got := keep(with(func(f *keepFacts) { f.Reachable = false })); !strings.Contains(got, "lose a commit") {
		t.Errorf("a commit on no other ref: %q", got)
	}
	if got := keep(with(func(f *keepFacts) { f.InUse = "991" })); !strings.Contains(got, "pid 991") {
		t.Errorf("a process inside: %q", got)
	}
	if got := keepReason(cleanTree, cleanNowMs, cleanIdleMs, "wa#1084 review"); !strings.Contains(got, "review agent is working") {
		t.Errorf("a review at work: %q", got)
	}
	if got := keep(with(func(f *keepFacts) { f.MtimeMs = cleanNowMs - 20*60000 })); got != "modified 20m ago" {
		t.Errorf("a change 20 minutes ago: %q", got)
	}
}

func TestCwdHolderMatchesTheTreeAndBelowItNotASiblingWithTheSamePrefix(t *testing.T) {
	lsof := strings.Join([]string{"p100", "fcwd", "n/home/me/wt/agent-ab12/src", "p200", "fcwd", "n/home/me/wt/agent-ab123"}, "\n")
	if pid, held := cwdHolder(lsof, "/home/me/wt/agent-ab12"); pid != "100" || !held {
		t.Errorf("agent-ab12: %q, %v", pid, held)
	}
	if pid, held := cwdHolder(lsof, "/home/me/wt/agent-ab1"); pid != "" || held {
		t.Errorf("agent-ab1: %q, %v", pid, held)
	}
	if pid, held := cwdHolder(lsof, "/home/me/wt/agent-ab123"); pid != "200" || !held {
		t.Errorf("agent-ab123: %q, %v", pid, held)
	}
}

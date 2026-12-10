package batch

import (
	"reflect"
	"strings"
	"testing"
)

// These are the cases of the batch script's retire.test.js, with the same names, runs, agents and facts, and
// the same expected values.

// The script's present time and its idle time: ten hours, and one hour.
const (
	retireNowMs  = 10 * hourMs
	retireIdleMs = hourMs
)

func TestPrOfReviewNameReadsThePRNumberOfAReviewWorktreeNameOnly(t *testing.T) {
	for name, want := range map[string]int{"review-wa-795": 795, "review-lw-12": 12} {
		if got, ok := prOfReviewName(name); !ok || got != want {
			t.Errorf("prOfReviewName(%q) = %d, %v, want %d", name, got, ok, want)
		}
	}
	for _, name := range []string{"review-wa-795-old", "feat-review-wa-795", "review-on-push", "agent-a3f9c1"} {
		if got, ok := prOfReviewName(name); ok {
			t.Errorf("prOfReviewName(%q) = %d, want none", name, got)
		}
	}
}

func TestPrOfReviewNameReadsEveryLabelThePlanLookupAccepts(t *testing.T) {
	for name, want := range map[string]int{"review-ui_-7": 7, "review-web.app-12": 12} {
		if got, ok := prOfReviewName(name); !ok || got != want {
			t.Errorf("prOfReviewName(%q) = %d, %v, want %d", name, got, ok, want)
		}
	}
	for _, name := range []string{"review-a/b-7", "review--7", "review-x-7a"} {
		if got, ok := prOfReviewName(name); ok {
			t.Errorf("prOfReviewName(%q) = %d, want none", name, got)
		}
	}
	for _, repo := range []string{"acme/ui_kit", "acme/a.b", "acme/web-app", "acme/.github"} {
		if got, ok := prOfReviewName(worktreeNameFor(repo, 41, nil)); !ok || got != 41 {
			t.Errorf("%s: prOfReviewName(%q) = %d, %v, want 41", repo, worktreeNameFor(repo, 41, nil), got, ok)
		}
	}
}

func TestLoupeStateReadsOnlyThisPRsRunsByRound(t *testing.T) {
	runs := []loupeRun{
		{Ref: "secondshift-labs/loupe#93@1", State: "published"},
		{Ref: "secondshift-labs/loupe#93@2", State: "published"},
		{Ref: "secondshift-labs/loupe#94@1", State: "ready"},
		{Ref: "secondshift-labs/loupe:local#93", State: "returned"},
		{Ref: "secondshift-labs/loupe#930@1", State: "ready"},
		{Ref: "other/loupe#93@1", State: "ready"},
	}
	withDraft := append(append([]loupeRun{}, runs...), loupeRun{Ref: "secondshift-labs/loupe#93@3", State: "captured"})
	for _, c := range []struct {
		runs   []loupeRun
		repo   string
		number int
		want   string
	}{
		{runs, "secondshift-labs/loupe", 93, "published"},
		{runs, "SecondShift-Labs/Loupe", 93, "published"},
		{runs, "secondshift-labs/loupe", 94, "unpublished"},
		{runs, "secondshift-labs/loupe", 95, "none"},
		{withDraft, "secondshift-labs/loupe", 93, "unpublished"},
		{nil, "secondshift-labs/loupe", 93, "none"},
	} {
		if got := loupeState(c.runs, c.repo, c.number); got != c.want {
			t.Errorf("loupeState(%s#%d) = %q, want %q", c.repo, c.number, got, c.want)
		}
	}
}

// restedAgent is the script's agent that came to rest two hours ago, with what a case changes laid over it.
func restedAgent(change func(a *orcaAgent)) orcaAgent {
	a := orcaAgent{State: str("done"), StateStartedAt: num(retireNowMs - 2*hourMs)}
	if change != nil {
		change(&a)
	}
	return a
}

func inState(state string) func(a *orcaAgent) {
	return func(a *orcaAgent) { a.State = str(state) }
}

func TestAPublishedReviewsAgentAtRestForAnHourHasItsTabClosed(t *testing.T) {
	for _, agent := range []orcaAgent{restedAgent(nil), restedAgent(inState("idle"))} {
		if got := tabKeepReason(agent, "published", retireNowMs, retireIdleMs); got != "" {
			t.Errorf("%s: tabKeepReason = %q, want none", *agent.State, got)
		}
	}
}

func TestEachTabGuardKeepsTheTabAndSaysWhy(t *testing.T) {
	keep := func(change func(a *orcaAgent), loupe string) string {
		return tabKeepReason(restedAgent(change), loupe, retireNowMs, retireIdleMs)
	}
	for _, c := range []struct {
		change func(a *orcaAgent)
		loupe  string
		want   string
	}{
		{inState("working"), "published", "the agent is working"},
		{inState("waiting"), "published", "the agent is waiting on you"},
		{inState("blocked"), "published", "the agent is blocked on a prompt"},
		{func(a *orcaAgent) { a.Interrupted = true }, "published", "the turn was interrupted"},
		{inState("monitoring"), "published", "the agent is in an unknown state 'monitoring'"},
		{func(a *orcaAgent) { a.StateStartedAt = num(retireNowMs - 12*60000) }, "published", "at rest for 12m"},
		{func(a *orcaAgent) { a.StateStartedAt = nil }, "published", "Orca gives no time the agent came to rest"},
		{nil, "unpublished", "an unpublished loupe round"},
		{nil, "none", "no loupe round for this PR"},
	} {
		if got := keep(c.change, c.loupe); got != c.want {
			t.Errorf("tabKeepReason = %q, want %q", got, c.want)
		}
	}
}

// retireTree is the script's review worktree with nothing to lose: last changed two hours ago.
var retireTree = keepFacts{Reachable: true, MtimeMs: retireNowMs - 2*hourMs}

// retiring is the script's merged pull request with a published review, one rested agent and a clean tree,
// with what a case changes laid over it.
func retiring(change func(c *retireCheck)) retireCheck {
	c := retireCheck{
		PRState: "MERGED", Loupe: "published", Agents: []orcaAgent{restedAgent(nil)}, Facts: retireTree,
		NowMs: retireNowMs, MinIdleMs: retireIdleMs,
	}
	if change != nil {
		change(&c)
	}
	return c
}

func TestAMergedOrClosedPRsCleanQuietReviewIsRetired(t *testing.T) {
	for _, state := range []string{"MERGED", "CLOSED"} {
		if got := retireKeepReason(retiring(func(c *retireCheck) { c.PRState = state })); got != "" {
			t.Errorf("%s: retireKeepReason = %q, want none", state, got)
		}
	}
	if got := retireKeepReason(retiring(func(c *retireCheck) { c.Loupe, c.Agents = "none", []orcaAgent{} })); got != "" {
		t.Errorf("no round and no agent: retireKeepReason = %q, want none", got)
	}
}

func TestEachRetireGuardKeepsTheReviewAndSaysWhy(t *testing.T) {
	agents := func(list ...orcaAgent) func(c *retireCheck) {
		return func(c *retireCheck) { c.Agents = list }
	}
	facts := func(change func(f *keepFacts)) func(c *retireCheck) {
		return func(c *retireCheck) { change(&c.Facts) }
	}
	for _, c := range []struct {
		change func(c *retireCheck)
		want   string
	}{
		{func(c *retireCheck) { c.PRState = "OPEN" }, "the PR is open"},
		// The script's case has no state at all.
		{func(c *retireCheck) { c.PRState = "" }, "the PR is in an unknown state"},
		{func(c *retireCheck) { c.Loupe = "unpublished" }, "an unpublished loupe round"},
		{agents(restedAgent(nil), restedAgent(inState("working"))), "an agent in it is working"},
		{agents(restedAgent(inState("waiting"))), "an agent in it is waiting"},
		{agents(restedAgent(func(a *orcaAgent) { a.Interrupted = true })), "an agent in it was interrupted"},
		{agents(restedAgent(inState("monitoring"))), "an agent in it is monitoring"},
		{facts(func(f *keepFacts) { f.Dirty = true }), "uncommitted changes"},
		{facts(func(f *keepFacts) { f.MtimeMs = retireNowMs - 5*60000 }), "modified 5m ago"},
	} {
		if got := retireKeepReason(retiring(c.change)); got != c.want {
			t.Errorf("retireKeepReason = %q, want %q", got, c.want)
		}
	}
	if got := retireKeepReason(retiring(facts(func(f *keepFacts) { f.InUse = "42" }))); !strings.Contains(got, "pid 42") {
		t.Errorf("a process inside: %q", got)
	}
	if got := retireKeepReason(retiring(facts(func(f *keepFacts) { *f = keepFacts{Error: "git status failed"} }))); !strings.Contains(got, "could not check it") {
		t.Errorf("facts that could not be gathered: %q", got)
	}
}

func TestAReviewBranchGoesOnlyWhenItsCommitsAreKeptElsewhere(t *testing.T) {
	if got := branchKeepReason(true, false); got != "" {
		t.Errorf("on the pull request's ref: %q", got)
	}
	if got := branchKeepReason(false, true); got != "" {
		t.Errorf("on another ref: %q", got)
	}
	if got := branchKeepReason(false, false); !strings.Contains(got, "commits found on no other ref") {
		t.Errorf("on no ref: %q", got)
	}
}

func TestLoupeReviewsInMapsEachHandoffPaneToItsRound(t *testing.T) {
	const root = "/home/me/.local/share/loupe"
	listing := strings.Join([]string{
		"  10     1 -zsh PATH=/usr/bin ORCA_TERMINAL_HANDLE=term-a",
		"  11    10 /opt/bin/loupe review acme/widget#7@2 PATH=/usr/bin LOUPE_HOME=" + root + " ORCA_TERMINAL_HANDLE=term-a",
		"  20     1 -zsh ORCA_TERMINAL_HANDLE=term-b",
		"  21    20 /Users/me/My Tools/loupe review acme/widget#8@1 LOUPE_HOME=" + root + " ORCA_TERMINAL_HANDLE=term-b",
		// Started by hand: no LOUPE_HOME, one that the shell exported as well, or one that the shell exported
		// after it started, which ps does not show, with loupe typed by name.
		"  30     1 -zsh ORCA_TERMINAL_HANDLE=term-c",
		"  31    30 /opt/bin/loupe review acme/widget#9@1 ORCA_TERMINAL_HANDLE=term-c",
		"  40     1 -zsh LOUPE_HOME=" + root + " ORCA_TERMINAL_HANDLE=term-d",
		"  41    40 /opt/bin/loupe review acme/widget#9@1 LOUPE_HOME=" + root + " ORCA_TERMINAL_HANDLE=term-d",
		"  45     1 -zsh ORCA_TERMINAL_HANDLE=term-j",
		"  46    45 loupe review acme/widget#9@1 LOUPE_HOME=" + root + " ORCA_TERMINAL_HANDLE=term-j",
		// Another store, one whose name only starts with the root, a local run, a flag in place of the run,
		// another verb, another program, and no handle.
		"  51    10 /opt/bin/loupe review acme/widget#7@2 LOUPE_HOME=/tmp/other ORCA_TERMINAL_HANDLE=term-e",
		"  57    10 /opt/bin/loupe review acme/widget#7@2 LOUPE_HOME=" + root + " archive ORCA_TERMINAL_HANDLE=term-k",
		"  52    10 /opt/bin/loupe review local#3 LOUPE_HOME=" + root + " ORCA_TERMINAL_HANDLE=term-f",
		"  53    10 /opt/bin/loupe review --help LOUPE_HOME=" + root + " ORCA_TERMINAL_HANDLE=term-g",
		"  54    10 /opt/bin/loupe wait acme/widget#7@2 LOUPE_HOME=" + root + " ORCA_TERMINAL_HANDLE=term-h",
		"  55    10 /bin/notloupe review acme/widget#7@2 LOUPE_HOME=" + root + " ORCA_TERMINAL_HANDLE=term-i",
		"  56    10 /opt/bin/loupe review acme/widget#7@2 LOUPE_HOME=" + root,
		"",
	}, "\n")
	want := map[string]string{"term-a": "acme/widget#7@2", "term-b": "acme/widget#8@1"}
	if got := loupeReviewsIn(listing, root); !reflect.DeepEqual(got, want) {
		t.Errorf("loupeReviewsIn = %v, want %v", got, want)
	}
}

func TestRoundKeepReasonClosesOnlyAPublishedRound(t *testing.T) {
	runs := []loupeRun{{Ref: "acme/widget#7@1", State: "published"}, {Ref: "acme/widget#7@2", State: "ready"}}
	for round, want := range map[string]string{
		"acme/widget#7@1": "",
		"ACME/Widget#7@1": "",
		"acme/widget#7@2": "its loupe round is ready",
		"acme/widget#7@3": "loupe lists no such round",
	} {
		if got := roundKeepReason(runs, round); got != want {
			t.Errorf("roundKeepReason(%s) = %q, want %q", round, got, want)
		}
	}
}

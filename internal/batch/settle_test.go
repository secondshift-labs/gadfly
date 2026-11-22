package batch

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// These are the cases of the batch script's settle.test.js, with the same polls, runs and captured screens,
// and the same expected values.

func freshState() *paneState { return &paneState{Ref: "o/r#7"} }

func readOf(status string) *paneRead { return &paneRead{AgentStatus: status} }

const startGraceMs = 180_000

func TestAPaneSeenWorkingSettlesWhenItStops(t *testing.T) {
	s := freshState()
	if got := paneOutcome(s, "p1", readOf("working"), 1000, startGraceMs); got != nil {
		t.Errorf("at work: %+v", got)
	}
	if got := paneOutcome(s, "p1", readOf("idle"), 2000, startGraceMs); !reflect.DeepEqual(got, &paneResult{Stopped: "idle"}) {
		t.Errorf("at rest: %+v", got)
	}
}

func TestIdleBeforeTheAgentEverWorkedIsAPendingLaunchThenAFailedOne(t *testing.T) {
	s := freshState()
	if got := paneOutcome(s, "p1", readOf("unknown"), 1000, startGraceMs); got != nil {
		t.Errorf("inside the grace: %+v", got)
	}
	out := paneOutcome(s, "p1", readOf("idle"), startGraceMs+1000, startGraceMs)
	if out == nil || !out.Failed || !strings.Contains(out.Line, "never started (still 'idle' after 181s in p1)") {
		t.Errorf("past the grace: %+v", out)
	}
}

// Blocked is a flag, and is not read out of the line's text: the wait reads the pane's scrollback for this
// outcome only, and a match on the message would tie that to its wording.
func TestBlockedFailsAtOnce(t *testing.T) {
	out := paneOutcome(freshState(), "p1", readOf("blocked"), 1000, startGraceMs)
	if want := (&paneResult{Failed: true, Blocked: true, Line: "o/r#7: blocked — needs a human in p1"}); !reflect.DeepEqual(out, want) {
		t.Errorf("paneOutcome = %+v, want %+v", out, want)
	}
}

func TestAPaneIsGoneOnlyAfterRepeatedMisses(t *testing.T) {
	s := freshState()
	for i := 1; i < missesBeforeGone; i++ {
		if got := paneOutcome(s, "p1", nil, 1000, startGraceMs); got != nil {
			t.Errorf("miss %d: %+v", i, got)
		}
	}
	if got := paneOutcome(s, "p1", nil, 1000, startGraceMs); !reflect.DeepEqual(got, &paneResult{Failed: true, Line: "o/r#7: pane p1 is gone"}) {
		t.Errorf("the last miss: %+v", got)
	}
}

func TestAPaneThatAnswersAgainResetsItsMisses(t *testing.T) {
	s := freshState()
	paneOutcome(s, "p1", nil, 1000, startGraceMs)
	paneOutcome(s, "p1", readOf("working"), 1000, startGraceMs)
	if s.Misses != 0 {
		t.Errorf("%d misses, want 0", s.Misses)
	}
}

func TestAnInterruptedAgentFailsRatherThanSettlingAsStopped(t *testing.T) {
	s := freshState()
	paneOutcome(s, "p1", readOf("working"), 1000, startGraceMs)
	out := paneOutcome(s, "p1", readOf("interrupted"), 2000, startGraceMs)
	if out == nil || !out.Failed || out.Stopped != "" || !strings.HasPrefix(out.Line, "o/r#7: interrupted") {
		t.Errorf("paneOutcome = %+v", out)
	}
}

func TestAnAgentRowThatVanishesAfterWorkingIsLostAfterRepeatedMisses(t *testing.T) {
	s := freshState()
	paneOutcome(s, "p1", readOf("working"), 1000, startGraceMs)
	for i := 1; i < missesBeforeGone; i++ {
		if got := paneOutcome(s, "p1", readOf("unknown"), 1000, startGraceMs); got != nil {
			t.Errorf("miss %d: %+v", i, got)
		}
	}
	out := paneOutcome(s, "p1", readOf("unknown"), 1000, startGraceMs)
	if out == nil || !out.Failed || !strings.HasPrefix(out.Line, "o/r#7: lost") {
		t.Errorf("the last miss: %+v", out)
	}
}

// The launch of the loupe cases, and the head that their plan saw.
const (
	launchedAt   = "2026-09-14T12:00:00Z"
	plannedHead  = "abc123"
	sinceLaunch  = "2026-09-14T12:03:00Z"
	beforeLaunch = "2026-09-13T12:00:00Z"
)

// finishedAt is the facts of a finished round at a head, with what a case changes laid over them.
func finishedAt(head string, change func(f *loupeFacts)) *loupeFacts {
	f := &loupeFacts{HeadSHA: head, Summary: "S", Awaiting: []string{}}
	if change != nil {
		change(f)
	}
	return f
}

func noSummary(f *loupeFacts)   { f.Summary = "" }
func oneAwaiting(f *loupeFacts) { f.Awaiting = []string{"n-1"} }

// evidenceFor is loupeEvidence for the pull request o/r#7 of the cases.
func evidenceFor(t *testing.T, runs []loupeRun, facts map[string]*loupeFacts, answerRef string) *evidence {
	t.Helper()
	return loupeEvidence(runs, facts, "o/r#7", plannedHead, msOf(t, launchedAt), answerRef)
}

func TestAFinishedRoundCapturedSinceLaunchIsDone(t *testing.T) {
	runs := []loupeRun{{Ref: "o/r#7@1", Round: 1, State: "ready", CapturedAt: sinceLaunch}}
	got := evidenceFor(t, runs, map[string]*loupeFacts{"o/r#7@1": finishedAt("moved", nil)}, "")
	if !reflect.DeepEqual(got, &evidence{Ref: "o/r#7@1", Done: true}) {
		t.Errorf("loupeEvidence = %+v", got)
	}
}

func TestARoundCapturedSinceLaunchWithNoSummaryIsNotDone(t *testing.T) {
	runs := []loupeRun{{Ref: "o/r#7@1", Round: 1, State: "captured", CapturedAt: sinceLaunch}}
	got := evidenceFor(t, runs, map[string]*loupeFacts{"o/r#7@1": finishedAt(plannedHead, noSummary)}, "")
	if !reflect.DeepEqual(got, &evidence{Ref: "o/r#7@1", Done: false}) {
		t.Errorf("loupeEvidence = %+v", got)
	}
}

func TestNoRoundForThePRIsNoLoupeRun(t *testing.T) {
	runs := []loupeRun{
		{Ref: "o/r#8@1", Round: 1, State: "ready", CapturedAt: sinceLaunch},
		{Ref: "o/r#7@1", Round: 1, State: "ready", CapturedAt: beforeLaunch},
	}
	facts := map[string]*loupeFacts{"o/r#8@1": finishedAt(plannedHead, nil), "o/r#7@1": finishedAt("old", nil)}
	// An older round at another head is not this agent's.
	if got := evidenceFor(t, runs, facts, ""); got != nil {
		t.Errorf("an older round at another head: %+v", got)
	}
	if got := evidenceFor(t, []loupeRun{}, map[string]*loupeFacts{}, ""); got != nil {
		t.Errorf("no runs: %+v", got)
	}
}

func TestAPublishedRoundAtTheHeadIsDoneTheAgentSkippedAReviewedHead(t *testing.T) {
	runs := []loupeRun{{Ref: "o/r#7@1", Round: 1, State: "published", CapturedAt: beforeLaunch}}
	got := evidenceFor(t, runs, map[string]*loupeFacts{"o/r#7@1": finishedAt(plannedHead, nil)}, "")
	if !reflect.DeepEqual(got, &evidence{Ref: "o/r#7@1", Done: true}) {
		t.Errorf("loupeEvidence = %+v", got)
	}
}

func TestANewerRoundCapturedSinceLaunchDecidesOverAPublishedRoundAtThePlannedHead(t *testing.T) {
	runs := []loupeRun{
		{Ref: "o/r#7@1", Round: 1, State: "published", CapturedAt: beforeLaunch},
		{Ref: "o/r#7@2", Round: 2, State: "captured", CapturedAt: sinceLaunch},
	}
	facts := map[string]*loupeFacts{"o/r#7@1": finishedAt(plannedHead, nil), "o/r#7@2": finishedAt("moved", noSummary)}
	if got := evidenceFor(t, runs, facts, ""); !reflect.DeepEqual(got, &evidence{Ref: "o/r#7@2", Done: false}) {
		t.Errorf("loupeEvidence = %+v", got)
	}
}

func TestADraftAtTheHeadFromBeforeLaunchIsDoneOnlyOnceTheAgentFinishedIt(t *testing.T) {
	runs := []loupeRun{{Ref: "o/r#7@2", Round: 2, State: "ready", CapturedAt: beforeLaunch}}
	for _, c := range []struct {
		why    string
		change func(f *loupeFacts)
		done   bool
	}{
		{"resumed and finished", nil, true},
		{"still no summary", noSummary, false},
		{"a note still unanswered", oneAwaiting, false},
	} {
		got := evidenceFor(t, runs, map[string]*loupeFacts{"o/r#7@2": finishedAt(plannedHead, c.change)}, "")
		if !reflect.DeepEqual(got, &evidence{Ref: "o/r#7@2", Done: c.done}) {
			t.Errorf("%s: %+v", c.why, got)
		}
	}
}

func TestAnOlderHeadRoundThePlanMarkedForAnsweringIsDoneOnceItsNotesAreAnswered(t *testing.T) {
	runs := []loupeRun{{Ref: "o/r#7@2", Round: 2, State: "ready", CapturedAt: beforeLaunch}}
	at := func(change func(f *loupeFacts), answerRef string) *evidence {
		return evidenceFor(t, runs, map[string]*loupeFacts{"o/r#7@2": finishedAt("old", change)}, answerRef)
	}
	if got := at(nil, "o/r#7@2"); !reflect.DeepEqual(got, &evidence{Ref: "o/r#7@2", Done: true}) {
		t.Errorf("answered: %+v", got)
	}
	if got := at(oneAwaiting, "o/r#7@2"); !reflect.DeepEqual(got, &evidence{Ref: "o/r#7@2", Done: false}) {
		t.Errorf("a note still unanswered: %+v", got)
	}
	if got := at(nil, ""); got != nil {
		t.Errorf("not marked by the plan: %+v", got)
	}
}

func TestARoundCapturedSinceLaunchDecidesOverTheRoundMarkedForAnswering(t *testing.T) {
	runs := []loupeRun{
		{Ref: "o/r#7@2", Round: 2, State: "ready", CapturedAt: beforeLaunch},
		{Ref: "o/r#7@3", Round: 3, State: "captured", CapturedAt: sinceLaunch},
	}
	facts := map[string]*loupeFacts{"o/r#7@2": finishedAt("old", nil), "o/r#7@3": finishedAt(plannedHead, noSummary)}
	if got := evidenceFor(t, runs, facts, "o/r#7@2"); !reflect.DeepEqual(got, &evidence{Ref: "o/r#7@3", Done: false}) {
		t.Errorf("loupeEvidence = %+v", got)
	}
}

// boxLine is one line of a box that Claude draws: the text between the two sides, padded to the box's width.
func boxLine(text string, width int) string {
	return "│" + text + strings.Repeat(" ", width-utf8.RuneCountInString(text)) + "│"
}

// bashPrompt has the form of a permission prompt for a command: the line that asks whether to proceed, a
// header that names Bash, and the list of three options with the cursor's glyph on the chosen one.
var bashPrompt = strings.Join([]string{
	"  I need the diff before I can review this.",
	"",
	"╭" + strings.Repeat("─", 68) + "╮",
	boxLine(" Bash command", 68),
	boxLine("", 68),
	// The script's line of the command is two characters wider than its box, and so is this one.
	boxLine("   gh pr diff 865 --repo acme/platform-v2", 70),
	boxLine("   Show the PR diff", 68),
	boxLine("", 68),
	boxLine(" Do you want to proceed?", 68),
	boxLine(" ❯ 1. Yes", 68),
	boxLine("   2. Yes, and don't ask again for gh commands in this project", 68),
	boxLine("   3. No, and tell Claude what to do differently (esc)", 68),
	"╰" + strings.Repeat("─", 68) + "╯",
}, "\n")

// "Do you want to proceed?" is on every prompt alike, so it is the one line that cannot tell four stalled
// tabs apart.
func TestAPermissionPromptNamesTheCommandNotTheBoilerplate(t *testing.T) {
	if got, want := promptAsk(bashPrompt), "Bash command · gh pr diff 865 --repo acme/platform-v2 · Show the PR diff"; got != want {
		t.Errorf("promptAsk = %q, want %q", got, want)
	}
}

// Claude pads the inside of the box with blank lines. To take a blank for the boundary cuts the box at "Do
// you want to proceed?", which leaves only lines that the filter of noise drops, so that the whole capture
// reports nothing.
func TestTheBoxPaddingIsNotMistakenForTheEdgeOfThePrompt(t *testing.T) {
	if got := promptAsk(bashPrompt); !strings.Contains(got, "gh pr diff 865") {
		t.Errorf("promptAsk = %q", got)
	}
	// The same box with its blank padding lines removed MUST read the same. If it does not, the blanks are
	// taken for the edge.
	var dense []string
	for _, line := range strings.Split(bashPrompt, "\n") {
		inked := strings.Map(func(r rune) rune {
			if r == '│' || jscompat.IsSpace(r) {
				return -1
			}
			return r
		}, line)
		if inked != "" {
			dense = append(dense, line)
		}
	}
	if got, want := promptAsk(strings.Join(dense, "\n")), promptAsk(bashPrompt); got != want {
		t.Errorf("with no padding: %q, want %q", got, want)
	}
}

// A footer of hints below the border of a box: the walk up stops at the border, every line is dropped as
// noise, and "Enter to select · Esc to cancel" after the blocked line would say less than nothing does.
func TestABlockOfPureBoilerplateReportsNothingRatherThanANonAnswer(t *testing.T) {
	footerOnly := strings.Join([]string{
		"╭" + strings.Repeat("─", 30) + "╮",
		"│ Where should the fix land?   │",
		"╰" + strings.Repeat("─", 30) + "╯",
		"Enter to select · Esc to cancel",
	}, "\n")
	if got := promptAsk(footerOnly); got != "" {
		t.Errorf("a footer alone: %q", got)
	}
	if got := promptAsk(strings.Repeat("─", 9) + "\nDo you want to proceed?"); got != "" {
		t.Errorf("the fixed line alone: %q", got)
	}
}

func TestAQuestionFormReportsItsQuestionNotItsKeystrokeHints(t *testing.T) {
	form := strings.Join([]string{
		strings.Repeat("─", 65),
		"Where should the fix land?",
		"❯ 1. Batch/loupe seam only (Recommended)",
		"  2. Both sides",
		"Enter to select · Esc to cancel · ↑↓ to navigate",
	}, "\n")
	if got := promptAsk(form); got != "Where should the fix land?" {
		t.Errorf("promptAsk = %q", got)
	}
}

// A pane holds every prompt that it was ever asked. To name the first one sends a person to a question that
// was answered an hour ago.
func TestOnlyTheLastPromptInTheScrollbackIsReported(t *testing.T) {
	box := func(command string) []string {
		return []string{
			"╭" + strings.Repeat("─", 23) + "╮",
			boxLine(" Bash command", 23),
			boxLine("   "+command, 23),
			"│ Do you want to proceed?│",
			"╰" + strings.Repeat("─", 23) + "╯",
		}
	}
	two := strings.Join(append(box("git fetch origin"), box("gh pr diff 865")...), "\n")
	if got := promptAsk(two); got != "Bash command · gh pr diff 865" {
		t.Errorf("promptAsk = %q", got)
	}
}

// A caller keeps its own line for the blocked pane when this gives nothing: to know that a pane is blocked
// MUST NOT depend on this reading. The script's cases of null and of undefined are both no text here.
func TestACaptureWithNoPromptInItYieldsNothingToAppend(t *testing.T) {
	for _, captured := range []string{"", "✻ Baked for 39s · done 2:27 PM\n❯\n  ⏵⏵ auto mode on"} {
		if got := promptAsk(captured); got != "" {
			t.Errorf("promptAsk(%q) = %q", captured, got)
		}
	}
}

func TestALongPromptIsElidedRatherThanPrintedWhole(t *testing.T) {
	long := strings.Join([]string{"╭──╮", "│ Bash command │", "│   " + strings.Repeat("x", 400) + " │", "│ Do you want to proceed? │", "╰──╯"}, "\n")
	got := promptAsk(long)
	if jscompat.Len16(got) > 120 || !strings.HasSuffix(got, "…") {
		t.Errorf("promptAsk = %q, of length %d", got, jscompat.Len16(got))
	}
}

// psWith is the list of `orca worktree ps` with one worktree and its agents.
func psWith(agents ...orcaAgent) []orcaWorktree {
	return []orcaWorktree{{WorktreeID: "r::/w", Agents: agents}}
}

func agentAt(state string) orcaAgent { return orcaAgent{PaneKey: "t:l", State: str(state)} }

func TestOrcaAgentStatesFoldOntoThePaneOutcomeReads(t *testing.T) {
	// Orca marks an Esc or a crash as `done` with a flag, and not as a state of its own.
	stopped := agentAt("done")
	stopped.Interrupted = true
	for _, c := range []struct {
		why  string
		ps   []orcaWorktree
		want string
	}{
		{"working", psWith(agentAt("working")), "working"},
		{"waiting", psWith(agentAt("waiting")), "blocked"},
		{"done", psWith(agentAt("done")), "idle"},
		{"done and interrupted", psWith(stopped), "interrupted"},
		{"interrupted", psWith(agentAt("interrupted")), "interrupted"},
		// No agent's row yet is a Claude that still boots, which only the grace can fail.
		{"no agent", psWith(), "unknown"},
	} {
		if got := orcaPane(c.ps, "r::/w", "t:l"); !reflect.DeepEqual(got, readOf(c.want)) {
			t.Errorf("%s: %+v, want %s", c.why, got, c.want)
		}
	}
	// A worktree that is gone from the list, and a call that failed, are each a miss.
	if got := orcaPane(psWith(agentAt("working")), "r::/other", "t:l"); got != nil {
		t.Errorf("another worktree: %+v", got)
	}
	if got := orcaPane(nil, "r::/w", "t:l"); got != nil {
		t.Errorf("no list: %+v", got)
	}
}

func TestAWorkingPaneParkedOnABackgroundWatchReadsAsMonitoring(t *testing.T) {
	in := func(mode string) []orcaWorktree {
		agent := agentAt("working")
		agent.WorkingMode = mode
		return psWith(agent)
	}
	if got := orcaPane(in("monitoring"), "r::/w", "t:l"); !reflect.DeepEqual(got, readOf("monitoring")) {
		t.Errorf("a background watch: %+v", got)
	}
	if got := orcaPane(in("thinking"), "r::/w", "t:l"); !reflect.DeepEqual(got, readOf("working")) {
		t.Errorf("a turn at work: %+v", got)
	}
}

func TestAMonitoringPaneIsNeitherFailedNorStoppedAndCountsAsHavingWorked(t *testing.T) {
	s := freshState()
	if got := paneOutcome(s, "p1", readOf("monitoring"), 1000, 60000); !reflect.DeepEqual(got, &paneResult{Monitoring: true}) {
		t.Errorf("paneOutcome = %+v", got)
	}
	if !s.EverWorked {
		t.Error("the pane does not count as having worked")
	}
}

// shellPrompt is the line of a shell's prompt in a review worktree, which starts with a glyph of a folder
// from outside the first plane of Unicode.
func shellPrompt(worktree string) string {
	return " " + string(rune(0xf024b)) + " …/" + worktree + "   " + worktree + " $"
}

func TestPickupOutcomeAnAgentRowPastBootingIsAStartedAgent(t *testing.T) {
	for _, status := range []string{"working", "monitoring", "blocked", "interrupted"} {
		if got := pickupOutcome(status, []string{}); !reflect.DeepEqual(got, &pickup{Started: true}) {
			t.Errorf("%s: %+v", status, got)
		}
	}
	if got := pickupOutcome("unknown", []string{shellPrompt("review-wa-1087"), "mise all tools are installed"}); got != nil {
		t.Errorf("a setup that still runs: %+v", got)
	}
	if got := pickupOutcome("idle", []string{}); got != nil {
		t.Errorf("an idle pane with no lines: %+v", got)
	}
}

func TestPickupOutcomeAFailedSetupReportsTheLastLineItPrinted(t *testing.T) {
	tail := []string{
		shellPrompt("review-ot-1087"),
		"Installing dependencies…",
		"npm ERR! code ERESOLVE",
		"npm ERR! ERESOLVE could not resolve",
		"",
		"review-batch: setup failed (exit 1)",
		shellPrompt("review-ot-1087"),
	}
	if got := pickupOutcome("unknown", tail); !reflect.DeepEqual(got, &pickup{SetupFailed: "npm ERR! ERESOLVE could not resolve"}) {
		t.Errorf("a setup that failed: %+v", got)
	}
	if got := pickupOutcome("unknown", []string{"review-batch: setup failed (exit 2)"}); !reflect.DeepEqual(got, &pickup{SetupFailed: "(the setup printed nothing)"}) {
		t.Errorf("a setup that printed nothing: %+v", got)
	}
}

func TestPickupOutcomeTheEchoedCommandLineIsNotASetupFailure(t *testing.T) {
	echoed := `{ env A=1 bash /tmp/s.sh || { echo "review-batch: setup failed (exit $?)"; false; }; } && claude "$(cat p.md)"`
	if got := pickupOutcome("unknown", []string{echoed}); got != nil {
		t.Errorf("pickupOutcome = %+v", got)
	}
}

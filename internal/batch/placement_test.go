package batch

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// These are the cases of the batch script's placement.test.js, with the same worktrees, runs and reviews,
// and the same expected values.

// pathOf is the path of a worktree that was found, or no text for none.
func pathOf(w *orcaWorktree) string {
	if w == nil {
		return ""
	}
	return w.Path
}

func TestTheTabLabelCarriesTheRepoSoTwoReposNumber37StayApartOnTheBoard(t *testing.T) {
	if got := tabLabelFor("acme/ui-kit", 268, nil); got != "uk#268" {
		t.Errorf("tabLabelFor = %q", got)
	}
	// The script's second number is a text. A number is a whole number here.
	if got := tabLabelFor("acme/web-app", 795, nil); got != "wa#795" {
		t.Errorf("tabLabelFor = %q", got)
	}
}

func TestTheRepoAbbreviationIsTheSegmentInitialsAndDoesNotDependOnTheBatch(t *testing.T) {
	for repo, want := range map[string]string{
		"acme/mobile-client":           "mc",
		"acme/media-batch-asset-cache": "mbac",
		// A name of one part has no initials to take, so it keeps a stem that does not move.
		"acme/loupe": "lou",
		// A clone with a dot agrees with what the worktree's path drops.
		"/home/e/.dotfiles": "dot",
	} {
		if got := repoAbbrev(repo, nil); got != want {
			t.Errorf("repoAbbrev(%q) = %q, want %q", repo, got, want)
		}
	}
}

func TestARepoInTheOverlaysLabelTableTakesThatLabelAndTheRestKeepTheirInitials(t *testing.T) {
	overrides := map[string]string{"widget-api": "wap"}
	for repo, want := range map[string]string{
		"acme/widget-api": "wap",
		// The URL of an origin can be in mixed case.
		"acme/Widget-API": "wap",
		"acme/web-app":    "wa",
	} {
		if got := repoAbbrev(repo, overrides); got != want {
			t.Errorf("repoAbbrev(%q) = %q, want %q", repo, got, want)
		}
	}
	if got := tabLabelFor("acme/widget-api", 38, overrides); got != "wap#38" {
		t.Errorf("tabLabelFor = %q", got)
	}
	if got := worktreeNameFor("acme/widget-api", 38, overrides); got != "review-wap-38" {
		t.Errorf("worktreeNameFor = %q", got)
	}
}

func TestAPRFindsTheReviewWorktreeAnEarlierLabelLeftWhateverThatLabelWas(t *testing.T) {
	wts := []orcaWorktree{
		{RepoID: "r1", Path: "/o/ws/widget-api/review-wa-38"},
		{RepoID: "r1", Path: "/o/ws/widget-api/review-wapi-39"},
		{RepoID: "r2", Path: "/o/ws/web-app/review-wa-38"},
		{RepoID: "r1", Path: "/o/ws/widget-api/review-wa-380"},
	}
	for _, c := range []struct {
		why, repoID string
		number      int
		name, want  string
	}{
		{"initials before an override", "r1", 38, "review-wap-38", "/o/ws/widget-api/review-wa-38"},
		{"an override that changed", "r1", 39, "review-wap-39", "/o/ws/widget-api/review-wapi-39"},
		{"another PR number is not a match", "r1", 3, "review-wap-3", ""},
		{"another repo is not a match", "r3", 38, "review-wap-38", ""},
	} {
		if got := pathOf(findReviewWorktree(wts, c.repoID, c.number, c.name)); got != c.want {
			t.Errorf("%s: %q, want %q", c.why, got, c.want)
		}
	}
}

func TestTheWorktreeUnderTheCurrentNameWinsOverOneAnEarlierLabelLeft(t *testing.T) {
	wts := []orcaWorktree{
		{RepoID: "r1", Path: "/o/ws/widget-api/review-wa-38"},
		{RepoID: "r1", Path: "/o/ws/widget-api/review-wap-38"},
	}
	if got := pathOf(findReviewWorktree(wts, "r1", 38, "review-wap-38")); got != "/o/ws/widget-api/review-wap-38" {
		t.Errorf("findReviewWorktree = %q", got)
	}
}

func TestALiveAgentUnderAnEarlierLabelWinsOverAnIdleWorktreeUnderTheCurrentName(t *testing.T) {
	wts := []orcaWorktree{
		{RepoID: "r1", Path: "/o/ws/widget-api/review-wap-38", LiveTerminalCount: 0},
		{RepoID: "r1", Path: "/o/ws/widget-api/review-wa-38", LiveTerminalCount: 1, Agents: []orcaAgent{{PaneKey: "p1", State: str("busy")}}},
	}
	if got := pathOf(findReviewWorktree(wts, "r1", 38, "review-wap-38")); got != "/o/ws/widget-api/review-wa-38" {
		t.Errorf("findReviewWorktree = %q", got)
	}
}

func TestADefaultLabelWithAnUnderscoreOrAPeriodStillFindsItsWorktree(t *testing.T) {
	wts := []orcaWorktree{
		{RepoID: "r1", Path: "/o/ws/ui_components/review-ui_-7"},
		{RepoID: "r2", Path: "/o/ws/foo.js/review-foo.-8"},
	}
	if got := pathOf(findReviewWorktree(wts, "r1", 7, worktreeNameFor("acme/ui_components", 7, nil))); got != "/o/ws/ui_components/review-ui_-7" {
		t.Errorf("under its own label: %q", got)
	}
	if got := pathOf(findReviewWorktree(wts, "r2", 8, "review-fo-8")); got != "/o/ws/foo.js/review-foo.-8" {
		t.Errorf("under an earlier label: %q", got)
	}
}

func TestALiveAgentWinsOverAWorktreeWhoseOnlyLiveTerminalIsAPlainShell(t *testing.T) {
	wts := []orcaWorktree{
		{RepoID: "r1", Path: "/o/ws/widget-api/review-wap-38", LiveTerminalCount: 1, Agents: []orcaAgent{}},
		{RepoID: "r1", Path: "/o/ws/widget-api/review-wa-38", LiveTerminalCount: 1, Agents: []orcaAgent{{PaneKey: "p1", State: str("busy")}}},
	}
	if got := pathOf(findReviewWorktree(wts, "r1", 38, "review-wap-38")); got != "/o/ws/widget-api/review-wa-38" {
		t.Errorf("findReviewWorktree = %q", got)
	}
}

func TestTheWorktreeNameCarriesTheRepoSoTwoReposNumber37GetTwoWorktrees(t *testing.T) {
	if got := worktreeNameFor("acme/ui-kit", 271, nil); got != "review-uk-271" {
		t.Errorf("worktreeNameFor = %q", got)
	}
	if got := worktreeNameFor("acme/web-app", 271, nil); got != "review-wa-271" {
		t.Errorf("worktreeNameFor = %q", got)
	}
}

func TestAnEarlierRoundsWorktreeIsFoundByRepoAndNameNotByNameAlone(t *testing.T) {
	wts := []orcaWorktree{
		{RepoID: "r1", Path: "/o/ws/wa/review-wa-9"},
		{RepoID: "r2", Path: "/o/ws/other/review-wa-9"},
	}
	if got := pathOf(findWorktree(wts, "r2", "review-wa-9")); got != "/o/ws/other/review-wa-9" {
		t.Errorf("findWorktree = %q", got)
	}
	if got := findWorktree(wts, "r1", "review-wa-10"); got != nil {
		t.Errorf("findWorktree = %+v, want none", got)
	}
}

func TestAnAgentInALiveWorktreeIsACollisionWhetherOrNotItIsBusy(t *testing.T) {
	worktree := func(live int, agents ...orcaAgent) *orcaWorktree {
		return &orcaWorktree{LiveTerminalCount: live, Agents: agents}
	}
	busy := worktree(1, orcaAgent{PaneKey: "t1:l1", State: str("working")})
	if got := findLiveTab(busy); !reflect.DeepEqual(got, &liveTab{PaneID: "t1:l1", AgentStatus: "working"}) {
		t.Errorf("a busy agent: %+v", got)
	}
	// An agent that is done holds a finished review that nobody has read yet, which is still a hit.
	done := worktree(1, orcaAgent{PaneKey: "t2:l2", State: str("done")})
	if got := findLiveTab(done); !reflect.DeepEqual(got, &liveTab{PaneID: "t2:l2", AgentStatus: "done"}) {
		t.Errorf("an agent that is done: %+v", got)
	}
	// Plain shells are none, and neither is the history of an agent with every terminal closed.
	if got := findLiveTab(worktree(2)); got != nil {
		t.Errorf("plain shells: %+v", got)
	}
	if got := findLiveTab(worktree(0, orcaAgent{PaneKey: "t3:l3", State: str("done")})); got != nil {
		t.Errorf("no live terminal: %+v", got)
	}
	if got := findLiveTab(nil); got != nil {
		t.Errorf("no worktree: %+v", got)
	}
}

// showOf is an answer of `loupe show`, read from its JSON as a caller reads it.
func showOf(t *testing.T, head, summary string, notes, replies []obj) *loupeShow {
	t.Helper()
	if notes == nil {
		notes = []obj{}
	}
	if replies == nil {
		replies = []obj{}
	}
	show := decode[loupeShow](t, obj{"target": obj{"headSha": head}, "summary": summary, "notes": notes, "replies": replies})
	return &show
}

// factsOf is the facts of a round with a head and a summary, and no notes.
func factsOf(t *testing.T, head, summary string) *loupeFacts {
	t.Helper()
	return roundFacts(showOf(t, head, summary, nil, nil))
}

func refOfRun(r *runRef) string {
	if r == nil {
		return ""
	}
	return r.Ref
}

func TestRoundFactsCountANoteAsAwaitingOnlyWhileItIsOpenAndUnanswered(t *testing.T) {
	facts := roundFacts(showOf(t, "abc", "S",
		[]obj{{"id": "n-1", "status": "open"}, {"id": "n-2", "status": "open"}, {"id": "n-3", "status": "resolved"}},
		[]obj{{"id": "r-1", "noteId": "n-1"}}))
	if want := (&loupeFacts{HeadSHA: "abc", Summary: "S", Awaiting: []string{"n-2"}}); !reflect.DeepEqual(facts, want) {
		t.Errorf("roundFacts = %+v, want %+v", facts, want)
	}
	if got := roundFacts(nil); got != nil {
		t.Errorf("roundFacts of no answer = %+v", got)
	}
}

func TestOnlyAFinishedLoupeDraftAtThePRHeadIsACollision(t *testing.T) {
	const head = "abc123"
	runs := []loupeRun{
		{Ref: "o/r#7@1", Round: 1, State: "published"},
		{Ref: "o/r#7@2", Round: 2, State: "captured"},
		{Ref: "o/r#8@1", Round: 1, State: "ready"},
	}
	finished := factsOf(t, head, "Summary")
	at := func(facts *loupeFacts) map[string]*loupeFacts {
		return map[string]*loupeFacts{"o/r#7@1": finished, "o/r#7@2": facts, "o/r#8@1": finished}
	}
	older := *finished
	older.HeadSHA = "old"

	if got := refOfRun(runCollision(runs, "o/r", 7, at(finished), head)); got != "o/r#7@2" {
		t.Errorf("finished, so skip: %q", got)
	}
	for _, c := range []struct {
		why    string
		runs   []loupeRun
		number int
		facts  map[string]*loupeFacts
	}{
		{"died before reporting, so launch", runs, 7, at(factsOf(t, head, ""))},
		// The script's facts here carry a count of findings as well, which nothing reads.
		{"died mid-report, so launch", runs, 7, at(factsOf(t, head, ""))},
		{"a note awaiting an answer, so launch", runs, 7, at(roundFacts(showOf(t, head, "Summary", []obj{{"id": "n-1", "status": "open"}}, nil)))},
		{"a round at an older head is not a collision", runs, 7, at(&older)},
		{"a published round is not a collision", runs[:1], 7, at(finished)},
		{"another PR", runs, 9, at(finished)},
		{"no show read for the round", runs, 7, map[string]*loupeFacts{}},
	} {
		if got := runCollision(c.runs, "o/r", c.number, c.facts, head); got != nil {
			t.Errorf("%s: %+v", c.why, got)
		}
	}
}

func TestAPublishedRoundAtTheHeadIsAReviewThatAlreadyRan(t *testing.T) {
	const head = "abc123"
	runs := []loupeRun{
		{Ref: "o/r#7@1", Round: 1, State: "published"},
		{Ref: "o/r#7@2", Round: 2, State: "published"},
		{Ref: "o/r#8@1", Round: 1, State: "published"},
	}
	atHead := factsOf(t, head, "Summary")
	stale := factsOf(t, "old", "Summary")
	// A draft at the same head is a review that died in the middle of its report, and the review skill takes
	// it up again.
	withDraft := []loupeRun{{Ref: "o/r#7@1", Round: 1, State: "published"}, {Ref: "o/r#7@2", Round: 2, State: "captured"}}

	for _, c := range []struct {
		why     string
		runs    []loupeRun
		number  int
		facts   map[string]*loupeFacts
		headSHA string
		want    string
	}{
		{"the newest published round is at the head, so skip", runs, 7, map[string]*loupeFacts{"o/r#7@2": atHead}, head, "o/r#7@2"},
		// To publish is final, so a published round never needs the test of a finished round that runCollision
		// applies: with no summary, the review still reached the user.
		{"no summary on a published round is still a skip", runs, 7, map[string]*loupeFacts{"o/r#7@2": factsOf(t, head, "")}, head, "o/r#7@2"},
		{"published at an older head: the PR moved on, so launch", runs, 7, map[string]*loupeFacts{"o/r#7@2": stale}, head, ""},
		// A skip on the round that was published before the draft would drop that work with no way back.
		{"a resumable draft at the head outranks anything published before it", withDraft, 7,
			map[string]*loupeFacts{"o/r#7@1": atHead, "o/r#7@2": factsOf(t, head, "")}, head, ""},
		// A draft that was left at an older head is no work to take up at this head, so the published round
		// still decides.
		{"a draft at an older head does not hold off the published skip", withDraft, 7,
			map[string]*loupeFacts{"o/r#7@1": atHead, "o/r#7@2": stale}, head, "o/r#7@1"},
		{"no published round at all, so launch", []loupeRun{}, 7, map[string]*loupeFacts{}, head, ""},
		{"another PR", runs, 9, map[string]*loupeFacts{"o/r#7@2": atHead}, head, ""},
		{"no head to compare against", runs, 7, map[string]*loupeFacts{"o/r#7@2": atHead}, "", ""},
	} {
		if got := refOfRun(publishedCollision(c.runs, "o/r", c.number, c.facts, c.headSHA)); got != c.want {
			t.Errorf("%s: %q, want %q", c.why, got, c.want)
		}
	}
}

// The order of the refs on the command line MUST NOT change the id: the same batch, planned again, has to
// reach the same file.
func TestTheBatchIDIsStableForTheSameRefsAndSeparatesTwoBatches(t *testing.T) {
	if a, b := batchId([]string{"o/r#2", "o/r#1"}), batchId([]string{"o/r#1", "o/r#2"}); a != b {
		t.Errorf("the order of the refs changes the id: %s and %s", a, b)
	}
	if got := batchId([]string{"o/r#1"}); !regexp.MustCompile(`^[0-9a-f]{6}$`).MatchString(got) {
		t.Errorf("batchId = %q, want six hex digits", got)
	}
	if a, b := batchId([]string{"o/r#1"}), batchId([]string{"o/r#3"}); a == b {
		t.Errorf("two batches share the id %s", a)
	}
	if got := planPathFor("b3f2a1"); got != "/tmp/review-batch-plan-b3f2a1.json" {
		t.Errorf("planPathFor = %q", got)
	}
	// The script's test pins no id. These two were printed by the script, and hold the hash, its input and
	// the order of the refs to it: a plan file that the script wrote MUST be found again.
	if got := batchId([]string{"o/r#1"}); got != "b7938c" {
		t.Errorf("batchId of o/r#1 = %q, want b7938c", got)
	}
	if got := batchId([]string{"acme/web-app#795", "acme/ui-kit#268", "Acme/web-app#9"}); got != "6fe2a8" {
		t.Errorf("batchId of three refs = %q, want 6fe2a8", got)
	}
}

// The script's case moves a mocked clock forward by an hour between the two calls. A second plan after a
// skip was trimmed is routine, and a new path there would strand the old file's list of launches, which is
// where the guard against a second tab on a running pull request is kept. batchId takes no time here and
// reads no clock, so there is no clock to move, and the two calls are all that is left of the case.
func TestARePlanOfOneBatchReachesTheSameFileWheneverItRuns(t *testing.T) {
	first := batchId([]string{"o/r#1", "o/r#2"})
	if again := batchId([]string{"o/r#1", "o/r#2"}); again != first {
		t.Errorf("batchId = %q, and then %q", first, again)
	}
}

func TestAWaveIsRefusedAgainstAnotherBatchsPlanNamingBothPaths(t *testing.T) {
	if got := planPathMismatch("/tmp/review-batch-plan-aaa-1430.json", "/tmp/review-batch-plan-aaa-1430.json"); got != "" {
		t.Errorf("one path: %q", got)
	}
	// One file that is spelled in two ways is no mismatch. Two batches are.
	if got := planPathMismatch("/tmp/../tmp/x.json", "/tmp/x.json"); got != "" {
		t.Errorf("one file, spelled in two ways: %q", got)
	}
	// macOS spells one file in two ways: /tmp is a link to /private/tmp, and an agent's scratch folder uses
	// the long form. To call that a launch across batches would refuse a correct command. The link is made
	// here and not read from /private, so that the case holds on Linux too.
	real := filepath.Join(t.TempDir(), "plan-real")
	link := real + "-link"
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if got := planPathMismatch(filepath.Join(link, "x.json"), filepath.Join(real, "x.json")); got != "" {
		t.Errorf("a folder that is a link is the same file, and not another batch: %q", got)
	}

	// The refusal names the plan that was read, and not only the path that was asked for.
	both := planPathMismatch("/tmp/review-batch-plan-aaa-1430.json", "/tmp/review-batch-plan-bbb-1431.json")
	if !strings.Contains(both, "aaa-1430") || !strings.Contains(both, "bbb-1431") {
		t.Errorf("two batches: %q", both)
	}
	// A plan from before this field is refused, and not trusted.
	if got := planPathMismatch("/tmp/old.json", ""); !strings.Contains(got, "older review-batch") {
		t.Errorf("a plan with no plan_path: %q", got)
	}
}

func TestOnlyTheNewestRoundUnpublishedAtAnOlderHeadAndOwedAnAnswerIsOneToAnswerIn(t *testing.T) {
	const head = "abc123"
	runs := []loupeRun{
		{Ref: "o/r#7@1", Round: 1, State: "published"},
		{Ref: "o/r#7@2", Round: 2, State: "ready"},
	}
	awaiting := roundFacts(showOf(t, "old", "Summary", []obj{{"id": "n-1", "status": "open"}}, nil))
	at := func(change func(f *loupeFacts)) map[string]*loupeFacts {
		facts := *awaiting
		if change != nil {
			change(&facts)
		}
		return map[string]*loupeFacts{"o/r#7@2": &facts}
	}
	withThird := append(append([]loupeRun{}, runs...), loupeRun{Ref: "o/r#7@3", Round: 3, State: "published"})

	if got := refOfRun(answerRound(runs, "o/r", 7, at(nil), head)); got != "o/r#7@2" {
		t.Errorf("older head, a note awaiting: %q", got)
	}
	for _, c := range []struct {
		why    string
		runs   []loupeRun
		number int
		facts  map[string]*loupeFacts
	}{
		{"at the head: runCollision and the fresh round decide", runs, 7, at(func(f *loupeFacts) { f.HeadSHA = head })},
		{"nothing awaiting: the agent captures", runs, 7, at(func(f *loupeFacts) { f.Awaiting = []string{} })},
		{"the newest round is published", withThird, 7, at(nil)},
		{"another PR", runs, 9, at(nil)},
		{"no show read for the round", runs, 7, map[string]*loupeFacts{}},
	} {
		if got := answerRound(c.runs, "o/r", c.number, c.facts, head); got != nil {
			t.Errorf("%s: %+v", c.why, got)
		}
	}
}

func TestWithoutLoupeOnlyTheViewersOwnReviewDecisionAtTheHeadSkipsThePR(t *testing.T) {
	const head = "abc123"
	reviews := decode[[]prReview](t, []obj{
		{"id": 1, "login": "Alice", "commit": "old", "state": "APPROVED", "submittedAt": "2026-09-01T00:00:00Z"},
		{"id": 2, "login": "someone", "commit": head, "state": "APPROVED", "submittedAt": "2026-09-02T00:00:00Z"},
		{"id": 3, "login": "alice", "commit": head, "state": "PENDING", "submittedAt": nil},
		{"id": 4, "login": "alice", "commit": head, "state": "COMMENTED", "submittedAt": "2026-09-03T00:00:00Z"},
	})
	// An older head, another reviewer, a draft that is pending, or a reply in a thread.
	if got := githubReviewAtHead(reviews, "alice", head); got != nil {
		t.Errorf("no decision at the head: %+v", got)
	}
	submitted := append(append([]prReview{}, reviews...), decode[[]prReview](t, []obj{
		{"id": 5, "login": "ALICE", "commit": head, "state": "CHANGES_REQUESTED", "submittedAt": "2026-09-04T00:00:00Z"},
		{"id": 6, "login": "alice", "commit": head, "state": "COMMENTED", "submittedAt": "2026-09-05T00:00:00Z"},
	})...)
	// The newest one, with the login compared without case.
	if got := githubReviewAtHead(submitted, "alice", head); !reflect.DeepEqual(got, &reviewAtHead{ID: 5, State: "CHANGES_REQUESTED"}) {
		t.Errorf("a decision at the head: %+v", got)
	}
	if got := githubReviewAtHead(submitted, "alice", ""); got != nil {
		t.Errorf("no head to compare: %+v", got)
	}
	if got := githubReviewAtHead(submitted, "", head); got != nil {
		t.Errorf("no viewer: %+v", got)
	}
}

func TestALaunchRecordBlocksARelaunchOnlyAtTheSameHeadAndCommand(t *testing.T) {
	pr := planEntry{Ref: "o/r#7", HeadSHA: "new"}
	at := func(headSHA, reviewCmd string) []launchRecord {
		return []launchRecord{{Ref: "o/r#7", HeadSHA: str(headSHA), ReviewCmd: str(reviewCmd)}}
	}
	if launchedFor(at("new", "/code-review"), pr, "/code-review") == nil {
		t.Error("same head and command: no record, want a skip")
	}
	if got := launchedFor(at("old", "/code-review"), pr, "/code-review"); got != nil {
		t.Errorf("pushed since, so relaunch: %+v", got)
	}
	if got := launchedFor(at("new", "/code-review"), pr, "/other-review"); got != nil {
		t.Errorf("other command, so relaunch: %+v", got)
	}
	if launchedFor(decode[[]launchRecord](t, []obj{{"ref": "o/r#7"}}), pr, "/code-review") == nil {
		t.Error("a legacy record without the fields: no record, want it to block still")
	}
	// The script's record of the other pull request names a head and no command.
	if got := launchedFor([]launchRecord{{Ref: "o/r#8", HeadSHA: str("new")}}, pr, "/code-review"); got != nil {
		t.Errorf("other PR: %+v", got)
	}
	if got := launchedFor(nil, pr, "/code-review"); got != nil {
		t.Errorf("no records: %+v", got)
	}
}

func TestAStackedPRFetchesEveryPRAboveItAndTheStacksBottomBase(t *testing.T) {
	lineage := []stackEntry{{Number: 10, Head: "a", Base: "main"}, {Number: 11, Head: "b", Base: "a"}}
	pr := planEntry{Lineage: lineage, Descendants: []stackEntry{{Number: 12, Head: "c", Base: "b"}, {Number: 13, Head: "d", Base: "b"}}}
	if got, want := stackArgs(pr), []string{"--stack-pr", "12", "--stack-pr", "13", "--stack-base", "main"}; !reflect.DeepEqual(got, want) {
		t.Errorf("stackArgs = %q, want %q", got, want)
	}
	// Nothing above: no stack to read.
	if got := stackArgs(planEntry{Lineage: lineage, Descendants: []stackEntry{}}); len(got) != 0 {
		t.Errorf("with nothing above: %q", got)
	}
	// A plan that was written before these fields.
	if got := stackArgs(decode[planEntry](t, obj{})); len(got) != 0 {
		t.Errorf("an entry from before these fields: %q", got)
	}
}

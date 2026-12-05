package batch

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// These are the cases of the batch script's sweep.test.js, with the same queue and plans and the same
// expected text.

const queueOwner = "acme"

func whole(n int) *int { return &n }

// reviewOf is an entry of the queue as the script's tests build one, with what a case changes laid over it.
func reviewOf(repo string, number int, bucket string, change func(r *queueReview)) queueReview {
	n := strconv.Itoa(number)
	r := queueReview{
		Repo: queueOwner + "/" + repo, Number: number, Bucket: bucket,
		Title:  str("title " + n),
		URL:    "https://github.com/" + queueOwner + "/" + repo + "/pull/" + n,
		Author: str("someone"),
		Size:   &reviewSize{Additions: 10, Deletions: 2, Files: whole(1)},
	}
	if change != nil {
		change(&r)
	}
	return r
}

// asked is an entry that changed since the viewer's review, with how the viewer was asked and how many
// commits other than merges landed.
func asked(assignment string, nonMerge int) func(r *queueReview) {
	return func(r *queueReview) { r.Assignment, r.NonMergeCount = assignment, nonMerge }
}

// entryOf is an entry of a plan with no open run. skipReason says why a skipped one is skipped.
func entryOf(repo string, number int, skipReason string) planEntry {
	return planEntry{Ref: queueOwner + "/" + repo + "#" + strconv.Itoa(number), SkipReason: skipReason}
}

// unreadOf is a skipped entry that carries a finished draft nobody has read.
func unreadOf(repo string, number int, skipReason string) planEntry {
	e := entryOf(repo, number, skipReason)
	e.OpenRun = &runRef{Ref: e.Ref + "@1"}
	return e
}

func reviewNumbers(reviews []queueReview) []int {
	numbers := []int{}
	for _, r := range reviews {
		numbers = append(numbers, r.Number)
	}
	return numbers
}

func rendered(t *testing.T, result sweepClasses, report sweepReport) string {
	t.Helper()
	out, err := renderSweep(result, report)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestQueueRefsSpellsEachEntryAsOwnerRepoNumber(t *testing.T) {
	if got := queueRefs([]queueReview{reviewOf("wa", 1, "never_reviewed", nil)}); !reflect.DeepEqual(got, []string{"acme/wa#1"}) {
		t.Errorf("queueRefs = %q", got)
	}
}

func TestAnUnreadDraftAbortsNothingAutoLaunchesEvenANeverReviewedPR(t *testing.T) {
	reviews := []queueReview{reviewOf("wa", 1, "never_reviewed", nil), reviewOf("uk", 2, "team_only", nil)}
	plan := planFile{
		Launch:  []planEntry{entryOf("wa", 1, "")},
		Skipped: []planEntry{unreadOf("uk", 2, "live agent x (done) in /w")},
	}
	r := classifySweep(reviews, plan, 4)
	if len(r.Unread) != 1 || len(r.Auto) != 0 || !reflect.DeepEqual(reviewNumbers(r.Rest), []int{1}) || len(r.Skipped) != 0 {
		t.Errorf("classifySweep = %+v", r)
	}
}

func TestADraftOnAPRTheOwnerAlreadyClearedDoesNotAbort(t *testing.T) {
	reviews := []queueReview{reviewOf("wa", 1, "never_reviewed", nil), reviewOf("uk", 2, "clear", nil)}
	cleared := unreadOf("uk", 2, "draft ready for review")
	plan := planFile{Launch: []planEntry{entryOf("wa", 1, "")}, Skipped: []planEntry{cleared}}
	r := classifySweep(reviews, plan, 4)
	if len(r.Unread) != 0 || !reflect.DeepEqual(reviewNumbers(r.Auto), []int{1}) || !reflect.DeepEqual(r.Skipped, []planEntry{cleared}) {
		t.Errorf("classifySweep = %+v", r)
	}
	// Beside a draft that does wait for a read, the cleared one is still no unread review: it stays with the
	// skipped entries.
	reviews = append(reviews, reviewOf("fr", 3, "team_only", nil))
	waiting := unreadOf("fr", 3, "live agent x (done) in /w")
	plan.Skipped = []planEntry{cleared, waiting}
	r = classifySweep(reviews, plan, 4)
	if !reflect.DeepEqual(r.Unread, []planEntry{waiting}) || len(r.Auto) != 0 || !reflect.DeepEqual(r.Skipped, []planEntry{cleared}) {
		t.Errorf("classifySweep, beside a draft that waits = %+v", r)
	}
}

func TestALiveAgentWithNoFinishedDraftDoesNotAbort(t *testing.T) {
	reviews := []queueReview{reviewOf("wa", 1, "never_reviewed", nil), reviewOf("uk", 2, "team_only", nil)}
	plan := planFile{Launch: []planEntry{entryOf("wa", 1, "")}, Skipped: []planEntry{entryOf("uk", 2, "live agent x (working) in /w")}}
	r := classifySweep(reviews, plan, 4)
	if len(r.Unread) != 0 || !reflect.DeepEqual(reviewNumbers(r.Auto), []int{1}) || len(r.Skipped) != 1 {
		t.Errorf("classifySweep = %+v", r)
	}
}

func TestNeverReviewedAndChangedPRsAutoLaunchCappedAtMaxInQueueOrder(t *testing.T) {
	reviews := []queueReview{
		reviewOf("wa", 5, "never_reviewed", nil),
		reviewOf("wa", 3, "changed_since_review", asked("direct", 2)),
		reviewOf("wa", 1, "never_reviewed", nil),
		reviewOf("wa", 9, "never_reviewed", nil),
		reviewOf("wa", 7, "never_reviewed", nil),
	}
	// The order of the plan differs from the queue's on purpose, and wa#7 was skipped.
	plan := planFile{
		Launch:  []planEntry{entryOf("wa", 1, ""), entryOf("wa", 3, ""), entryOf("wa", 5, ""), entryOf("wa", 9, "")},
		Skipped: []planEntry{entryOf("wa", 7, "already reviewed at this head — loupe run x")},
	}
	r := classifySweep(reviews, plan, 3)
	if !reflect.DeepEqual(reviewNumbers(r.Auto), []int{5, 3, 1}) || !reflect.DeepEqual(reviewNumbers(r.Rest), []int{9}) {
		t.Errorf("auto %v, rest %v", reviewNumbers(r.Auto), reviewNumbers(r.Rest))
	}
}

func TestTeamOnlyBlockedClearUnrequestedAndMergeOnlyChangedPRsNeverAutoLaunch(t *testing.T) {
	reviews := []queueReview{
		reviewOf("wa", 1, "team_only", asked("team", 0)),
		reviewOf("wa", 2, "blocked_on_author", asked("direct", 0)),
		reviewOf("wa", 3, "changed_since_review", asked("direct", 1)),
		reviewOf("wa", 4, "changed_since_review", asked("none", 1)),
		reviewOf("wa", 5, "clear", asked("direct", 0)),
		reviewOf("wa", 6, "changed_since_review", asked("direct", 0)),
	}
	plan := planFile{Skipped: []planEntry{}}
	for _, r := range reviews {
		plan.Launch = append(plan.Launch, entryOf("wa", r.Number, ""))
	}
	r := classifySweep(reviews, plan, 4)
	if !reflect.DeepEqual(reviewNumbers(r.Auto), []int{3}) || !reflect.DeepEqual(reviewNumbers(r.Rest), []int{1, 2, 4, 5, 6}) {
		t.Errorf("auto %v, rest %v", reviewNumbers(r.Auto), reviewNumbers(r.Rest))
	}
}

func TestRefsMatchAcrossCase(t *testing.T) {
	reviews := []queueReview{reviewOf("WA", 1, "never_reviewed", nil)}
	if r := classifySweep(reviews, planFile{Launch: []planEntry{entryOf("wa", 1, "")}}, 4); len(r.Auto) != 1 {
		t.Errorf("classifySweep = %+v", r)
	}
}

func TestTheAbortReportListsEachUnreadDraftWithItsLoupeCommandAndStops(t *testing.T) {
	reviews := []queueReview{reviewOf("uk", 2, "team_only", nil), reviewOf("wa", 1, "never_reviewed", nil)}
	result := sweepClasses{Unread: []planEntry{unreadOf("uk", 2, "")}, Rest: reviews[1:]}
	want := strings.Join([]string{
		"## Unread reviews (1) — nothing launched",
		"",
		"- [**uk#2**](https://github.com/acme/uk/pull/2) — title 2",
		"  someone · +10/−2, 1 file",
		"  `loupe review acme/uk#2@1`",
		"",
		"1 other PR is launchable. Read these first, then sweep again.",
		"",
	}, "\n")
	if got := rendered(t, result, sweepReport{Reviews: reviews}); got != want {
		t.Errorf("renderSweep =\n%s\nwant\n%s", got, want)
	}
}

func TestTheLaunchReportTakesTheLaunchListFromTheAutoPlanAndNamesItLast(t *testing.T) {
	reviews := []queueReview{
		reviewOf("wa", 1, "never_reviewed", nil),
		reviewOf("wa", 2, "never_reviewed", nil),
		reviewOf("uk", 3, "team_only", func(r *queueReview) { r.Size = nil }),
	}
	result := sweepClasses{Auto: reviews[:2], Rest: reviews[2:], Skipped: []planEntry{entryOf("wa", 4, "r4")}}
	got := rendered(t, result, sweepReport{
		Reviews:   reviews,
		Launched:  []planEntry{entryOf("wa", 1, "")},
		LateSkips: []planEntry{entryOf("wa", 2, "live agent y (working) in /w")},
		AutoPlan:  "/tmp/review-batch-plan-abc.json",
	})
	want := strings.Join([]string{
		"## Launching (1)",
		"",
		"- [**wa#1**](https://github.com/acme/wa/pull/1) — title 1",
		"  someone · +10/−2, 1 file",
		"",
		"## Your pick (1)",
		"",
		"- [**uk#3**](https://github.com/acme/uk/pull/3) — title 3",
		"  someone · `team only`",
		"",
		"## Skipped (2)",
		"",
		"- wa#4 — r4",
		"- wa#2 — live agent y (working) in /w",
		"",
		"auto plan: /tmp/review-batch-plan-abc.json",
		"",
	}, "\n")
	if got != want {
		t.Errorf("renderSweep =\n%s\nwant\n%s", got, want)
	}
}

func TestNothingLaunchableSaysSoAndPrintsNoPlanLine(t *testing.T) {
	if got := rendered(t, sweepClasses{}, sweepReport{}); got != "## Your pick (0)\n\nNothing else is launchable.\n" {
		t.Errorf("renderSweep = %q", got)
	}
}

func TestAPlanEntryMissingFromTheQueueFailsLoudly(t *testing.T) {
	out, err := renderSweep(sweepClasses{}, sweepReport{Launched: []planEntry{entryOf("wa", 1, "")}})
	if err == nil || !strings.Contains(err.Error(), "in the plan but not in the queue") {
		t.Errorf("renderSweep = %q, %v", out, err)
	}
}

func TestAFirstSweepHasNoPreviousQueueSoNothingLeftIt(t *testing.T) {
	if got := leftQueue(nil, []queueReview{reviewOf("wa", 1, "never_reviewed", nil)}); got != nil {
		t.Errorf("leftQueue = %+v, want none", got)
	}
	if got := renderLeft(nil); got != "" {
		t.Errorf("renderLeft = %q, want no text", got)
	}
}

func TestLeftQueueListsRefsFromTheLastQueueMissingFromThisOneCaseBlind(t *testing.T) {
	before := queueSnapshot([]queueReview{reviewOf("wa", 1, "never_reviewed", nil), reviewOf("ot", 1087, "team_only", nil), reviewOf("uk", 2, "never_reviewed", nil)})
	gone := queueEntry{Ref: "acme/ot#1087", Title: str("title 1087")}
	if !reflect.DeepEqual(before[1], gone) {
		t.Errorf("the second entry of the snapshot is %+v", before[1])
	}
	now := []queueReview{reviewOf("WA", 1, "never_reviewed", nil), reviewOf("uk", 2, "never_reviewed", nil)}
	if got := leftQueue(before, now); !reflect.DeepEqual(got, []queueEntry{gone}) {
		t.Errorf("leftQueue = %+v", got)
	}
	if got := renderLeft(leftQueue(before, now)); got != "## Left the queue since the last sweep (1)\n\n- ot#1087 — title 1087" {
		t.Errorf("renderLeft = %q", got)
	}
	// A queue that still holds every entry of the last one: each is read back from its ref, as the script's
	// case does, and has a repository and a number only.
	var same []queueReview
	for _, p := range before {
		repo, number, _ := strings.Cut(p.Ref, "#")
		n, err := strconv.Atoi(number)
		if err != nil {
			t.Fatal(err)
		}
		same = append(same, queueReview{Repo: repo, Number: n})
	}
	if got := renderLeft(leftQueue(before, same)); got != "" {
		t.Errorf("renderLeft with nothing gone = %q", got)
	}
}

func TestHousekeepingSectionsPrintBeforeTheAutoPlanLine(t *testing.T) {
	reviews := []queueReview{reviewOf("wa", 1, "never_reviewed", nil)}
	r := classifySweep(reviews, planFile{Launch: []planEntry{entryOf("wa", 1, "")}}, 4)
	out := rendered(t, r, sweepReport{
		Reviews: reviews, Launched: []planEntry{entryOf("wa", 1, "")}, AutoPlan: "/tmp/p.json",
		Sections: []string{"## Left the queue since the last sweep (1)\n\n- ot#9 — gone"},
	})
	if !regexp.MustCompile(`## Left the queue since the last sweep \(1\)\n\n- ot#9 — gone\n\nauto plan: /tmp/p.json\n$`).MatchString(out) {
		t.Errorf("renderSweep =\n%s", out)
	}
}

func TestHousekeepingSectionsStillPrintWhenAnUnreadDraftStopsTheSweep(t *testing.T) {
	reviews := []queueReview{reviewOf("uk", 2, "team_only", nil)}
	plan := planFile{Skipped: []planEntry{unreadOf("uk", 2, "")}}
	out := rendered(t, classifySweep(reviews, plan, 4), sweepReport{
		Reviews: reviews, Sections: []string{"## Held for a session limit (1)\n\n- wa#1 — held until x (t)"},
	})
	if !strings.Contains(out, "sweep again.\n\n## Held for a session limit (1)") {
		t.Errorf("renderSweep =\n%s", out)
	}
}

func TestRenderNudgesNamesWhatWasSentAndWhatIsHeld(t *testing.T) {
	out := renderNudges(nudges{
		Nudged: []nudge{
			{Ref: "acme/wa#1084", Terminal: "term_1", Why: "stopped on an API error", Text: "/gadfly-review-pr 1084"},
			{Ref: "acme/wa#7", Terminal: "term_2", Error: "terminal gone"},
		},
		Held: []hold{{Ref: "acme/mc#37", Terminal: "term_3", Until: "2026-10-19 15:00"}},
	}, false)
	want := strings.Join([]string{
		"## Nudged (2)",
		"",
		"- wa#1084 — stopped on an API error; sent `/gadfly-review-pr 1084` to term_1",
		"- wa#7 — nudge FAILED in term_2: terminal gone",
		"",
		"## Held for a session limit (1)",
		"",
		"- mc#37 — held until 2026-10-19 15:00 (term_3)",
	}, "\n")
	if out != want {
		t.Errorf("renderNudges =\n%s\nwant\n%s", out, want)
	}
	if got := renderNudges(nudges{}, false); got != "" {
		t.Errorf("renderNudges of nothing = %q", got)
	}
}

func TestRenderCleanupReportsRemovedKeptWithReasonsAndFailures(t *testing.T) {
	out := renderCleanup(cleanupResult{
		Removed: []string{"/c/.claude/worktrees/agent-1"},
		Kept:    []keptPath{{Path: "/c/.claude/worktrees/agent-2", Reason: "uncommitted changes"}},
		Failed:  []failedPath{{Path: "/w/c-agent-3", Error: "survived removal"}},
	}, true)
	want := strings.Join([]string{
		"## Cleaned up subagent worktrees — 1 would be removed, 1 kept, 1 failed",
		"",
		"- would remove /c/.claude/worktrees/agent-1",
		"- kept /c/.claude/worktrees/agent-2 — uncommitted changes",
		"- FAILED /w/c-agent-3 — survived removal",
	}, "\n")
	if out != want {
		t.Errorf("renderCleanup =\n%s\nwant\n%s", out, want)
	}
	if got := renderCleanup(cleanupResult{}, false); got != "" {
		t.Errorf("renderCleanup of nothing = %q", got)
	}
}

func TestRenderTabClosesReportsClosedTabsKeptOnesWithReasonsAndFailures(t *testing.T) {
	out := renderTabCloses(housekeeping{
		Done:   []houseItem{{What: "lp#93 review tab (term_1)"}},
		Kept:   []houseItem{{What: "lp#94 review tab (term_2)", Reason: "an unpublished loupe round"}},
		Failed: []houseItem{{What: "lp#95 review tab (term_3)", Error: "orca terminal close failed"}},
	}, false)
	want := strings.Join([]string{
		"## Closed finished review tabs — 1 closed, 1 kept, 1 failed",
		"",
		"- closed lp#93 review tab (term_1)",
		"- kept lp#94 review tab (term_2) — an unpublished loupe round",
		"- FAILED lp#95 review tab (term_3) — orca terminal close failed",
	}, "\n")
	if out != want {
		t.Errorf("renderTabCloses =\n%s\nwant\n%s", out, want)
	}
	if got := renderTabCloses(housekeeping{}, false); got != "" {
		t.Errorf("renderTabCloses of nothing = %q", got)
	}
}

func TestRenderRetiredSaysWhatADryRunWouldRemove(t *testing.T) {
	out := renderRetired(housekeeping{
		Done: []houseItem{{What: "branch erik/review-lp-93"}, {What: "ref refs/review-batch/pr93"}},
		Kept: []houseItem{},
	}, true)
	want := strings.Join([]string{
		"## Retired merged or closed reviews — 2 would be removed, 0 kept",
		"",
		"- would remove branch erik/review-lp-93",
		"- would remove ref refs/review-batch/pr93",
	}, "\n")
	if out != want {
		t.Errorf("renderRetired =\n%s\nwant\n%s", out, want)
	}
	if got := renderRetired(housekeeping{Done: []houseItem{}, Kept: []houseItem{}, Failed: []houseItem{}}, false); got != "" {
		t.Errorf("renderRetired of nothing = %q", got)
	}
}

package queue

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// These are the cases of the queue script's classify.test.js, with the same pull requests and the same
// expected values. The helpers build a pull request as that file's helpers did: a whole one, with what a
// case names laid over it.

const viewer = "octo-viewer"

var t0 = time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)

const (
	hour = time.Hour
	day  = 24 * time.Hour
)

// iso is a time as JavaScript's toISOString writes it.
func iso(at time.Time) string { return at.UTC().Format("2006-01-02T15:04:05.000Z") }

// before is the time that is d before the tests' present.
func before(d time.Duration) string { return iso(t0.Add(-d)) }

type obj = map[string]any

func over(base obj, with ...obj) obj {
	out := obj{}
	for k, v := range base {
		out[k] = v
	}
	for _, w := range with {
		for k, v := range w {
			out[k] = v
		}
	}
	return out
}

func commitNode(with ...obj) obj {
	return obj{"commit": over(obj{
		"oid":               "c0ffee",
		"committedDate":     iso(t0),
		"messageHeadline":   "do a thing",
		"parents":           obj{"totalCount": 1},
		"authors":           obj{"nodes": []obj{{"user": obj{"login": "octo-author"}, "name": "O Author"}}},
		"statusCheckRollup": obj{"state": "SUCCESS"},
	}, with...)}
}

func nodes(list ...obj) obj {
	if list == nil {
		list = []obj{}
	}
	return obj{"nodes": list}
}

// pr builds a pull request, as the JavaScript tests' pr() does.
func pr(t *testing.T, with ...obj) *pullRequest {
	t.Helper()
	whole := over(obj{
		"repository": obj{"nameWithOwner": "acme/alpha-platform"},
		"number":     730,
		"title":      "Add the thing",
		"createdAt":  before(30 * day),
		"url":        "https://github.com/acme/alpha-platform/pull/730",
		"updatedAt":  iso(t0),
		"additions":  10, "deletions": 2, "changedFiles": 3,
		"reviewDecision": "APPROVED", "mergeable": "MERGEABLE", "isDraft": false,
		"author":         obj{"login": "octo-author"},
		"commits":        nodes(commitNode()),
		"reviews":        nodes(),
		"reviewRequests": nodes(),
		"reviewThreads":  nodes(),
		"timelineItems":  nodes(),
	}, with...)
	b, err := json.Marshal(whole)
	if err != nil {
		t.Fatal(err)
	}
	var p pullRequest
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return &p
}

func userRequest(login string) obj {
	return obj{"requestedReviewer": obj{"__typename": "User", "login": login, "slug": nil}}
}
func teamRequest(slug string) obj {
	return obj{"requestedReviewer": obj{"__typename": "Team", "login": nil, "slug": slug}}
}
func botRequest() obj {
	return obj{"requestedReviewer": obj{"__typename": "Bot", "login": nil, "slug": nil}}
}
func requestEventAt(reviewer obj, ago time.Duration) obj {
	return over(obj{"createdAt": before(ago)}, reviewer)
}
func reviewAt(login, state string, ago time.Duration) obj {
	return obj{"author": obj{"login": login}, "state": state, "submittedAt": before(ago)}
}

// pendingReview is the viewer's own draft, which has no time.
func pendingReview(login string) obj {
	return obj{"author": obj{"login": login}, "state": "PENDING", "submittedAt": nil}
}

func classified(t *testing.T, only string, reviews, mine []*pullRequest) *Queue {
	t.Helper()
	q, err := classify(envelope{viewer: viewer, orgs: []string{"acme"}, generatedAt: iso(t0), only: only, reviews: reviews, mine: mine})
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func waitingNames(list []Waiting) []string {
	names := []string{}
	for _, w := range list {
		names = append(names, w.Reviewer)
	}
	return names
}

// A review removes the pending request, so a pull request that was already reviewed has no request left.
// The direct ask is still read from the timeline.
func TestAnAlreadyReviewedPRWithNoPendingRequestStillResolvesAssignmentDirect(t *testing.T) {
	r := classifyReview(pr(t, obj{
		"reviewRequests": nodes(),
		"timelineItems":  nodes(requestEventAt(userRequest(viewer), 5*day)),
		"reviews":        nodes(reviewAt(viewer, "APPROVED", 4*day)),
	}), viewer)
	if r.Assignment != "direct" || r.Bucket != ChangedSinceReview {
		t.Errorf("assignment %q, bucket %q", r.Assignment, r.Bucket)
	}
}

// A team's request is real work and no direct ask, and is never reported as one.
func TestATeamOnlyRequestClassifiesAsTeamOnlyNeverDirect(t *testing.T) {
	r := classifyReview(pr(t, obj{
		"reviewRequests": nodes(teamRequest("platform")),
		"timelineItems":  nodes(requestEventAt(teamRequest("platform"), 2*day)),
	}), viewer)
	if r.Assignment != "team" || r.Bucket != TeamOnly {
		t.Errorf("assignment %q, bucket %q", r.Assignment, r.Bucket)
	}
}

// A Bot has no login and no slug, so only its type tells it apart. It is ignored.
func TestABotReviewerIsIgnoredInBothThePendingListAndTheTimeline(t *testing.T) {
	botOnly := pr(t, obj{
		"reviewRequests": nodes(botRequest()),
		"timelineItems":  nodes(requestEventAt(botRequest(), 6*day)),
	})
	if got := botOnly.assignment(viewer); got != "none" {
		t.Errorf("a bot alone: assignment %q", got)
	}
	if got := classifyReview(botOnly, viewer).Bucket; got != NeverReviewed {
		t.Errorf("a bot alone: bucket %q", got)
	}
	withMe := pr(t, obj{
		"reviewRequests": nodes(botRequest(), userRequest(viewer)),
		"timelineItems":  nodes(requestEventAt(botRequest(), 6*day), requestEventAt(userRequest(viewer), 6*day)),
	})
	if got := withMe.assignment(viewer); got != "direct" {
		t.Errorf("a bot and the viewer: assignment %q", got)
	}
	if m := classifyMine(botOnly, viewer, float64(t0.UnixMilli())); len(m.Signals.UnresponsiveReviewers) != 0 {
		t.Errorf("a bot counts as a silent reviewer: %+v", m.Signals.UnresponsiveReviewers)
	}
}

// The gate MUST NOT fire for a pull request whose only new commit merges main. That is the most common push
// after a review, and it holds nothing to read.
func TestALoneMergeCommitSinceReviewYieldsNonMergeCountZeroAndNoModelPass(t *testing.T) {
	r := classifyReview(pr(t, obj{
		"commits": nodes(
			commitNode(obj{"oid": "aaa", "committedDate": before(3 * day)}),
			commitNode(obj{"oid": "bbb", "committedDate": before(hour), "messageHeadline": "Merge branch 'main' into feat", "parents": obj{"totalCount": 2}}),
		),
		"reviews": nodes(reviewAt(viewer, "APPROVED", 2*day)),
	}), viewer)
	if r.Bucket != ChangedSinceReview || len(r.CommitsSinceReview) != 1 || !r.CommitsSinceReview[0].IsMerge || r.NonMergeCount != 0 || r.NeedsModelPass {
		t.Errorf("entry = %+v", r)
	}
}

func TestFiveNonMergeCommitsSinceReviewTriggersTheModelPass(t *testing.T) {
	list := []obj{commitNode(obj{"oid": "base", "committedDate": before(5 * day)})}
	for i := 1; i <= 5; i++ {
		list = append(list, commitNode(obj{"oid": "sha" + string(rune('0'+i)), "committedDate": before(time.Duration(5-i) * hour)}))
	}
	r := classifyReview(pr(t, obj{"commits": nodes(list...), "reviews": nodes(reviewAt(viewer, "APPROVED", 2*day))}), viewer)
	if r.NonMergeCount != 5 || !r.NeedsModelPass {
		t.Errorf("non-merge %d, model pass %v", r.NonMergeCount, r.NeedsModelPass)
	}
}

// The viewer's request for changes, with nothing pushed since, is the author's turn.
func TestStandingChangesRequestedIsBlockedOnAuthorUntilSomethingIsPushed(t *testing.T) {
	blocked := classifyReview(pr(t, obj{
		"commits": nodes(commitNode(obj{"committedDate": before(3 * day)})),
		"reviews": nodes(reviewAt(viewer, "CHANGES_REQUESTED", 2*day)),
	}), viewer)
	if blocked.Bucket != BlockedOnAuthor {
		t.Errorf("nothing pushed: bucket %q", blocked.Bucket)
	}
	pushed := classifyReview(pr(t, obj{
		"commits": nodes(
			commitNode(obj{"oid": "aaa", "committedDate": before(3 * day)}),
			commitNode(obj{"oid": "bbb", "committedDate": before(hour)}),
		),
		"reviews": nodes(reviewAt(viewer, "CHANGES_REQUESTED", 2*day)),
	}), viewer)
	if pushed.Bucket != ChangedSinceReview {
		t.Errorf("after a push: bucket %q", pushed.Bucket)
	}
}

// A PENDING review is a draft that only the viewer sees. As a review, it would report a pull request as
// looked at when nobody was told anything.
func TestAPendingReviewByTheViewerIsNotASubmittedReview(t *testing.T) {
	r := classifyReview(pr(t, obj{
		"reviewRequests": nodes(userRequest(viewer)),
		"reviews":        nodes(pendingReview(viewer)),
	}), viewer)
	if r.Bucket != NeverReviewed || r.MyLastReview != nil {
		t.Errorf("bucket %q, last review %+v", r.Bucket, r.MyLastReview)
	}
}

// No evidence is not evidence against. UNKNOWN means that GitHub is still working it out, and no rollup
// means that no check exists.
func TestMergeableUnknownAndANullStatusCheckRollupReadAsNeitherMergeableNorFailing(t *testing.T) {
	m := classifyMine(pr(t, obj{
		"mergeable": "UNKNOWN",
		"commits":   nodes(commitNode(obj{"statusCheckRollup": nil})),
	}), viewer, float64(t0.UnixMilli()))
	if m.Signals.ReadyToMerge || m.Signals.CIFailing || m.Signals.HasConflicts {
		t.Errorf("signals = %+v", m.Signals)
	}
}

// Worked out for each author: a later approval by somebody else does not hide the first reviewer's block.
func TestChangesRequestedStandingSurvivesALaterApprovalByADifferentReviewer(t *testing.T) {
	now := float64(t0.UnixMilli())
	m := classifyMine(pr(t, obj{"reviews": nodes(
		reviewAt("osric", "CHANGES_REQUESTED", 3*day),
		reviewAt("thiago", "APPROVED", day),
	)}), viewer, now)
	if !m.Signals.ChangesRequestedStanding {
		t.Error("another reviewer's approval cleared the block")
	}
	cleared := classifyMine(pr(t, obj{"reviews": nodes(
		reviewAt("osric", "CHANGES_REQUESTED", 3*day),
		reviewAt("osric", "APPROVED", day),
	)}), viewer, now)
	if cleared.Signals.ChangesRequestedStanding {
		t.Error("the same reviewer's approval did not clear the block")
	}
}

func TestAnUnresponsiveReviewerIsReportedOnlyPastTheThreeDayThreshold(t *testing.T) {
	now := float64(t0.UnixMilli())
	stale := classifyMine(pr(t, obj{
		"reviewRequests": nodes(userRequest("osric")),
		"timelineItems":  nodes(requestEventAt(userRequest("osric"), 5*day)),
	}), viewer, now)
	if want := []Waiting{{Reviewer: "osric", RequestedAt: before(5 * day), Days: 5}}; !reflect.DeepEqual(stale.Signals.UnresponsiveReviewers, want) {
		t.Errorf("five days: %+v", stale.Signals.UnresponsiveReviewers)
	}
	fresh := classifyMine(pr(t, obj{
		"reviewRequests": nodes(userRequest("osric")),
		"timelineItems":  nodes(requestEventAt(userRequest("osric"), 2*day)),
	}), viewer, now)
	if len(fresh.Signals.UnresponsiveReviewers) != 0 {
		t.Errorf("two days: %+v", fresh.Signals.UnresponsiveReviewers)
	}
	answered := classifyMine(pr(t, obj{
		"reviewRequests": nodes(userRequest("osric")),
		"timelineItems":  nodes(requestEventAt(userRequest("osric"), 5*day)),
		"reviews":        nodes(reviewAt("osric", "COMMENTED", 4*day)),
	}), viewer, now)
	if len(answered.Signals.UnresponsiveReviewers) != 0 {
		t.Errorf("answered: %+v", answered.Signals.UnresponsiveReviewers)
	}
}

func TestReviewsSinceLastPushCountsOnlyReviewsLandedAfterTheHeadCommit(t *testing.T) {
	m := classifyMine(pr(t, obj{
		"commits": nodes(commitNode(obj{"committedDate": before(2 * day)})),
		"reviews": nodes(
			reviewAt("osric", "COMMENTED", 3*day),
			reviewAt("thiago", "CHANGES_REQUESTED", day),
			reviewAt(viewer, "COMMENTED", hour),
		),
	}), viewer, float64(t0.UnixMilli()))
	if m.Signals.ReviewsSinceLastPush != 1 {
		t.Errorf("reviews since the last push = %d", m.Signals.ReviewsSinceLastPush)
	}
}

func TestTheEnvelopeOnlyFlagDecidesWhichSectionsAreEmitted(t *testing.T) {
	one := []*pullRequest{pr(t)}
	if q := classified(t, "reviews", one, one); q.Reviews == nil || q.Mine != nil {
		t.Errorf("reviews only: %+v", q)
	}
	if q := classified(t, "mine", one, one); q.Reviews != nil {
		t.Errorf("mine only: %+v", q)
	}
	all := classified(t, "all", one, one)
	if len(all.Reviews) != 1 || len(all.Mine) != 1 {
		t.Errorf("all: %d reviews, %d of the viewer's own", len(all.Reviews), len(all.Mine))
	}
}

func TestMineSortsReadyToMergeFirstThenUnresponsiveReviewers(t *testing.T) {
	ready := pr(t, obj{"number": 1})
	waiting := pr(t, obj{
		"number": 2, "reviewDecision": nil,
		"reviewRequests": nodes(userRequest("osric")),
		"timelineItems":  nodes(requestEventAt(userRequest("osric"), 9*day)),
	})
	quiet := pr(t, obj{"number": 3, "reviewDecision": nil, "mergeable": "UNKNOWN"})
	q := classified(t, "mine", nil, []*pullRequest{quiet, waiting, ready})
	var numbers []int
	for _, m := range q.Mine {
		numbers = append(numbers, m.Number)
	}
	if !reflect.DeepEqual(numbers, []int{1, 2, 3}) {
		t.Errorf("order = %v", numbers)
	}
}

// A renamed field of the size or of the signals would pass both halves' own tests: the report reads a field
// only when it is there, and drops it in silence. Only a check across the two catches that.
func TestTheFieldsTheReportRendersSurviveTheClassifyToReportSeam(t *testing.T) {
	q := classified(t, "all",
		[]*pullRequest{pr(t, obj{
			"additions": 60, "deletions": 16, "changedFiles": 9,
			"timelineItems": nodes(requestEventAt(userRequest(viewer), 5*day)),
		})},
		[]*pullRequest{pr(t, obj{
			"number": 35, "reviewDecision": nil, "mergeable": "UNKNOWN",
			"reviewThreads": nodes(obj{"isResolved": false}, obj{"isResolved": false}, obj{"isResolved": true}),
		})})
	rendered, err := Render(q)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"+60/−16, 9 files", "2 unresolved"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("the report lacks %q:\n%s", want, rendered)
		}
	}
}

// The shape that was not covered: a pull request that asks the viewer and a team that the viewer is in. With
// the checks the other way round it reads as team_only, which takes it out of the headline's count. So both
// orders are held.
func TestADirectRequestOutranksATeamRequestWhicheverOrderTheyArriveIn(t *testing.T) {
	both := []obj{userRequest(viewer), teamRequest("platform")}
	reversed := []obj{teamRequest("platform"), userRequest(viewer)}
	for _, list := range [][]obj{both, reversed} {
		if got := pr(t, obj{"reviewRequests": nodes(list...)}).assignment(viewer); got != "direct" {
			t.Errorf("pending requests %v: %q", list, got)
		}
	}
	events := []obj{requestEventAt(teamRequest("platform"), 6*day), requestEventAt(userRequest(viewer), 5*day)}
	eventsReversed := []obj{events[1], events[0]}
	for _, list := range [][]obj{events, eventsReversed} {
		if got := pr(t, obj{"timelineItems": nodes(list...)}).assignment(viewer); got != "direct" {
			t.Errorf("events %v: %q", list, got)
		}
	}
	// A team's request alone is still a team's, or the case above proves nothing.
	if got := pr(t, obj{"reviewRequests": nodes(teamRequest("platform"))}).assignment(viewer); got != "team" {
		t.Errorf("a team alone: %q", got)
	}
}

// The list of organizations is a boundary, and a search with a qualifier that is wrong finds nothing where
// it should fail. So nothing before this can be trusted to have failed loudly, and the boundary is checked
// here again.
func TestAnEntryOutsideTheOrgListIsDroppedFromBothSections(t *testing.T) {
	inside := pr(t, obj{"repository": obj{"nameWithOwner": "acme/alpha-platform"}})
	outside := pr(t, obj{"number": 99, "repository": obj{"nameWithOwner": "someone-else/side-project"}})
	both := []*pullRequest{inside, outside}
	q := classified(t, "all", both, both)
	if len(q.Reviews) != 1 || q.Reviews[0].Number != 730 || len(q.Mine) != 1 || q.Mine[0].Number != 730 {
		t.Errorf("reviews %+v, the viewer's own %+v", q.Reviews, q.Mine)
	}
	if got := len(withinOrgs(both, []string{"ACME"})); got != 1 {
		t.Errorf("a name in capitals keeps %d", got)
	}
	if got := len(withinOrgs(both, []string{})); got != 0 {
		t.Errorf("an empty list keeps %d", got)
	}
	if got := len(withinOrgs(both, nil)); got != 0 {
		t.Errorf("no list keeps %d", got)
	}
	if got := len(withinOrgs([]*pullRequest{pr(t, obj{"repository": nil})}, []string{"acme"})); got != 0 {
		t.Errorf("a pull request with no repository is kept")
	}
}

func TestAnEnvelopeWithNoOrgsIsRefusedRatherThanRenderedEmpty(t *testing.T) {
	base := envelope{viewer: viewer, generatedAt: iso(t0), only: "reviews", reviews: []*pullRequest{pr(t)}}
	for name, orgs := range map[string][]string{"an empty list": {}, "no list": nil} {
		e := base
		e.orgs = orgs
		if _, err := classify(e); err == nil || !strings.Contains(err.Error(), "no orgs") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	e := base
	e.orgs = []string{"acme"}
	if q, err := classify(e); err != nil || q.Reviews == nil {
		t.Errorf("with a list: %+v, %v", q, err)
	}
}

func TestMineCarriesIsDraftSoTheReportCanMarkADraftRatherThanHideIt(t *testing.T) {
	now := float64(t0.UnixMilli())
	if !classifyMine(pr(t, obj{"isDraft": true}), viewer, now).IsDraft {
		t.Error("a draft is not marked")
	}
	if classifyMine(pr(t, obj{"isDraft": false}), viewer, now).IsDraft {
		t.Error("a pull request that is no draft is marked")
	}
	// A pull request that says nothing about it is no draft.
	if classifyMine(pr(t, obj{"isDraft": nil}), viewer, now).IsDraft {
		t.Error("a pull request with no word on it is marked")
	}
}

// GitHub makes a COMMENTED review for every reply in a thread, and a COMMENTED does not clear a standing
// request for changes. The latest review of any state disagreed with GitHub's own decision on two live pull
// requests.
func TestACommentedReplyDoesNotClearYourOwnStandingChangesRequested(t *testing.T) {
	shape := obj{
		"commits":       nodes(commitNode(obj{"committedDate": before(5 * day)})),
		"timelineItems": nodes(requestEventAt(userRequest(viewer), 8*day)),
		"reviews": nodes(
			reviewAt(viewer, "CHANGES_REQUESTED", 4*day),
			reviewAt(viewer, "COMMENTED", 2*day),
			reviewAt(viewer, "COMMENTED", day),
		),
	}
	r := classifyReview(pr(t, shape), viewer)
	if r.MyLastDecision == nil || r.MyLastDecision.State != "CHANGES_REQUESTED" || r.Bucket != BlockedOnAuthor {
		t.Errorf("decision %+v, bucket %q", r.MyLastDecision, r.Bucket)
	}
	// Blocked means that nothing was pushed since the review, so there is no new diff to read.
	if r.NeedsModelPass {
		t.Error("a blocked entry asks for a diff read")
	}
	// The question of when the viewer last looked is still answered by the reply.
	if r.MyLastReview == nil || r.MyLastReview.State != "COMMENTED" {
		t.Errorf("last review %+v", r.MyLastReview)
	}
	// The same sequence on the viewer's own pull request: the signal agrees with GitHub.
	m := classifyMine(pr(t, shape, obj{"reviews": nodes(
		reviewAt("tmerle", "CHANGES_REQUESTED", 4*day),
		reviewAt("tmerle", "COMMENTED", day),
	)}), viewer, float64(t0.UnixMilli()))
	if !m.Signals.ChangesRequestedStanding {
		t.Error("a reply cleared the block on the viewer's own pull request")
	}
}

func TestAnApprovedFromTheSameReviewerDoesClearIt(t *testing.T) {
	r := classifyReview(pr(t, obj{
		"commits":       nodes(commitNode(obj{"committedDate": before(5 * day)})),
		"timelineItems": nodes(requestEventAt(userRequest(viewer), 8*day)),
		"reviews": nodes(
			reviewAt(viewer, "CHANGES_REQUESTED", 4*day),
			reviewAt(viewer, "APPROVED", 2*day),
		),
	}), viewer)
	if r.MyLastDecision == nil || r.MyLastDecision.State != "APPROVED" || r.Bucket == BlockedOnAuthor || r.NeedsModelPass {
		t.Errorf("entry = %+v", r)
	}
	m := classifyMine(pr(t, obj{"reviews": nodes(
		reviewAt("tmerle", "CHANGES_REQUESTED", 4*day),
		reviewAt("tmerle", "APPROVED", 2*day),
	)}), viewer, float64(t0.UnixMilli()))
	if m.Signals.ChangesRequestedStanding {
		t.Error("the approval did not clear the block")
	}
}

func TestAViewerWithOnlyCommentedReviewsHasNoStandingDecision(t *testing.T) {
	r := classifyReview(pr(t, obj{
		"timelineItems": nodes(requestEventAt(userRequest(viewer), 8*day)),
		"reviews":       nodes(reviewAt(viewer, "COMMENTED", 2*day)),
	}), viewer)
	if r.MyLastDecision != nil || r.Bucket == BlockedOnAuthor {
		t.Errorf("decision %+v, bucket %q", r.MyLastDecision, r.Bucket)
	}
}

// Each of the next four tests fails for a change that both halves' other tests let through: the order of the
// sections, the order inside one, and the two thresholds at their exact edge.
func TestReviewsSortByBucketPriorityThenNewestHeadFirst(t *testing.T) {
	mk := func(number int, head time.Duration, with ...obj) *pullRequest {
		return pr(t, over(obj{
			"number": number, "createdAt": before(40 * day),
			"commits":       nodes(commitNode(obj{"committedDate": before(head)})),
			"timelineItems": nodes(requestEventAt(userRequest(viewer), 30*day)),
		}, with...))
	}
	never := mk(1, 9*day)
	changedOld := mk(2, 8*day, obj{"reviews": nodes(reviewAt(viewer, "APPROVED", 20*day))})
	changedNew := mk(3, day, obj{"reviews": nodes(reviewAt(viewer, "APPROVED", 20*day))})
	blocked := mk(4, 15*day, obj{"reviews": nodes(reviewAt(viewer, "CHANGES_REQUESTED", 10*day))})
	teamOnly := mk(5, 2*day, obj{"timelineItems": nodes(requestEventAt(teamRequest("platform"), 30*day))})

	q := classified(t, "reviews", []*pullRequest{teamOnly, changedOld, blocked, changedNew, never}, nil)
	var buckets []string
	var numbers []int
	for _, r := range q.Reviews {
		buckets = append(buckets, r.Bucket)
		numbers = append(numbers, r.Number)
	}
	if want := []string{NeverReviewed, ChangedSinceReview, ChangedSinceReview, BlockedOnAuthor, TeamOnly}; !reflect.DeepEqual(buckets, want) {
		t.Errorf("buckets = %v", buckets)
	}
	// Inside a bucket the newest head comes first.
	if !reflect.DeepEqual(numbers[1:3], []int{3, 2}) {
		t.Errorf("the two that changed = %v", numbers[1:3])
	}
}

func TestTheModelPassFiresAboveThreeNonMergeCommitsAndNotAtThree(t *testing.T) {
	withCommits := func(n int) Review {
		var list []obj
		for i := range n {
			list = append(list, commitNode(obj{"oid": "c" + string(rune('0'+i)), "committedDate": before(time.Duration(n-i) * hour)}))
		}
		return classifyReview(pr(t, obj{
			"createdAt":     before(40 * day),
			"timelineItems": nodes(requestEventAt(userRequest(viewer), 30*day)),
			"reviews":       nodes(reviewAt(viewer, "APPROVED", day)),
			"commits":       nodes(list...),
		}), viewer)
	}
	if three := withCommits(3); three.NonMergeCount != 3 || three.NeedsModelPass {
		t.Errorf("three commits: %+v", three)
	}
	if !withCommits(4).NeedsModelPass {
		t.Error("four commits do not fire")
	}
}

func TestAnUnresponsiveReviewerFiresAtExactlyTheThresholdAndNotBelow(t *testing.T) {
	at := func(d time.Duration) []Waiting {
		return classifyMine(pr(t, obj{
			"reviewRequests": nodes(userRequest("osric")),
			"timelineItems":  nodes(requestEventAt(userRequest("osric"), d)),
		}), viewer, float64(t0.UnixMilli())).Signals.UnresponsiveReviewers
	}
	if len(at(2*day)) != 0 {
		t.Error("two days fire")
	}
	if three := at(3 * day); len(three) != 1 || three[0].Days != 3 {
		t.Errorf("three days: %+v", three)
	}
}

func TestBlockedOnAuthorHoldsWhenTheHeadLandsExactlyAtTheBlockingReview(t *testing.T) {
	at := func(head time.Duration) string {
		return classifyReview(pr(t, obj{
			"createdAt":     before(40 * day),
			"timelineItems": nodes(requestEventAt(userRequest(viewer), 30*day)),
			"reviews":       nodes(reviewAt(viewer, "CHANGES_REQUESTED", 5*day)),
			"commits":       nodes(commitNode(obj{"committedDate": before(head)})),
		}), viewer).Bucket
	}
	if got := at(5 * day); got != BlockedOnAuthor {
		t.Errorf("at the same time: %q", got)
	}
	if got := at(6 * day); got != BlockedOnAuthor {
		t.Errorf("before it: %q", got)
	}
	if got := at(4 * day); got != ChangedSinceReview {
		t.Errorf("after it: %q", got)
	}
}

func TestATeamReviewerIsChasedAndAReRequestRestartsTheClock(t *testing.T) {
	now := float64(t0.UnixMilli())
	teamOnly := classifyMine(pr(t, obj{
		"reviewRequests": nodes(teamRequest("platform")),
		"timelineItems":  nodes(requestEventAt(teamRequest("platform"), 9*day)),
	}), viewer, now).Signals.UnresponsiveReviewers
	if got := waitingNames(teamOnly); !reflect.DeepEqual(got, []string{"team/platform"}) {
		t.Errorf("a team: %v", got)
	}
	// Reviewed once, and asked again after a fix: the clock starts again.
	reRequested := classifyMine(pr(t, obj{
		"reviewRequests": nodes(userRequest("osric")),
		"timelineItems":  nodes(requestEventAt(userRequest("osric"), 20*day), requestEventAt(userRequest("osric"), 8*day)),
		"reviews":        nodes(reviewAt("osric", "COMMENTED", 15*day)),
	}), viewer, now).Signals.UnresponsiveReviewers
	if got := waitingNames(reRequested); !reflect.DeepEqual(got, []string{"osric"}) || reRequested[0].Days != 8 {
		t.Errorf("asked again: %+v", reRequested)
	}
	// Answered after the latest request.
	answered := classifyMine(pr(t, obj{
		"reviewRequests": nodes(userRequest("osric")),
		"timelineItems":  nodes(requestEventAt(userRequest("osric"), 8*day)),
		"reviews":        nodes(reviewAt("osric", "COMMENTED", 2*day)),
	}), viewer, now).Signals.UnresponsiveReviewers
	if len(answered) != 0 {
		t.Errorf("answered: %+v", answered)
	}
}

func TestReviewsSinceLastPushCountsReviewersNotThreadReplies(t *testing.T) {
	m := classifyMine(pr(t, obj{
		"commits": nodes(commitNode(obj{"committedDate": before(3 * day)})),
		"reviews": nodes(
			reviewAt("tmerle", "COMMENTED", 2*day),
			reviewAt("tmerle", "COMMENTED", 2*day-hour),
			reviewAt("tmerle", "COMMENTED", 2*day-2*hour),
			reviewAt("tgenz", "CHANGES_REQUESTED", day),
		),
	}), viewer, float64(t0.UnixMilli()))
	if m.Signals.ReviewsSinceLastPush != 2 {
		t.Errorf("reviews since the last push = %d, and three replies from one person count once", m.Signals.ReviewsSinceLastPush)
	}
}

// The three shapes that made a pushed pull request vanish. Each ends with a reply in a thread and no push
// after it, so an anchor at the last review of any state leaves the head looking unchanged. The anchor MUST
// be the last decision, or the opening of the pull request with none.
func TestAPushFollowedByAnyThreadReplyStillSurfaces(t *testing.T) {
	shape := func(reviews ...obj) Review {
		return classifyReview(pr(t, obj{
			"createdAt":     before(30 * day),
			"timelineItems": nodes(requestEventAt(userRequest(viewer), 25*day)),
			"commits":       nodes(commitNode(obj{"committedDate": before(5 * day)})),
			"reviews":       nodes(reviews...),
		}), viewer)
	}
	requestedThenReplied := shape(reviewAt(viewer, "CHANGES_REQUESTED", 10*day), reviewAt(viewer, "COMMENTED", 2*day))
	if requestedThenReplied.Bucket != ChangedSinceReview || len(requestedThenReplied.CommitsSinceReview) != 1 {
		t.Errorf("asked for changes, then replied: %+v", requestedThenReplied)
	}
	// A push against a standing request for changes asks for a diff read at any count of commits.
	if !requestedThenReplied.NeedsModelPass {
		t.Error("a push against a standing request for changes asks for no diff read")
	}
	if got := shape(reviewAt(viewer, "APPROVED", 10*day), reviewAt(viewer, "COMMENTED", 2*day)).Bucket; got != ChangedSinceReview {
		t.Errorf("approved, then replied: %q", got)
	}
	// With no decision ever, the anchor is the opening, so the commits still show. The entry is not
	// never_reviewed, because the viewer did look.
	commentOnly := shape(reviewAt(viewer, "COMMENTED", 2*day))
	if commentOnly.Bucket != ChangedSinceReview || commentOnly.MyLastDecision != nil {
		t.Errorf("comments only: %+v", commentOnly)
	}
}

// never_reviewed means "I have not looked at this". A pull request that the viewer left comments on MUST NOT
// stand under it.
func TestACommentOnlyReviewKeepsAPROutOfNeverReviewed(t *testing.T) {
	shape := func(reviews ...obj) string {
		return classifyReview(pr(t, obj{
			"createdAt":     before(30 * day),
			"timelineItems": nodes(requestEventAt(userRequest(viewer), 25*day)),
			"commits":       nodes(commitNode(obj{"committedDate": before(20 * day)})),
			"reviews":       nodes(reviews...),
		}), viewer).Bucket
	}
	if got := shape(reviewAt(viewer, "COMMENTED", 2*day)); got == NeverReviewed {
		t.Error("a pull request with the viewer's comments stands under never_reviewed")
	}
	if got := shape(); got != NeverReviewed {
		t.Errorf("a pull request that the viewer never touched: %q", got)
	}
}

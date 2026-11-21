package queue

import (
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// The classification of a queue. It is a port of the queue script's classify.js: the same rules, in the same
// order, with the same keys in what it prints. It does no I/O and reads no clock. The time is handed in.

const (
	dayMs = 86_400_000
	// unresponsiveDays is how long a requested reviewer may stay silent before the entry says so.
	unresponsiveDays = 3
	// modelPassCommits is the count of commits since a review above which a commit log is no longer readable
	// on its own, and the caller reads the diff.
	modelPassCommits = 3
)

// The buckets of a review entry, in the order that the queue lists them.
const (
	NeverReviewed      = "never_reviewed"
	ChangedSinceReview = "changed_since_review"
	BlockedOnAuthor    = "blocked_on_author"
	Clear              = "clear"
	TeamOnly           = "team_only"
)

var bucketOrder = []string{NeverReviewed, ChangedSinceReview, BlockedOnAuthor, Clear, TeamOnly}

// pullRequest is one pull request as the detail call returns it. A field that GitHub can leave null is a
// pointer.
type pullRequest struct {
	Number         int     `json:"number"`
	Title          *string `json:"title"`
	URL            string  `json:"url"`
	CreatedAt      string  `json:"createdAt"`
	UpdatedAt      string  `json:"updatedAt"`
	Additions      int     `json:"additions"`
	Deletions      int     `json:"deletions"`
	ChangedFiles   *int    `json:"changedFiles"`
	ReviewDecision *string `json:"reviewDecision"`
	Mergeable      *string `json:"mergeable"`
	IsDraft        *bool   `json:"isDraft"`
	Repository     *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Author  *actor `json:"author"`
	Commits *struct {
		Nodes []*struct {
			Commit *commit `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
	Reviews *struct {
		Nodes []*review `json:"nodes"`
	} `json:"reviews"`
	ReviewRequests *struct {
		Nodes []*struct {
			RequestedReviewer *reviewer `json:"requestedReviewer"`
		} `json:"nodes"`
	} `json:"reviewRequests"`
	ReviewThreads *struct {
		Nodes []*struct {
			IsResolved *bool `json:"isResolved"`
		} `json:"nodes"`
	} `json:"reviewThreads"`
	TimelineItems *struct {
		Nodes []*requestEvent `json:"nodes"`
	} `json:"timelineItems"`
}

type actor struct {
	Login string `json:"login"`
}

type commit struct {
	OID             string `json:"oid"`
	CommittedDate   string `json:"committedDate"`
	MessageHeadline string `json:"messageHeadline"`
	Parents         *struct {
		TotalCount int `json:"totalCount"`
	} `json:"parents"`
	Authors *struct {
		Nodes []*struct {
			User *actor `json:"user"`
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"authors"`
	StatusCheckRollup *struct {
		State string `json:"state"`
	} `json:"statusCheckRollup"`
}

type review struct {
	Author      *actor `json:"author"`
	State       string `json:"state"`
	SubmittedAt string `json:"submittedAt"`
}

// reviewer is who a review was asked of: a User, a Team or a Bot. A Bot has no login and no slug, so the
// type's name is the only thing that tells the three apart.
type reviewer struct {
	Typename string `json:"__typename"`
	Login    string `json:"login"`
	Slug     string `json:"slug"`
}

type requestEvent struct {
	CreatedAt         string    `json:"createdAt"`
	RequestedReviewer *reviewer `json:"requestedReviewer"`
}

// parseTime is JavaScript's Date.parse for the forms that GitHub and the tests use: a date and a time in
// UTC, with or without a fraction of a second, or with an offset. It returns milliseconds, and NaN for a
// text that is no such time. NaN compares false with everything, as it does in JavaScript, so a time that
// cannot be read never counts as before or after another.
func parseTime(text string) float64 {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02"} {
		if t, err := time.Parse(layout, text); err == nil {
			return float64(t.UnixMilli())
		}
	}
	return math.NaN()
}

func (pr *pullRequest) commits() []*commit {
	if pr.Commits == nil {
		return nil
	}
	var out []*commit
	for _, n := range pr.Commits.Nodes {
		if n != nil && n.Commit != nil {
			out = append(out, n.Commit)
		}
	}
	return out
}

// head is the newest commit. The detail call asks for the last hundred, oldest first.
func (pr *pullRequest) head() *commit {
	commits := pr.commits()
	if len(commits) == 0 {
		return nil
	}
	return commits[len(commits)-1]
}

// submittedReviews leaves out a review with no time. That is the viewer's own draft, which nobody else can
// see, and it MUST NOT count as a review.
func (pr *pullRequest) submittedReviews() []*review {
	if pr.Reviews == nil {
		return nil
	}
	var out []*review
	for _, r := range pr.Reviews.Nodes {
		if r != nil && r.SubmittedAt != "" {
			out = append(out, r)
		}
	}
	return out
}

func (pr *pullRequest) requestedReviewers() []*reviewer {
	if pr.ReviewRequests == nil {
		return nil
	}
	var out []*reviewer
	for _, n := range pr.ReviewRequests.Nodes {
		if n != nil && n.RequestedReviewer != nil {
			out = append(out, n.RequestedReviewer)
		}
	}
	return out
}

func (pr *pullRequest) requestEvents() []*requestEvent {
	if pr.TimelineItems == nil {
		return nil
	}
	var out []*requestEvent
	for _, e := range pr.TimelineItems.Nodes {
		if e != nil && e.CreatedAt != "" {
			out = append(out, e)
		}
	}
	return out
}

func userLogin(r *reviewer) string {
	if r == nil || r.Typename != "User" {
		return ""
	}
	return r.Login
}

func isTeam(r *reviewer) bool { return r != nil && r.Typename == "Team" }

// GitHub keeps a CHANGES_REQUESTED standing until the same reviewer approves or the review is dismissed. A
// COMMENTED does not clear it, and GitHub makes one for every reply in a thread.
func decisive(r *review) bool {
	return r != nil && (r.State == "APPROVED" || r.State == "CHANGES_REQUESTED")
}

// latest returns the review with the latest time. Of two with the same time, the later in the list wins.
func latest(list []*review) *review {
	var best *review
	for _, r := range list {
		if best == nil || parseTime(r.SubmittedAt) >= parseTime(best.SubmittedAt) {
			best = r
		}
	}
	return best
}

func by(login string) func(*review) bool {
	return func(r *review) bool { return r.Author != nil && r.Author.Login == login }
}

func keep(list []*review, ok func(*review) bool) []*review {
	var out []*review
	for _, r := range list {
		if ok(r) {
			out = append(out, r)
		}
	}
	return out
}

// Two questions about the viewer's reviews. The last review, of any state, says when the viewer last looked.
// The last decision says whether an approval or a request for changes still stands.
func (pr *pullRequest) myLastReview(viewer string) *review {
	return latest(keep(pr.submittedReviews(), by(viewer)))
}

func (pr *pullRequest) myLastDecision(viewer string) *review {
	return latest(keep(keep(pr.submittedReviews(), by(viewer)), decisive))
}

// assignment says how the viewer was asked. The pending requests list only those that nobody answered yet:
// a review removes the viewer's own. So a pull request that the viewer has reviewed shows no request, and a
// direct ask is read from the timeline's events, with the pending list as a second source.
func (pr *pullRequest) assignment(viewer string) string {
	pending, events := pr.requestedReviewers(), pr.requestEvents()
	if slices.ContainsFunc(events, func(e *requestEvent) bool { return userLogin(e.RequestedReviewer) == viewer }) {
		return "direct"
	}
	if slices.ContainsFunc(pending, func(r *reviewer) bool { return userLogin(r) == viewer }) {
		return "direct"
	}
	if slices.ContainsFunc(pending, isTeam) || slices.ContainsFunc(events, func(e *requestEvent) bool { return isTeam(e.RequestedReviewer) }) {
		return "team"
	}
	return "none"
}

func (c *commit) author() *string {
	if c.Authors == nil {
		return nil
	}
	for _, a := range c.Authors.Nodes {
		if a == nil {
			continue
		}
		if a.User != nil && a.User.Login != "" {
			return &a.User.Login
		}
		if a.Name != "" {
			return &a.Name
		}
		return nil
	}
	return nil
}

// Stamp is a review's state and its time.
type Stamp struct {
	State string
	At    string
}

// Size is how much a pull request changes.
type Size struct {
	Additions int
	Deletions int
	// Files is nil when GitHub gave no count.
	Files *int
}

// Commit is one commit that landed after the viewer's last decision.
type Commit struct {
	SHA     string
	Date    string
	Author  *string
	Subject string
	IsMerge bool
}

// Review is one pull request that waits on the viewer's review.
type Review struct {
	// Repo is owner/name. It is nil for a pull request that names no repository.
	Repo   *string
	Number int
	Title  *string
	URL    string
	Author *string
	// Bucket is one of the five buckets, and Assignment is direct, team or none.
	Bucket         string
	Assignment     string
	MyLastReview   *Stamp
	MyLastDecision *Stamp
	// HeadCommittedAt is the time of the newest commit, or nil with no commit.
	HeadCommittedAt    *string
	Size               Size
	CommitsSinceReview []Commit
	NonMergeCount      int
	// NeedsModelPass says that the diff since the viewer's review is worth a read.
	NeedsModelPass bool
}

func repoOf(pr *pullRequest) *string {
	if pr.Repository == nil {
		return nil
	}
	return &pr.Repository.NameWithOwner
}

func stamp(r *review) *Stamp {
	if r == nil {
		return nil
	}
	return &Stamp{State: r.State, At: r.SubmittedAt}
}

func classifyReview(pr *pullRequest, viewer string) Review {
	assignment := pr.assignment(viewer)
	last := pr.myLastReview(viewer)
	decision := pr.myLastDecision(viewer)
	head := pr.head()
	headAt := math.NaN()
	if head != nil {
		headAt = parseTime(head.CommittedDate)
	}

	// The anchor is the viewer's last decision, and not the last review: GitHub makes a COMMENTED review for
	// every reply in a thread, and typing is not reading. With no decision the anchor is when the pull request
	// was opened, and then the start of time, so that a pull request with no review still shows its commits.
	anchorAt := 0.0
	switch {
	case decision != nil:
		anchorAt = parseTime(decision.SubmittedAt)
	case pr.CreatedAt != "":
		anchorAt = parseTime(pr.CreatedAt)
	}
	blocking := decision != nil && decision.State == "CHANGES_REQUESTED"
	blockingAt := math.NaN()
	if blocking {
		blockingAt = parseTime(decision.SubmittedAt)
	}

	var bucket string
	switch {
	case assignment == "team":
		bucket = TeamOnly
	case last == nil:
		bucket = NeverReviewed
	case blocking && head != nil && headAt <= blockingAt:
		bucket = BlockedOnAuthor
	case head != nil && headAt > anchorAt:
		bucket = ChangedSinceReview
	default:
		bucket = Clear
	}

	// The commits are counted from the anchor that the bucket used, or the count would contradict the label
	// that it stands beside.
	since := []Commit{}
	nonMerge := 0
	for _, c := range pr.commits() {
		if !(parseTime(c.CommittedDate) > anchorAt) {
			continue
		}
		merge := c.Parents != nil && c.Parents.TotalCount > 1
		if !merge {
			nonMerge++
		}
		since = append(since, Commit{SHA: c.OID, Date: c.CommittedDate, Author: c.author(), Subject: c.MessageHeadline, IsMerge: merge})
	}

	out := Review{
		Repo: repoOf(pr), Number: pr.Number, Title: pr.Title, URL: pr.URL,
		Bucket: bucket, Assignment: assignment,
		MyLastReview: stamp(last), MyLastDecision: stamp(decision),
		Size:               Size{Additions: pr.Additions, Deletions: pr.Deletions, Files: pr.ChangedFiles},
		CommitsSinceReview: since, NonMergeCount: nonMerge,
		// Only a changed_since_review entry has a new diff to read. A blocked_on_author entry has the same
		// standing request for changes, and nothing pushed since it.
		NeedsModelPass: bucket == ChangedSinceReview && (nonMerge > modelPassCommits || blocking),
	}
	if pr.Author != nil {
		out.Author = &pr.Author.Login
	}
	if head != nil {
		out.HeadCommittedAt = &head.CommittedDate
	}
	return out
}

// Waiting is a reviewer who was asked and has not answered.
type Waiting struct {
	// Reviewer is a login, or team/<slug> for a team.
	Reviewer    string
	RequestedAt string
	Days        int
}

// Signals are what a pull request of the viewer's own needs.
type Signals struct {
	ReadyToMerge             bool
	CIFailing                bool
	HasConflicts             bool
	ReviewsSinceLastPush     int
	UnresolvedThreads        int
	ChangesRequestedStanding bool
	UnresponsiveReviewers    []Waiting
}

// Own is one open pull request of the viewer's own.
type Own struct {
	Repo    *string
	Number  int
	URL     string
	Title   *string
	IsDraft bool
	// StaleDays is the whole days since the last update. It is nil when that time cannot be read.
	StaleDays *int
	Signals   Signals
}

// reviewerKey names a reviewer who can be chased. Teams are chased like people. A Bot and the other kinds
// have no name to chase.
func reviewerKey(r *reviewer) string {
	switch {
	case r == nil:
		return ""
	case r.Typename == "User":
		return r.Login
	case r.Typename == "Team" && r.Slug != "":
		return "team/" + r.Slug
	}
	return ""
}

// days is JavaScript's Math.floor of the days between two times, and ok is false when one of them is NaN.
func days(nowMs, at float64) (n int, ok bool) {
	d := math.Floor((nowMs - at) / dayMs)
	if math.IsNaN(d) {
		return 0, false
	}
	return int(d), true
}

func classifyMine(pr *pullRequest, viewer string, nowMs float64) Own {
	head := pr.head()
	headAt := math.NaN()
	rollup := ""
	if head != nil {
		headAt = parseTime(head.CommittedDate)
		if head.StatusCheckRollup != nil {
			rollup = head.StatusCheckRollup.State
		}
	}

	others := keep(pr.submittedReviews(), func(r *review) bool { return r.Author != nil && r.Author.Login != viewer })
	// Distinct reviewers, and not reviews: GitHub makes a review for each reply in a thread, so one person
	// who answers four threads would count as four.
	sincePush := map[string]bool{}
	if head != nil {
		for _, r := range others {
			if parseTime(r.SubmittedAt) > headAt {
				sincePush[r.Author.Login] = true
			}
		}
	}

	// The latest decisive review of each author. Per author, so that a later approval by somebody else does
	// not hide a standing block. Decisive only, so that the blocker's own reply does not hide it either.
	lastDecision := map[string]*review{}
	for _, r := range keep(others, decisive) {
		if prev := lastDecision[r.Author.Login]; prev == nil || parseTime(r.SubmittedAt) >= parseTime(prev.SubmittedAt) {
			lastDecision[r.Author.Login] = r
		}
	}
	standing := false
	for _, r := range lastDecision {
		standing = standing || r.State == "CHANGES_REQUESTED"
	}

	// The latest review of each reviewer, so that a second request after a fix starts the clock again and is
	// not answered by a review from before it.
	reviewedAt := map[string]string{}
	for _, r := range others {
		if prev, ok := reviewedAt[r.Author.Login]; !ok || parseTime(r.SubmittedAt) > parseTime(prev) {
			reviewedAt[r.Author.Login] = r.SubmittedAt
		}
	}
	requestedAt := map[string]string{}
	for _, e := range pr.requestEvents() {
		key := reviewerKey(e.RequestedReviewer)
		if key == "" {
			continue
		}
		if prev, ok := requestedAt[key]; !ok || parseTime(e.CreatedAt) > parseTime(prev) {
			requestedAt[key] = e.CreatedAt
		}
	}
	unresponsive := []Waiting{}
	for _, r := range pr.requestedReviewers() {
		key := reviewerKey(r)
		at, asked := requestedAt[key]
		if key == "" || !asked {
			continue
		}
		if answered, ok := reviewedAt[key]; ok && parseTime(answered) > parseTime(at) {
			continue
		}
		if n, ok := days(nowMs, parseTime(at)); ok && n >= unresponsiveDays {
			unresponsive = append(unresponsive, Waiting{Reviewer: key, RequestedAt: at, Days: n})
		}
	}

	unresolved := 0
	if pr.ReviewThreads != nil {
		for _, t := range pr.ReviewThreads.Nodes {
			if t != nil && t.IsResolved != nil && !*t.IsResolved {
				unresolved++
			}
		}
	}

	out := Own{
		Repo: repoOf(pr), Number: pr.Number, URL: pr.URL, Title: pr.Title,
		IsDraft: pr.IsDraft != nil && *pr.IsDraft,
		Signals: Signals{
			// A mergeable state of UNKNOWN means that GitHub is still working it out, and no rollup means that
			// no check is set up. Neither is evidence, so neither makes a pull request ready or failing.
			ReadyToMerge:             is(pr.ReviewDecision, "APPROVED") && rollup == "SUCCESS" && is(pr.Mergeable, "MERGEABLE"),
			CIFailing:                rollup == "FAILURE" || rollup == "ERROR",
			HasConflicts:             is(pr.Mergeable, "CONFLICTING"),
			ReviewsSinceLastPush:     len(sincePush),
			UnresolvedThreads:        unresolved,
			ChangesRequestedStanding: standing,
			UnresponsiveReviewers:    unresponsive,
		},
	}
	if n, ok := days(nowMs, parseTime(pr.UpdatedAt)); ok {
		out.StaleDays = &n
	}
	return out
}

func is(value *string, want string) bool { return value != nil && *value == want }

// withinOrgs keeps the pull requests whose owner is one of the organizations. It is the second of two locks
// on the boundary of the search. An empty list drops everything: a lock that opens when its input is empty
// is no lock.
func withinOrgs(prs []*pullRequest, orgs []string) []*pullRequest {
	var out []*pullRequest
	for _, pr := range prs {
		if pr == nil || pr.Repository == nil {
			continue
		}
		owner, _, found := strings.Cut(pr.Repository.NameWithOwner, "/")
		if !found {
			continue
		}
		if slices.ContainsFunc(orgs, func(o string) bool { return strings.EqualFold(o, owner) }) {
			out = append(out, pr)
		}
	}
	return out
}

func reviewRank(r Review) int {
	if i := slices.Index(bucketOrder, r.Bucket); i >= 0 {
		return i
	}
	return len(bucketOrder)
}

// A pull request that is ready to merge and one whose reviewer is silent are the two that nobody tracks, and
// the two that most change what the viewer does next.
func mineRank(m Own) int {
	s := m.Signals
	switch {
	case s.ReadyToMerge:
		return 0
	case len(s.UnresponsiveReviewers) > 0:
		return 1
	case s.ChangesRequestedStanding || s.CIFailing || s.HasConflicts:
		return 2
	}
	return 3
}

// noHead is the time that stands for a pull request with no commit when reviews are ordered, so that such a
// pull request comes last in its bucket. The script's Date.parse(0) gives the first day of 2000 in the
// machine's zone. This is that day in UTC, on every machine.
const noHead = 946684800000

// Queue is a classified queue. Reviews is nil for a queue that was asked for the viewer's own pull requests
// only, and Mine is nil for one that was asked for the reviews only. A section that was asked for and is
// empty is an empty list.
type Queue struct {
	GeneratedAt string
	Viewer      string
	Orgs        []string
	Reviews     []Review
	Mine        []Own
}

// envelope is the raw material of a classification: who asks, where, when, and the pull requests that the
// searches found.
type envelope struct {
	viewer      string
	orgs        []string
	generatedAt string
	// only is reviews, mine or all.
	only    string
	reviews []*pullRequest
	mine    []*pullRequest
}

// errNoOrgs is the classifier's refusal of a queue with no boundary.
var errNoOrgs = errors.New("classify: envelope has no orgs — the list of organizations is a scope boundary and MUST be supplied")

// classify turns the raw pull requests into a queue. The present time is the envelope's own.
func classify(e envelope) (*Queue, error) {
	if len(e.orgs) == 0 {
		return nil, errNoOrgs
	}
	nowMs := parseTime(e.generatedAt)
	q := &Queue{GeneratedAt: e.generatedAt, Viewer: e.viewer, Orgs: e.orgs}
	if e.only == "reviews" || e.only == "all" {
		q.Reviews = []Review{}
		for _, pr := range withinOrgs(e.reviews, e.orgs) {
			q.Reviews = append(q.Reviews, classifyReview(pr, e.viewer))
		}
		headAt := func(r Review) float64 {
			if r.HeadCommittedAt == nil || *r.HeadCommittedAt == "" {
				return noHead
			}
			return parseTime(*r.HeadCommittedAt)
		}
		// By bucket, and inside a bucket the newest head first. The sort is stable, as Node's is.
		slices.SortStableFunc(q.Reviews, func(a, b Review) int {
			if d := reviewRank(a) - reviewRank(b); d != 0 {
				return d
			}
			return sign(headAt(b) - headAt(a))
		})
	}
	if e.only == "mine" || e.only == "all" {
		q.Mine = []Own{}
		for _, pr := range withinOrgs(e.mine, e.orgs) {
			q.Mine = append(q.Mine, classifyMine(pr, e.viewer, nowMs))
		}
		slices.SortStableFunc(q.Mine, func(a, b Own) int {
			if d := mineRank(a) - mineRank(b); d != 0 {
				return d
			}
			if a.StaleDays == nil || b.StaleDays == nil {
				return 0
			}
			return *b.StaleDays - *a.StaleDays
		})
	}
	return q, nil
}

// sign turns a difference into -1, 0 or 1. NaN is 0, as it is for a comparison in Node's sort.
func sign(d float64) int {
	switch {
	case d < 0:
		return -1
	case d > 0:
		return 1
	}
	return 0
}

// JSON writes the queue as the script prints it: the keys in the script's order, with an indent of two, and
// a newline at the end.
func (q *Queue) JSON() []byte {
	out := jscompat.Object{
		{Key: "generated_at", Value: q.GeneratedAt},
		{Key: "viewer", Value: q.Viewer},
		{Key: "orgs", Value: q.Orgs},
	}
	if q.Reviews != nil {
		list := make([]jscompat.Object, len(q.Reviews))
		for i, r := range q.Reviews {
			list[i] = r.object()
		}
		out = append(out, jscompat.Member{Key: "reviews", Value: list})
	}
	if q.Mine != nil {
		list := make([]jscompat.Object, len(q.Mine))
		for i, m := range q.Mine {
			list[i] = m.object()
		}
		out = append(out, jscompat.Member{Key: "mine", Value: list})
	}
	return append(jscompat.Marshal(out), '\n')
}

// text is a text that can be null.
func text(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func (s *Stamp) object() any {
	if s == nil {
		return nil
	}
	return jscompat.Object{{Key: "state", Value: s.State}, {Key: "at", Value: s.At}}
}

func (r Review) object() jscompat.Object {
	commits := make([]jscompat.Object, len(r.CommitsSinceReview))
	for i, c := range r.CommitsSinceReview {
		commits[i] = jscompat.Object{
			{Key: "sha", Value: c.SHA},
			{Key: "date", Value: c.Date},
			{Key: "author", Value: text(c.Author)},
			{Key: "subject", Value: c.Subject},
			{Key: "is_merge", Value: c.IsMerge},
		}
	}
	var files any
	if r.Size.Files != nil {
		files = *r.Size.Files
	}
	return jscompat.Object{
		{Key: "repo", Value: text(r.Repo)},
		{Key: "number", Value: r.Number},
		{Key: "title", Value: text(r.Title)},
		{Key: "url", Value: r.URL},
		{Key: "author", Value: text(r.Author)},
		{Key: "bucket", Value: r.Bucket},
		{Key: "assignment", Value: r.Assignment},
		{Key: "my_last_review", Value: r.MyLastReview.object()},
		{Key: "my_last_decision", Value: r.MyLastDecision.object()},
		{Key: "head_committed_at", Value: text(r.HeadCommittedAt)},
		{Key: "size", Value: jscompat.Object{
			{Key: "additions", Value: r.Size.Additions},
			{Key: "deletions", Value: r.Size.Deletions},
			{Key: "files", Value: files},
		}},
		{Key: "commits_since_review", Value: commits},
		{Key: "non_merge_count", Value: r.NonMergeCount},
		{Key: "needs_model_pass", Value: r.NeedsModelPass},
	}
}

func (m Own) object() jscompat.Object {
	waiting := make([]jscompat.Object, len(m.Signals.UnresponsiveReviewers))
	for i, w := range m.Signals.UnresponsiveReviewers {
		waiting[i] = jscompat.Object{
			{Key: "reviewer", Value: w.Reviewer},
			{Key: "requested_at", Value: w.RequestedAt},
			{Key: "days", Value: w.Days},
		}
	}
	var stale any
	if m.StaleDays != nil {
		stale = *m.StaleDays
	}
	s := m.Signals
	return jscompat.Object{
		{Key: "repo", Value: text(m.Repo)},
		{Key: "number", Value: m.Number},
		{Key: "url", Value: m.URL},
		{Key: "title", Value: text(m.Title)},
		{Key: "is_draft", Value: m.IsDraft},
		{Key: "stale_days", Value: stale},
		{Key: "signals", Value: jscompat.Object{
			{Key: "ready_to_merge", Value: s.ReadyToMerge},
			{Key: "ci_failing", Value: s.CIFailing},
			{Key: "has_conflicts", Value: s.HasConflicts},
			{Key: "reviews_since_last_push", Value: s.ReviewsSinceLastPush},
			{Key: "unresolved_threads", Value: s.UnresolvedThreads},
			{Key: "changes_requested_standing", Value: s.ChangesRequestedStanding},
			{Key: "unresponsive_reviewers", Value: waiting},
		}},
	}
}

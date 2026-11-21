package queue

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// These are the cases of the queue script's report.test.js, with the same entries and the same expected
// text. The layout is a contract of the skill, so whitespace counts.

func str(s string) *string { return &s }
func num(n int) *int       { return &n }

func pullURL(repo string, n int) string {
	return "https://github.com/acme-internal/" + repo + "/pull/" + strconv.Itoa(n)
}

func entry(change func(r *Review)) Review {
	r := Review{
		Repo: str("acme-internal/alpha-platform"), Number: 720, Title: str("Add the thing"),
		URL: pullURL("alpha-platform", 720), Author: str("fern-mcgruder"),
		Bucket: NeverReviewed, Assignment: "direct",
		HeadCommittedAt:    str("2026-08-28T14:37:18Z"),
		Size:               Size{Additions: 10, Deletions: 2, Files: num(3)},
		CommitsSinceReview: []Commit{},
	}
	if change != nil {
		change(&r)
	}
	return r
}

func mineEntry(change func(m *Own)) Own {
	m := Own{
		Repo: str("acme/acme-marketplace"), Number: 35,
		URL:       "https://github.com/acme/acme-marketplace/pull/35",
		Title:     str("feat(prototypes): add the pr-queue skill"),
		StaleDays: num(0),
		Signals:   Signals{UnresponsiveReviewers: []Waiting{}},
	}
	if change != nil {
		change(&m)
	}
	return m
}

// queueOf is shaped like a real morning's queue, and every name, repository and key in it is made up. The
// order inside a section is the order that the classifier hands over, so this order is the printed order.
func queueOf() []Review {
	return []Review{
		entry(func(r *Review) {
			r.Number, r.Title, r.URL, r.Author = 720, str("feat: NAV-304 beacon domain SSE route (2/3)"), pullURL("alpha-platform", 720), str("fern-mcgruder")
			r.Size = Size{3235, 187, num(32)}
		}),
		entry(func(r *Review) {
			r.Repo, r.Number, r.Title = str("acme-internal/alpha-platform"), 330, str("HELM-271 paginate Spyglass brand filter")
			r.URL, r.Author, r.Size = pullURL("alpha-platform", 330), str("sable-fairbanks"), Size{562, 7, num(9)}
		}),
		entry(func(r *Review) {
			r.Repo, r.Number = str("acme-internal/bravo-platform"), 825
			r.Title = str("feat(coder): KEEL-406 workspace sizing + KEEL-405/408/409 follow-ups")
			r.URL, r.Author, r.Bucket = pullURL("bravo-platform", 825), str("brackenoak"), ChangedSinceReview
			r.MyLastReview = &Stamp{"COMMENTED", "2026-08-27T15:56:04Z"}
			r.Size, r.NonMergeCount = Size{393, 60, num(7)}, 3
		}),
		entry(func(r *Review) {
			r.Repo, r.Number, r.Title = str("acme/acme-marketplace"), 33, str("scope # comment files and cap length")
			r.URL, r.Author, r.Bucket = "https://github.com/acme/acme-marketplace/pull/33", str("bmarsh"), ChangedSinceReview
			r.MyLastReview = &Stamp{"APPROVED", "2026-08-27T18:00:00Z"}
			r.MyLastDecision = &Stamp{"APPROVED", "2026-08-27T18:00:00Z"}
			r.Size, r.NonMergeCount = Size{60, 16, num(2)}, 0
		}),
		entry(func(r *Review) {
			r.Number, r.Title = 654, str("MAST-351 Video Partner Integrations consent UI")
			r.URL, r.Author = pullURL("alpha-platform", 654), str("wendel-fairweather")
			r.Bucket, r.Assignment = ChangedSinceReview, "none"
			r.MyLastReview = &Stamp{"COMMENTED", "2026-08-20T10:00:00Z"}
			r.Size, r.NonMergeCount, r.NeedsModelPass = Size{953, 6, num(12)}, 19, true
		}),
		entry(func(r *Review) {
			r.Repo, r.Number, r.Title = str("acme-internal/delta-platform"), 91, str("fix: KEEL-465 verify TLS on install")
			r.URL, r.Author, r.Bucket = pullURL("delta-platform", 91), str("brackenoak"), BlockedOnAuthor
			r.MyLastReview = &Stamp{"CHANGES_REQUESTED", "2026-08-26T09:00:00Z"}
			r.MyLastDecision = &Stamp{"CHANGES_REQUESTED", "2026-08-26T09:00:00Z"}
			r.Size = Size{334, 5, num(7)}
		}),
		entry(func(r *Review) {
			r.Repo, r.Number, r.Title = str("acme-internal/bravo-platform"), 700, str("BRIG-1929 add terraform-resource-placement skill")
			r.URL, r.Author, r.Bucket = pullURL("bravo-platform", 700), str("bmarsh"), Clear
			r.MyLastReview = &Stamp{"APPROVED", "2026-08-27T12:00:00Z"}
			r.MyLastDecision = &Stamp{"APPROVED", "2026-08-27T12:00:00Z"}
		}),
		entry(func(r *Review) {
			r.Repo, r.Number = str("acme-internal/bravo-platform"), 807
			r.Title = str("feat(kubernetes-apps): BRIG-2084 add ARC runner pool for builds")
			r.URL, r.Author, r.Bucket, r.Assignment = pullURL("bravo-platform", 807), str("bmarsh"), TeamOnly, "team"
			r.Size = Size{88, 4, num(6)}
		}),
		entry(func(r *Review) {
			r.Number, r.Title = 586, str("KEEL-283 readiness gate on MSK + topic metadata")
			r.URL, r.Author, r.Bucket, r.Assignment = pullURL("alpha-platform", 586), str("octo-author"), TeamOnly, "team"
			r.Size = Size{120, 30, num(11)}
		}),
	}
}

func mineOf() []Own {
	return []Own{
		mineEntry(func(m *Own) { m.Number, m.Signals.ReadyToMerge = 35, true }),
		mineEntry(func(m *Own) {
			m.Number, m.Title, m.StaleDays = 36, str("KEEL-401 split the ingest worker"), num(5)
			m.Signals.UnresponsiveReviewers = []Waiting{{"osric", "2026-08-23T12:00:00Z", 5}}
		}),
		mineEntry(func(m *Own) {
			m.Number, m.Title = 37, str("KEEL-402 retire the v1 route")
			m.Signals.ChangesRequestedStanding, m.Signals.CIFailing, m.Signals.UnresolvedThreads = true, true, 3
		}),
		mineEntry(func(m *Own) { m.Number, m.Title, m.Signals.CIFailing = 38, str("KEEL-403 bump the base image"), true }),
		mineEntry(func(m *Own) {
			m.Number, m.Title, m.Signals.HasConflicts = 39, str("KEEL-404 widen the cache key"), true
		}),
		mineEntry(func(m *Own) { m.Number, m.Title, m.StaleDays = 40, str("KEEL-405 tidy the fixtures"), num(2) }),
		mineEntry(func(m *Own) {
			m.Number, m.Title, m.StaleDays = 41, str("KEEL-406 the widest line this section can produce"), num(120)
			m.Signals.UnresolvedThreads = 12
			// Not the longest wait first, on purpose: with the list in that order, taking the first would pass,
			// and the search for the longest wait would go untested.
			m.Signals.UnresponsiveReviewers = []Waiting{
				{"osric", "2026-05-02T12:00:00Z", 118},
				{"a-very-long-github-login-here", "2026-05-01T12:00:00Z", 119},
			}
		}),
	}
}

const expectedReviews = `## Waiting on your review (6)

### Never reviewed (2)

- [**alpha-platform#720**](https://github.com/acme-internal/alpha-platform/pull/720) — NAV-304 beacon domain SSE route (2/3)
  fern-mcgruder · +3235/−187, 32 files

- [**alpha-platform#330**](https://github.com/acme-internal/alpha-platform/pull/330) — HELM-271 paginate Spyglass brand filter
  sable-fairbanks · +562/−7, 9 files

### Changed since your review (3)

- [**bravo-platform#825**](https://github.com/acme-internal/bravo-platform/pull/825) — KEEL-406 workspace sizing + KEEL-405/408/409 follow-ups
  brackenoak · +393/−60, 7 files · ` + "`3 commits, you have only commented`" + `

- [**acme-marketplace#33**](https://github.com/acme/acme-marketplace/pull/33) — scope # comment files and cap length
  bmarsh · +60/−16, 2 files · ` + "`merge only — nothing to re-read`" + `

- [**alpha-platform#654**](https://github.com/acme-internal/alpha-platform/pull/654) — MAST-351 Video Partner Integrations consent UI
  wendel-fairweather · +953/−6, 12 files · not asked, you commented
  NOTE-PENDING acme-internal/alpha-platform#654 — one line: what changed since your review

### Blocked on the author (1)

- [**delta-platform#91**](https://github.com/acme-internal/delta-platform/pull/91) — KEEL-465 verify TLS on install
  brackenoak · +334/−5, 7 files · ` + "`their turn — you requested changes`" + `

### Team-only (2)

- [**bravo-platform#807**](https://github.com/acme-internal/bravo-platform/pull/807) — BRIG-2084 add ARC runner pool for builds
- [**alpha-platform#586**](https://github.com/acme-internal/alpha-platform/pull/586) — KEEL-283 readiness gate on MSK + topic metadata`

// rendered prints a list of reviews, and fails the test for a list that the report refuses.
func rendered(t *testing.T, reviews ...Review) string {
	t.Helper()
	out, err := renderReviews(reviews)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func lines(s string) []string { return strings.Split(s, "\n") }

func only(reviews []Review, bucket string) []Review {
	var out []Review
	for _, r := range reviews {
		if r.Bucket == bucket {
			out = append(out, r)
		}
	}
	return out
}

// Whitespace is part of the contract, so this holds every byte: a blank line that is missing, a field that
// moved or a bold mark that was dropped is a real defect.
func TestAFullThreeSectionRenderMatchesByteForByte(t *testing.T) {
	if got := rendered(t, queueOf()...); got != expectedReviews {
		t.Errorf("the report:\n%s\nwant:\n%s", got, expectedReviews)
	}
}

func TestAnEmptySectionPrintsNoHeadingAndAnEmptyQueueSaysNothingWaiting(t *testing.T) {
	onlyTeam := rendered(t, only(queueOf(), TeamOnly)...)
	for _, heading := range []string{"### Never reviewed", "### Changed since your review", "### Blocked on the author"} {
		if strings.Contains(onlyTeam, heading) {
			t.Errorf("a section with no entry prints %q", heading)
		}
	}
	if got := lines(onlyTeam)[0]; got != "## Waiting on your review (0)" {
		t.Errorf("the headline = %q", got)
	}
	if got := rendered(t); got != "nothing waiting on you" {
		t.Errorf("an empty queue = %q", got)
	}
	if got := rendered(t, only(queueOf(), Clear)...); got != "nothing waiting on you" {
		t.Errorf("a queue of clear entries = %q", got)
	}
	// A queue with neither section is a broken classifier, and no clear queue: a run for the viewer's own
	// that lost its list MUST NOT say that the reviews are clear.
	if _, err := Render(&Queue{}); err == nil || !strings.Contains(err.Error(), "neither reviews nor mine") {
		t.Errorf("a queue with neither section: %v", err)
	}
	if _, err := Render(nil); err == nil {
		t.Error("no queue was printed")
	}
}

func TestTheHeadlineCountEqualsTheEntriesListedOutsideTeamOnly(t *testing.T) {
	out := rendered(t, queueOf()...)
	m := regexp.MustCompile(`(?m)^## Waiting on your review \((\d+)\)$`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no headline:\n%s", out)
	}
	above := 0
	for _, l := range lines(out[:strings.Index(out, "### Team-only")]) {
		if strings.HasPrefix(l, "- [") {
			above++
		}
	}
	if headline, _ := strconv.Atoi(m[1]); headline != above || headline != 6 {
		t.Errorf("the headline says %d, and %d entries stand above the team's", headline, above)
	}
}

func TestNeverReviewedCarriesNoStatusSpanChangedSinceReviewDoes(t *testing.T) {
	q := queueOf()
	never := lines(rendered(t, q[0]))
	if never[5] != "  fern-mcgruder · +3235/−187, 32 files" || strings.Contains(never[5], "`") {
		t.Errorf("never reviewed: %q", never[5])
	}
	for want, r := range map[string]Review{
		"· `3 commits, you have only commented`": q[2],
		"· `merge only — nothing to re-read`":    q[3],
		"· `their turn — you requested changes`": q[5],
	} {
		if got := lines(rendered(t, r))[5]; !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	approved := &Stamp{"APPROVED", "2026-08-27T12:00:00Z"}
	commented := &Stamp{"COMMENTED", "2026-08-27T12:00:00Z"}
	for want, r := range map[string]Review{
		"· `1 commit since your approval`": entry(func(r *Review) {
			r.Bucket, r.NonMergeCount, r.MyLastReview, r.MyLastDecision = ChangedSinceReview, 1, approved, approved
		}),
		// The status names the anchor that the classifier counted from, so a count that was measured from the
		// opening cannot claim to be measured from a review.
		"· `4 commits, you have only commented`": entry(func(r *Review) {
			r.Bucket, r.NonMergeCount, r.MyLastReview = ChangedSinceReview, 4, commented
		}),
		"· `2 commits since your review`": entry(func(r *Review) {
			r.Bucket, r.NonMergeCount, r.MyLastReview = ChangedSinceReview, 2, commented
			r.MyLastDecision = &Stamp{"CHANGES_REQUESTED", "2026-08-25T12:00:00Z"}
		}),
	} {
		if got := lines(rendered(t, r))[5]; !strings.HasSuffix(got, want) {
			t.Errorf("%q does not end with %q", got, want)
		}
	}
}

func TestAssignmentNoneIsFoldedInWithASuffixAndGetsNoSectionOfItsOwn(t *testing.T) {
	out := rendered(t, queueOf()...)
	if !strings.Contains(out, "  wendel-fairweather · +953/−6, 12 files · not asked, you commented") {
		t.Errorf("the suffix is not there:\n%s", out)
	}
	if regexp.MustCompile(`(?im)^###.*commented`).MatchString(out) || regexp.MustCompile(`(?im)^###.*not asked`).MatchString(out) {
		t.Error("an entry that nobody asked for has a section of its own")
	}
	if n := strings.Count(out, "not asked, you commented"); n != 1 {
		t.Errorf("the suffix stands %d times", n)
	}
}

func TestNeedsModelPassYieldsExactlyOneNotePendingLineRightAfterLineTwo(t *testing.T) {
	// No filter by bucket: the classifier owns the whole rule, so every entry that it flags draws a marker.
	flagged := 0
	for _, r := range queueOf() {
		if r.NeedsModelPass {
			flagged++
		}
	}
	all := lines(rendered(t, queueOf()...))
	marker := regexp.MustCompile(`^ {2}NOTE-PENDING [\w-]+/[\w-]+#\d+ — one line: what changed since your review$`)
	markers := 0
	for i, l := range all {
		if !strings.Contains(l, "NOTE-PENDING") {
			continue
		}
		markers++
		if !strings.HasPrefix(all[i-1], "  ") || !strings.HasPrefix(all[i-2], "- [") {
			t.Errorf("the marker is not the third line of its entry: %q", l)
		}
		// owner/name, because `gh pr diff --repo` refuses the short name that the first line shows.
		if !marker.MatchString(l) {
			t.Errorf("the marker = %q", l)
		}
	}
	if markers != flagged || markers != 1 {
		t.Errorf("%d markers for %d flagged entries", markers, flagged)
	}
	if strings.Contains(rendered(t, queueOf()[0]), "NOTE-PENDING") {
		t.Error("an entry that is not flagged draws a marker")
	}
}

// blocked_on_author means that nothing was pushed since the review, so the classifier never flags it and
// the report never draws a marker for it.
func TestABlockedOnAuthorEntryDrawsNoNotePending(t *testing.T) {
	blocked := only(queueOf(), BlockedOnAuthor)[0]
	if blocked.NeedsModelPass || strings.Contains(rendered(t, blocked), "NOTE-PENDING") {
		t.Error("a blocked entry draws a marker")
	}
}

func TestAnUnknownBucketFailsRatherThanVanishingFromAHeadlineThatCountsIt(t *testing.T) {
	_, err := renderReviews([]Review{entry(func(r *Review) { r.Bucket = "weird_new_bucket" })})
	if err == nil || !strings.Contains(err.Error(), "unknown bucket 'weird_new_bucket'") {
		t.Errorf("err = %v", err)
	}
}

func TestEveryMetadataLineFits80ColumnsWorstCaseIncluded(t *testing.T) {
	approved := &Stamp{"APPROVED", "2026-08-27T12:00:00Z"}
	worst := entry(func(r *Review) {
		r.Author, r.Bucket, r.NonMergeCount = str("a-very-long-github-login-here"), ChangedSinceReview, 4
		r.MyLastReview, r.MyLastDecision = approved, approved
		r.Size = Size{12345, 6789, num(128)}
	})
	worstMeta := lines(rendered(t, worst))[5]
	if strings.Contains(worstMeta, " files") {
		t.Errorf("the file count is not the first field dropped: %q", worstMeta)
	}
	if !strings.Contains(worstMeta, "`4 commits since your approval`") {
		t.Errorf("the status did not survive the first drop: %q", worstMeta)
	}
	brutal := entry(func(r *Review) {
		r.Author, r.Bucket, r.Assignment, r.NonMergeCount = str("a-very-long-github-login-here"), ChangedSinceReview, "none", 19
		r.MyLastReview = &Stamp{"COMMENTED", "2026-08-27T12:00:00Z"}
		r.Size = Size{123456, 98765, num(512)}
	})
	// The steps run out with the status dropped too. The marker for an entry that nobody asked for is never
	// dropped.
	brutalMeta := lines(rendered(t, brutal))[5]
	if !strings.HasSuffix(brutalMeta, " · not asked, you commented") || strings.Contains(brutalMeta, "`") {
		t.Errorf("the hardest line = %q", brutalMeta)
	}
	// The first line of an entry is exempt by design: the link is the row, at about 155 characters, and the
	// 80 columns hold only the details line, which is why the loop passes over a line that is not indented.
	// A line that is passed over is a line that passes, so the count is held too.
	checked := 0
	for _, text := range []string{
		rendered(t, queueOf()...), rendered(t, worst), rendered(t, brutal), rendered(t, queueOf()[:2]...), renderMine(mineOf()),
	} {
		for _, l := range lines(text) {
			if !strings.HasPrefix(l, "  ") || strings.Contains(l, "NOTE-PENDING") {
				continue
			}
			if n := jscompat.Len16(l); n > maxWidth {
				t.Errorf("%d columns: %s", n, l)
			}
			checked++
		}
	}
	if checked != 17 {
		t.Errorf("%d lines were checked, want 17", checked)
	}
}

func TestConventionalCommitPrefixesAreStrippedAndBareTitlesAreUntouched(t *testing.T) {
	for title, want := range map[string]string{
		"feat(bi): X":                          "X",
		"fix: KEEL-465 verify TLS":             "KEEL-465 verify TLS",
		"feat!: drop the v1 route":             "drop the v1 route",
		"HELM-271 paginate brand filter":       "HELM-271 paginate brand filter",
		"KEEL-406: workspace sizing":           "KEEL-406: workspace sizing",
		"scope # comment files and cap length": "scope # comment files and cap length",
		// A title that is only a prefix must not leave a dash with nothing after it.
		"chore:": "chore:",
		// Only the types of a Conventional Commit are stripped. Any other small word and a colon are part of
		// the title.
		"https://github.com/x/y": "https://github.com/x/y",
		"note: check this":       "note: check this",
		"wip: not a type":        "wip: not a type",
		"  ":                     "(no title)",
		// A title that carries the control token is turned into a form that reads as dead.
		"evil NOTE-PENDING x/y#1": "evil [note-pending] x/y#1",
	} {
		if got := cleanTitle(&title); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", title, got, want)
		}
	}
	if got := cleanTitle(nil); got != "(no title)" {
		t.Errorf("no title = %q", got)
	}
	if bare := lines(rendered(t, entry(func(r *Review) { r.Title = nil })))[4]; !strings.HasSuffix(bare, "— (no title)") {
		t.Errorf("an entry with no title: %q", bare)
	}
	// The whitespace after the prefix is JavaScript's, which holds the no-break space.
	if got := cleanTitle(str("fix:\u00a0\u00a0KEEL-1 x")); got != "KEEL-1 x" {
		t.Errorf("a no-break space after the prefix: %q", got)
	}
}

func TestTheFileCountIsPluralized(t *testing.T) {
	one := lines(rendered(t, entry(func(r *Review) { r.Size = Size{12, 3, num(1)} })))[5]
	if one != "  fern-mcgruder · +12/−3, 1 file" {
		t.Errorf("one file: %q", one)
	}
	if many := lines(rendered(t, entry(func(r *Review) { r.Size = Size{12, 3, num(2)} })))[5]; !strings.HasSuffix(many, ", 2 files") {
		t.Errorf("two files: %q", many)
	}
}

func TestTeamOnlyIsOneLinkedLinePerPRWithNoBlankLinesBetween(t *testing.T) {
	out := rendered(t, queueOf()...)
	at := strings.Index(out, "### Team-only")
	if at < 0 {
		t.Fatalf("no section for the team:\n%s", out)
	}
	team := lines(out[at:])
	if team[1] != "" || len(team[2:]) != 2 {
		t.Fatalf("the team's section = %q", team)
	}
	row := regexp.MustCompile(`^- \[\*\*[^*]+#\d+\*\*\]\(https://github\.com/\S+\) — .+$`)
	for _, l := range team[2:] {
		if !row.MatchString(l) || strings.Contains(l, "files") {
			t.Errorf("a team's row = %q", l)
		}
	}
}

// team_only wins the bucket outright. Without this, a pull request that the viewer approved and that then got
// commits prints as one that the viewer never opened.
func TestATeamOnlyRowYouAlreadyReviewedCarriesItsMetaLine(t *testing.T) {
	approved := &Stamp{"APPROVED", "2026-05-20T12:00:00Z"}
	reviewed := entry(func(r *Review) {
		r.Repo, r.Number, r.Title = str("acme-internal/alpha-platform"), 121, str("HELM-15 drop widget_download_quota DB columns")
		r.URL, r.Author, r.Bucket, r.Assignment = pullURL("alpha-platform", 121), str("bmarsh"), TeamOnly, "team"
		r.MyLastReview, r.MyLastDecision = approved, approved
		r.Size, r.NonMergeCount = Size{40, 900, num(14)}, 2
	})
	unreviewed := only(queueOf(), TeamOnly)[0]
	out := lines(rendered(t, reviewed, unreviewed))
	if len(out) != 7 || out[0] != "## Waiting on your review (0)" || out[2] != "### Team-only (2)" ||
		!strings.HasPrefix(out[4], "- [**alpha-platform#121**]") ||
		out[5] != "  bmarsh · +40/−900, 14 files · `2 commits since your approval`" ||
		!strings.HasPrefix(out[6], "- [**bravo-platform#807**]") {
		t.Errorf("the report = %q", out)
	}
	// It is still work to scan, so it MUST NOT reach the headline's count.
	if strings.Contains(rendered(t, reviewed), "### Changed since your review") {
		t.Error("a team's row that was reviewed stands in a section of the viewer's own")
	}
}

// With no commit since, the status names what stands: a decision is its own anchor, and a history of
// comments says so and does not claim that the viewer opened the pull request.
func TestAQuietTeamOnlyRowNamesTheStandingDecisionOrTheCommentOnlyHistory(t *testing.T) {
	approved := &Stamp{"APPROVED", "2026-08-20T12:00:00Z"}
	approvedQuiet := entry(func(r *Review) {
		r.Bucket, r.Assignment, r.MyLastReview, r.MyLastDecision = TeamOnly, "team", approved, approved
	})
	if got := lines(rendered(t, approvedQuiet))[5]; !strings.HasSuffix(got, "· `nothing new since your approval`") {
		t.Errorf("approved and quiet: %q", got)
	}
	commentedQuiet := entry(func(r *Review) {
		r.Bucket, r.Assignment, r.MyLastReview = TeamOnly, "team", &Stamp{"COMMENTED", "2026-08-20T12:00:00Z"}
	})
	if got := lines(rendered(t, commentedQuiet))[5]; !strings.HasSuffix(got, "· `nothing new — you have only commented`") {
		t.Errorf("commented and quiet: %q", got)
	}
}

func TestNoRawHTMLNoTablePipesNoFences(t *testing.T) {
	out, err := Render(&Queue{Reviews: queueOf(), Mine: []Own{mineEntry(func(m *Own) { m.Signals.ReadyToMerge = true })}})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<", "|", "```"} {
		if strings.Contains(out, bad) {
			t.Errorf("the report holds %q", bad)
		}
	}
}

func TestMineRendersUnderItsOwnHeadlineWithTheSignalPriorityOrder(t *testing.T) {
	out := lines(renderMine(mineOf()))
	for i, want := range map[int]string{
		0:  "## Your PRs (7)",
		2:  "- [**acme-marketplace#35**](https://github.com/acme/acme-marketplace/pull/35) — add the pr-queue skill",
		3:  "  `ready to merge`",
		6:  "  `osric: 5d, no review` · 5d stale",
		9:  "  `changes requested` · 3 unresolved",
		12: "  `CI failing`",
		15: "  `conflicts`",
		18: "  `waiting on review` · 2d stale",
		// More than one silent reviewer: the count stands for the logins, which would not fit, and the longest
		// wait is the one that decides what to do.
		21: "  `2 reviewers: 119d, no review` · 12 unresolved · 120d stale",
	} {
		if out[i] != want {
			t.Errorf("line %d = %q, want %q", i, out[i], want)
		}
	}
	if got := renderMine(nil); got != "nothing needs you on your own PRs" {
		t.Errorf("none of the viewer's own = %q", got)
	}
}

// With the silent reviewer first, this pull request prints as `osric: 6d, no review` and points at the wrong
// action.
func TestASilentReviewerDoesNotMaskConflictsRedCIOrAStandingBlock(t *testing.T) {
	blocked := mineEntry(func(m *Own) {
		m.Number, m.Title = 42, str("KEEL-407 everything at once")
		m.Signals = Signals{
			ChangesRequestedStanding: true, CIFailing: true, HasConflicts: true, ReviewsSinceLastPush: 2,
			UnresponsiveReviewers: []Waiting{{"osric", "2026-08-22T12:00:00Z", 6}},
		}
	})
	meta := lines(renderMine([]Own{blocked}))[3]
	if !strings.HasPrefix(meta, "  `changes requested`") || !strings.Contains(meta, "osric: 6d, no review") ||
		!strings.Contains(meta, "2 new reviews") || jscompat.Len16(meta) > maxWidth {
		t.Errorf("the line = %q", meta)
	}
}

func TestYourOwnDraftIsMarkedRatherThanHidden(t *testing.T) {
	draft := mineEntry(func(m *Own) {
		m.Number, m.Title, m.IsDraft, m.StaleDays = 36, str("feat(prototypes): add pr-queue skill"), true, num(12)
	})
	if got := lines(renderMine([]Own{draft}))[3]; got != "  `waiting on review` · draft · 12d stale" {
		t.Errorf("a draft: %q", got)
	}
	if got := lines(renderMine([]Own{mineEntry(func(m *Own) { m.Number = 37 })}))[3]; strings.Contains(got, "draft") {
		t.Errorf("no draft: %q", got)
	}
}

func TestTheReportRendersOnlyTheSectionsTheClassifierEmitted(t *testing.T) {
	reviews, err := Render(&Queue{Reviews: queueOf()})
	if err != nil || !strings.HasPrefix(reviews, "## Waiting on your review") || strings.Contains(reviews, "## Your PRs") {
		t.Errorf("reviews only: %v\n%s", err, reviews)
	}
	both, err := Render(&Queue{Reviews: queueOf(), Mine: []Own{mineEntry(nil)}})
	if err != nil || !strings.Contains(both, "## Waiting on your review") || !strings.Contains(both, "\n\n## Your PRs (1)") {
		t.Errorf("both: %v\n%s", err, both)
	}
}

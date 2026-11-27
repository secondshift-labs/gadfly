package queue

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The report: a classified queue as the markdown that the queue skill prints as it is. It is a port of the
// queue script's report.js, and the layout is a contract of the skill, so the tests hold it byte for byte.
//
// It is markdown only, with no fence and no HTML: the terminal turns a markdown link into a link, prints
// fenced text as it is so that its links go dead, and drops HTML.

// maxWidth is the longest that a line of an entry's details may be, in characters. The script counted UTF-16
// units, so that a character outside the first plane, such as an emoji, counted as two.
const maxWidth = 80

var sections = []struct{ bucket, heading string }{
	{NeverReviewed, "Never reviewed"},
	{ChangedSinceReview, "Changed since your review"},
	{BlockedOnAuthor, "Blocked on the author"},
}

const (
	noneMarker   = " · not asked, you commented"
	emptyReviews = "nothing waiting on you"
	emptyMine    = "nothing needs you on your own PRs"
)

func shortRepo(repo *string) string {
	if repo == nil || *repo == "" {
		return "unknown"
	}
	if _, name, found := strings.Cut(*repo, "/"); found {
		return name
	}
	return *repo
}

// conventional matches the prefix of a Conventional Commit. A capital is left alone on purpose, so that a
// ticket key survives: `KEEL-406:` is what a reader scans for, and `feat(coder):` is the widest thing on the
// line and says nothing.
var conventional = regexp.MustCompile(`^(build|chore|ci|docs|feat|fix|perf|refactor|revert|style|test)(\([^)]*\))?!?:\s*`)

func cleanTitle(title *string) string {
	raw := ""
	if title != nil {
		raw = strings.TrimSpace(*title)
	}
	stripped := strings.TrimSpace(conventional.ReplaceAllString(raw, ""))
	if stripped == "" {
		stripped = raw
	}
	if cleaned := neutralizeMarker(stripped); cleaned != "" {
		return cleaned
	}
	return "(no title)"
}

// neutralizeMarker defuses a title that carries NOTE-PENDING. The token is an instruction to the model: the
// skill tells it to replace every one, and to take owner/name from it. A title that held it would forge an
// instruction that names a repository nobody chose.
func neutralizeMarker(text string) string {
	return strings.ReplaceAll(text, "NOTE-PENDING", "[note-pending]")
}

// anchorOf says what the classifier counted an entry's commits from: the viewer's standing decision, or the
// opening of the pull request when the viewer has only commented. It is worked out here from the two review
// fields, and is no field of its own in the queue, where it could contradict the two that it restates.
func anchorOf(r Review) string {
	switch {
	case r.MyLastDecision != nil:
		return "decision"
	case r.MyLastReview != nil:
		return "opened"
	}
	return ""
}

// anchorLabel names the anchor that the classifier counted from. It is called only with a decision.
func anchorLabel(r Review) string {
	if r.MyLastDecision != nil && r.MyLastDecision.State == "APPROVED" {
		return "your approval"
	}
	return "your review"
}

func commitsSinceStatus(r Review) string {
	n := r.NonMergeCount
	if n == 0 {
		return ""
	}
	commits := strconv.Itoa(n) + " commit"
	if n != 1 {
		commits += "s"
	}
	if anchorOf(r) == "opened" {
		return commits + ", you have only commented"
	}
	return commits + " since " + anchorLabel(r)
}

// statusFor is the status of a review entry, or no text where the section's heading already says it.
func statusFor(r Review) string {
	switch r.Bucket {
	case BlockedOnAuthor:
		return "their turn — you requested changes"
	case TeamOnly:
		// The first bucket that matches wins, and a team's request wins outright. So a pull request that a
		// team was asked about and that the viewer has reviewed lands here, and would print as one that the
		// viewer never opened.
		if r.MyLastReview == nil {
			return ""
		}
		if since := commitsSinceStatus(r); since != "" {
			return since
		}
		if r.MyLastDecision != nil {
			return "nothing new since " + anchorLabel(r)
		}
		return "nothing new — you have only commented"
	case ChangedSinceReview:
		// In this bucket the head is after the anchor, so a count of zero means that every commit was a merge.
		if since := commitsSinceStatus(r); since != "" {
			return since
		}
		return "merge only — nothing to re-read"
	}
	return ""
}

func refLine(repo *string, number int, url string, title *string) string {
	return "- [**" + shortRepo(repo) + "#" + strconv.Itoa(number) + "**](" + url + ") — " + cleanTitle(title)
}

func metaLine(r Review) string {
	author := "unknown"
	if r.Author != nil && *r.Author != "" {
		author = *r.Author
	}
	diff := "+" + strconv.Itoa(r.Size.Additions) + "/−" + strconv.Itoa(r.Size.Deletions)
	files := ""
	if r.Size.Files != nil {
		files = ", " + strconv.Itoa(*r.Size.Files) + " file"
		if *r.Size.Files != 1 {
			files += "s"
		}
	}
	status := statusFor(r)
	// The marker is never dropped: an entry that nobody asked the viewer to review MUST still say so.
	marker := ""
	if r.Assignment == "none" {
		marker = noneMarker
	}
	build := func(withFiles, withStatus bool) string {
		line := "  " + author + " · " + diff
		if withFiles {
			line += files
		}
		if withStatus && status != "" {
			line += " · `" + status + "`"
		}
		return line + marker
	}
	// What is dropped, in order: the file count first, then the status. The third step puts the file count
	// back before both are gone, so a line never loses two fields where the loss of one would have fit.
	last := ""
	for _, step := range [][2]bool{{true, true}, {false, true}, {true, false}, {false, false}} {
		last = build(step[0], step[1])
		if utf8.RuneCountInString(last) <= maxWidth {
			return last
		}
	}
	return last
}

func renderEntry(r Review) string {
	lines := []string{refLine(r.Repo, r.Number, r.URL, r.Title), metaLine(r)}
	if r.NeedsModelPass {
		// owner/name, and not the short name: `gh pr diff --repo` refuses a bare name.
		repo := "null"
		if r.Repo != nil {
			repo = *r.Repo
		}
		lines = append(lines, "  NOTE-PENDING "+repo+"#"+strconv.Itoa(r.Number)+" — one line: what changed since your review")
	}
	return strings.Join(lines, "\n")
}

func renderReviews(reviews []Review) (string, error) {
	var direct, team []Review
	for _, r := range reviews {
		switch r.Bucket {
		case NeverReviewed, ChangedSinceReview, BlockedOnAuthor:
			direct = append(direct, r)
		case TeamOnly:
			team = append(team, r)
		case Clear:
		default:
			repo := "null"
			if r.Repo != nil {
				repo = *r.Repo
			}
			return "", fmt.Errorf("report: unknown bucket '%s' on %s#%d — the classifier grew a bucket that the report has no section for", r.Bucket, repo, r.Number)
		}
	}
	if len(direct) == 0 && len(team) == 0 {
		return emptyReviews, nil
	}
	// The count is taken from what is about to be printed, so the headline cannot disagree with the list.
	blocks := []string{"## Waiting on your review (" + strconv.Itoa(len(direct)) + ")"}
	for _, section := range sections {
		var entries []string
		for _, r := range direct {
			if r.Bucket == section.bucket {
				entries = append(entries, renderEntry(r))
			}
		}
		if len(entries) == 0 {
			continue
		}
		blocks = append(blocks, "### "+section.heading+" ("+strconv.Itoa(len(entries))+")", strings.Join(entries, "\n\n"))
	}
	if len(team) > 0 {
		// Dense on purpose: a list to scan for a known name, and not to read. A row that the viewer has
		// reviewed is the exception. It has real history, and MUST NOT hide among rows that were never opened.
		rows := make([]string, len(team))
		for i, r := range team {
			rows[i] = refLine(r.Repo, r.Number, r.URL, r.Title)
			if r.MyLastReview != nil {
				rows[i] += "\n" + metaLine(r)
			}
		}
		blocks = append(blocks, "### Team-only ("+strconv.Itoa(len(team))+")", strings.Join(rows, "\n"))
	}
	return strings.Join(blocks, "\n\n"), nil
}

func waitingStatus(s Signals) string {
	waiting := s.UnresponsiveReviewers
	if len(waiting) == 0 {
		return ""
	}
	// The longest wait, and of two that are equal the first.
	worst := waiting[0]
	for _, w := range waiting[1:] {
		if w.Days > worst.Days {
			worst = w
		}
	}
	who := worst.Reviewer
	if len(waiting) != 1 {
		who = strconv.Itoa(len(waiting)) + " reviewers"
	}
	return who + ": " + strconv.Itoa(worst.Days) + "d, no review"
}

// mineStatus is the one thing to act on. A silent reviewer MUST NOT hide a signal that blocks: with that
// branch first, a pull request with conflicts, red checks and a request for changes would print as a silent
// reviewer and point at the wrong action.
func mineStatus(s Signals) string {
	switch {
	case s.ReadyToMerge:
		return "ready to merge"
	case s.ChangesRequestedStanding:
		return "changes requested"
	case s.CIFailing:
		return "CI failing"
	case s.HasConflicts:
		return "conflicts"
	}
	if waiting := waitingStatus(s); waiting != "" {
		return waiting
	}
	return "waiting on review"
}

func mineMetaLine(m Own) string {
	s := m.Signals
	status := mineStatus(s)
	parts := []string{"`" + status + "`"}
	if m.IsDraft {
		parts = append(parts, "draft")
	}
	if waiting := waitingStatus(s); waiting != "" && waiting != status {
		parts = append(parts, waiting)
	}
	if n := s.ReviewsSinceLastPush; n != 0 {
		text := strconv.Itoa(n) + " new review"
		if n != 1 {
			text += "s"
		}
		parts = append(parts, text)
	}
	if s.UnresolvedThreads != 0 {
		parts = append(parts, strconv.Itoa(s.UnresolvedThreads)+" unresolved")
	}
	if m.StaleDays != nil && *m.StaleDays != 0 {
		parts = append(parts, strconv.Itoa(*m.StaleDays)+"d stale")
	}
	// The counts are what can be dropped, from the end. The status is what the viewer acts on, and stays.
	line := ""
	for keep := len(parts); keep >= 1; keep-- {
		line = "  " + strings.Join(parts[:keep], " · ")
		if utf8.RuneCountInString(line) <= maxWidth {
			return line
		}
	}
	return line
}

func renderMine(mine []Own) string {
	if len(mine) == 0 {
		return emptyMine
	}
	entries := make([]string, len(mine))
	for i, m := range mine {
		entries[i] = refLine(m.Repo, m.Number, m.URL, m.Title) + "\n" + mineMetaLine(m)
	}
	return "## Your PRs (" + strconv.Itoa(len(mine)) + ")\n\n" + strings.Join(entries, "\n\n")
}

// errNoSections is the report's refusal of a queue with neither section. Such a queue is a broken
// classifier, and to print it as nothing waiting would be a lie.
var errNoSections = errors.New("report: classified queue has neither reviews nor mine — refusing to render an all-clear")

// Render writes a classified queue as the markdown block that the queue skill prints, with no newline at
// the end. It prints the sections that the queue holds.
func Render(q *Queue) (string, error) {
	var blocks []string
	if q != nil && q.Reviews != nil {
		reviews, err := renderReviews(q.Reviews)
		if err != nil {
			return "", err
		}
		blocks = append(blocks, reviews)
	}
	if q != nil && q.Mine != nil {
		blocks = append(blocks, renderMine(q.Mine))
	}
	if len(blocks) == 0 {
		return "", errNoSections
	}
	return strings.Join(blocks, "\n\n"), nil
}

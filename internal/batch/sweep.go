package batch

import (
	"errors"
	"strconv"
	"strings"
)

// The sweep's classification of the queue, and the text of its report. It is a port of the batch script's
// sweep.js. The sweep hands it the queue's reviews and the plans that it wrote.

// queueReview is one pull request that waits on the viewer's review, as the queue lists it under `reviews`.
// Only the members that the sweep reads are here.
type queueReview struct {
	// Repo is owner/name.
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// Title and Author are nil where the queue gives null.
	Title  *string `json:"title"`
	URL    string  `json:"url"`
	Author *string `json:"author"`
	// Bucket is the queue's class for the entry, and Assignment is direct, team or none.
	Bucket     string      `json:"bucket"`
	Assignment string      `json:"assignment"`
	Size       *reviewSize `json:"size"`
	// NonMergeCount is how many commits other than merges of the base landed since the viewer's review.
	NonMergeCount int `json:"non_merge_count"`
}

// reviewSize is how much a pull request changes. Files is nil when GitHub gave no count.
type reviewSize struct {
	Additions int  `json:"additions"`
	Deletions int  `json:"deletions"`
	Files     *int `json:"files"`
}

// refOf is the ref of a queue's entry, owner/name#number. Two refs are one pull request when they differ
// only in case, so they are compared by keyOf.
func refOf(r queueReview) string { return r.Repo + "#" + strconv.Itoa(r.Number) }
func keyOf(ref string) string    { return strings.ToLower(ref) }

// queueRefs spells each entry of the queue as owner/name#number.
func queueRefs(reviews []queueReview) []string {
	refs := make([]string, len(reviews))
	for i, r := range reviews {
		refs[i] = refOf(r)
	}
	return refs
}

// autoLaunches reports whether an entry is launched with no pick by the user. A second review of a head that
// changed is as clear a call as a first review, but only when the viewer was asked (the queue also lists
// pull requests that the viewer only commented on) and a commit other than a merge of the base landed.
func autoLaunches(r queueReview) bool {
	return r.Bucket == "never_reviewed" ||
		(r.Bucket == "changed_since_review" && r.Assignment == "direct" && r.NonMergeCount > 0)
}

// planFile holds the two lists of a plan file that the sweep classifies by. The file has more members, which
// the verbs read.
type planFile struct {
	Launch  []planEntry `json:"launch"`
	Skipped []planEntry `json:"skipped"`
}

// sweepClasses is the queue as the sweep sorts it. Unread holds the skipped entries of the plan that carry a
// finished draft. Auto holds the reviews that are launched with no pick, and Rest the other ones that can be
// launched. Skipped holds the plan's other skipped entries.
type sweepClasses struct {
	Unread  []planEntry
	Auto    []queueReview
	Rest    []queueReview
	Skipped []planEntry
}

// classifySweep sorts the queue's reviews by what a plan of them says. A finished draft that nobody has read
// stops every launch: more reviews while one waits for a read only make the pile higher. The open run rides
// on every skipped entry, so that a live agent that is done does not hide the draft behind it.
//
// The draft of a pull request that the queue holds as clear stops nothing. The viewer already reviewed that
// head on GitHub, loupe cannot discard a draft, and the queue keeps the pull request until it merges, so its
// draft would stop every sweep until then.
//
// At most max reviews launch with no pick, in the order of the queue and not of the plan: the plan sorts by
// the depth of the stack, and the queue already ranks what most needs a read.
func classifySweep(reviews []queueReview, plan planFile, max int) sweepClasses {
	out := sweepClasses{Unread: []planEntry{}, Auto: []queueReview{}, Rest: []queueReview{}, Skipped: []planEntry{}}
	cleared := map[string]bool{}
	for _, r := range reviews {
		if r.Bucket == "clear" {
			cleared[keyOf(refOf(r))] = true
		}
	}
	isUnread := func(e planEntry) bool { return e.OpenRun != nil && !cleared[keyOf(e.Ref)] }
	for _, e := range plan.Skipped {
		if isUnread(e) {
			out.Unread = append(out.Unread, e)
		}
	}
	launchable := map[string]bool{}
	for _, e := range plan.Launch {
		launchable[keyOf(e.Ref)] = true
	}
	var open []queueReview
	for _, r := range reviews {
		if launchable[keyOf(refOf(r))] {
			open = append(open, r)
		}
	}
	if len(out.Unread) > 0 {
		out.Rest = append(out.Rest, open...)
		for _, e := range plan.Skipped {
			if !isUnread(e) {
				out.Skipped = append(out.Skipped, e)
			}
		}
		return out
	}
	picked := map[string]bool{}
	for _, r := range open {
		if len(out.Auto) < max && autoLaunches(r) {
			out.Auto = append(out.Auto, r)
			picked[keyOf(refOf(r))] = true
		}
	}
	for _, r := range open {
		if !picked[keyOf(refOf(r))] {
			out.Rest = append(out.Rest, r)
		}
	}
	out.Skipped = append(out.Skipped, plan.Skipped...)
	return out
}

// shortRepo drops the owner from a ref, or from any text that has one before its first slash.
func shortRepo(ref string) string {
	if slash := strings.IndexByte(ref, '/'); slash > 0 {
		return ref[slash+1:]
	}
	return ref
}

// entryLines writes the two lines of one review. A title, an author or a count of files that the queue gives
// as null is printed as the word null, as the script prints it. note is the entry's bucket, or no text.
func entryLines(r queueReview, note string) []string {
	size := ""
	if r.Size != nil {
		files, plural := "null", "s"
		if r.Size.Files != nil {
			files = strconv.Itoa(*r.Size.Files)
			if *r.Size.Files == 1 {
				plural = ""
			}
		}
		size = " · +" + strconv.Itoa(r.Size.Additions) + "/−" + strconv.Itoa(r.Size.Deletions) + ", " + files + " file" + plural
	}
	if note != "" {
		note = " · `" + note + "`"
	}
	return []string{
		"- [**" + shortRepo(refOf(r)) + "**](" + r.URL + ") — " + shown(r.Title, "null"),
		"  " + shown(r.Author, "null") + size + note,
	}
}

// sweepReport is what the sweep's report is written from, beside the classes.
type sweepReport struct {
	// Reviews is the queue.
	Reviews []queueReview
	// Launched and LateSkips are the launch list and the skipped list of the plan that was made for the
	// reviews that launch with no pick. State can move between the two plans, and the report MUST NOT
	// claim a launch that will not happen.
	Launched  []planEntry
	LateSkips []planEntry
	// AutoPlan is the path of that plan, or no text.
	AutoPlan string
	// Sections are the sweep's own housekeeping, each one already written.
	Sections []string
}

// renderSweep writes the sweep's report as markdown, with a newline at its end. It returns an error for an
// unread or a launched entry of a plan that the queue does not hold.
func renderSweep(result sweepClasses, report sweepReport) (string, error) {
	byKey := map[string]queueReview{}
	for _, r := range report.Reviews {
		byKey[keyOf(refOf(r))] = r
	}
	queued := func(ref string) (queueReview, error) {
		r, ok := byKey[keyOf(ref)]
		if !ok {
			return r, errors.New(ref + " is in the plan but not in the queue")
		}
		return r, nil
	}
	count := func(n int) string { return "(" + strconv.Itoa(n) + ")" }
	var out []string

	if len(result.Unread) > 0 {
		out = append(out, "## Unread reviews "+count(len(result.Unread))+" — nothing launched", "")
		for _, e := range result.Unread {
			r, err := queued(e.Ref)
			if err != nil {
				return "", err
			}
			run := ""
			if e.OpenRun != nil {
				run = e.OpenRun.Ref
			}
			out = append(append(out, entryLines(r, "")...), "  `loupe review "+run+"`", "")
		}
		others := " other PRs are"
		if len(result.Rest) == 1 {
			others = " other PR is"
		}
		out = append(out, strconv.Itoa(len(result.Rest))+others+" launchable. Read these first, then sweep again.")
		for _, s := range report.Sections {
			out = append(out, "", strings.TrimRight(s, "\n"))
		}
		return strings.Join(out, "\n") + "\n", nil
	}

	if len(report.Launched) > 0 {
		out = append(out, "## Launching "+count(len(report.Launched)), "")
		for _, e := range report.Launched {
			r, err := queued(e.Ref)
			if err != nil {
				return "", err
			}
			out = append(out, entryLines(r, "")...)
		}
		out = append(out, "")
	}
	out = append(out, "## Your pick "+count(len(result.Rest)), "")
	for _, r := range result.Rest {
		out = append(out, entryLines(r, strings.ReplaceAll(r.Bucket, "_", " "))...)
	}
	if len(result.Rest) == 0 {
		out = append(out, "Nothing else is launchable.")
	}
	out = append(out, "")
	if skipped := len(result.Skipped) + len(report.LateSkips); skipped > 0 {
		out = append(out, "## Skipped "+count(skipped), "")
		for _, list := range [][]planEntry{result.Skipped, report.LateSkips} {
			for _, e := range list {
				out = append(out, "- "+shortRepo(e.Ref)+" — "+e.SkipReason)
			}
		}
		out = append(out, "")
	}
	for _, s := range report.Sections {
		out = append(out, strings.TrimRight(s, "\n"), "")
	}
	if report.AutoPlan != "" {
		out = append(out, "auto plan: "+report.AutoPlan)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n", nil
}

// queueEntry is one pull request of a sweep's queue, as the sweep's state keeps it for the next sweep: its
// ref and its title only. Title is nil where the queue gives none.
type queueEntry struct {
	Ref   string  `json:"ref"`
	Title *string `json:"title"`
}

// queueSnapshot returns what the next sweep compares its queue with.
func queueSnapshot(reviews []queueReview) []queueEntry {
	entries := make([]queueEntry, len(reviews))
	for i, r := range reviews {
		entries[i] = queueEntry{Ref: refOf(r), Title: r.Title}
	}
	return entries
}

// leftQueue returns the entries of the last sweep's queue that are not in this one: merged, closed,
// reviewed, or asked of somebody else. It returns nil for a first sweep, whose queue of before is nil and
// which has nothing to compare with.
func leftQueue(previous []queueEntry, reviews []queueReview) []queueEntry {
	if previous == nil {
		return nil
	}
	now := map[string]bool{}
	for _, r := range reviews {
		now[keyOf(refOf(r))] = true
	}
	left := []queueEntry{}
	for _, p := range previous {
		if !now[keyOf(p.Ref)] {
			left = append(left, p)
		}
	}
	return left
}

// renderLeft writes the section of the pull requests that left the queue, or no text for none.
func renderLeft(left []queueEntry) string {
	if len(left) == 0 {
		return ""
	}
	out := []string{"## Left the queue since the last sweep (" + strconv.Itoa(len(left)) + ")", ""}
	for _, p := range left {
		line := "- " + shortRepo(p.Ref)
		if p.Title != nil && *p.Title != "" {
			line += " — " + *p.Title
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// nudge is one message that the sweep sent, or would send, to an agent that stalled. Why says what the agent
// stopped on, and Text is the message. Error has text for a message that could not be sent, and then Why and
// Text are not printed.
type nudge struct {
	Ref      string
	Terminal string
	Why      string
	Text     string
	Error    string
}

// hold is one agent that is held for a session limit. Until is when the limit ends, and has no text when the
// screen names no time.
type hold struct {
	Ref      string
	Terminal string
	Until    string
}

// nudges is what the sweep did about the agents that stalled.
type nudges struct {
	Nudged []nudge
	Held   []hold
}

// renderNudges writes up to two sections, the nudges and the agents that are held for a session limit, or
// no text when there is neither.
func renderNudges(result nudges, dryRun bool) string {
	var out []string
	if len(result.Nudged) > 0 {
		heading, sent := "Nudged", "sent"
		if dryRun {
			heading, sent = "Would nudge", "would send"
		}
		out = append(out, "## "+heading+" ("+strconv.Itoa(len(result.Nudged))+")", "")
		for _, n := range result.Nudged {
			if n.Error != "" {
				out = append(out, "- "+shortRepo(n.Ref)+" — nudge FAILED in "+n.Terminal+": "+n.Error)
			} else {
				out = append(out, "- "+shortRepo(n.Ref)+" — "+n.Why+"; "+sent+" `"+n.Text+"` to "+n.Terminal)
			}
		}
	}
	if len(result.Held) > 0 {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, "## Held for a session limit ("+strconv.Itoa(len(result.Held))+")", "")
		for _, h := range result.Held {
			until := h.Until
			if until == "" {
				until = "its reset (the screen names no time, so it is not nudged)"
			}
			out = append(out, "- "+shortRepo(h.Ref)+" — held until "+until+" ("+h.Terminal+")")
		}
	}
	return strings.Join(out, "\n")
}

// keptPath is a worktree that the cleanup kept, with the reason, and failedPath is one that it could not
// remove, with the error.
type keptPath struct {
	Path   string
	Reason string
}

type failedPath struct {
	Path  string
	Error string
}

// cleanupResult is what the cleanup of the subagents' leftover worktrees did. Removed holds paths.
type cleanupResult struct {
	Removed []string
	Kept    []keptPath
	Failed  []failedPath
}

// failedCount is the end of a section's heading, which names the failures only when there are some.
func failedCount(n int) string {
	if n == 0 {
		return ""
	}
	return ", " + strconv.Itoa(n) + " failed"
}

// renderCleanup writes the section of the cleanup, or no text when it touched nothing.
func renderCleanup(result cleanupResult, dryRun bool) string {
	if len(result.Removed) == 0 && len(result.Kept) == 0 && len(result.Failed) == 0 {
		return ""
	}
	removed, each := "removed", "removed"
	if dryRun {
		removed, each = "would be removed", "would remove"
	}
	out := []string{"## Cleaned up subagent worktrees — " + strconv.Itoa(len(result.Removed)) + " " + removed + ", " +
		strconv.Itoa(len(result.Kept)) + " kept" + failedCount(len(result.Failed)), ""}
	for _, path := range result.Removed {
		out = append(out, "- "+each+" "+path)
	}
	for _, k := range result.Kept {
		out = append(out, "- kept "+k.Path+" — "+k.Reason)
	}
	for _, f := range result.Failed {
		out = append(out, "- FAILED "+f.Path+" — "+f.Error)
	}
	return strings.Join(out, "\n")
}

// houseItem is one thing that a step of housekeeping did, kept or failed on. Reason is set for one that
// was kept, and Error for one that failed.
type houseItem struct {
	What   string
	Reason string
	Error  string
}

// housekeeping is what one step of the sweep's housekeeping did.
type housekeeping struct {
	Done   []houseItem
	Kept   []houseItem
	Failed []houseItem
}

// houseVerbs holds the words of one housekeeping section: for the count in its heading and for each line,
// each for a real run and for a dry one.
type houseVerbs struct {
	past, dry, pastEach, dryEach string
}

// renderHousekeeping writes a housekeeping section in the form of renderCleanup's: what was done, each thing
// that was kept with its reason, and each failure. It returns no text when the step touched nothing.
func renderHousekeeping(title string, verbs houseVerbs, result housekeeping, dryRun bool) string {
	if len(result.Done) == 0 && len(result.Kept) == 0 && len(result.Failed) == 0 {
		return ""
	}
	verb, each := verbs.past, verbs.pastEach
	if dryRun {
		verb, each = verbs.dry, verbs.dryEach
	}
	out := []string{"## " + title + " — " + strconv.Itoa(len(result.Done)) + " " + verb + ", " +
		strconv.Itoa(len(result.Kept)) + " kept" + failedCount(len(result.Failed)), ""}
	for _, d := range result.Done {
		out = append(out, "- "+each+" "+d.What)
	}
	for _, k := range result.Kept {
		out = append(out, "- kept "+k.What+" — "+k.Reason)
	}
	for _, f := range result.Failed {
		out = append(out, "- FAILED "+f.What+" — "+f.Error)
	}
	return strings.Join(out, "\n")
}

// renderTabCloses writes the section of the finished reviews' tabs that the sweep closed.
func renderTabCloses(result housekeeping, dryRun bool) string {
	return renderHousekeeping("Closed finished review tabs",
		houseVerbs{past: "closed", dry: "would be closed", pastEach: "closed", dryEach: "would close"}, result, dryRun)
}

// renderRetired writes the section of the reviews of merged or closed pull requests that the sweep removed.
func renderRetired(result housekeeping, dryRun bool) string {
	return renderHousekeeping("Retired merged or closed reviews",
		houseVerbs{past: "removed", dry: "would be removed", pastEach: "removed", dryEach: "would remove"}, result, dryRun)
}

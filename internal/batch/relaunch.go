package batch

import (
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// What an earlier launch of a pull request means for a new one. The scripts had one rule: a pull request
// that its plan file records at the same head, for the same review command, is not launched again. That rule
// held a review back for good when its agent ended before it left a round: every sweep planned it, every
// launch passed it over, and nobody was told. It also held it back only in the one plan file, so a batch of
// other pull requests opened a second terminal on it.
//
// The rule here asks whether that agent can still be there. A record holds a launch back while its agent is
// on its way or is in the review's worktree. Once it is gone, `launch` starts the review again. The sweep,
// which launches with nobody watching, does that once for a head: a review that was launched twice and that
// has no agent left is not planned again, and the report names it once a day. The records of every plan file
// of this user count, so that the answer does not depend on which pull requests a batch holds.

// launchAttempts is how often the sweep has a review launched at one head: once, and once more when the
// first agent is gone. A person who names the pull request can launch it again after that.
const launchAttempts = 2

// launchGrace is the least time for which a launch holds another one back. A new agent is in none of Orca's
// rows while the repository's setup runs, so the time of the launch is all that says that it is on its way.
const launchGrace = 15 * time.Minute

// planFileIsOwn reports whether a plan file is one to trust: a regular file of this user that nobody else
// can write. The plans are in a folder that every user shares, and what they name decides what is launched
// and what is typed into an agent's terminal.
func planFileIsOwn(info fs.FileInfo) bool {
	owner, known := info.Sys().(*syscall.Stat_t)
	return info.Mode().IsRegular() && known && int(owner.Uid) == os.Getuid() && info.Mode().Perm()&0o022 == 0
}

// recordedLaunches returns the launches that this user's plan files record, in the order of the files' names
// and of each file's list. The plan at skip is left out, for a caller that has read it already. A file that
// is not this user's own, that cannot be read or that is no plan is passed over: the stall check of the
// sweep is what warns of such a file.
func (r *run) recordedLaunches(skip string) []launchRecord {
	dir := r.planDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var records []launchRecord
	for _, entry := range entries {
		planPath := filepath.Join(dir, entry.Name())
		if !sweepPlanName.MatchString(entry.Name()) || (skip != "" && samePath(planPath, skip)) {
			continue
		}
		info, err := os.Lstat(planPath)
		if err != nil || !planFileIsOwn(info) {
			continue
		}
		text, err := os.ReadFile(planPath)
		if err != nil {
			continue
		}
		var plan struct {
			Launched []launchRecord `json:"launched"`
		}
		if json.Unmarshal(text, &plan) != nil {
			continue
		}
		records = append(records, plan.Launched...)
	}
	return records
}

// earlierLaunch returns the newest record of a launch of a pull request at its present head and for this
// review command, or nil. A record with no head or no review command is from before those fields, and counts
// for every head and every command, as in launchedFor. Two refs that differ only in case are one pull
// request. A record whose time cannot be read is older than every other.
func earlierLaunch(records []launchRecord, pr planEntry, reviewCmd string) *launchRecord {
	var newest *launchRecord
	newestAt := math.Inf(-1)
	for i, l := range records {
		if keyOf(l.Ref) != keyOf(pr.Ref) || (l.HeadSHA != nil && *l.HeadSHA != pr.HeadSHA) || (l.ReviewCmd != nil && *l.ReviewCmd != reviewCmd) {
			continue
		}
		at := dateParse(l.LaunchedAt)
		if math.IsNaN(at) {
			at = math.Inf(-1)
		}
		if newest == nil || at > newestAt {
			newest, newestAt = &records[i], at
		}
	}
	return newest
}

// launchStarting reports whether a launch is so new that its agent may still be on its way: younger than
// the time that a launch waits for an agent to take up its prompt, and than launchGrace.
func (r *run) launchStarting(l *launchRecord) bool {
	at := dateParse(l.LaunchedAt)
	return !math.IsNaN(at) && r.e.nowMs()-at < sweepMs(max(r.cfg.confirm, launchGrace))
}

// attemptOf is which launch of its head a record is. A record from before that member is the first.
func attemptOf(l *launchRecord) int { return max(l.Attempt, 1) }

// launchedWhen writes the time of a launch as the report prints a time, or no text for a time that cannot
// be read.
func launchedWhen(l *launchRecord) string {
	if at := dateParse(l.LaunchedAt); !math.IsNaN(at) {
		return sweepTime(at)
	}
	return ""
}

// gaveUp is a review that the sweep does not plan again: it was launched launchAttempts times at its head,
// and no agent is left.
type gaveUp struct {
	Ref      string
	Attempts int
	// Terminal is the terminal of the last launch, and At is when that was, as the report prints a time.
	// Either can be no text.
	Terminal string
	At       string
}

// gaveUpReason is why such a review is on the sweep's record of what only a person can clear.
const gaveUpReason = "launched as often as the sweep launches one head, and no agent is left"

// settleLaunches takes out of a plan's launch list each review that an earlier launch holds back. One whose
// agent is still on its way goes to the skipped list. One that the sweep has given up on is returned, for
// the report's own section. What stays is launched: a review with no launch at its head, and one whose first
// agent is gone, which the launch starts once more. --force lifts the giving up, as it lifts every skip for
// finished work.
//
// No row of Orca is read here: the plan has just read them, and skipped each review with an agent in its
// worktree.
func (r *run) settleLaunches(plan *planFile, o options) []gaveUp {
	records := r.recordedLaunches("")
	var stay []planEntry
	var given []gaveUp
	for _, entry := range plan.Launch {
		earlier := earlierLaunch(records, entry, o.reviewCmd)
		switch {
		case earlier == nil:
			stay = append(stay, entry)
		case r.launchStarting(earlier):
			entry.SkipReason = "launched at " + launchedWhen(earlier) + ", and its agent is still on its way"
			plan.Skipped = append(plan.Skipped, entry)
		case attemptOf(earlier) >= launchAttempts && !o.force:
			given = append(given, gaveUp{Ref: entry.Ref, Attempts: attemptOf(earlier), Terminal: earlier.TerminalHandle, At: launchedWhen(earlier)})
		default:
			stay = append(stay, entry)
		}
	}
	plan.Launch = stay
	return given
}

// renderGaveUp writes the section of the reviews that the sweep does not plan again, or no text when there
// is none.
func renderGaveUp(given []gaveUp) string {
	if len(given) == 0 {
		return ""
	}
	out := []string{"## Launched before, and no agent is left (" + strconv.Itoa(len(given)) + ")", ""}
	for _, g := range given {
		last := ""
		if g.At != "" {
			last += " at " + g.At
		}
		if g.Terminal != "" {
			last += " in " + g.Terminal
		}
		if last != "" {
			last = ", last" + last
		}
		out = append(out, "- "+shortRepo(g.Ref)+" — launched "+strconv.Itoa(g.Attempts)+" times at this head"+last+
			", and not planned again. Name it to launch it once more.")
	}
	return strings.Join(out, "\n")
}

// freshGaveUp is for --quiet-repeats. It leaves out each review whose line the sweep already printed today,
// and returns the lines of the ones that stay.
func (s *sweepState) freshGaveUp(given []gaveUp) ([]gaveUp, []string) {
	if !s.quiet {
		return given, nil
	}
	var fresh []gaveUp
	var lines []string
	for _, g := range given {
		if line := sweepItem(renderGaveUp([]gaveUp{g})); !s.repeated(line) {
			fresh, lines = append(fresh, g), append(lines, line)
		}
	}
	return fresh, lines
}

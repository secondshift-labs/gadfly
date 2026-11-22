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

	"github.com/secondshift-labs/gadfly/internal/orca"
)

// What an earlier launch of a pull request means for a new one. The scripts had one rule: a pull request
// that its plan file records at the same head, for the same review command, is not launched again. That rule
// held a review back for good when its agent ended before it left a round: every sweep planned it, every
// launch passed it over, and nobody was told. It also held it back only in the one plan file, so a batch of
// other pull requests opened a second terminal on it.
//
// The rule here asks whether a launch can still be at work. The newest launch of a pull request, at any
// head, holds a new one back while its agent is on its way, while its terminal is open, and while an agent
// is in the review's worktree: a review's worktree belongs to the pull request and not to a head, so a
// second terminal beside any of those would share one worktree with it. Once the terminal is gone,
// `launch` starts the review again. The sweep, which launches with nobody watching, does that once for a
// head: a review that was launched twice at its head is not planned again. What the sweep holds back for
// good, it names in its report once a day, so that a person can close a dead tab or name the pull request.
// The records of every plan file of this user count, so that the answer does not depend on which pull
// requests a batch holds.

// launchAttempts is how often the sweep has a review launched at one head: once, and once more when the
// first launch's terminal is gone. A person who names the pull request can launch it again after that.
const launchAttempts = 2

// launchGrace is the least time for which a launch holds another one back with nothing asked of Orca. A
// second run of a wave, a moment after the first failed part of the way, opens no second terminal by this
// alone.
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

// newestLaunch returns the newest record of a launch of a pull request, at any head and for any review
// command, or nil. It is the launch whose terminal can still be open in the review's worktree.
func newestLaunch(records []launchRecord, ref string) *launchRecord {
	var newest *launchRecord
	newestAt := math.Inf(-1)
	for i, l := range records {
		if keyOf(l.Ref) != keyOf(ref) {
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

// standing is what the launches on record mean for a new launch of a pull request.
type standing struct {
	// last is the newest launch of the pull request at any head, and was is what it means now. A launch
	// that is starting or whose terminal is open holds every new one back, whatever its head was.
	last *launchRecord
	was  past
	// same is the newest launch at the pull request's present head and for this review command, or nil.
	// It says which launch of that head a new one is.
	same *launchRecord
}

// standingOf reads what the launches on record mean for a pull request.
func (r *run) standingOf(records []launchRecord, pr planEntry, reviewCmd string) (standing, error) {
	st := standing{last: newestLaunch(records, pr.Ref), same: earlierLaunch(records, pr, reviewCmd)}
	var err error
	st.was, err = r.pastOf(st.last)
	return st, err
}

// past is what an earlier launch means for a new one.
type past int

const (
	// pastNone: there is no such launch, so the review is started.
	pastNone past = iota
	// pastStarting: the launch is so new that its agent may still be on its way.
	pastStarting
	// pastOpen: the launch's terminal is still open. It can hold a setup that runs long, one that waits on
	// a question, a setup that failed, or the shell that an agent left behind. Orca lists no agent for any
	// of them, and a second terminal would share the worktree with the first.
	pastOpen
	// pastGone: the launch's terminal is gone, or the launch failed before it had one.
	pastGone
)

// launchStarting reports whether a launch is so new that its agent may still be on its way: younger than
// the time that a launch waits for an agent to take up its prompt, and than launchGrace.
func (r *run) launchStarting(l *launchRecord) bool {
	at := dateParse(l.LaunchedAt)
	return !math.IsNaN(at) && r.e.nowMs()-at < sweepMs(max(r.cfg.confirm, launchGrace))
}

// pastOf says what an earlier launch means now. For a launch that is no longer new, Orca is asked whether
// its terminal is still open. An Orca that cannot say stops the caller: to guess "gone" would open a second
// terminal on a review that is at work.
func (r *run) pastOf(earlier *launchRecord) (past, error) {
	switch {
	case earlier == nil:
		return pastNone, nil
	case r.launchStarting(earlier):
		// This holds for a launch that failed too. One that failed after its terminal was created has an
		// agent on its way all the same, behind a record that names no terminal.
		return pastStarting, nil
	case earlier.Failed != "" || earlier.TerminalHandle == "" || earlier.WorktreeID == "":
		// A launch that failed, or a record from before the terminal's handle was kept, has no terminal
		// to look for.
		return pastGone, nil
	}
	answer := r.orcaClient().Call(r.ctx, r.cfg.orcaLimit, "terminal list", orca.With("worktree", "id:"+earlier.WorktreeID))
	switch {
	case answer.TimedOut:
		return pastNone, fail("orca terminal list did not answer within %ss, so the terminal of the earlier launch of %s cannot be looked for — check `orca status`", seconds(r.cfg.orcaLimit), earlier.Ref)
	case answer.Code == "selector_not_found":
		// The worktree is gone, and its terminals with it.
		return pastGone, nil
	case answer.Error != "":
		return pastNone, fail("the terminal of the earlier launch of %s cannot be looked for — orca terminal list failed: %s", earlier.Ref, answer.Error)
	}
	var listed struct {
		Terminals []orcaTerminal `json:"terminals"`
	}
	if !decoded(answer.Result, &listed) {
		return pastNone, fail("the terminal of the earlier launch of %s cannot be looked for — orca terminal list gave an answer that cannot be read", earlier.Ref)
	}
	for _, t := range listed.Terminals {
		if t.Handle == earlier.TerminalHandle && !t.Orphaned {
			return pastOpen, nil
		}
	}
	return pastGone, nil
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

// gaveUp is a review that the sweep holds back until a person acts: its earlier launch's terminal is still
// open, or it was launched launchAttempts times at its head.
type gaveUp struct {
	Ref string
	// Head is the head that the launch was at.
	Head     string
	Attempts int
	// Terminal is the terminal of the last launch, and At is when that was, as the report prints a time.
	// Either can be no text.
	Terminal string
	At       string
	// Open says that the terminal is still open, which is why the review is held back. Failed is why the
	// last launch failed, for one that did.
	Open   bool
	Failed string
}

// The two reasons that such a review is on the sweep's record of what only a person can clear.
const (
	gaveUpReason = "launched as often as the sweep launches one head, and not started again"
	openReason   = "the terminal of its earlier launch is still open, with no agent in it"
)

func (g gaveUp) reason() string {
	if g.Open {
		return openReason
	}
	return gaveUpReason
}

// settleLaunches takes out of a plan's launch list each review that an earlier launch holds back. Only the
// reviews that the sweep launches with no pick are looked at, which auto names: the others are the user's
// to start, and stay in the report as they are. A review whose launch is minutes old goes to the skipped
// list. One whose terminal is still open, and one that was launched launchAttempts times, are returned for
// the report's own section. What stays is launched: a review with no launch at its head, and one whose
// first launch is gone, which the launch starts once more. --force lifts the limit of launches, as it lifts
// every skip for finished work. It does not lift an open terminal.
func (r *run) settleLaunches(plan *planFile, auto map[string]bool, o options) ([]gaveUp, error) {
	records := r.recordedLaunches("")
	var stay []planEntry
	var given []gaveUp
	for _, entry := range plan.Launch {
		if !auto[keyOf(entry.Ref)] {
			stay = append(stay, entry)
			continue
		}
		st, err := r.standingOf(records, entry, o.reviewCmd)
		if err != nil {
			return nil, err
		}
		switch {
		case st.was == pastStarting:
			entry.SkipReason = "launched at " + launchedWhen(st.last) + ", and its agent is still on its way"
			plan.Skipped = append(plan.Skipped, entry)
		case st.was == pastOpen:
			given = append(given, gaveUp{Ref: entry.Ref, Head: entry.HeadSHA, Attempts: attemptOf(st.last), Terminal: st.last.TerminalHandle, At: launchedWhen(st.last), Open: true})
		case st.same != nil && attemptOf(st.same) >= launchAttempts && !o.force:
			given = append(given, gaveUp{Ref: entry.Ref, Head: entry.HeadSHA, Attempts: attemptOf(st.same), Terminal: st.same.TerminalHandle, At: launchedWhen(st.same), Failed: st.same.Failed})
		default:
			stay = append(stay, entry)
		}
	}
	plan.Launch = stay
	return given, nil
}

// renderGaveUp writes the section of the reviews that the sweep holds back until a person acts, or no text
// when there is none.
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
		line := "- " + shortRepo(g.Ref) + " — "
		switch {
		case g.Open:
			line += "launched" + last + ", which is still open with no agent in it. Close that tab, and the next sweep launches it again."
		case g.Failed != "":
			line += "launched " + strconv.Itoa(g.Attempts) + " times at this head, and the last launch failed (" + g.Failed + "). It is not planned again. Name it to launch it once more."
		default:
			if last != "" {
				last = ", last" + last
			}
			line += "launched " + strconv.Itoa(g.Attempts) + " times at this head" + last + ", and not planned again. Name it to launch it once more."
		}
		out = append(out, line)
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

// toldOf names a review that the sweep told of today, by its pull request and the head that the launch was
// at. A push gives the review a new head, and a review that is held back there is a new thing to tell.
func toldOf(ref, head string) string { return keyOf(ref) + "\x00" + head }

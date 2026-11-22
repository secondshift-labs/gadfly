package batch

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// What one poll of a launched pane means. It is a port of the batch script's settle.js.

// missesBeforeGone is how many polls in a row have to miss a pane before it counts as gone. One
// `worktree ps` can fail on a hiccup of the socket or on a restart of Orca. To take the first miss for a pane
// that is gone would end a wave that is still running.
const missesBeforeGone = 3

// paneState is what the earlier polls of one pane recorded. paneOutcome writes Misses and EverWorked.
type paneState struct {
	// Ref is the pull request that the pane reviews.
	Ref        string
	EverWorked bool
	Misses     int
}

// paneRead is one read of a pane: the status of its agent. No read at all is nil.
type paneRead struct {
	AgentStatus string
}

// paneResult is what one poll settled. Line is the line to print for a pane that failed. Blocked marks a
// failure on a prompt, which a caller reads the pane's screen for. Stopped is the status of an agent that
// worked and then stopped.
type paneResult struct {
	Failed     bool
	Blocked    bool
	Monitoring bool
	Line       string
	Stopped    string
}

func failed(line string) *paneResult { return &paneResult{Failed: true, Line: line} }

// paneOutcome judges one poll of one pane against what the earlier polls recorded in s. It returns nil while
// the pane is still pending. pane names the pane in the lines that it writes.
func paneOutcome(s *paneState, pane string, got *paneRead, elapsedMs, graceMs float64) *paneResult {
	if got == nil {
		s.Misses++
		if s.Misses >= missesBeforeGone {
			return failed(s.Ref + ": pane " + pane + " is gone")
		}
		return nil
	}
	status := got.AgentStatus
	// A row that is gone after work is an agent that left or crashed in the middle of its review, and not
	// one that finished. One poll can miss a row, so it counts as a lost pane does.
	if s.EverWorked && status == "unknown" {
		s.Misses++
		if s.Misses >= missesBeforeGone {
			return failed(s.Ref + ": lost — its agent vanished after working, so the review may not have finished (" + pane + ")")
		}
		return nil
	}
	s.Misses = 0

	switch status {
	case "working":
		s.EverWorked = true
		return nil
	case "monitoring":
		// A turn that ended on a background watch. It can be a finished review that is parked on a hand-off,
		// or a review that still watches its own subagents, so only the caller's evidence can tell the two
		// apart.
		s.EverWorked = true
		return &paneResult{Monitoring: true}
	case "blocked":
		// It waits on a permission prompt in its own tab. Nothing else will show that, and no number of
		// polls clears it.
		return &paneResult{Failed: true, Blocked: true, Line: s.Ref + ": blocked — needs a human in " + pane}
	case "interrupted":
		return failed(s.Ref + ": interrupted — the agent stopped before its review finished (" + pane + ")")
	}
	// A pane reports `unknown` before its agent attaches and `idle` once it is done, so rest counts only
	// after the pane was seen at work. A pane that never works inside the grace time is the only sign that
	// the launch failed.
	if !s.EverWorked {
		if elapsedMs <= graceMs {
			return nil
		}
		return failed(s.Ref + ": never started (still '" + status + "' after " + jscompat.Number(mathRound(elapsedMs/1000)) + "s in " + pane + ")")
	}
	return &paneResult{Stopped: status}
}

// orcaState maps a state of an Orca agent onto a status that paneOutcome reads. `waiting` and `blocked` are
// both a turn that is parked on a person, which is what `blocked` means to paneOutcome.
var orcaState = map[string]string{
	"working": "working", "waiting": "blocked", "blocked": "blocked", "done": "idle", "idle": "idle", "interrupted": "interrupted",
}

// orcaPane reads one pane out of the list of `orca worktree ps`. It returns nil for a worktree that the list
// lacks, and for no list at all, which is how a failed call arrives.
//
// A pane with no agent's row reads `unknown`. Before the agent has worked, that is a Claude that still boots,
// which only the start grace can fail. After, paneOutcome counts it as a miss, as it does the nil of a
// worktree that is gone.
func orcaPane(worktrees []orcaWorktree, worktreeID, paneKey string) *paneRead {
	w := slices.IndexFunc(worktrees, func(w orcaWorktree) bool { return w.WorktreeID == worktreeID })
	if w < 0 {
		return nil
	}
	agents := worktrees[w].Agents
	a := slices.IndexFunc(agents, func(a orcaAgent) bool { return a.PaneKey == paneKey })
	if a < 0 {
		return &paneRead{AgentStatus: "unknown"}
	}
	agent := agents[a]
	switch {
	case agent.Interrupted:
		// Orca reports an Esc or a crash as `done` with this flag, which reads as a finished turn unless
		// the flag is checked first.
		return &paneRead{AgentStatus: "interrupted"}
	case is(agent.State, "working") && agent.WorkingMode == "monitoring":
		return &paneRead{AgentStatus: "monitoring"}
	case agent.State == nil:
		return &paneRead{AgentStatus: "unknown"}
	}
	if status, known := orcaState[*agent.State]; known {
		return &paneRead{AgentStatus: status}
	}
	return &paneRead{AgentStatus: *agent.State}
}

var (
	// asks matches what Claude's screen draws when it stops for a person. Claude draws a permission box, a
	// form with a question and a request of an MCP server in three ways, and no one line is common to them.
	asks = regexp.MustCompile(`(` + fold("do you want to") + `|` + fold("would you like to") + `|` + fold("requests your input") + `|` +
		fold("waiting for permission") + `|` + fold("permission required") + `|` + fold("allow ") + `(?:` + fold("once") + `|` + fold("command") + `)|` +
		fold("esc to cancel") + `|` + fold("enter to ") + `(?:` + fold("select") + `|` + fold("confirm") + `))`)
	// boundary matches a rule or the border of a box: drawn glyphs only, and never a blank line. Claude pads
	// the inside of a permission box with blank lines, so to take those for the edge would cut the box in
	// half and throw away the command that is asked about.
	boundary = regexp.MustCompile(`^[\x{2500}-\x{257f}]+(?:[\x{2500}-\x{257f}]|` + space + `)*$`)
	// noise matches the hints for the keys, the list of options and the fixed line that asks whether to
	// proceed. They are on every prompt alike, so none of them says which prompt this is.
	noise = regexp.MustCompile(`^(?:\x{276f}` + space + `*)?(?:\d+\.` + space + `|(?:` + fold("esc") + `|` + fold("enter") + `|` + fold("tab") + `|` +
		fold("ctrl+") + `|` + fold("shift+") + `|` + fold("arrow") + `[sS]?\b|\x{2191}|\x{2193})|` +
		fold("do you want to proceed") + `\?*$|` + fold("yes") + `$|` + fold("no") + `$)`)
)

const (
	// maxAsk is the longest that the line of promptAsk may be, in UTF-16 units as the script counts.
	maxAsk = 120
	// maxBlockLines is how far above the prompt's line a block may reach.
	maxBlockLines = 8
)

// promptAsk returns one line that names what a blocked pane waits on, read from the scrollback that was
// captured from it. It returns no text when the capture holds no prompt. A caller then keeps its own line
// for the blocked pane: to know that a pane is blocked MUST NOT depend on this reading.
func promptAsk(captured string) string {
	// The sides of a box are still in a capture as text, which has lost only its colors. As spaces they
	// make the body of the box plain lines again. The top and the bottom border stay, because they are the
	// boundary.
	lines := strings.Split(captured, "\n")
	for i, line := range lines {
		lines[i] = screenLine(line)
	}

	// The last prompt only. Scrollback holds every prompt that the pane was ever asked, and to name the first
	// one would send a person to a question that was answered long ago.
	anchor := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if !boundary.MatchString(lines[i]) && asks.MatchString(lines[i]) {
			anchor = i
			break
		}
	}
	if anchor < 0 {
		return ""
	}

	// A prompt with no box and no rule above it would take in the transcript behind it, so the block has a
	// floor.
	floor := max(0, anchor-maxBlockLines)
	top := anchor
	for top > floor && !boundary.MatchString(lines[top-1]) {
		top--
	}

	// A block of nothing but boilerplate, such as a footer of hints below the border of a box, has nothing
	// to add to the blocked line. To print its last line still would add "Enter to select · Esc to cancel",
	// which is the very non-answer that this function is here to replace.
	var said []string
	for _, line := range lines[top : anchor+1] {
		if line != "" && !noise.MatchString(line) {
			said = append(said, line)
		}
	}
	if len(said) == 0 {
		return ""
	}
	one := strings.Join(said, " · ")
	if jscompat.Len16(one) > maxAsk {
		return strings.TrimRightFunc(jscompat.Cut16(one, maxAsk-1), jscompat.IsSpace) + "…"
	}
	return one
}

// dateParse is JavaScript's Date.parse for the forms that loupe writes and the tests use: a date and a time
// in UTC, with a fraction of a second or without, or with an offset. It returns milliseconds, and NaN for a
// text that is no such time. NaN compares false with everything, as it does in JavaScript, so a time that
// cannot be read is never at or after another.
func dateParse(text string) float64 {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02"} {
		if t, err := time.Parse(layout, text); err == nil {
			return float64(t.UnixMilli())
		}
	}
	return math.NaN()
}

// evidence names the loupe round that decides whether a stopped agent finished, and says whether it did.
type evidence struct {
	Ref  string
	Done bool
}

// loupeEvidence returns the round that decides whether the agent of a pull request finished, or nil when
// the pull request has no round that the agent could have used. An agent that died, or that left before it
// captured, rests as one that handed off does, so a stopped pane counts as done only on what loupe holds.
//
// ref is the pull request's, headSHA is the head that the plan saw, launchedAtMs is when the agent was
// launched, and answerRef is the round that the plan marked for an answer in place, or no text.
func loupeEvidence(runs []loupeRun, factsByRef map[string]*loupeFacts, ref, headSHA string, launchedAtMs float64, answerRef string) *evidence {
	prefix := strings.ToLower(ref + "@")
	var rounds []loupeRun
	for _, r := range runs {
		if strings.HasPrefix(strings.ToLower(r.Ref), prefix) {
			rounds = append(rounds, r)
		}
	}
	// The newest round first. The sort is stable, as Node's is.
	slices.SortStableFunc(rounds, func(a, b loupeRun) int { return b.Round - a.Round })
	done := func(r loupeRun) bool { return r.State == "published" || isFinished(factsByRef[r.Ref]) }
	decided := func(r loupeRun) *evidence { return &evidence{Ref: r.Ref, Done: done(r)} }

	// A round that was captured after the launch is the agent's own, and decides alone: an older round at
	// the planned head says nothing about a newer one that the agent gave up.
	for _, r := range rounds {
		if dateParse(r.CapturedAt) >= launchedAtMs {
			return decided(r)
		}
	}
	// The plan launches a draft at the head that is not finished, so that it is taken up again, and a round
	// at an older head that is owed an answer, so that it is answered in place: when the head has only moved
	// ahead, the agent replies there and captures nothing.
	var candidates []loupeRun
	for _, r := range rounds {
		if atHead(factsByRef, r, headSHA) {
			candidates = append(candidates, r)
		}
	}
	for _, r := range rounds {
		if answerRef != "" && r.Ref == answerRef {
			candidates = append(candidates, r)
		}
	}
	if i := slices.IndexFunc(candidates, done); i >= 0 {
		return decided(candidates[i])
	}
	if len(candidates) > 0 {
		return decided(candidates[0])
	}
	return nil
}

// started holds the states of an agent's row that say the agent has attached and taken its prompt. Before
// that, `idle` and `unknown` are a Claude that still boots, or one that never will.
var started = map[string]bool{"working": true, "monitoring": true, "blocked": true, "interrupted": true}

// setupFailed matches the line that the launch prints when the repository's setup fails. The command line
// of the launch spells `$?` and never a number, so the command that the terminal echoes cannot match. The
// launch code and this pattern MUST change together.
var setupFailed = regexp.MustCompile(`^review-batch: setup failed \(exit \d+\)$`)

// pickup is the answer of one poll of a pane that was just launched. Started says that the agent took its
// prompt. SetupFailed is the last line that the setup printed before it failed, and has text only then.
type pickup struct {
	Started     bool
	SetupFailed string
}

// pickupOutcome judges one poll of a pane that was just launched, from the status of its agent and the last
// lines of its terminal. It returns nil while the launch is not decided.
func pickupOutcome(status string, tail []string) *pickup {
	if started[status] {
		return &pickup{Started: true}
	}
	mark := -1
	lines := make([]string, len(tail))
	for i, line := range tail {
		lines[i] = jscompat.TrimSpace(line)
		if setupFailed.MatchString(lines[i]) {
			mark = i
		}
	}
	if mark < 0 {
		return nil
	}
	for i := mark - 1; i >= 0; i-- {
		if lines[i] != "" {
			return &pickup{SetupFailed: lines[i]}
		}
	}
	return &pickup{SetupFailed: "(the setup printed nothing)"}
}

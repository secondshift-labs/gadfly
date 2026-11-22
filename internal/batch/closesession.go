package batch

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/orca"
	"github.com/secondshift-labs/gadfly/internal/proc"
)

// The verb `close-session` and its worker. It is a port of the script's closingPane, paneAgent, closeSession
// and closeSessionWorker. closer.go holds the two decisions: when the pane may go, and whether its tab goes
// with it.

const (
	// closeEvery is the rest between two reads of the pane by the worker, which is the script's CLOSE_POLL_S.
	closeEvery = 5 * time.Second
	// closePromptVar is the variable that carries the session's prompt from `close-session` to its worker, as
	// JSON: a text, or null for a session that has none.
	closePromptVar = "REVIEW_BATCH_CLOSE_PROMPT"
	// closeStamp is the form of the time at the start of each line of the worker's log, which is JavaScript's
	// toISOString: UTC, with milliseconds.
	closeStamp = "2006-01-02T15:04:05.000Z"
)

// closePane is the pane that `close-session` closes: the terminal that this process runs in, as the
// variables that Orca sets in a terminal name it. tabID has no text when Orca set none.
type closePane struct {
	terminal   string
	paneKey    string
	worktreeID string
	tabID      string
}

// closingPane returns the pane that this process runs in. It reports false outside an Orca terminal, where a
// variable is missing or empty. The tab's id is not required: without it the pane is closed alone.
func (r *run) closingPane() (closePane, bool) {
	read := func(name string) string {
		value, _ := r.e.variable(name)
		return value
	}
	pane := closePane{
		terminal:   read("ORCA_TERMINAL_HANDLE"),
		paneKey:    read("ORCA_PANE_KEY"),
		worktreeID: read("ORCA_WORKTREE_ID"),
		tabID:      read("ORCA_TAB_ID"),
	}
	return pane, pane.terminal != "" && pane.paneKey != "" && pane.worktreeID != ""
}

// paneAgent returns the pane's row in the list of `orca worktree ps`, or nil when the list has no such row.
// Only the first worktree with the pane's id is read, as in the script.
func paneAgent(worktrees []orcaWorktree, pane closePane) *orcaAgent {
	w := slices.IndexFunc(worktrees, func(w orcaWorktree) bool { return w.WorktreeID == pane.worktreeID })
	if w < 0 {
		return nil
	}
	agents := worktrees[w].Agents
	a := slices.IndexFunc(agents, func(a orcaAgent) bool { return a.PaneKey == pane.paneKey })
	if a < 0 {
		return nil
	}
	return &agents[a]
}

// closeSession starts the worker that closes this session's pane, and returns at once. The session cannot
// close its own tab in the middle of a turn without cutting off the report that it is printing, so a detached
// child waits for the turn to end and closes it.
func (r *run) closeSession() error {
	pane, inOrca := r.closingPane()
	if !inOrca {
		r.say("not in an Orca terminal — nothing to close\n")
		return nil
	}
	result, err := r.orcaOrDie("worktree ps", orca.With("limit", "10000"))
	if err != nil {
		return err
	}
	agent := paneAgent(waitWorktrees(result), pane)
	if agent == nil {
		return fail("Orca shows no agent in pane %s of %s — refusing to close a tab it cannot watch", pane.paneKey, pane.worktreeID)
	}
	// The script let a folder or a log that cannot be made escape as Node's trace. Each is one line here.
	if err := os.MkdirAll(r.stateDir(), 0o755); err != nil {
		return fail("cannot make the folder of the close log — %s", err.Error())
	}
	// The worker gets this process's environment, and the prompt that the session has now. A prompt that
	// differs later is a new message, which keeps the tab open.
	var prompt any
	if agent.Prompt != nil {
		prompt = *agent.Prompt
	}
	worker := proc.Cmd{
		Name: r.e.Executable,
		Args: []string{"batch", "close-session-worker"},
		Env:  closeEnviron(r.e.environ(), closePromptVar, string(jscompat.Compact(prompt))),
	}
	if err := r.e.Run.Detach(worker, r.closeLog()); err != nil {
		return fail("cannot start the worker that closes %s — %s", pane.terminal, err.Error())
	}
	r.say("closing %s %ss after this turn ends, unless a new message arrives or it asks you something — log: %s\n", pane.terminal, seconds(r.cfg.closeGrace), r.closeLog())
	return nil
}

// closeEnviron returns an environment with one variable set. An entry that already names the variable is
// left out, so that the list holds the variable once, as the script's object did.
func closeEnviron(environ []string, name, value string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, entry := range environ {
		if !strings.HasPrefix(entry, name+"=") {
			out = append(out, entry)
		}
	}
	return append(out, name+"="+value)
}

// closeStartPrompt reads the prompt that the session had when `close-session` ran, from the variable that it
// set for the worker. No variable is no prompt, as is the JSON null.
//
// The script let a value that is no JSON escape as Node's trace, and compared any other JSON value with the
// session's prompt, which it could never equal. Both stop the worker here with one line, and the tab stays
// open either way.
func (r *run) closeStartPrompt() (*string, error) {
	text, set := r.e.variable(closePromptVar)
	if !set {
		return nil, nil
	}
	value, err := jscompat.Parse([]byte(text))
	if err != nil {
		return nil, fail("%s is not JSON (%s) — close-session-worker runs only under close-session", closePromptVar, err.Error())
	}
	switch prompt := value.(type) {
	case nil:
		return nil, nil
	case string:
		return &prompt, nil
	}
	return nil, fail("%s holds neither a text nor null — close-session-worker runs only under close-session", closePromptVar)
}

// closeSessionWorker waits for the turn of this session to end, and then closes its pane, or the whole tab
// when the pane is the tab's last. `close-session` starts it detached, with its output added to the close
// log, so each thing that it does is one line there, with the time and the terminal in front.
func (r *run) closeSessionWorker() error {
	pane, inOrca := r.closingPane()
	if !inOrca {
		return fail("close-session-worker runs only under close-session")
	}
	startPrompt, err := r.closeStartPrompt()
	if err != nil {
		return err
	}
	say := func(format string, a ...any) {
		r.say("%s %s: %s\n", r.e.now().UTC().Format(closeStamp), pane.terminal, fmt.Sprintf(format, a...))
	}
	graceMs := closeMs(r.cfg.closeGrace)
	deadline := r.e.nowMs() + closeMs(r.cfg.closeDeadline)
	check := func(ps []orcaWorktree, settledAt *float64) closeAction {
		return closeStep(closeCheck{Agent: paneAgent(ps, pane), StartPrompt: startPrompt, SettledAt: settledAt, Now: r.e.nowMs(), GraceMs: graceMs})
	}
	var settledAt *float64
	reads := 0
	// missing is why the last read gave no result. No text means that the last read gave one.
	missing := ""
	for r.e.nowMs() < deadline {
		// A read that fails is one missed poll. It is no reason to close, and none to give up.
		ps, reason, err := r.orcaCall(true, "worktree ps", orca.With("limit", "10000"))
		if err != nil {
			return err
		}
		if ps == nil {
			reason = closeReason(reason)
			if missing == "" {
				say("orca worktree ps failed, still polling — %s", reason)
			}
			missing = reason
		} else {
			missing = ""
			reads++
			step := check(waitWorktrees(ps), settledAt)
			switch step.Action {
			case closeAbort:
				say("left open — %s", step.Why)
				return nil
			case closeNow:
				return r.closePaneNow(pane, settledAt, check, say)
			}
			settledAt = step.SettledAt
		}
		r.e.sleep(closeEvery)
	}
	if reads == 0 {
		// The script printed the word null for a loop that never read, which only a deadline of no length
		// gives.
		last := missing
		if last == "" {
			last = "null"
		}
		say("left open — Orca never answered in %ss (last error: %s)", seconds(r.cfg.closeDeadline), last)
		return nil
	}
	failing := ""
	if missing != "" {
		failing = " (Orca was failing at the end: " + missing + ")"
	}
	say("left open — the turn did not end within %ss%s", seconds(r.cfg.closeDeadline), failing)
	return nil
}

// closePaneNow closes the pane, once closeStep said that it may go. check judges one more read of the pane,
// and say writes one line of the log.
func (r *run) closePaneNow(pane closePane, settledAt *float64, check func([]orcaWorktree, *float64) closeAction, say func(string, ...any)) error {
	// A close with `--tab` on a guess could close a pane that someone else is using.
	listed, reason, err := r.orcaCall(true, "terminal list", orca.With("worktree", "id:"+pane.worktreeID))
	if err != nil {
		return err
	}
	if listed == nil {
		return fail("%s: orca terminal list failed, so the other panes in this tab are unknown — left open (%s)", pane.terminal, closeReason(reason))
	}
	var list struct {
		Terminals []orcaTerminal `json:"terminals"`
		Truncated bool           `json:"truncated"`
	}
	// A list of another shape shows no pane, and closeArgs then closes this pane alone.
	if !decoded(listed, &list) {
		list.Terminals, list.Truncated = nil, false
	}
	args := closeArgs(list.Terminals, pane.terminal, pane.tabID, list.Truncated)
	// The list can take as long as a call to Orca is allowed to, and a message that is sent in that time
	// makes the session the user's again. So the pane is judged once more right before the close. Orca has no
	// close-if-unchanged, so this narrows the race to the close call itself.
	again, reason, err := r.orcaCall(true, "worktree ps", orca.With("limit", "10000"))
	if err != nil {
		return err
	}
	if again == nil {
		return fail("%s: orca worktree ps failed before the close, so the session state is unknown — left open (%s)", pane.terminal, closeReason(reason))
	}
	if recheck := check(waitWorktrees(again), settledAt); recheck.Action != closeNow {
		why := recheck.Why
		if why == "" {
			why = "the session changed before the close"
		}
		say("left open — %s", why)
		return nil
	}
	command, flags := fromArgs(args)
	_, reason, err = r.orcaCall(true, command, flags...)
	if err != nil {
		return err
	}
	if reason != "" {
		return fail("%s: orca terminal close failed — %s", pane.terminal, reason)
	}
	if slices.Contains(args, "--tab") {
		say("closed the tab")
	} else {
		say("closed the pane, other panes share its tab")
	}
	return nil
}

// closeReason is Orca's own words for a call that gave no result, or the script's words where Orca gave none.
func closeReason(reason string) string {
	if reason == "" {
		return "no result"
	}
	return reason
}

// closeMs is a time in milliseconds, as the script's numbers are.
func closeMs(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

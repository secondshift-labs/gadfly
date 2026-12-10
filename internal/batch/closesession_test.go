package batch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The verb `close-session` and the cases of its worker that the node test does not have. Each case of the
// worker was first run through the script, against the same stand-in `orca` and with a clock that only a
// `sleep` moves, and the lines that a case requires are the ones that the script wrote.
//
// No test here starts a real worker, and none can reach the real Orca: the stand-ins are the whole of PATH,
// the variables that name the pane are made up, and the runner of a `close-session` records the worker and
// starts nothing.

// closeRunner is the runner of a test of `close-session`. It records the worker that the verb starts, and
// starts no process for it. Every other call goes to the real runner.
type closeRunner struct {
	proc.OS
	// started holds each command that was detached, and logs the log file that it was given.
	started []proc.Cmd
	logs    []string
	// fail is what Detach returns.
	fail error
	// before runs ahead of each call that is captured, where a test sets it.
	before func(proc.Cmd)
}

// Detach implements proc.Runner.
func (c *closeRunner) Detach(cmd proc.Cmd, logPath string) error {
	c.started = append(c.started, cmd)
	c.logs = append(c.logs, logPath)
	return c.fail
}

// Capture implements proc.Runner.
func (c *closeRunner) Capture(ctx context.Context, cmd proc.Cmd) (proc.Result, error) {
	if c.before != nil {
		c.before(cmd)
	}
	return c.OS.Capture(ctx, cmd)
}

// closePrompt is the message that the session of the cases was sent last.
const closePrompt = "/gadfly-review-batch sweep"

// closeAgent is the pane's row in `orca worktree ps` for a state, with the prompt of the cases. more holds
// further members, each with a comma in front.
func closeAgent(state, more string) string {
	return `{"paneKey":"pk1","state":"` + state + `","prompt":"` + closePrompt + `"` + more + `}`
}

// closePs is one answer of `orca worktree ps`. It lists another worktree first, with a pane of the same key,
// and in the pane's own worktree another pane first, so that the pane is found by both of its names. agent is
// the pane's row as JSON, and no text is a worktree that has lost the row.
func closePs(agent string) standin.Answer {
	mine := ""
	if agent != "" {
		mine = `{"paneKey":"pk0","state":"working","prompt":"other pane"},` + agent
	}
	return standin.Answer{
		When:   []string{"worktree", "ps"},
		Stdout: orcaOK(`{"worktrees":[{"worktreeId":"wt0","agents":[{"paneKey":"pk1","state":"done","prompt":"another"}]},{"worktreeId":"wt1","agents":[` + mine + `]}]}`),
	}
}

// closeDown is an answer of Orca that refuses a call.
func closeDown(message string, when ...string) standin.Answer {
	return standin.Answer{When: when, Stdout: orcaRefusal("runtime_unavailable", message), Status: 1}
}

// closeList is the answer of `orca terminal list` with the pane's own terminal and the given others, each as
// JSON with a comma in front.
func closeList(others string) standin.Answer {
	return standin.Answer{When: []string{"terminal", "list"}, Stdout: orcaOK(`{"terminals":[{"handle":"term1","tabId":"tab1"}` + others + `]}`)}
}

// closeOK is the answer of an `orca terminal close` that worked.
func closeOK() standin.Answer {
	return standin.Answer{When: []string{"terminal", "close"}, Stdout: orcaOK(`{}`)}
}

// closeBox makes the machine of a test of the worker: the four variables that Orca sets in a terminal, the
// prompt that `close-session` hands on, a grace of a millisecond and a deadline of 30 seconds, as in the node
// test. vars changes them, and a variable with no value there is not set.
func closeBox(t *testing.T, vars map[string]string, answers ...standin.Answer) *box {
	t.Helper()
	b := newBox(t)
	b.Vars["ORCA_TERMINAL_HANDLE"] = "term1"
	b.Vars["ORCA_PANE_KEY"] = "pk1"
	b.Vars["ORCA_WORKTREE_ID"] = "wt1"
	b.Vars["ORCA_TAB_ID"] = "tab1"
	b.Vars["REVIEW_BATCH_CLOSE_PROMPT"] = `"` + closePrompt + `"`
	b.Vars["REVIEW_BATCH_CLOSE_GRACE_S"] = "0.001"
	b.Vars["REVIEW_BATCH_CLOSE_DEADLINE_S"] = "30"
	for name, value := range vars {
		if value == closeUnset {
			delete(b.Vars, name)
			continue
		}
		b.Vars[name] = value
	}
	if len(answers) > 0 {
		b.Stand.Add("orca", answers...)
	}
	return b
}

// closeUnset marks a variable that a case takes away.
const closeUnset = "\x00unset"

// The calls of the worker, as the stand-in records them.
const (
	closePsCall   = "worktree ps --limit 10000 --json"
	closeListCall = "terminal list --worktree id:wt1 --json"
	closeTabCall  = "terminal close --terminal term1 --tab --json"
	closePaneCall = "terminal close --terminal term1 --json"
)

// closeTimes repeats one call.
func closeTimes(n int, call string) []string {
	return slices.Repeat([]string{call}, n)
}

func TestTheWorkerClosesThePaneOnceItsTurnHasEndedAndStayedEnded(t *testing.T) {
	// at is the start of a line of the log, a number of seconds after the worker started.
	at := func(seconds int, line string) string {
		return time.Date(2026, 8, 28, 12, 0, seconds, 0, time.UTC).Format("2006-01-02T15:04:05.000Z") + " term1: " + line + "\n"
	}
	// closing is the order of the calls of a worker that closes at its second read.
	closing := func(last string) []string {
		return []string{closePsCall, closePsCall, closeListCall, closePsCall, last}
	}
	cases := []struct {
		name    string
		vars    map[string]string
		answers []standin.Answer
		status  int
		// log is what the worker printed on stdout, which `close-session` adds to the close log.
		log    string
		stderr string
		calls  []string
	}{
		{
			name:    "another live pane in the tab keeps the tab",
			answers: []standin.Answer{closePs(closeAgent("done", "")), closeList(`,{"handle":"term2","tabId":"tab1"}`), closeOK()},
			log:     at(5, "closed the pane, other panes share its tab"),
			calls:   closing(closePaneCall),
		},
		{
			name: "a pane that is orphaned, and one of another tab, do not share the tab",
			answers: []standin.Answer{
				closePs(closeAgent("done", "")),
				closeList(`,{"handle":"term2","tabId":"tab1","orphaned":true},{"handle":"term3","tabId":"tab9"}`),
				closeOK(),
			},
			log:   at(5, "closed the tab"),
			calls: closing(closeTabCall),
		},
		{
			// Orca lists an orphaned pane with a pty stand-in for its tab, and closes the tab that it recorded.
			name: "an orphaned pane that is still connected shares the tab that Orca recorded for it",
			answers: []standin.Answer{
				closePs(closeAgent("done", "")),
				closeList(`,{"handle":"term2","tabId":"pty:p2","leafId":"pty:p2","orphaned":true,"connected":true,"recordedPaneKey":"tab1:leaf2"}`),
				closeOK(),
			},
			log:   at(5, "closed the pane, other panes share its tab"),
			calls: closing(closePaneCall),
		},
		{
			// A list that was cut short proves nothing about the panes that it does not show.
			name: "a list that was cut short closes the pane alone",
			answers: []standin.Answer{
				closePs(closeAgent("done", "")),
				{When: []string{"terminal", "list"}, Stdout: orcaOK(`{"terminals":[{"handle":"term1","tabId":"tab1"}],"truncated":true}`)},
				closeOK(),
			},
			log:   at(5, "closed the pane, other panes share its tab"),
			calls: closing(closePaneCall),
		},
		{
			name:    "a terminal with no tab id is closed alone",
			vars:    map[string]string{"ORCA_TAB_ID": ""},
			answers: []standin.Answer{closePs(closeAgent("done", "")), closeList(""), closeOK()},
			log:     at(5, "closed the pane, other panes share its tab"),
			calls:   closing(closePaneCall),
		},
		{
			// With no variable the session had no prompt, and a row with none is still the same session.
			name:    "a session with no prompt is closed while it has none",
			vars:    map[string]string{"REVIEW_BATCH_CLOSE_PROMPT": closeUnset},
			answers: []standin.Answer{closePs(`{"paneKey":"pk1","state":"done","prompt":null}`), closeList(""), closeOK()},
			log:     at(5, "closed the tab"),
			calls:   closing(closeTabCall),
		},
		{
			// The turn runs for two reads and rests from the third, ten seconds in. The grace of eight
			// seconds has not passed at the fourth, and has at the fifth.
			name: "the grace starts when the turn first rests",
			vars: map[string]string{"REVIEW_BATCH_CLOSE_GRACE_S": "8"},
			answers: []standin.Answer{
				closePs(closeAgent("working", "")), closePs(closeAgent("working", "")), closePs(closeAgent("idle", "")),
				closeList(""), closeOK(),
			},
			log:   at(20, "closed the tab"),
			calls: append(closeTimes(5, closePsCall), closeListCall, closePsCall, closeTabCall),
		},
		{
			// Two reads fail, which is said once. One works and starts the grace. One gives no result, which
			// is said again, because a read worked in between. The next closes.
			name: "a read that fails is one missed poll, said once for each run of them",
			answers: []standin.Answer{
				closeDown("the runtime is down", "worktree", "ps"),
				{When: []string{"worktree", "ps"}, Stderr: "orca: socket hung up\n", Status: 1},
				closePs(closeAgent("done", "")),
				{When: []string{"worktree", "ps"}, Stdout: orcaOK(`null`)},
				closePs(closeAgent("done", "")),
				closeList(""), closeOK(),
			},
			log: at(0, "orca worktree ps failed, still polling — the runtime is down") +
				at(15, "orca worktree ps failed, still polling — no result") +
				at(20, "closed the tab"),
			calls: append(closeTimes(5, closePsCall), closeListCall, closePsCall, closeTabCall),
		},
		{
			name:    "an Orca that never answers leaves the tab open at the deadline",
			vars:    map[string]string{"REVIEW_BATCH_CLOSE_DEADLINE_S": "12"},
			answers: []standin.Answer{closeDown("the runtime is down", "worktree", "ps")},
			log: at(0, "orca worktree ps failed, still polling — the runtime is down") +
				at(15, "left open — Orca never answered in 12s (last error: the runtime is down)"),
			calls: closeTimes(3, closePsCall),
		},
		{
			name:    "a turn that does not end leaves the tab open at the deadline",
			vars:    map[string]string{"REVIEW_BATCH_CLOSE_DEADLINE_S": "12"},
			answers: []standin.Answer{closePs(closeAgent("working", ""))},
			log:     at(15, "left open — the turn did not end within 12s"),
			calls:   closeTimes(3, closePsCall),
		},
		{
			name:    "a turn that does not end, with an Orca that fails at the end",
			vars:    map[string]string{"REVIEW_BATCH_CLOSE_DEADLINE_S": "12"},
			answers: []standin.Answer{closePs(closeAgent("working", "")), closeDown("the runtime is down", "worktree", "ps")},
			log: at(5, "orca worktree ps failed, still polling — the runtime is down") +
				at(15, "left open — the turn did not end within 12s (Orca was failing at the end: the runtime is down)"),
			calls: closeTimes(3, closePsCall),
		},
		{
			name:    "a list of the terminals that fails leaves the tab open",
			answers: []standin.Answer{closePs(closeAgent("done", "")), closeDown("no such worktree", "terminal", "list")},
			status:  1,
			stderr:  "review-batch: term1: orca terminal list failed, so the other panes in this tab are unknown — left open (no such worktree)\n",
			calls:   []string{closePsCall, closePsCall, closeListCall},
		},
		{
			name:    "a list of the terminals with no result leaves the tab open",
			answers: []standin.Answer{closePs(closeAgent("done", "")), {When: []string{"terminal", "list"}, Stdout: orcaOK(`null`)}},
			status:  1,
			stderr:  "review-batch: term1: orca terminal list failed, so the other panes in this tab are unknown — left open (no result)\n",
			calls:   []string{closePsCall, closePsCall, closeListCall},
		},
		{
			name: "a read that fails right before the close leaves the tab open",
			answers: []standin.Answer{
				closePs(closeAgent("done", "")), closePs(closeAgent("done", "")), closeDown("the runtime is down", "worktree", "ps"),
				closeList(""), closeOK(),
			},
			status: 1,
			stderr: "review-batch: term1: orca worktree ps failed before the close, so the session state is unknown — left open (the runtime is down)\n",
			calls:  []string{closePsCall, closePsCall, closeListCall, closePsCall},
		},
		{
			name:    "a close that Orca refuses is a failure",
			answers: []standin.Answer{closePs(closeAgent("done", "")), closeList(""), closeDown("the terminal is busy", "terminal", "close")},
			status:  1,
			stderr:  "review-batch: term1: orca terminal close failed — the terminal is busy\n",
			calls:   closing(closeTabCall),
		},
		{
			name:    "a pane that is gone from Orca is left",
			answers: []standin.Answer{closePs("")},
			log:     at(0, "left open — the pane is gone from Orca"),
			calls:   []string{closePsCall},
		},
		{
			name:    "a turn that was interrupted is left open",
			answers: []standin.Answer{closePs(closeAgent("done", `,"interrupted":true`))},
			log:     at(0, "left open — the turn was interrupted"),
			calls:   []string{closePsCall},
		},
		{
			name:    "a session that waits on its user is left open",
			answers: []standin.Answer{closePs(closeAgent("waiting", ""))},
			log:     at(0, "left open — the session is waiting on you"),
			calls:   []string{closePsCall},
		},
		{
			name:    "a session that works again inside the grace is left open",
			vars:    map[string]string{"REVIEW_BATCH_CLOSE_GRACE_S": "8"},
			answers: []standin.Answer{closePs(closeAgent("done", "")), closePs(closeAgent("working", ""))},
			log:     at(5, "left open — the session started working again"),
			calls:   []string{closePsCall, closePsCall},
		},
		{
			// The third read is the one after the list of the terminals.
			name: "a session that works again while the terminals are listed is left open",
			answers: []standin.Answer{
				closePs(closeAgent("done", "")), closePs(closeAgent("done", "")), closePs(closeAgent("working", "")),
				closeList(""), closeOK(),
			},
			log:   at(5, "left open — the session started working again"),
			calls: []string{closePsCall, closePsCall, closeListCall, closePsCall},
		},
		{
			name:    "a pane in a state that is not known is left open",
			answers: []standin.Answer{closePs(closeAgent("paused", ""))},
			log:     at(0, "left open — the pane is in an unknown state 'paused'"),
			calls:   []string{closePsCall},
		},
		{
			name:    "a pane with no state is left open, with the script's word for it",
			answers: []standin.Answer{closePs(`{"paneKey":"pk1","prompt":"` + closePrompt + `"}`)},
			log:     at(0, "left open — the pane is in an unknown state 'undefined'"),
			calls:   []string{closePsCall},
		},
		{
			name:    "outside an Orca terminal the worker refuses",
			vars:    map[string]string{"ORCA_PANE_KEY": ""},
			answers: []standin.Answer{closePs(closeAgent("done", ""))},
			status:  1,
			stderr:  "review-batch: close-session-worker runs only under close-session\n",
		},
		{
			// The script compared the session's prompt with the number, which no prompt equals, and wrote
			// that a new message arrived. The worker stops here, and the tab stays open either way.
			name:    "a prompt from close-session that is neither a text nor null stops the worker",
			vars:    map[string]string{"REVIEW_BATCH_CLOSE_PROMPT": "5"},
			answers: []standin.Answer{closePs(closeAgent("done", ""))},
			status:  1,
			stderr:  "review-batch: REVIEW_BATCH_CLOSE_PROMPT holds neither a text nor null — close-session-worker runs only under close-session\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := closeBox(t, c.vars, c.answers...)
			if status := b.run("close-session-worker"); status != c.status {
				t.Errorf("status = %d, want %d", status, c.status)
			}
			if got := b.Out.String(); got != c.log {
				t.Errorf("log:\n%s\nwant:\n%s", got, c.log)
			}
			if got := b.Err.String(); got != c.stderr {
				t.Errorf("stderr:\n%s\nwant:\n%s", got, c.stderr)
			}
			if got, want := strings.Join(closeCalls(b), "\n"), strings.Join(c.calls, "\n"); got != want {
				t.Errorf("calls:\n%s\nwant:\n%s", got, want)
			}
			for _, d := range b.Slept {
				if d != 5*time.Second {
					t.Errorf("a rest of %s, want 5s", d)
				}
			}
		})
	}
}

func TestAClockThatStepsBackWhileTheTerminalsAreListedLeavesTheTabOpen(t *testing.T) {
	// The worker reads the time of day, which a correction of the machine's clock can move back. The grace of
	// eight seconds has passed at the third read, ten seconds in. While the terminals are listed the clock
	// goes back four seconds, so the read before the close finds the grace not yet over. That is neither a
	// close nor a reason that closeStep names, and the worker says so in its own words.
	b := closeBox(t, map[string]string{"REVIEW_BATCH_CLOSE_GRACE_S": "8"}, closePs(closeAgent("done", "")), closeList(""), closeOK())
	runner := &closeRunner{}
	runner.before = func(cmd proc.Cmd) {
		if cmd.Name == "orca" && strings.HasPrefix(strings.Join(cmd.Args, " "), "terminal list ") {
			b.Now = b.Now.Add(-4 * time.Second)
		}
	}
	b.Env.Run = runner
	if status := b.run("close-session-worker"); status != 0 || b.Err.Len() != 0 {
		t.Fatalf("status %d, stderr %q", status, b.Err)
	}
	if got, want := b.Out.String(), "2026-08-28T12:00:06.000Z term1: left open — the session changed before the close\n"; got != want {
		t.Errorf("log = %q, want %q", got, want)
	}
	want := []string{closePsCall, closePsCall, closePsCall, closeListCall, closePsCall}
	if got := closeCalls(b); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

func TestAPromptFromCloseSessionThatIsNoJSONStopsTheWorker(t *testing.T) {
	// The script stopped with Node's trace. A variable that is set and empty is no JSON either.
	for _, value := range []string{"not json", ""} {
		b := closeBox(t, map[string]string{"REVIEW_BATCH_CLOSE_PROMPT": value}, closePs(closeAgent("done", "")))
		status := b.run("close-session-worker")
		if status != 1 || b.Out.Len() != 0 || !strings.HasPrefix(b.Err.String(), "review-batch: REVIEW_BATCH_CLOSE_PROMPT is not JSON (") {
			t.Errorf("%q: status %d, stdout %q, stderr %q", value, status, b.Out, b.Err)
		}
		if calls := closeCalls(b); len(calls) != 0 {
			t.Errorf("%q: the worker called orca: %q", value, calls)
		}
	}
}

// closeSessionBox makes the machine of a test of `close-session`: the pane's variables, a stand-in `orca`
// with the given answers, and a runner that records the worker and starts nothing.
func closeSessionBox(t *testing.T, vars map[string]string, answers ...standin.Answer) (*box, *closeRunner) {
	t.Helper()
	b := closeBox(t, vars, answers...)
	// `close-session` runs in a session whose variables hold no prompt of an earlier close, and with the
	// script's own grace and deadline.
	for _, name := range []string{"REVIEW_BATCH_CLOSE_PROMPT", "REVIEW_BATCH_CLOSE_GRACE_S", "REVIEW_BATCH_CLOSE_DEADLINE_S"} {
		if _, given := vars[name]; !given {
			delete(b.Vars, name)
		}
	}
	runner := &closeRunner{}
	b.Env.Run = runner
	return b, runner
}

func TestCloseSessionStartsAWorkerAndReturnsAtOnce(t *testing.T) {
	// The session's prompt holds what JSON escapes, and what Go's own encoder escapes and JavaScript's does not.
	b, runner := closeSessionBox(t, nil, closePs(`{"paneKey":"pk1","state":"working","prompt":"say \"hi\" — <now>\n"}`))
	b.Env.Executable = "/opt/gadfly/bin/gadfly"
	closeLog := filepath.Join(b.stateDir(), "close-session.log")

	if status := b.run("close-session"); status != 0 || b.Err.Len() != 0 {
		t.Fatalf("status %d, stderr %q", status, b.Err)
	}
	if got, want := b.Out.String(), "closing term1 60s after this turn ends, unless a new message arrives or it asks you something — log: "+closeLog+"\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if got := closeCalls(b); len(got) != 1 || got[0] != closePsCall {
		t.Errorf("calls = %q", got)
	}
	// The worker is this binary again, detached, with its output added to the close log.
	if len(runner.started) != 1 {
		t.Fatalf("%d workers were started, want 1", len(runner.started))
	}
	worker := runner.started[0]
	if worker.Name != "/opt/gadfly/bin/gadfly" || strings.Join(worker.Args, " ") != "batch close-session-worker" || worker.Dir != "" {
		t.Errorf("the worker is %s %q in %q", worker.Name, worker.Args, worker.Dir)
	}
	if runner.logs[0] != closeLog {
		t.Errorf("the worker's log is %s, want %s", runner.logs[0], closeLog)
	}
	// The log's folder is there before the worker starts, because the runner opens the log in it.
	if info, err := os.Stat(b.stateDir()); err != nil || !info.IsDir() {
		t.Errorf("the state folder was not made: %v", err)
	}
	// The worker gets the whole environment of this process, and the session's prompt as JSON, as
	// JSON.stringify wrote it.
	env := map[string]string{}
	for _, entry := range worker.Env {
		name, value, _ := strings.Cut(entry, "=")
		if _, twice := env[name]; twice {
			t.Errorf("the worker's environment holds %s twice", name)
		}
		env[name] = value
	}
	if got, want := env["REVIEW_BATCH_CLOSE_PROMPT"], `"say \"hi\" — <now>\n"`; got != want {
		t.Errorf("the prompt for the worker is %s, want %s", got, want)
	}
	for _, name := range []string{"PATH", "XDG_STATE_HOME", "ORCA_TERMINAL_HANDLE", "ORCA_PANE_KEY", "ORCA_WORKTREE_ID", "ORCA_TAB_ID"} {
		if want, set := b.Vars[name]; set && env[name] != want {
			t.Errorf("the worker's %s is %q, want %q", name, env[name], want)
		}
		if _, there := env[name]; !there {
			t.Errorf("the worker's environment lacks %s", name)
		}
	}

	// What the verb handed on is what the worker reads: with that prompt still in the session, the worker
	// closes the tab.
	w := closeBox(t, map[string]string{"REVIEW_BATCH_CLOSE_PROMPT": env["REVIEW_BATCH_CLOSE_PROMPT"]},
		closePs(`{"paneKey":"pk1","state":"done","prompt":"say \"hi\" — <now>\n"}`), closeList(""), closeOK())
	if status := w.run("close-session-worker"); status != 0 || w.Out.String() != "2026-08-28T12:00:05.000Z term1: closed the tab\n" {
		t.Errorf("the worker: status %d, stdout %q, stderr %q", status, w.Out, w.Err)
	}
}

func TestCloseSessionHandsOnTheSessionsPromptInThePlaceOfAnOlderOne(t *testing.T) {
	// A prompt of an earlier close is still in the session's environment. The worker gets the present one,
	// once. A session with no prompt hands on null, and the grace in the line is the setting's.
	for _, c := range []struct {
		row, want string
	}{
		{`{"paneKey":"pk1","state":"working","prompt":"` + closePrompt + `"}`, `"` + closePrompt + `"`},
		{`{"paneKey":"pk1","state":"working","prompt":null}`, "null"},
		{`{"paneKey":"pk1","state":"working"}`, "null"},
	} {
		b, runner := closeSessionBox(t, map[string]string{"REVIEW_BATCH_CLOSE_PROMPT": `"an older prompt"`, "REVIEW_BATCH_CLOSE_GRACE_S": "2.5"}, closePs(c.row))
		if status := b.run("close-session"); status != 0 || !strings.HasPrefix(b.Out.String(), "closing term1 2.5s after this turn ends, ") {
			t.Fatalf("%s: status %d, stdout %q, stderr %q", c.row, status, b.Out, b.Err)
		}
		var prompts []string
		for _, entry := range runner.started[0].Env {
			if value, is := strings.CutPrefix(entry, "REVIEW_BATCH_CLOSE_PROMPT="); is {
				prompts = append(prompts, value)
			}
		}
		if len(prompts) != 1 || prompts[0] != c.want {
			t.Errorf("%s: the prompt for the worker is %q, want %s once", c.row, prompts, c.want)
		}
	}
}

func TestCloseSessionOutsideAnOrcaTerminalClosesNothing(t *testing.T) {
	// Each of the three variables that name the pane is required. The tab's id is not.
	for _, missing := range []string{"ORCA_TERMINAL_HANDLE", "ORCA_PANE_KEY", "ORCA_WORKTREE_ID"} {
		for _, value := range []string{closeUnset, ""} {
			b, runner := closeSessionBox(t, map[string]string{missing: value}, closePs(closeAgent("working", "")))
			if status := b.run("close-session"); status != 0 || b.Out.String() != "not in an Orca terminal — nothing to close\n" || b.Err.Len() != 0 {
				t.Errorf("without %s: status %d, stdout %q, stderr %q", missing, status, b.Out, b.Err)
			}
			if len(runner.started) != 0 || len(closeCalls(b)) != 0 {
				t.Errorf("without %s: %d workers were started, and orca was called %q", missing, len(runner.started), closeCalls(b))
			}
		}
	}
	b, runner := closeSessionBox(t, map[string]string{"ORCA_TAB_ID": closeUnset}, closePs(closeAgent("working", "")))
	if status := b.run("close-session"); status != 0 || len(runner.started) != 1 {
		t.Errorf("without ORCA_TAB_ID: status %d, %d workers, stderr %q", status, len(runner.started), b.Err)
	}
}

func TestCloseSessionRefusesWhatItCannotWatch(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		answers []standin.Answer
		fail    error
		stderr  string
		// asked says that Orca was asked for its worktrees before the verb stopped.
		asked bool
	}{
		{
			name:    "an argument",
			args:    []string{"--force"},
			answers: []standin.Answer{closePs(closeAgent("working", ""))},
			stderr:  "review-batch: close-session takes no arguments or flags — it closes the Orca tab it runs in\n",
		},
		{
			name:    "an Orca that is down",
			answers: []standin.Answer{closeDown("the runtime is down", "worktree", "ps")},
			stderr:  "review-batch: orca worktree ps --limit 10000 failed (the runtime is down) — check `orca status`, and start Orca with `orca open`\n",
			asked:   true,
		},
		{
			name:    "a pane with no agent's row",
			answers: []standin.Answer{closePs("")},
			stderr:  "review-batch: Orca shows no agent in pane pk1 of wt1 — refusing to close a tab it cannot watch\n",
			asked:   true,
		},
		{
			name:    "a list of worktrees of another shape",
			answers: []standin.Answer{{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"worktrees":"none"}`)}},
			stderr:  "review-batch: Orca shows no agent in pane pk1 of wt1 — refusing to close a tab it cannot watch\n",
			asked:   true,
		},
		{
			// The script had no line for a worker that does not start. This one names the terminal that stays.
			name:    "a worker that does not start",
			answers: []standin.Answer{closePs(closeAgent("working", ""))},
			fail:    errors.New("start gadfly: no such file"),
			stderr:  "review-batch: cannot start the worker that closes term1 — start gadfly: no such file\n",
			asked:   true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, runner := closeSessionBox(t, nil, c.answers...)
			runner.fail = c.fail
			status := b.run(append([]string{"close-session"}, c.args...)...)
			if status != 1 || b.Out.Len() != 0 || b.Err.String() != c.stderr {
				t.Errorf("status %d, stdout %q, stderr %q, want %q", status, b.Out, b.Err, c.stderr)
			}
			if c.fail == nil && len(runner.started) != 0 {
				t.Errorf("%d workers were started, want none", len(runner.started))
			}
			if got := len(closeCalls(b)) == 1; got != c.asked {
				t.Errorf("orca was called %q", closeCalls(b))
			}
		})
	}
}

func TestThePaneOfASessionIsFoundByItsWorktreeAndItsKey(t *testing.T) {
	prompt := "p"
	worktrees := []orcaWorktree{
		{WorktreeID: "wt0", Agents: []orcaAgent{{PaneKey: "pk1"}}},
		{WorktreeID: "wt1", Agents: []orcaAgent{{PaneKey: "pk0"}, {PaneKey: "pk1", Prompt: &prompt}, {PaneKey: "pk1"}}},
		// Only the first worktree with the id is read, as in the script.
		{WorktreeID: "wt2"},
		{WorktreeID: "wt2", Agents: []orcaAgent{{PaneKey: "pk1"}}},
	}
	if got := paneAgent(worktrees, closePane{worktreeID: "wt1", paneKey: "pk1"}); got == nil || got.Prompt != &prompt {
		t.Errorf("agent = %+v, want the first row of pk1 in wt1", got)
	}
	for _, pane := range []closePane{{worktreeID: "wt9", paneKey: "pk1"}, {worktreeID: "wt1", paneKey: "pk9"}, {worktreeID: "wt2", paneKey: "pk1"}} {
		if got := paneAgent(worktrees, pane); got != nil {
			t.Errorf("%+v: agent = %+v, want none", pane, got)
		}
	}
	if got := paneAgent(nil, closePane{worktreeID: "wt1", paneKey: "pk1"}); got != nil {
		t.Errorf("no list: agent = %+v", got)
	}
}

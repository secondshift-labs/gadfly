package batch

import (
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The two cases of the script's close-worker.test.js. Each runs the worker against a stand-in `orca` on PATH,
// so that the order of the worker's calls to Orca is tested, and not only the closeStep that it feeds.

// closeWorkerRun runs the worker as the node test's runWorker did. prompts is what each `orca worktree ps` in
// turn reports as the pane's prompt, and the last one is repeated. It returns the machine and the exit status.
func closeWorkerRun(t *testing.T, prompts ...string) (*box, int) {
	t.Helper()
	b := newBox(t)
	for _, prompt := range prompts {
		b.Stand.Add("orca", standin.Answer{
			When:   []string{"worktree", "ps"},
			Stdout: orcaOK(`{"worktrees":[{"worktreeId":"wt1","agents":[{"paneKey":"pk1","state":"done","prompt":` + string(jscompat.Compact(prompt)) + `}]}]}`),
		})
	}
	b.Stand.Add("orca",
		standin.Answer{When: []string{"terminal", "list"}, Stdout: orcaOK(`{"terminals":[{"handle":"term1","tabId":"tab1"}]}`)},
		standin.Answer{When: []string{"terminal", "close"}, Stdout: orcaOK(`{}`)},
	)
	b.Vars["ORCA_TERMINAL_HANDLE"] = "term1"
	b.Vars["ORCA_PANE_KEY"] = "pk1"
	b.Vars["ORCA_WORKTREE_ID"] = "wt1"
	b.Vars["ORCA_TAB_ID"] = "tab1"
	b.Vars["REVIEW_BATCH_CLOSE_PROMPT"] = string(jscompat.Compact(prompts[0]))
	// The grace MUST be positive, so the first poll only starts it and the next one, five seconds on, closes.
	b.Vars["REVIEW_BATCH_CLOSE_GRACE_S"] = "0.001"
	b.Vars["REVIEW_BATCH_CLOSE_DEADLINE_S"] = "30"
	return b, b.run("close-session-worker")
}

// closeCalls returns the calls that the stand-in `orca` got, each as one line.
func closeCalls(b *box) []string {
	var lines []string
	for _, call := range b.Stand.Calls("orca") {
		lines = append(lines, strings.Join(call, " "))
	}
	return lines
}

// closeClosed returns the `orca terminal close` calls among the stand-in's calls, which the node test's
// stand-in wrote to closed.log.
func closeClosed(b *box) []string {
	var closed []string
	for _, line := range closeCalls(b) {
		if strings.HasPrefix(line, "terminal close ") {
			closed = append(closed, line)
		}
	}
	return closed
}

func TestAQuietSessionIsClosedWithItsTabWhenItIsTheTabsLastPane(t *testing.T) {
	b, status := closeWorkerRun(t, "/gadfly-review-batch sweep")
	if status != 0 || b.Err.Len() != 0 {
		t.Fatalf("status %d, stderr %q", status, b.Err)
	}
	if got := closeClosed(b); len(got) != 1 || got[0] != "terminal close --terminal term1 --tab --json" {
		t.Errorf("closed = %q", got)
	}
	if got, want := b.Out.String(), "2026-08-28T12:00:05.000Z term1: closed the tab\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	// The whole order: a read that starts the grace, one that ends it, the list of the tab's panes, the read
	// before the close, and the close.
	want := []string{
		"worktree ps --limit 10000 --json",
		"worktree ps --limit 10000 --json",
		"terminal list --worktree id:wt1 --json",
		"worktree ps --limit 10000 --json",
		"terminal close --terminal term1 --tab --json",
	}
	if got := closeCalls(b); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls = %q, want %q", got, want)
	}
	if len(b.Slept) != 1 || b.Slept[0] != 5*time.Second {
		t.Errorf("slept %v, want one wait of 5s", b.Slept)
	}
}

func TestAMessageThatArrivesWhileTheTerminalsAreListedKeepsTheSessionOpen(t *testing.T) {
	// The third ps is the check after the list of the terminals.
	b, status := closeWorkerRun(t, "/gadfly-review-batch sweep", "/gadfly-review-batch sweep", "one more thing")
	if status != 0 || b.Err.Len() != 0 {
		t.Fatalf("status %d, stderr %q", status, b.Err)
	}
	if got := closeClosed(b); len(got) != 0 {
		t.Errorf("closed = %q, want nothing", got)
	}
	if got, want := b.Out.String(), "2026-08-28T12:00:05.000Z term1: left open — a new message arrived in the session\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

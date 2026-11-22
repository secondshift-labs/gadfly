package orca

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

func TestCallReturnsTheResultOfACommandInTheTable(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{Stdout: `{"ok":true,"result":{"worktrees":[{"id":"w1"}],"truncated":false}}` + "\n"})
	got := client().Call(context.Background(), time.Minute, "worktree ps", With("limit", "10000"))
	if got.Error != "" || got.TimedOut || string(got.Result) != `{"worktrees":[{"id":"w1"}],"truncated":false}` {
		t.Errorf("answer = %+v", got)
	}
	// The flags go in the order that they were given, each value after its flag, and --json comes last.
	client().Call(context.Background(), time.Minute, "terminal send", With("terminal", "t1"), With("text", "--not a flag"), On("enter"))
	want := [][]string{
		{"worktree", "ps", "--limit", "10000", "--json"},
		{"terminal", "send", "--terminal", "t1", "--text", "--not a flag", "--enter", "--json"},
	}
	if calls := d.Calls("orca"); !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}

func TestCallReadsEachWayThatACallHasNoResult(t *testing.T) {
	for name, c := range map[string]struct {
		answer standin.Answer
		want   Answer
	}{
		// Orca prints JSON for a refusal and exits with a status other than 0.
		"a refusal with a message": {
			standin.Answer{Stdout: `{"ok":false,"error":{"code":"selector_not_found","message":"no worktree here"}}`, Status: 1},
			Answer{Error: "no worktree here", Code: "selector_not_found"}},
		"a refusal with no message is reported whole": {
			standin.Answer{Stdout: `{"ok":false,"error":"nope"}`, Status: 1},
			Answer{Error: `{"ok":false,"error":"nope"}`}},
		"a failure that printed no JSON": {
			standin.Answer{Stderr: "orca: runtime is not running\n", Status: 2},
			Answer{Error: "orca: runtime is not running"}},
		"a failure that printed nothing": {
			standin.Answer{Status: 3},
			Answer{Error: "orca repo list exited with status 3"}},
		"output that is not JSON": {
			standin.Answer{Stdout: "starting up...\n"},
			Answer{Error: "unparseable JSON ("}},
		"an answer with no ok is a result": {
			standin.Answer{Stdout: `{"result":{"repos":[]}}`},
			Answer{Result: []byte(`{"repos":[]}`)}},
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.New(t)
			d.Add("orca", c.answer)
			got := client().Call(context.Background(), time.Minute, "repo list")
			if got.Code != c.want.Code || got.TimedOut || string(got.Result) != string(c.want.Result) || !strings.HasPrefix(got.Error, c.want.Error) || (c.want.Error == "") != (got.Error == "") {
				t.Errorf("answer = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestCallStopsAtItsLimitAndSaysSo(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{Run: "sleep 5"})
	start := time.Now()
	got := client().Call(context.Background(), 200*time.Millisecond, "status")
	if !got.TimedOut || got.Result != nil || got.Error == "" {
		t.Errorf("answer = %+v", got)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the call took %s past a limit of 200ms", took)
	}
}

func TestCallWithNoOrcaOnPathSaysSo(t *testing.T) {
	standin.Only(t)
	got := client().Call(context.Background(), time.Minute, "status")
	if got.Error == "" || got.TimedOut || got.Result != nil {
		t.Errorf("answer = %+v", got)
	}
}

func TestCallRefusesACommandOrAFlagThatTheTableDoesNotHold(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{Stdout: `{"ok":true,"result":{}}`})
	for want, call := range map[string]func() Answer{
		"gadfly's table of Orca commands does not hold `orca worktree archive`": func() Answer {
			return client().Call(context.Background(), time.Minute, "worktree archive")
		},
		"gadfly's table of Orca commands does not hold `orca worktree rm --delete-branch`": func() Answer {
			return client().Call(context.Background(), time.Minute, "worktree rm", With("worktree", "id:w1"), On("delete-branch"))
		},
	} {
		if got := call(); got.Error != want || got.Result != nil {
			t.Errorf("answer = %+v, want the error %q", got, want)
		}
	}
	// Orca was not asked: a call that the table lacks is one that `gadfly doctor` could not have checked.
	if calls := d.Calls("orca"); len(calls) != 0 {
		t.Errorf("orca was called: %q", calls)
	}
}

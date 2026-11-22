package batch

import (
	"reflect"
	"strings"
	"testing"
)

// These are the cases of the batch script's closer.test.js, with the same reads of the pane and the same
// expected values.

const dispatchPrompt = "/gadfly-review-batch sweep"

func str(s string) *string   { return &s }
func num(n float64) *float64 { return &n }

// rowIn is an agent's row in a state, with the prompt that the session was dispatched with.
func rowIn(state string) *orcaAgent {
	return &orcaAgent{State: str(state), Prompt: str(dispatchPrompt)}
}

// step is one read as the script's tests make it: at the time 1000, with a grace of 60.
func step(agent *orcaAgent, settledAt *float64) closeAction {
	return closeStep(closeCheck{Agent: agent, StartPrompt: str(dispatchPrompt), SettledAt: settledAt, Now: 1000, GraceMs: 60})
}

func TestAWorkingPaneWaitsUntilItFirstRests(t *testing.T) {
	if got := step(rowIn("working"), nil); !reflect.DeepEqual(got, closeAction{Action: "wait"}) {
		t.Errorf("step = %+v", got)
	}
}

func TestWorkingAgainAfterARestAbortsEvenOnTheSamePrompt(t *testing.T) {
	got := step(rowIn("working"), num(990))
	if got.Action != "abort" || !strings.Contains(got.Why, "working again") {
		t.Errorf("step = %+v", got)
	}
}

func TestAPaneAtRestWaitsOutTheGraceThenCloses(t *testing.T) {
	for _, c := range []struct {
		settledAt *float64
		want      closeAction
	}{
		{nil, closeAction{Action: "wait", SettledAt: num(1000)}},
		{num(950), closeAction{Action: "wait", SettledAt: num(950)}},
		{num(940), closeAction{Action: "close"}},
	} {
		if got := step(rowIn("done"), c.settledAt); !reflect.DeepEqual(got, c.want) {
			t.Errorf("step = %+v, want %+v", got, c.want)
		}
	}
}

func TestANewMessageAbortsEvenAtRestPastTheGrace(t *testing.T) {
	got := step(&orcaAgent{State: str("done"), Prompt: str("thanks, now also do X")}, num(0))
	if got.Action != "abort" || !strings.Contains(got.Why, "new message") {
		t.Errorf("step = %+v", got)
	}
}

func TestAPaneWaitingOnTheUserAborts(t *testing.T) {
	for _, state := range []string{"waiting", "blocked"} {
		if got := step(rowIn(state), nil); got.Action != "abort" {
			t.Errorf("%s: step = %+v", state, got)
		}
	}
}

func TestAnInterruptedMissingOrUnknownPaneAborts(t *testing.T) {
	interrupted := rowIn("done")
	interrupted.Interrupted = true
	if got := step(interrupted, nil); got.Action != "abort" {
		t.Errorf("interrupted: step = %+v", got)
	}
	if got := step(nil, nil); got.Action != "abort" {
		t.Errorf("missing: step = %+v", got)
	}
	if got := step(rowIn("zombie"), nil); !strings.Contains(got.Why, "unknown state 'zombie'") {
		t.Errorf("unknown: step = %+v", got)
	}
}

func TestTheWholeTabClosesOnlyWhenThisPaneIsItsLastLiveOne(t *testing.T) {
	base := []string{"terminal", "close", "--terminal", "t1"}
	withTab := append(append([]string{}, base...), "--tab")
	row := func(handle, tabID string) orcaTerminal { return orcaTerminal{Handle: handle, TabID: tabID} }
	orphan := orcaTerminal{Handle: "t2", TabID: "A", Orphaned: true}
	for _, c := range []struct {
		terminals []orcaTerminal
		tabID     string
		want      []string
	}{
		{[]orcaTerminal{row("t1", "A"), row("t2", "B")}, "A", withTab},
		{[]orcaTerminal{row("t1", "A"), row("t2", "A")}, "A", base},
		{[]orcaTerminal{row("t1", "A"), orphan}, "A", withTab},
		// The script's case has no tab here, which is an empty one.
		{[]orcaTerminal{row("t1", "A")}, "", base},
	} {
		if got := closeArgs(c.terminals, "t1", c.tabID, false); !reflect.DeepEqual(got, c.want) {
			t.Errorf("closeArgs(%+v, t1, %q) = %q, want %q", c.terminals, c.tabID, got, c.want)
		}
	}
}

func TestAListMissingThisPaneOrTruncatedClosesOnlyThePane(t *testing.T) {
	base := []string{"terminal", "close", "--terminal", "t1"}
	if got := closeArgs([]orcaTerminal{{Handle: "t9", TabID: "B"}}, "t1", "A", false); !reflect.DeepEqual(got, base) {
		t.Errorf("a list with no t1: %q", got)
	}
	if got := closeArgs([]orcaTerminal{{Handle: "t1", TabID: "A"}}, "t1", "A", true); !reflect.DeepEqual(got, base) {
		t.Errorf("a list that was cut short: %q", got)
	}
}

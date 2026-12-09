package batch

// When the pane that dispatched a sweep may be closed. It is a port of the batch script's closer.js. The worker
// that `close-session` starts asks Orca for the pane again and again, and hands each read to closeStep. The
// pane is closed only once its turn has ended and stayed ended, so that the report it printed is on the screen
// before the tab goes.

import "strings"

// The three things that closeStep can say.
const (
	closeAbort = "abort"
	closeWait  = "wait"
	closeNow   = "close"
)

// closeCheck is one read of the pane, with what the worker knows from earlier reads.
type closeCheck struct {
	// Agent is the pane's row from `orca worktree ps`, or nil when the row is gone.
	Agent *orcaAgent
	// StartPrompt is the prompt that the session had when the close was asked for, or nil for none.
	StartPrompt *string
	// SettledAt is when the pane was first seen at rest, in milliseconds, or nil.
	SettledAt *float64
	// Now and GraceMs are the present time and how long the pane must stay at rest, in milliseconds.
	Now     float64
	GraceMs float64
}

// closeAction is what to do after one read. Why is set for an abort. SettledAt is set for a wait, and is the
// value to hand to the next read.
type closeAction struct {
	Action    string
	Why       string
	SettledAt *float64
}

func abort(why string) closeAction { return closeAction{Action: closeAbort, Why: why} }

// closeStep judges one read of the pane. It says close only for a pane that is done or idle and has been so
// for the whole grace time.
func closeStep(c closeCheck) closeAction {
	agent := c.Agent
	if agent == nil {
		return abort("the pane is gone from Orca")
	}
	if agent.Interrupted {
		return abort("the turn was interrupted")
	}
	// A new message means that someone is using the session, so it is no longer a finished dispatch.
	if (agent.Prompt == nil) != (c.StartPrompt == nil) || (agent.Prompt != nil && *agent.Prompt != *c.StartPrompt) {
		return abort("a new message arrived in the session")
	}
	if is(agent.State, "waiting") || is(agent.State, "blocked") {
		return abort("the session is waiting on you")
	}
	// Work after a rest is a new turn, also one that the same prompt started when it was sent twice, which
	// the check of the prompt cannot see.
	if is(agent.State, "working") {
		if c.SettledAt == nil {
			return closeAction{Action: closeWait}
		}
		return abort("the session started working again")
	}
	if is(agent.State, "done") || is(agent.State, "idle") {
		since := c.Now
		if c.SettledAt != nil {
			since = *c.SettledAt
		}
		if c.Now-since >= c.GraceMs {
			return closeAction{Action: closeNow}
		}
		return closeAction{Action: closeWait, SettledAt: &since}
	}
	return abort("the pane is in an unknown state '" + shown(agent.State, "undefined") + "'")
}

// orcaTerminal is one row of `orca terminal list`.
type orcaTerminal struct {
	Handle string `json:"handle"`
	// TabID and LeafID are the two halves of a pane's key.
	TabID  string `json:"tabId"`
	LeafID string `json:"leafId"`
	// Orphaned marks a terminal whose pane Orca does not show. Its TabID and LeafID are then a pty stand-in, and
	// RecordedPaneKey holds the pane that Orca recorded for it, when Orca has one.
	Orphaned        bool   `json:"orphaned"`
	Connected       bool   `json:"connected"`
	RecordedPaneKey string `json:"recordedPaneKey"`
}

// livePanes maps the handle of each live terminal to its pane, as `<tabId>:<leafId>`. An orphaned terminal that
// is still connected is in the pane that Orca recorded for it, because Orca can list an open pane as orphaned.
// As Orca does, a recorded pane counts only when no shown terminal is in it and no other terminal recorded it,
// which a list that was cut short cannot prove. unplaced maps each terminal that fails that test to its pane.
func livePanes(terminals []orcaTerminal, truncated bool) (panes, unplaced map[string]string) {
	panes, unplaced = map[string]string{}, map[string]string{}
	shown, recorded := map[string]bool{}, map[string]int{}
	for _, t := range terminals {
		if !t.Orphaned {
			shown[t.TabID+":"+t.LeafID] = true
			panes[t.Handle] = t.TabID + ":" + t.LeafID
		} else if key := t.recordedPane(); key != "" {
			recorded[key]++
		}
	}
	for _, t := range terminals {
		if key := t.recordedPane(); key != "" {
			if truncated || shown[key] || recorded[key] > 1 {
				unplaced[t.Handle] = key
			} else {
				panes[t.Handle] = key
			}
		}
	}
	return panes, unplaced
}

// recordedPane returns the pane that Orca recorded for a connected orphaned terminal, as `<tabId>:<leafId>`, or
// no text.
func (t orcaTerminal) recordedPane() string {
	if !t.Orphaned || !t.Connected {
		return ""
	}
	tabID, rest, _ := strings.Cut(t.RecordedPaneKey, ":")
	leafID, _, _ := strings.Cut(rest, ":")
	if tabID == "" || leafID == "" {
		return ""
	}
	return tabID + ":" + leafID
}

// closeArgs returns the arguments of the `orca terminal close` that closes one terminal. --tab closes every
// pane of the tab, so it is added only when this pane is the tab's last one. A list that was cut short, or
// that does not show this pane, proves nothing about the other panes, so it gets the close of the pane alone.
func closeArgs(terminals []orcaTerminal, terminal, tabID string, truncated bool) []string {
	seen, shared := false, false
	// A terminal that cannot be placed is still in the tab that it recorded.
	panes, unplaced := livePanes(terminals, truncated)
	for _, t := range terminals {
		pane, found := panes[t.Handle]
		if !found {
			pane = unplaced[t.Handle]
		}
		if t.Handle == terminal {
			seen = true
		} else if other, _, _ := strings.Cut(pane, ":"); other != "" && other == tabID {
			shared = true
		}
	}
	args := []string{"terminal", "close", "--terminal", terminal}
	if tabID != "" && !truncated && seen && !shared {
		args = append(args, "--tab")
	}
	return args
}

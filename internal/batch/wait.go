package batch

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/orca"
)

// The verb `wait`: it blocks until every agent of one wave has finished. It is a port of the script's wait,
// paneAsk and loupeEvidenceFor.

// waitEvery is the rest between two polls of the wave, which is the script's POLL_S.
const waitEvery = 15 * time.Second

// waitScreenLines is how many lines from the end of a blocked pane's screen are read for its prompt.
const waitScreenLines = 20

// waitPane is one agent of the wave that has not settled yet: where its pane is, when it was launched, and
// what paneOutcome recorded in the earlier polls.
type waitPane struct {
	paneState
	// terminal is the handle of the pane's terminal, which every line names.
	terminal     string
	launchedAtMs float64
	worktreeID   string
	paneKey      string
}

// wait blocks until every agent of the wave has finished, and prints one line as each settles. It polls
// `worktree ps`, with one call in each round for the whole wave: `terminal wait --for tui-idle` would fire on
// the first idle between two turns.
func (r *run) wait(planPath string, wave float64, o options) error {
	plan, err := r.loadPlan(planPath)
	if err != nil {
		return err
	}
	// Of two entries with one ref the later one counts, as in the script's Map.
	launchByRef := make(map[string]*planEntry, len(plan.Launch))
	for i := range plan.Launch {
		launchByRef[plan.Launch[i].Ref] = &plan.Launch[i]
	}
	// The plan recorded loupe mode when it was written. A loupe that left PATH since then must not abandon
	// the panes in the middle of a poll, so wait says so once and settles on the state of the panes alone, as
	// a plan outside loupe mode does. A loupe that is there and is older or broken still stops the verb in
	// loupeVersion.
	loupe := ""
	if plan.Loupe != nil && *plan.Loupe != "" {
		if loupe, err = r.loupeVersion(); err != nil {
			return err
		}
		if loupe == "" {
			r.warn("loupe is not on PATH, so wait settles on pane state alone; a monitoring pane stays pending until it stops or the deadline passes")
		}
	}
	pending, err := waitTargets(plan, launchByRef, planPath, wave)
	if err != nil {
		return err
	}

	startedAt := r.e.nowMs()
	graceMs := o.startGrace * 1000
	deadlineMs := o.deadline * 1000
	failed := 0

	for len(pending) > 0 {
		elapsed := r.e.nowMs() - startedAt
		result, err := r.orca("worktree ps", orca.With("limit", "10000"))
		if err != nil {
			return err
		}
		worktrees := waitWorktrees(result)
		// Each pane is judged in the order of the plan, and its line is printed before the next pane is read.
		var still []*waitPane
		for _, p := range pending {
			line, bad, err := r.waitJudge(p, orcaPane(worktrees, p.worktreeID, p.paneKey), launchByRef[p.Ref], loupe != "", elapsed, graceMs)
			if err != nil {
				return err
			}
			if line == "" {
				still = append(still, p)
				continue
			}
			r.say("%s\n", line)
			if bad {
				failed++
			}
		}
		pending = still

		if len(pending) > 0 && elapsed > deadlineMs {
			for _, p := range pending {
				r.say("%s: still running after %ss — giving up on %s\n", p.Ref, jscompat.Number(mathRound(elapsed/1000)), p.terminal)
			}
			return errStopped
		}
		if len(pending) > 0 {
			r.e.sleep(waitEvery)
		}
	}

	if failed > 0 {
		return errStopped
	}
	return nil
}

// waitTargets returns the agents of the wave that the plan recorded, in the plan's order. A plan with none
// for the wave, and a record that lacks what a poll needs, each stop the verb.
func waitTargets(plan *planDoc, launchByRef map[string]*planEntry, planPath string, wave float64) ([]*waitPane, error) {
	// A plan that was made again carries `launched` forward, so an entry can name a ref that was trimmed
	// from this plan. An entry with no ref is kept, so that the check below names it.
	var targets []launchRecord
	for _, t := range plan.Launched {
		if float64(t.Wave) != wave || t.TerminalHandle == "" {
			continue
		}
		if _, planned := launchByRef[t.Ref]; t.Ref != "" && !planned {
			continue
		}
		targets = append(targets, t)
	}
	if len(targets) == 0 {
		return nil, fail("no launched agents recorded for wave %s in %s — each launch-tab line must carry terminal_handle and wave", jscompat.Number(wave), planPath)
	}

	pending := make([]*waitPane, 0, len(targets))
	place := make(map[string]int, len(targets))
	for _, t := range targets {
		launchedAtMs := dateParse(t.LaunchedAt)
		if t.Ref == "" || math.IsNaN(launchedAtMs) || t.WorktreeID == "" || t.PaneKey == "" {
			return nil, fail("launched agent %s in %s has no ref, launched_at, worktree_id or pane_key — record launch-tab's output line as printed", t.TerminalHandle, planPath)
		}
		p := &waitPane{
			paneState:    paneState{Ref: t.Ref},
			terminal:     t.TerminalHandle,
			launchedAtMs: launchedAtMs,
			worktreeID:   t.WorktreeID,
			paneKey:      t.PaneKey,
		}
		// Two records of one terminal are one pane to watch. The later record is the one that counts, in the
		// place of the first, as in the script's Map.
		if at, seen := place[t.TerminalHandle]; seen {
			pending[at] = p
			continue
		}
		place[t.TerminalHandle] = len(pending)
		pending = append(pending, p)
	}
	return pending, nil
}

// waitJudge judges one pane in one poll. It returns the line to print for a pane that settled, and whether
// that pane failed. No line means that the pane is still pending. planned is the pane's entry in the plan,
// or nil, and withLoupe says that loupe's runs decide whether a pane that rests has finished.
func (r *run) waitJudge(p *waitPane, got *paneRead, planned *planEntry, withLoupe bool, elapsedMs, graceMs float64) (line string, failed bool, err error) {
	out := paneOutcome(&p.paneState, p.terminal, got, elapsedMs, graceMs)
	if out == nil {
		return "", false, nil
	}
	evidenceOf := func() (*evidence, error) {
		headSHA, answerRef := "", ""
		if planned != nil {
			headSHA = planned.HeadSHA
			if planned.AnswerRun != nil {
				answerRef = planned.AnswerRun.Ref
			}
		}
		return r.loupeEvidenceFor(p.Ref, headSHA, p.launchedAtMs, answerRef)
	}

	// Only a finished loupe draft proves that a monitoring pane is done. Without loupe it stays pending until
	// it stops or the deadline passes.
	if out.Monitoring {
		if !withLoupe {
			return "", false, nil
		}
		hit, err := evidenceOf()
		if err != nil || hit == nil || !hit.Done {
			return "", false, err
		}
		return p.Ref + ": done, loupe run " + hit.Ref + ", handed off and waiting on your notes (" + p.terminal + ")", false, nil
	}
	if out.Stopped == "" {
		line := out.Line
		if !out.Failed {
			// An agent that worked, and whose state Orca then gives as an empty text, has stopped with a
			// status that is no text. The script took that for a failure with no line, and printed the word
			// that JavaScript has for a value that is not there.
			line = "undefined"
		}
		// `blocked` alone sends a person to a tab without a word on what is asked there. Four launches that
		// stalled read the same, whether they wanted one grant or four different ones.
		if out.Blocked {
			asking, err := r.paneAsk(p.terminal)
			if err != nil {
				return "", false, err
			}
			if asking != "" {
				line += "\n    asking: " + asking
			}
		}
		return line, true, nil
	}
	// Without loupe there is no run to confirm, so the pane's stop is the whole outcome.
	if !withLoupe {
		return p.Ref + ": done (" + p.terminal + ")", false, nil
	}
	hit, err := evidenceOf()
	if err != nil {
		return "", false, err
	}
	// loupe has already decided whether this finished, so the evidence names the outcome. An agent that
	// handed off and one that died both read `done` in Orca.
	switch {
	case hit != nil && hit.Done:
		return p.Ref + ": done, loupe run " + hit.Ref + " (" + p.terminal + ")", false, nil
	case hit != nil:
		return p.Ref + ": stopped with loupe run " + hit.Ref + " unfinished (" + p.terminal + ")", true, nil
	}
	return p.Ref + ": stopped with no loupe run (" + p.terminal + ")", true, nil
}

// waitWorktrees reads the list of worktrees out of an answer of `orca worktree ps`. It returns nil for no
// answer and for one of another shape, which a caller reads as a list that holds no worktree. `wait`, the
// pickup check of `launch` and the worker of `close-session` all read the list this way.
//
// Each row is read by itself, and a row that cannot be read is left out. Read as one list, a single member
// of another type in the row of some other worktree would empty the whole list: every pane of a wave would
// then read as gone while its agent still runs. The script read member by member, and found the pane. A pane
// whose own row cannot be read is still a pane that is not there, which keeps a tab open and never closes
// one.
func waitWorktrees(result json.RawMessage) []orcaWorktree {
	var ps struct {
		Worktrees []json.RawMessage `json:"worktrees"`
	}
	if !decoded(result, &ps) {
		return nil
	}
	rows := make([]orcaWorktree, 0, len(ps.Worktrees))
	for _, raw := range ps.Worktrees {
		var row orcaWorktree
		if json.Unmarshal(raw, &row) == nil {
			rows = append(rows, row)
		}
	}
	return rows
}

// paneAsk returns what a blocked pane asks, or no text. `worktree ps` carries no text of the prompt. The end
// of the terminal's screen is the only place that has it. A read that fails or comes back empty gives no
// text, and the caller keeps the plain line for a blocked pane: to know that an agent is blocked must not
// fall back to knowing nothing.
func (r *run) paneAsk(handle string) (string, error) {
	result, err := r.orca("terminal read", orca.With("terminal", handle))
	if err != nil {
		return "", err
	}
	var read struct {
		Terminal struct {
			Tail []string `json:"tail"`
		} `json:"terminal"`
	}
	if !decoded(result, &read) || len(read.Terminal.Tail) == 0 {
		return "", nil
	}
	tail := read.Terminal.Tail
	if len(tail) > waitScreenLines {
		tail = tail[len(tail)-waitScreenLines:]
	}
	return promptAsk(strings.Join(tail, "\n")), nil
}

// loupeEvidenceFor asks loupe for the round that decides whether the agent of a pull request finished. Every
// round of the pull request goes through `show`: `list` carries no head, no summary and no notes.
func (r *run) loupeEvidenceFor(ref, headSHA string, launchedAtMs float64, answerRef string) (*evidence, error) {
	var list struct {
		Runs []loupeRun `json:"runs"`
	}
	if err := r.loupeList(&list); err != nil {
		return nil, err
	}
	prefix := strings.ToLower(ref + "@")
	factsByRef := map[string]*loupeFacts{}
	for _, round := range list.Runs {
		if !strings.HasPrefix(strings.ToLower(round.Ref), prefix) {
			continue
		}
		var show loupeShow
		if err := r.loupeShow(round.Ref, &show); err != nil {
			return nil, err
		}
		factsByRef[round.Ref] = roundFacts(&show)
	}
	return loupeEvidence(list.Runs, factsByRef, ref, headSHA, launchedAtMs, answerRef), nil
}

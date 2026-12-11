package batch

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The tests of the sweep that are no port of a node case: the queue, the nudges, the failures that MUST NOT
// stop a sweep, what the state file gains, and --quiet-repeats. retire_sweep_test.go holds the node cases,
// and compare_sweep_test.go the recorded comparison with the script.

// sweepQueueOf makes the queue of a box answer with a text, or fail with a line.
func sweepQueueOf(b *box, text string, fault string) {
	b.Env.Queue = func(context.Context) ([]byte, error) {
		if fault != "" {
			return nil, errors.New(fault)
		}
		return []byte(text), nil
	}
}

func TestASweepStopsWithTheQueuesOwnLineWhenTheQueueFails(t *testing.T) {
	// What is left of the node case 'a sweep stops with gadfly's own line when the queue fails'. The script
	// started gadfly for the queue. The Go sweep calls it, and the line names the queue.
	b := sweepBare(t)
	sweepQueueOf(b, "", "pr-queue: no organizations are set\n")
	status := b.run("sweep")
	if want := "review-batch: the queue failed: pr-queue: no organizations are set\n"; status != 1 || b.Out.Len() != 0 || b.Err.String() != want {
		t.Errorf("status %d, stdout %q, stderr %q, want %q", status, b.Out, b.Err, want)
	}
	// The queue is read first: Orca is asked nothing by a sweep that has no queue.
	if calls := b.Stand.Calls("orca"); len(calls) != 0 {
		t.Errorf("orca was called: %q", calls)
	}

	b.reset()
	b.Env.Queue = nil
	if status := b.run("sweep"); status != 1 || b.Err.String() != "review-batch: the queue failed: no queue was given\n" {
		t.Errorf("with no queue: status %d, stderr %q", status, b.Err)
	}
}

func TestTheSweepKeepsTheScriptsThreeChecksOfTheQueue(t *testing.T) {
	long := `{"repo":"acme/widget","title":"` + strings.Repeat("a long title ", 20) + `"}`
	for name, c := range map[string]struct {
		queue string
		// want is the failure's line, and wantStart its start where it ends with the runtime's own words.
		want, wantStart string
	}{
		"no JSON":                {queue: "pr-queue: something else", wantStart: "the queue returned unparseable JSON: "},
		"null":                   {queue: "null", want: "the queue returned unparseable JSON: the answer is null"},
		"no reviews":             {queue: `{"viewer":"octo"}`, want: "the queue printed no `reviews` array"},
		"reviews that is object": {queue: `{"reviews":{}}`, want: "the queue printed no `reviews` array"},
		"a number":               {queue: `7`, want: "the queue printed no `reviews` array"},
		"an entry with no repo":  {queue: `{"reviews":[{"repo":"acme/widget","number":7},{"number": 8, "title": "x"}]}`, want: `the queue has an entry with no repo or number: {"number":8,"title":"x"}`},
		"a number with a part":   {queue: `{"reviews":[{"repo":"acme/widget","number":7.5}]}`, want: `the queue has an entry with no repo or number: {"repo":"acme/widget","number":7.5}`},
		"a number as text":       {queue: `{"reviews":[{"repo":"acme/widget","number":"7"}]}`, want: `the queue has an entry with no repo or number: {"repo":"acme/widget","number":"7"}`},
		"an entry that is null":  {queue: `{"reviews":[null]}`, want: "the queue has an entry with no repo or number: null"},
		// The entry is cut at two hundred characters.
		"a long entry": {queue: `{"reviews":[` + long + `]}`, want: "the queue has an entry with no repo or number: " + long[:200]},
	} {
		t.Run(name, func(t *testing.T) {
			b := sweepBare(t)
			sweepQueueOf(b, c.queue, "")
			status := b.run("sweep")
			got := b.Err.String()
			if status != 1 || b.Out.Len() != 0 {
				t.Errorf("status %d, stdout %q", status, b.Out)
			}
			if c.want != "" && got != "review-batch: "+c.want+"\n" {
				t.Errorf("stderr = %q, want %q", got, c.want)
			}
			if c.wantStart != "" && !strings.HasPrefix(got, "review-batch: "+c.wantStart) {
				t.Errorf("stderr = %q, want it to start with %q", got, c.wantStart)
			}
		})
	}
}

func TestASweepStopsWhenOrcaDoesNotListItsWorktrees(t *testing.T) {
	// An empty list from a runtime that is down would read as "no agent is anywhere", and the housekeeping
	// would remove the worktree of a review that is at work.
	for name, c := range map[string]struct {
		answer          string
		want, wantStart string
	}{
		"a refusal":                {answer: orcaRefusal("runtime_unreachable", "the runtime is not reachable"), want: "orca worktree ps --limit 10000 failed (the runtime is not reachable) — check `orca status`, and start Orca with `orca open`"},
		"a list that is cut short": {answer: orcaOK(`{"worktrees":[{"worktreeId":"w1"}],"totalCount":2,"truncated":true}`), want: "orca worktree ps truncated at 1 of 2 — raise its --limit here"},
		"cut short with no list":   {answer: orcaOK(`{"truncated":true}`), want: "orca worktree ps truncated at undefined of undefined — raise its --limit here"},
		"a list of another shape":  {answer: orcaOK(`{"worktrees":"none"}`), wantStart: "orca worktree ps --limit 10000 gave an answer that cannot be read ("},
		"a row of another shape":   {answer: orcaOK(`{"worktrees":[{"agents":{}}]}`), wantStart: "orca worktree ps --limit 10000 gave an answer that cannot be read ("},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			b.Stand.Add("orca", standin.Answer{When: []string{"worktree", "ps"}, Stdout: c.answer})
			sweepQueueOf(b, `{"reviews":[]}`, "")
			status := b.run("sweep")
			got := b.Err.String()
			if status != 1 || b.Out.Len() != 0 {
				t.Errorf("status %d, stdout %q", status, b.Out)
			}
			if c.want != "" && got != "review-batch: "+c.want+"\n" {
				t.Errorf("stderr = %q, want %q", got, c.want)
			}
			if c.wantStart != "" && !strings.HasPrefix(got, "review-batch: "+c.wantStart) {
				t.Errorf("stderr = %q, want it to start with %q", got, c.wantStart)
			}
			if exists(sweepStatePath(b)) {
				t.Error("a sweep that stopped before its housekeeping wrote its state")
			}
		})
	}
}

func TestASweepStopsWhenOrcaDoesNotListItsRepositories(t *testing.T) {
	// The tab and the retire steps find the review worktrees through Orca's repositories, so this one
	// failure of the housekeeping ends the sweep.
	b := newBox(t)
	b.Stand.Add("orca",
		standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"worktrees":[]}`)},
		standin.Answer{When: []string{"repo", "list"}, Stdout: orcaRefusal("starting", "Orca is starting")},
	)
	sweepQueueOf(b, `{"reviews":[]}`, "")
	status := b.run("sweep")
	if want := "review-batch: orca repo list failed (Orca is starting) — check `orca status`, and start Orca with `orca open`\n"; status != 1 || b.Out.Len() != 0 || b.Err.String() != want {
		t.Errorf("status %d, stdout %q, stderr %q, want %q", status, b.Out, b.Err, want)
	}
}

// launch is the record of an earlier launch of one of a scenario's pull requests, as a plan file holds it.
func (s *sweepScene) launch(number int) jscompat.Object {
	n := strconv.Itoa(number)
	tree := filepath.Join(s.ws, "review-wi-"+n)
	return jscompat.Object{
		{Key: "ref", Value: "acme/widget#" + n}, {Key: "wave", Value: 1},
		{Key: "terminal_handle", Value: s.terminal(number)}, {Key: "pane_key", Value: "tab" + n + ":leaf" + n},
		{Key: "launched_at", Value: "2026-08-28T08:00:00Z"}, {Key: "worktree_id", Value: "r1::" + tree},
		{Key: "worktree", Value: tree}, {Key: "tab_label", Value: "wid#" + n},
		{Key: "head_sha", Value: strings.Repeat(fmt.Sprintf("%02d", number), 20)},
		{Key: "review_cmd", Value: "/gadfly:gadfly-review-pr"}, {Key: "untrusted", Value: false},
	}
}

// terminal is the handle of the terminal of a scenario's pull request, and nudgeKey the key that the state
// keeps its nudge under.
func (s *sweepScene) terminal(number int) string {
	n := strconv.Itoa(number)
	return "term-tab" + n + ":leaf" + n
}

func (s *sweepScene) nudgeKey(number int) string {
	return nudgeKey(s.terminal(number), strings.Repeat(fmt.Sprintf("%02d", number), 20))
}

// sweepPlanOf writes a plan file that holds these launches into a box's plan folder, under an id, and
// returns its path.
func sweepPlanOf(t *testing.T, b *box, id string, launched ...jscompat.Object) string {
	t.Helper()
	path := filepath.Join(b.Env.PlanDir, "review-batch-plan-"+id+".json")
	list := []any{}
	for _, l := range launched {
		list = append(list, l)
	}
	writeFile(t, path, string(jscompat.Marshal(jscompat.Object{{Key: "launched", Value: list}}))+"\n")
	return path
}

// screen makes the stand-in orca answer the read of the terminal of a pull request with these lines, in a
// terminal that runs. send makes it answer the message to a terminal: with nothing for a message that
// arrived, and with Orca's refusal otherwise.
func (s *sweepScene) screen(number int, lines ...string) {
	s.Stand.Add("orca", standin.Answer{
		When:   []string{"terminal", "read", "--terminal", s.terminal(number)},
		Stdout: orcaOK(`{"terminal":{"status":"running","tail":` + string(jscompat.Compact(lines)) + `}}`),
	})
}

func (s *sweepScene) send(refusal string) {
	answer := standin.Answer{When: []string{"terminal", "send"}, Stdout: orcaOK(`{}`)}
	if refusal != "" {
		answer.Stdout = orcaRefusal("refused", refusal)
	}
	s.Stand.Add("orca", answer)
}

// orcaCalls returns the calls that the stand-in orca got, each as one line, without the --json that every
// call ends with.
func (s *sweepScene) orcaCalls() []string {
	calls := []string{}
	for _, call := range s.Stand.Calls("orca") {
		calls = append(calls, strings.TrimSuffix(strings.Join(call, " "), " --json"))
	}
	return calls
}

// sweepStateOf reads the state file of a box. A file that cannot be read stops the test.
func sweepStateOf(t *testing.T, b *box) *sweepState {
	t.Helper()
	state, err := b.verbs().readSweepState()
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// The last lines of a screen: an agent that stopped on an API error, and one that finished its turn.
var (
	sweepAPIError = []string{"⏺ Reading the diff.", "  ⎿  API Error: 529 overloaded", "", "│ >  │"}
	sweepFinished = []string{"⏺ The review is ready in loupe.", "", "│ >  │"}
)

func TestAStalledAgentIsNudgedOnceAndTheNudgeIsRecorded(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN", runs: []string{"published"}}})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	s.screen(20, sweepAPIError...)
	s.send("")
	tree := filepath.Join(s.ws, "review-wi-20")

	s.sweep()
	want := `Nothing is waiting on your review.

## Nudged (1)

- widget#20 — stopped on an API error (⎿ API Error: 529 overloaded); sent ` + "`/gadfly:gadfly-review-pr 20`" + ` to term-tab20:leaf20

## Closed finished review tabs — 0 closed, 1 kept

- kept acme/widget#20 review tab (review-wi-20) — nudged in this sweep
`
	if got := s.Out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	// The order of the calls: Orca's worktrees, the screen, the one message, and only then the tabs. The
	// message is the review command and the number, and nothing else.
	first := []string{
		"worktree ps --limit 10000",
		"terminal read --terminal term-tab20:leaf20 --screen",
		"terminal send --terminal term-tab20:leaf20 --text /gadfly:gadfly-review-pr 20 --enter",
		"repo list",
		"terminal list --worktree id:r1::" + tree,
	}
	if got := s.orcaCalls(); !reflect.DeepEqual(got, first) {
		t.Errorf("the calls to orca =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(first, "\n"))
	}
	if sent := s.Stand.Calls("orca")[2]; !reflect.DeepEqual(sent, []string{"terminal", "send", "--terminal", "term-tab20:leaf20", "--text", "/gadfly:gadfly-review-pr 20", "--enter", "--json"}) {
		t.Errorf("the message = %q", sent)
	}
	wantNudges := jscompat.Object{{Key: s.nudgeKey(20), Value: jscompat.Object{
		{Key: "ref", Value: "acme/widget#20"}, {Key: "sent_at", Value: "2026-08-28T12:00:00.000Z"},
		{Key: "why", Value: "stopped on an API error (⎿ API Error: 529 overloaded)"}, {Key: "text", Value: "/gadfly:gadfly-review-pr 20"},
	}}}
	if got := sweepStateOf(t, s.box).nudges; !reflect.DeepEqual(got, wantNudges) {
		t.Errorf("the nudges of the state = %+v, want %+v", got, wantNudges)
	}

	// The next sweep reads no screen and sends nothing: the nudge is on record. The agent's row is as it
	// was, so its tab is closed now.
	s.sweep()
	second := []string{"worktree ps --limit 10000", "repo list", "terminal list --worktree id:r1::" + tree, "terminal close --terminal term-tab20:leaf20 --tab"}
	if got := s.orcaCalls()[len(first):]; !reflect.DeepEqual(got, second) {
		t.Errorf("the calls of the second sweep =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(second, "\n"))
	}
	if got := sweepStateOf(t, s.box).nudges; !reflect.DeepEqual(got, wantNudges) {
		t.Errorf("the nudges after the second sweep = %+v", got)
	}

	// A push gives the pull request a new head and the agent a new review, so a stop there is a new stop.
	moved := s.launch(20)
	for i := range moved {
		if moved[i].Key == "head_sha" {
			moved[i].Value = strings.Repeat("ab", 20)
		}
	}
	sweepPlanOf(t, s.box, "aaaaaa", moved)
	s.sweep()
	if got := s.orcaCalls(); !strings.HasPrefix(got[len(first)+len(second)+2], "terminal send ") {
		t.Errorf("the calls of the third sweep = %q, want a message for the new head", got[len(first)+len(second):])
	}
	if got := sweepStateOf(t, s.box).nudges; len(got) != 1 || got[0].Key != nudgeKey(s.terminal(20), strings.Repeat("ab", 20)) {
		t.Errorf("the nudges after the push = %+v, want the one of the new head alone", got)
	}
}

// A step after the nudges can stop the sweep. The nudge that was sent is on record all the same, so the next
// sweep does not send it again.
func TestANudgeIsRecordedBeforeALaterStepCanStopTheSweep(t *testing.T) {
	down := standin.Answer{When: []string{"repo", "list"}, Stdout: orcaRefusal("runtime_unavailable", "the runtime is down"), Status: 1}
	s := sweepScenarioWith(t, map[int]sweepCase{20: {state: "OPEN", runs: []string{"published"}}}, sweepSetup{extra: []standin.Answer{down}})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	s.screen(20, sweepAPIError...)
	s.send("")
	s.reset()
	if status := s.run("sweep"); status == 0 {
		t.Fatalf("the sweep went on past an Orca that lists no repositories:\n%s", s.Out)
	}
	if sent := strings.Count(s.orcaLog(), "terminal send "); sent != 1 {
		t.Fatalf("%d messages were sent, want 1:\n%s", sent, s.orcaLog())
	}
	if got := sweepStateOf(t, s.box).nudges; len(got) != 1 || got[0].Key != s.nudgeKey(20) {
		t.Errorf("the nudges of the state = %+v, want the one that was sent", got)
	}
}

func TestANudgeThatFailsIsReportedAndNotRecorded(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN", runs: []string{"published"}}})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	s.screen(20, sweepAPIError...)
	s.send("the terminal has exited")
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `(?m)^- widget#20 — nudge FAILED in term-tab20:leaf20: the terminal has exited$`)
	if got := sweepStateOf(t, s.box).nudges; len(got) != 0 {
		t.Errorf("a nudge that failed is on record: %+v", got)
	}
	// An agent that was not woken has its tab closed, as any finished review has.
	sweepMatch(t, "stdout", s.Out.String(), `## Closed finished review tabs — 1 closed, 0 kept`)
}

func TestADryRunSaysWhatItWouldSendAndSendsNothing(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN", runs: []string{"published"}}})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	s.screen(20, sweepAPIError...)
	s.sweep("--dry-run")
	sweepMatch(t, "stdout", s.Out.String(), "## Would nudge \\(1\\)\n\n- widget#20 — stopped on an API error \\(⎿ API Error: 529 overloaded\\); would send `/gadfly:gadfly-review-pr 20` to term-tab20:leaf20\n")
	// The agent that would be woken keeps its tab, as it would in the sweep that sends the message.
	sweepMatch(t, "stdout", s.Out.String(), `0 would be closed, 1 kept`)
	sweepNoMatch(t, "the orca log", s.orcaLog(), `terminal send|terminal close`)
	if exists(sweepStatePath(s.box)) {
		t.Error("a dry run wrote the state file")
	}
}

func TestAnAgentOnASessionLimitIsHeldUntilItsResetAndNudgedAfterIt(t *testing.T) {
	// The agent came to rest two hours before the box's time, at 10:00 UTC, on a limit that resets at 15:00
	// UTC. The pull request has no loupe round, so its tab stays.
	s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN"}})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	limit := []string{"⏺ Reading the diff.", "  ⎿  You've hit your session limit · resets 3pm (UTC)", "", "│ >  │"}
	s.screen(20, limit...)
	s.send("")
	reset := time.Date(2026, 8, 28, 15, 0, 0, 0, time.UTC)
	// A time of the report is the day and the minute in the machine's own zone, with the zone's name.
	at := reset.Local().Format("2006-01-02 15:04 MST")

	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), "## Held for a session limit \\(1\\)\n\n- widget#20 — held until "+regexp.QuoteMeta(at)+" \\(term-tab20:leaf20\\)\n")
	sweepNoMatch(t, "the orca log", s.orcaLog(), `terminal send`)
	state := sweepStateOf(t, s.box)
	wantHeld := jscompat.Object{{Key: s.nudgeKey(20), Value: jscompat.Object{{Key: "ref", Value: "acme/widget#20"}, {Key: "reset_at", Value: "2026-08-28T15:00:00.000Z"}}}}
	if !reflect.DeepEqual(state.held, wantHeld) || len(state.nudges) != 0 {
		t.Errorf("the state = held %+v, nudges %+v, want held %+v and no nudge", state.held, state.nudges, wantHeld)
	}

	// A minute before the reset the agent is still held, by the time that the state recorded: the screen is
	// not asked for the time a second time.
	s.Now = reset.Add(-time.Minute)
	s.screen(20, "⏺ Reading the diff.", "  ⎿  You've hit your session limit · resets 9pm (UTC)")
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), "held until "+regexp.QuoteMeta(at))
	sweepNoMatch(t, "the orca log", s.orcaLog(), `terminal send`)

	// After the reset, the one message goes out, and the hold is dropped.
	s.Now = reset.Add(time.Second)
	s.screen(20, limit...)
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), "## Nudged \\(1\\)\n\n- widget#20 — session limit reset at "+regexp.QuoteMeta(at)+" has passed; sent `/gadfly:gadfly-review-pr 20` to term-tab20:leaf20\n")
	sweepMatch(t, "the orca log", s.orcaLog(), `terminal send --terminal term-tab20:leaf20 --text /gadfly:gadfly-review-pr 20 --enter`)
	state = sweepStateOf(t, s.box)
	if len(state.held) != 0 || len(state.nudges) != 1 || state.nudges[0].Key != s.nudgeKey(20) {
		t.Errorf("the state after the nudge = held %+v, nudges %+v", state.held, state.nudges)
	}
}

func TestALimitWithNoTimeOnTheScreenIsHeldForOneSessionWindow(t *testing.T) {
	// No time on the screen: one session window after the stop, which the setting batch.limitHoldSeconds
	// gives as five hours, and not a hold for ever.
	s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN"}})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	s.screen(20, "⏺ Reading the diff.", "  ⎿  You've hit your 5-hour limit")
	s.sweep()
	if got, want := sweepStateOf(t, s.box).held, "2026-08-28T15:00:00.000Z"; len(got) != 1 || member(got[0].Value.(jscompat.Object), "reset_at") != want {
		t.Errorf("the hold = %+v, want one until %s", got, want)
	}
}

func TestAResetTimeThatCannotBeReadHoldsTheAgentAndSaysSo(t *testing.T) {
	s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN"}})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	s.screen(20, "⏺ Reading the diff.", "  ⎿  You've hit your session limit · resets 3pm (Mars/Olympus)")
	s.send("")
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `- widget#20 — held until its reset \(the screen names no time, so it is not nudged\) \(term-tab20:leaf20\)`)
	start, end := "review-batch: cannot read the reset time on term-tab20:leaf20 ('⎿ You've hit your session limit · resets 3pm (Mars/Olympus)') — ", "; holding it\n"
	if got := s.Err.String(); !strings.HasPrefix(got, start) || !strings.HasSuffix(got, end) {
		t.Errorf("stderr = %q, want %q…%q", got, start, end)
	}
	sweepNoMatch(t, "the orca log", s.orcaLog(), `terminal send`)
	if got := sweepStateOf(t, s.box).held; len(got) != 0 {
		t.Errorf("a hold with no time is on record: %+v", got)
	}
}

func TestAnAgentThatIsNotAtRestOnAStallIsSentNothing(t *testing.T) {
	// An agent that is working, asking, or parked on a hand-off belongs to the user: its screen is not even
	// read. An agent at rest has its screen read, and is sent nothing when the screen shows a turn that
	// finished, when its terminal no longer runs, and when Orca gives no lines.
	published := []string{"published"}
	s := sweepScenario(t, map[int]sweepCase{
		20: {state: "OPEN", runs: published, agentState: "working"},
		21: {state: "OPEN", runs: published, agentState: "waiting"},
		22: {state: "OPEN", runs: published, agentState: "blocked"},
		23: {state: "OPEN", runs: published},
		24: {state: "OPEN", runs: published},
		25: {state: "OPEN", runs: published},
	})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20), s.launch(21), s.launch(22), s.launch(23), s.launch(24), s.launch(25))
	stalled := `{"terminal":{"status":"running","tail":` + string(jscompat.Compact(sweepAPIError)) + `}}`
	for number, answer := range map[int]string{
		20: stalled, 21: stalled, 22: stalled,
		23: `{"terminal":{"status":"running","tail":` + string(jscompat.Compact(sweepFinished)) + `}}`,
		24: `{"terminal":{"status":"exited","tail":` + string(jscompat.Compact(sweepAPIError)) + `}}`,
		25: `{"terminal":{"status":"running"}}`,
	} {
		s.Stand.Add("orca", standin.Answer{When: []string{"terminal", "read", "--terminal", s.terminal(number)}, Stdout: orcaOK(answer)})
	}
	s.send("")
	s.sweep()
	var read []string
	for _, call := range s.orcaCalls() {
		if strings.HasPrefix(call, "terminal read ") {
			read = append(read, call)
		}
	}
	want := []string{
		"terminal read --terminal term-tab23:leaf23 --screen",
		"terminal read --terminal term-tab24:leaf24 --screen",
		"terminal read --terminal term-tab25:leaf25 --screen",
	}
	if !reflect.DeepEqual(read, want) {
		t.Errorf("the screens that were read = %q, want %q", read, want)
	}
	sweepNoMatch(t, "the orca log", s.orcaLog(), `terminal send`)
	sweepNoMatch(t, "stdout", s.Out.String(), `Nudged|Held`)
}

func TestOnlyTheNewestLaunchOfAPullRequestCounts(t *testing.T) {
	// An older terminal of a pull request that was launched again is superseded, and not stalled. The plans
	// are read in the order of their names, and of two launches at one time the first that was read stays.
	s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN", runs: []string{"published"}}})
	change := func(l jscompat.Object, key string, value any) jscompat.Object {
		l = append(jscompat.Object{}, l...)
		return withMember(l, key, value)
	}
	old := change(change(change(s.launch(20), "terminal_handle", "term-old"), "launched_at", "2026-08-27T08:00:00Z"), "ref", "Acme/Widget#20")
	same := change(s.launch(20), "terminal_handle", "term-same-time")
	sweepPlanOf(t, s.box, "aaaaaa", old)
	sweepPlanOf(t, s.box, "bbbbbb", s.launch(20), same)
	s.Stand.Add("orca", standin.Answer{When: []string{"terminal", "read"}, Stdout: orcaOK(`{"terminal":{"status":"running","tail":` + string(jscompat.Compact(sweepAPIError)) + `}}`)})
	s.sweep("--dry-run")
	var reads []string
	for _, call := range s.orcaCalls() {
		if strings.HasPrefix(call, "terminal read ") {
			reads = append(reads, call)
		}
	}
	if want := []string{"terminal read --terminal term-tab20:leaf20 --screen"}; !reflect.DeepEqual(reads, want) {
		t.Errorf("the screens that were read = %q, want %q", reads, want)
	}
	// The ref is written as the newest launch spells it.
	sweepMatch(t, "stdout", s.Out.String(), "would send `/gadfly:gadfly-review-pr 20` to term-tab20:leaf20\n")
}

func TestTheStallCheckTrustsOnlyThisUsersOwnPlanFiles(t *testing.T) {
	// The plan folder is shared, and what a plan names gets typed into an agent's terminal.
	b := sweepBare(t)
	launched := jscompat.Object{
		{Key: "ref", Value: "acme/widget#20"}, {Key: "terminal_handle", Value: "term-20"}, {Key: "pane_key", Value: "tab20:leaf20"},
		{Key: "worktree_id", Value: "wt-20"}, {Key: "review_cmd", Value: "/gadfly:gadfly-review-pr"},
	}
	with := func(key string, value any) jscompat.Object {
		return withMember(append(jscompat.Object{}, launched...), key, value)
	}
	shared := sweepPlanOf(t, b, "aa", launched)
	if err := os.Chmod(shared, 0o664); err != nil {
		t.Fatal(err)
	}
	good := sweepPlanOf(t, b, "0d", launched)
	link := filepath.Join(b.Env.PlanDir, "review-batch-plan-bb.json")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(b.Env.PlanDir, "review-batch-plan-cc.json")
	writeFile(t, broken, "{nope")
	// A review command that is no bare slash command, a ref that names no pull request, and three launches
	// that lack a member, which are passed over without a word.
	sweepPlanOf(t, b, "dd",
		with("review_cmd", "/code-review; touch /tmp/x"),
		with("ref", "widget 20"),
		with("review_cmd", 7),
		with("terminal_handle", ""),
		with("pane_key", nil),
		jscompat.Object{{Key: "ref", Value: "acme/widget#21"}},
	)
	folder := filepath.Join(b.Env.PlanDir, "review-batch-plan-ee.json")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	// Names that are no plan's: these are not read, and not warned about.
	writeFile(t, filepath.Join(b.Env.PlanDir, "review-batch-plan-XYZ.json"), "{nope")
	writeFile(t, filepath.Join(b.Env.PlanDir, "notes.json"), "{nope")
	writeFile(t, filepath.Join(b.Env.PlanDir, "review-batch-plan-ff.json.tmp"), "{nope")

	if status := b.run("sweep"); status != 0 || b.Out.String() != sweepNothing {
		t.Fatalf("status %d, stdout %q, stderr %q", status, b.Out, b.Err)
	}
	unsafe := " for the stall check — not a regular file only you can write"
	want := []string{
		"review-batch: skipping the plan at " + shared + unsafe,
		"review-batch: skipping the plan at " + link + unsafe,
		"review-batch: skipping the plan at " + broken + " for the stall check — not readable JSON (",
		"review-batch: not nudging acme/widget#20 — its review command '/code-review; touch /tmp/x' is not a bare slash command",
		"review-batch: not nudging widget 20 — its review command '/gadfly:gadfly-review-pr' is not a bare slash command",
		"review-batch: not nudging acme/widget#20 — its review command '7' is not a bare slash command",
		"review-batch: skipping the plan at " + folder + unsafe,
	}
	got := strings.Split(strings.TrimSuffix(b.Err.String(), "\n"), "\n")
	if len(got) != len(want) {
		t.Fatalf("stderr holds %d lines, want %d:\n%s", len(got), len(want), b.Err)
	}
	for i := range want {
		if exact := !strings.HasSuffix(want[i], "("); (exact && got[i] != want[i]) || !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("line %d of stderr = %q, want %q", i+1, got[i], want[i])
		}
	}
	// The one plan that can be trusted names an agent that Orca does not list, which is sent nothing.
	if calls := strings.Join(sweepCallsOf(b), "\n"); strings.Contains(calls, "terminal") {
		t.Errorf("a terminal was read or written:\n%s", calls)
	}
}

// sweepCallsOf returns the calls that a box's stand-in orca got, each as one line.
func sweepCallsOf(b *box) []string {
	calls := []string{}
	for _, call := range b.Stand.Calls("orca") {
		calls = append(calls, strings.Join(call, " "))
	}
	return calls
}

func TestAPlanThatTheStallCheckCannotWalkStopsTheSweepWithOneLine(t *testing.T) {
	// The script stopped with Node's trace in these three places.
	t.Run("a launched that is no list", func(t *testing.T) {
		b := sweepBare(t)
		path := filepath.Join(b.Env.PlanDir, "review-batch-plan-aa.json")
		writeFile(t, path, `{"launched": {"ref": "acme/widget#20"}}`)
		status := b.run("sweep")
		if want := "review-batch: the plan at " + path + " holds a `launched` that is no list, so the stall check cannot read it — check it by hand, then delete it\n"; status != 1 || b.Err.String() != want {
			t.Errorf("status %d, stderr %q, want %q", status, b.Err, want)
		}
	})
	t.Run("a launch that is null", func(t *testing.T) {
		b := sweepBare(t)
		path := filepath.Join(b.Env.PlanDir, "review-batch-plan-aa.json")
		writeFile(t, path, `{"launched": [null]}`)
		status := b.run("sweep")
		if want := "review-batch: the plan at " + path + " holds a launch that is null, so the stall check cannot read it — check it by hand, then delete it\n"; status != 1 || b.Err.String() != want {
			t.Errorf("status %d, stderr %q, want %q", status, b.Err, want)
		}
	})
	t.Run("no plan folder", func(t *testing.T) {
		b := sweepBare(t)
		b.Env.PlanDir = filepath.Join(b.Env.PlanDir, "gone")
		status := b.run("sweep")
		if want := "review-batch: cannot read the plans in " + b.Env.PlanDir + " for the stall check — "; status != 1 || !strings.HasPrefix(b.Err.String(), want) {
			t.Errorf("status %d, stderr %q, want it to start with %q", status, b.Err, want)
		}
	})
	// A launched that is a text, or is not there, holds no launch, as in the script.
	for _, text := range []string{`{"launched": "abc"}`, `{}`, `[]`, `{"launched": [7, "x", [], true]}`} {
		b := sweepBare(t)
		writeFile(t, filepath.Join(b.Env.PlanDir, "review-batch-plan-aa.json"), text)
		if status := b.run("sweep"); status != 0 || b.Err.Len() != 0 {
			t.Errorf("%s: status %d, stderr %q", text, status, b.Err)
		}
	}
}

func TestAnOrcaCallThatTimesOutDuringTheHousekeepingDoesNotStopTheSweep(t *testing.T) {
	// The list of a worktree's terminals is a soft call: its failure is reported, and the sweep goes on.
	// The limit is three seconds, so that a stand-in that is slow to start on a busy machine is not taken
	// for one that hangs.
	s := sweepScenario(t, map[int]sweepCase{
		7: {state: "OPEN", runs: []string{"published"}, listRun: "/bin/sleep 20"},
		9: {state: "CLOSED", noWorktree: true},
	})
	s.Vars["REVIEW_BATCH_ORCA_TIMEOUT_S"] = "3"
	tree := filepath.Join(s.ws, "review-wi-7")
	s.sweep()
	want := "- FAILED acme/widget#7 review tab (review-wi-7) — orca terminal list failed: orca terminal list --worktree id:r1::" + tree +
		" did not answer within 3s — check `orca status`, restart Orca if it is wedged, or raise REVIEW_BATCH_ORCA_TIMEOUT_S\n"
	if got := s.Out.String(); !strings.Contains(got, want) {
		t.Errorf("stdout =\n%s\nwant it to hold\n%s", got, want)
	}
	// The step after it still ran.
	if s.refExists("refs/review-batch/pr9") {
		t.Error("the retire step did not run after the list timed out")
	}
}

func TestAScreenThatOrcaDoesNotAnswerForStopsTheSweep(t *testing.T) {
	// The read of a screen is no soft call: an Orca that hangs answers no later call either.
	s := sweepScenario(t, map[int]sweepCase{20: {state: "OPEN", runs: []string{"published"}}})
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	s.Stand.Add("orca", standin.Answer{When: []string{"terminal", "read"}, Run: "/bin/sleep 20"})
	s.Vars["REVIEW_BATCH_ORCA_TIMEOUT_S"] = "3"
	status := s.run("sweep")
	want := "review-batch: orca terminal read --terminal term-tab20:leaf20 --screen did not answer within 3s — check `orca status`, restart Orca if it is wedged, or raise REVIEW_BATCH_ORCA_TIMEOUT_S\n"
	if status != 1 || s.Out.Len() != 0 || s.Err.String() != want {
		t.Errorf("status %d, stdout %q, stderr %q, want %q", status, s.Out, s.Err, want)
	}
}

func TestAWorktreeWhoseRemovalFailsKeepsItsBranchAndItsRef(t *testing.T) {
	for name, c := range map[string]struct{ rm, want string }{
		// An exit 0 is not a removal: the folder has been seen to survive one.
		"it survived the removal": {`printf '{"ok":true,"result":{}}'`, "it survived the removal"},
		"Orca refuses":            {`printf '{"ok":false,"error":{"message":"the worktree is busy"}}'; exit 1`, "the worktree is busy"},
	} {
		t.Run(name, func(t *testing.T) {
			s := sweepScenarioWith(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}}, sweepSetup{rm: c.rm})
			s.sweep()
			tree := filepath.Join(s.ws, "review-wi-7")
			want := "## Retired merged or closed reviews — 0 removed, 0 kept, 1 failed\n\n- FAILED acme/widget#7 worktree " + tree + " — " + c.want + "\n"
			if got := s.Out.String(); !strings.HasSuffix(got, want) {
				t.Errorf("stdout =\n%s\nwant it to end with\n%s", got, want)
			}
			if !s.treeExists(7) || !s.refExists("refs/heads/t/review-wi-7") || !s.refExists("refs/review-batch/pr7") {
				t.Error("the worktree, its branch or its private ref went, though the removal failed")
			}
		})
	}
}

func TestAReviewWorktreeThatOrcaDoesNotTrackIsRemovedThroughGit(t *testing.T) {
	// Orca lists no row for the worktree, so no agent is known in it, and git removes it. git refuses a
	// worktree with uncommitted work by itself, which is a second guard behind the facts.
	s := sweepScenarioWith(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}}, sweepSetup{
		extra: []standin.Answer{{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"worktrees":[]}`)}},
	})
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `## Retired merged or closed reviews — 3 removed, 0 kept`)
	sweepNoMatch(t, "the orca log", s.orcaLog(), `worktree rm`)
	if s.treeExists(7) || s.refExists("refs/heads/t/review-wi-7") || s.refExists("refs/review-batch/pr7") {
		t.Error("the worktree, its branch or its private ref is still there")
	}
}

func TestTheSweepRecordsTheReviewsThatOnlyAPersonCanClear(t *testing.T) {
	// Pull request 7 holds uncommitted work, which no hour clears. Pull request 8 was touched ten minutes
	// ago, which an hour does clear. The first is on record for the hourly check, and the second is not.
	s := sweepScenario(t, map[int]sweepCase{
		7: {state: "MERGED", runs: []string{"published"}},
		8: {state: "MERGED", runs: []string{"published"}},
	})
	dirty, recent := filepath.Join(s.ws, "review-wi-7"), filepath.Join(s.ws, "review-wi-8")
	writeFile(t, filepath.Join(dirty, "scratch"), "scratch\n")
	sweepAged(t, dirty, s.Now.Add(-sweepOld))
	sweepAged(t, recent, s.Now.Add(-10*time.Minute))

	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `- kept acme/widget#7 worktree .*review-wi-7 — uncommitted changes`)
	sweepMatch(t, "stdout", s.Out.String(), `- kept acme/widget#8 worktree .*review-wi-8 — modified 10m ago`)
	state := sweepStateOf(t, s.box)
	want := []sweepKept{{Ref: "acme/widget#7", Worktree: dirty, Reason: "uncommitted changes", Day: sweepDay(s.Now)}}
	if !reflect.DeepEqual(state.kept, want) {
		t.Errorf("the kept reviews of the state = %+v, want %+v", state.kept, want)
	}
	if got := state.keptToday(s.Now); !reflect.DeepEqual(got, want) {
		t.Errorf("kept today = %+v, want %+v", got, want)
	}
	if got := state.keptToday(s.Now.Add(24 * time.Hour)); len(got) != 0 {
		t.Errorf("kept on the next day = %+v, want none", got)
	}

	// A dry run records nothing, and leaves the record as it is.
	before := readFile(t, sweepStatePath(s.box))
	s.sweep("--dry-run")
	if readFile(t, sweepStatePath(s.box)) != before {
		t.Error("a dry run changed the state")
	}

	// Once the work is gone, the next sweep retires the review, and the record is empty. Each sweep writes
	// the list anew.
	if err := os.Remove(filepath.Join(dirty, "scratch")); err != nil {
		t.Fatal(err)
	}
	sweepAged(t, dirty, s.Now.Add(-sweepOld))
	sweepAged(t, recent, s.Now.Add(-sweepOld))
	s.sweep()
	if s.treeExists(7) || s.treeExists(8) {
		t.Errorf("the reviews were not retired:\n%s", s.Out)
	}
	if got := sweepStateOf(t, s.box).kept; len(got) != 0 {
		t.Errorf("the kept reviews after the retirement = %+v, want none", got)
	}
}

func TestWithQuietRepeatsAFaultIsPrintedOnceOnADay(t *testing.T) {
	// The login of gh has expired, and every sweep of the day stops on it.
	b := sweepBare(t)
	expired := "review-batch: the queue failed: gh: the login has expired\n"
	sweepQueueOf(b, "", "gh: the login has expired")
	quiet := func() (int, string) {
		b.reset()
		status := b.run("sweep", "--quiet-repeats")
		if b.Out.Len() != 0 {
			t.Errorf("stdout = %q", b.Out)
		}
		return status, b.Err.String()
	}

	if status, said := quiet(); status != 1 || said != expired {
		t.Errorf("the first sweep: status %d, stderr %q, want %q", status, said, expired)
	}
	// The record is the one thing that a sweep which stopped writes. The time of the last sweep stays
	// empty: this sweep read no queue.
	want := `{
  "queue": null,
  "nudges": {},
  "held": {},
  "updated_at": null,
  "kept": [],
  "said": {
    "day": "` + sweepDay(b.Now) + `",
    "lines": [
      "review-batch: the queue failed: gh: the login has expired"
    ]
  },
  "queue_at": null,
  "waiting": null
}
`
	if got := readFile(t, sweepStatePath(b)); got != want {
		t.Errorf("the state file is\n%s\nwant\n%s", got, want)
	}
	// The same fault an hour later: the status says that the sweep stopped, and nothing is printed.
	b.Now = b.Now.Add(time.Hour)
	if status, said := quiet(); status != 1 || said != "" {
		t.Errorf("the second sweep: status %d, stderr %q, want nothing", status, said)
	}
	// A new fault is printed at once.
	sweepQueueOf(b, "", "gh: the rate limit is used up")
	if status, said := quiet(); status != 1 || said != "review-batch: the queue failed: gh: the rate limit is used up\n" {
		t.Errorf("the sweep with a new fault: status %d, stderr %q", status, said)
	}
	if status, said := quiet(); status != 1 || said != "" {
		t.Errorf("the new fault a second time: status %d, stderr %q, want nothing", status, said)
	}
	// A sweep with no such flag prints the line every time, and uses up nothing.
	b.reset()
	if status := b.run("sweep"); status != 1 || b.Err.String() != "review-batch: the queue failed: gh: the rate limit is used up\n" {
		t.Errorf("a sweep with no --quiet-repeats: status %d, stderr %q", status, b.Err)
	}
	// On the next day the fault is printed again.
	sweepQueueOf(b, "", "gh: the login has expired")
	b.Now = b.Now.Add(24 * time.Hour)
	if status, said := quiet(); status != 1 || said != expired {
		t.Errorf("the next day: status %d, stderr %q, want %q", status, said, expired)
	}
	if got := sweepStateOf(t, b); got.saidDay != sweepDay(b.Now) || !reflect.DeepEqual(got.saidLines, []string{strings.TrimSuffix(expired, "\n")}) {
		t.Errorf("the lines of the next day = %q on %s", got.saidLines, got.saidDay)
	}
}

func TestAFaultThatIsLeftOutChangesNothingElseInTheState(t *testing.T) {
	// The state of the last sweep that did its work stays as it is, with its time: the hourly check reads
	// that time as the time that the queue was last read.
	b := sweepBare(t)
	sweepQueueOf(b, `{"reviews":[{"repo":"acme/widget","number":7,"title":"One"}]}`, "")
	b.Stand.Add("orca", standin.Answer{When: []string{"repo", "list"}, Stdout: orcaOK(`{"repos":[]}`)})
	if status := b.run("sweep", "--quiet-repeats"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, b.Err)
	}
	before := readFile(t, sweepStatePath(b))
	if !strings.Contains(before, `"updated_at": "2026-08-28T12:00:00.000Z"`) || !strings.Contains(before, `"ref": "acme/widget#7"`) {
		t.Fatalf("the state of the sweep that worked:\n%s", before)
	}

	b.Now = b.Now.Add(time.Hour)
	sweepQueueOf(b, "", "gh: the login has expired")
	b.reset()
	if status := b.run("sweep", "--quiet-repeats"); status != 1 {
		t.Fatalf("status %d", status)
	}
	after := readFile(t, sweepStatePath(b))
	// The sweep that worked said one lasting line: Orca tracks no clone of the pull request's repository.
	// The fault's line joins it, and nothing else changes.
	said := "\"lines\": [\n      \"- widget#7 — no local clone\""
	if !strings.Contains(before, said+"\n    ]") {
		t.Fatalf("the state of the sweep that worked holds no line of the skipped review:\n%s", before)
	}
	want := strings.Replace(before, said, said+",\n      \"review-batch: the queue failed: gh: the login has expired\"", 1)
	if after != want {
		t.Errorf("the state after the fault is\n%s\nwant\n%s", after, want)
	}
}

func TestADryRunWithQuietRepeatsRecordsNothing(t *testing.T) {
	b := sweepBare(t)
	sweepQueueOf(b, "", "gh: the login has expired")
	for range 2 {
		b.reset()
		if status := b.run("sweep", "--dry-run", "--quiet-repeats"); status != 1 || b.Err.String() != "review-batch: the queue failed: gh: the login has expired\n" {
			t.Errorf("status %d, stderr %q", status, b.Err)
		}
	}
	if exists(sweepStatePath(b)) {
		t.Error("a dry run wrote the state file")
	}
}

func TestWithQuietRepeatsAFailureOfTheHousekeepingIsPrintedOnceOnADay(t *testing.T) {
	// gh cannot read the state of pull request 9, whose private ref has no worktree. The step fails in the
	// same way every hour.
	s := sweepScenario(t, map[int]sweepCase{9: {noWorktree: true, ghFails: "GraphQL: Could not resolve to a PullRequest"}})
	failed := "- FAILED ref refs/review-batch/pr9 in " + s.repo + " — gh pr view failed: GraphQL: Could not resolve to a PullRequest"
	section := "\n## Retired merged or closed reviews — 0 removed, 0 kept, 1 failed\n\n" + failed + "\n"

	s.sweep("--quiet-repeats")
	if got := s.Out.String(); got != sweepNothing+section {
		t.Errorf("the first sweep printed\n%s\nwant\n%s", got, sweepNothing+section)
	}
	if got := sweepStateOf(t, s.box).saidLines; !reflect.DeepEqual(got, []string{failed}) {
		t.Errorf("the lines of the day = %q, want %q", got, failed)
	}
	// An hour later the line is left out, and with it the section, which holds nothing else.
	s.Now = s.Now.Add(time.Hour)
	s.sweep("--quiet-repeats")
	if got := s.Out.String(); got != sweepNothing {
		t.Errorf("the second sweep printed %q, want %q", got, sweepNothing)
	}
	// A sweep with no such flag prints the script's report.
	s.sweep()
	if got := s.Out.String(); got != sweepNothing+section {
		t.Errorf("the sweep with no --quiet-repeats printed\n%s", got)
	}
	// A dry run leaves the line out too, and it writes nothing.
	before := readFile(t, sweepStatePath(s.box))
	s.sweep("--dry-run", "--quiet-repeats")
	if got := s.Out.String(); got != sweepNothing {
		t.Errorf("the dry run printed %q, want %q", got, sweepNothing)
	}
	if readFile(t, sweepStatePath(s.box)) != before {
		t.Error("the dry run changed the state")
	}
	// The next day it is printed again.
	s.Now = s.Now.Add(24 * time.Hour)
	s.sweep("--quiet-repeats")
	if got := s.Out.String(); got != sweepNothing+section {
		t.Errorf("the sweep of the next day printed\n%s", got)
	}
}

func TestWithQuietRepeatsAWarningIsPrintedOnceOnADay(t *testing.T) {
	// A plan file that others can write stays in the plan folder until somebody removes it.
	b := sweepBare(t)
	shared := sweepPlanOf(t, b, "aa")
	if err := os.Chmod(shared, 0o664); err != nil {
		t.Fatal(err)
	}
	warning := "review-batch: skipping the plan at " + shared + " for the stall check — not a regular file only you can write\n"
	for i, want := range []string{warning, "", ""} {
		b.reset()
		if status := b.run("sweep", "--quiet-repeats"); status != 0 || b.Out.String() != sweepNothing || b.Err.String() != want {
			t.Errorf("sweep %d: status %d, stdout %q, stderr %q, want %q", i+1, status, b.Out, b.Err, want)
		}
	}
	b.reset()
	if status := b.run("sweep"); status != 0 || b.Err.String() != warning {
		t.Errorf("a sweep with no --quiet-repeats: status %d, stderr %q", status, b.Err)
	}
}

func TestTheReportLeavesOutTheUnreadReviewsThatWereNamedToday(t *testing.T) {
	reviews := []queueReview{reviewOf("widget", 1, "never_reviewed", nil), reviewOf("widget", 2, "never_reviewed", nil), reviewOf("widget", 3, "never_reviewed", nil)}
	classes := func() sweepClasses {
		return sweepClasses{Unread: []planEntry{unreadOf("widget", 1, "draft"), unreadOf("widget", 2, "draft")}, Rest: reviews[2:]}
	}
	report := sweepReport{Reviews: reviews, Sections: []string{"## Left the queue since the last sweep (1)\n\n- widget#9"}}
	entry := func(n string) string {
		return "- [**widget#" + n + "**](https://github.com/acme/widget/pull/" + n + ") — title " + n + "\n  someone · +10/−2, 1 file\n  `loupe review acme/widget#" + n + "@1`\n\n"
	}
	tail := "1 other PR is launchable. Read these first, then sweep again.\n\n## Left the queue since the last sweep (1)\n\n- widget#9\n"
	today := "2026-08-28"

	// A sweep with no --quiet-repeats prints the script's report, and has nothing to record.
	plain := &sweepState{}
	plain.listen(false, today)
	text, said, err := plain.report(classes(), report)
	if want := "## Unread reviews (2) — nothing launched\n\n" + entry("1") + entry("2") + tail; err != nil || text != want || said != nil {
		t.Errorf("with no flag: %q, said %q, err %v, want %q", text, said, err, want)
	}

	// The first quiet sweep of the day prints the same, and names both reviews as said.
	quiet := &sweepState{}
	quiet.listen(true, today)
	text, said, err = quiet.report(classes(), report)
	if want := "## Unread reviews (2) — nothing launched\n\n" + entry("1") + entry("2") + tail; err != nil || text != want {
		t.Errorf("the first quiet report: %q, err %v, want %q", text, err, want)
	}
	if want := []string{"`loupe review acme/widget#1@1`", "`loupe review acme/widget#2@1`"}; !reflect.DeepEqual(said, want) {
		t.Errorf("said = %q, want %q", said, want)
	}

	// Once the first is on record, only the second is named, and the heading counts the ones that are.
	quiet.note(said[0])
	text, said, err = quiet.report(classes(), report)
	if want := "## Unread reviews (1) — nothing launched\n\n" + entry("2") + tail; err != nil || text != want {
		t.Errorf("with one review named before: %q, err %v, want %q", text, err, want)
	}
	if want := []string{"`loupe review acme/widget#2@1`"}; !reflect.DeepEqual(said, want) {
		t.Errorf("said = %q, want %q", said, want)
	}

	// With both on record the block goes, with its last line, and the housekeeping is what is left.
	quiet.note(said[0])
	text, said, err = quiet.report(classes(), report)
	if want := "## Left the queue since the last sweep (1)\n\n- widget#9\n"; err != nil || text != want || said != nil {
		t.Errorf("with both named before: %q, said %q, err %v, want %q", text, said, err, want)
	}
	// With no housekeeping either, the sweep has nothing to say.
	text, _, err = quiet.report(classes(), sweepReport{Reviews: reviews})
	if err != nil || text != "" {
		t.Errorf("with nothing left to say: %q, err %v", text, err)
	}
	// A later round of a pull request is a new review to read.
	later := classes()
	later.Unread[0].OpenRun = &runRef{Ref: "acme/widget#1@2"}
	text, said, err = quiet.report(later, sweepReport{Reviews: reviews})
	if err != nil || !strings.Contains(text, "`loupe review acme/widget#1@2`") || len(said) != 1 {
		t.Errorf("a later round: %q, said %q, err %v", text, said, err)
	}
	// A plan's entry that the queue does not hold is one line, where the script printed Node's trace.
	_, _, err = plain.report(sweepClasses{Unread: []planEntry{unreadOf("widget", 99, "draft")}}, report)
	if got := failureOf(t, err); got != "acme/widget#99 is in the plan but not in the queue" {
		t.Errorf("the refusal = %q", got)
	}
}

func TestWithQuietRepeatsAnUnreadReviewIsNamedOnceOnADay(t *testing.T) {
	// The recording's queue that an unread review holds back, in a sweep that is no dry run.
	s := sweepRecorded(t, "unread.json")
	t.Setenv("SWEEP_REAL", "1")
	warning := "review-batch: not nudging acme/widget#50 — its review command '/code-review now' is not a bare slash command"
	unread := "`loupe review acme/widget#43@1`"
	failures := []string{
		"- FAILED acme/widget#29 review tab (review-wi-29) — orca terminal list failed: no worktree has the id wt-29",
		"- FAILED acme/widget#18 worktree " + filepath.Join(s.ws, "review-wi-18") + " — gh pr view failed: GraphQL: Could not resolve to a PullRequest with the number of 18. (repository.pullRequest)",
	}

	if status := s.run("sweep", "--quiet-repeats"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, s.Err)
	}
	// Nothing was said before, so the first sweep prints what a sweep with no such flag prints.
	first := s.Out.String()
	for _, want := range append([]string{"## Unread reviews (1) — nothing launched\n", "  " + unread + "\n"}, failures...) {
		if !strings.Contains(first, want) {
			t.Errorf("the first sweep did not print %q:\n%s", want, first)
		}
	}
	if got := s.Err.String(); got != warning+"\n" {
		t.Errorf("stderr of the first sweep = %q", got)
	}
	// The lines of the day, in the order that they were printed: the warning of the stall check, the
	// failures of the two steps, and the unread review. Between them are the lines of what the housekeeping
	// kept, and of the agent that is held for a session limit.
	said := sweepStateOf(t, s.box).saidLines
	at := 0
	for _, want := range append(append([]string{warning}, failures...), unread) {
		next := slices.Index(said[at:], want)
		if next < 0 {
			t.Fatalf("the lines of the day lack %q, or hold it out of its place:\n%s", want, strings.Join(said, "\n"))
		}
		at += next + 1
	}
	var lasting []string
	for _, line := range said {
		if strings.HasPrefix(line, "- kept ") || strings.Contains(line, " — held until ") {
			lasting = append(lasting, line)
			if !strings.Contains(first, line+"\n") {
				t.Errorf("the first sweep did not print %q", line)
			}
		}
	}
	if len(lasting) < 2 || !slices.ContainsFunc(lasting, func(line string) bool { return strings.Contains(line, " — held until ") }) {
		t.Fatalf("the lines of the day hold no kept thing, or no held agent:\n%s", strings.Join(said, "\n"))
	}

	// The second sweep of the day is still held back, and says so no more. It has housekeeping of its own
	// to report, and none of the lines of before.
	s.reset()
	if status := s.run("sweep", "--quiet-repeats"); status != 0 {
		t.Fatalf("the second sweep: status %d, stderr %q", status, s.Err)
	}
	second := s.Out.String()
	for _, gone := range append([]string{"Unread reviews", "loupe review", "Read these first", "FAILED", "Launching", "auto plan"}, lasting...) {
		if strings.Contains(second, gone) {
			t.Errorf("the second sweep printed %q:\n%s", gone, second)
		}
	}
	if !strings.HasPrefix(second, "## Left the queue since the last sweep") && !strings.HasPrefix(second, "## ") {
		t.Errorf("the second sweep printed\n%s\nwant its housekeeping alone", second)
	}
	if s.Err.Len() != 0 {
		t.Errorf("stderr of the second sweep = %q, want nothing", s.Err)
	}
}

func TestAListOfOrcasWorktreesThatFailsIsReportedAndStopsNothing(t *testing.T) {
	// The cleanup of the subagents' leftover trees asks Orca which of them it tracks. The stand-in refuses
	// that one call here. The first tree is reported, the second is not tried, and the sweep goes on to its
	// plans and its report.
	s := sweepRecorded(t, "queue.json")
	t.Setenv("SWEEP_REAL", "1")
	orca := filepath.Join(s.Stand.Path(), "orca")
	recorded := strings.TrimPrefix(strings.TrimSpace(readFile(t, orca)), "#!/bin/sh\n")
	writeFile(t, orca, "#!/bin/sh\ncase \"$1 $2\" in \"worktree list\") printf '{\"ok\":false,\"error\":{\"message\":\"Orca is busy\"}}'; exit 1 ;; esac\n"+recorded+"\n")
	if err := os.Chmod(orca, 0o755); err != nil {
		t.Fatal(err)
	}
	if status := s.run("sweep", "--max", "2"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, s.Err)
	}
	want := "## Cleaned up subagent worktrees — 0 removed, 3 kept, 1 failed\n\n"
	wantFailed := "- FAILED " + filepath.Join(s.root, "gadget-agent-00ff") + " — orca worktree list failed: Orca is busy\n"
	if got := s.Out.String(); !strings.Contains(got, want) || !strings.Contains(got, wantFailed) || !strings.Contains(got, "\nauto plan: ") {
		t.Errorf("stdout =\n%s\nwant it to hold\n%s%s", got, want, wantFailed)
	}
	for _, name := range []string{"gadget-agent-00ff", "gadget-agent-11aa"} {
		if !exists(filepath.Join(s.root, name)) {
			t.Errorf("%s was removed, though Orca's list failed", name)
		}
	}
}

func TestSweepTimeIsTheDayAndTheMinuteInTheMachinesOwnZone(t *testing.T) {
	at := time.Date(2026, 8, 28, 15, 4, 59, 0, time.UTC)
	got := sweepTime(float64(at.UnixMilli()))
	if want := at.Local().Format("2006-01-02 15:04 MST"); got != want {
		t.Errorf("sweepTime = %q, want %q", got, want)
	}
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2} \S+$`).MatchString(got) {
		t.Errorf("sweepTime = %q, want a day, a minute and a zone", got)
	}
	// A time that is no time is written as the script writes one.
	for _, ms := range []float64{math.NaN(), 9e15, -9e15} {
		if got := sweepTime(ms); got != "Invalid Date" {
			t.Errorf("sweepTime(%v) = %q, want Invalid Date", ms, got)
		}
	}
}

func TestTheNeighborsOfTheLaunchesAreTheQueuesRepositories(t *testing.T) {
	reviews := []queueReview{{Repo: "acme/widget"}, {Repo: "acme/gizmo"}, {Repo: "acme/widget"}, {Repo: "acme/gadget"}}
	got := sweepNeighbors([]string{"acme/gadget", "tools"}, reviews)
	if want := []string{"acme/gadget", "tools", "acme/widget", "acme/gizmo"}; !reflect.DeepEqual(got, want) {
		t.Errorf("sweepNeighbors = %q, want %q", got, want)
	}
	if got := sweepNeighbors(nil, nil); got == nil || len(got) != 0 {
		t.Errorf("sweepNeighbors of nothing = %#v, want an empty list", got)
	}
}

func TestAPullRequestInAStateThatIsNeitherOpenNorClosedKeepsItsReview(t *testing.T) {
	// gh answers with a state that the sweep does not know. The review worktree and the leftover ref both
	// stay, each with the script's words, which differ.
	s := sweepScenario(t, map[int]sweepCase{
		7: {state: "LOCKED", runs: []string{"published"}, agentState: "working"},
		9: {state: "LOCKED", noWorktree: true},
	})
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `(?m)^- kept acme/widget#7 worktree .*review-wi-7 — the PR is in an unknown state$`)
	sweepMatch(t, "stdout", s.Out.String(), `(?m)^- kept ref refs/review-batch/pr9 in .* — the PR is in state 'LOCKED'$`)
	if !s.treeExists(7) || !s.refExists("refs/review-batch/pr7") || !s.refExists("refs/review-batch/pr9") {
		t.Error("a review of a pull request in an unknown state was removed")
	}
	// Neither is a reason that only a person can clear, so the state records no review as kept.
	if got := sweepStateOf(t, s.box).kept; len(got) != 0 {
		t.Errorf("the kept reviews of the state = %+v, want none", got)
	}
}

func TestWithQuietRepeatsTwoFailuresWhoseErrorsEndAlikeAreTwo(t *testing.T) {
	// git's words for a ref that it could not lock are several lines, and the last is the same for every ref.
	locked := func(ref string) houseItem {
		return houseItem{What: "ref " + ref + " in /repos/widget", Error: "error: cannot lock ref '" + ref + "'\nhint: another git process seems to be running"}
	}
	first, second := locked("refs/review-batch/pr9"), locked("refs/review-batch/pr10")
	state := &sweepState{}
	state.listen(true, "2026-08-28")

	fresh, lines := state.freshHouse(housekeeping{Failed: []houseItem{first}}, renderRetired, false)
	if len(fresh.Failed) != 1 || len(lines) != 1 || !strings.Contains(lines[0], "pr9") || !strings.HasSuffix(lines[0], "hint: another git process seems to be running") {
		t.Fatalf("the first sweep keeps %+v and says %q, want the whole item of the first ref", fresh.Failed, lines)
	}
	state.note(lines[0])
	// An hour later a second ref fails in the same words. It is a new failure, and it is printed. The first
	// one is left out.
	fresh, lines = state.freshHouse(housekeeping{Failed: []houseItem{first, second}}, renderRetired, false)
	if !reflect.DeepEqual(fresh.Failed, []houseItem{second}) || len(lines) != 1 || !strings.Contains(lines[0], "pr10") {
		t.Errorf("the second sweep keeps %+v and says %q, want the second ref alone", fresh.Failed, lines)
	}
}

func TestAReviewThatWasKeptForACheckThatCouldNotRunIsNotOnRecord(t *testing.T) {
	// lsof fails, so the sweep cannot tell whether a process works in the tree, and it keeps the review of a
	// merged pull request. The next hour can clear that, so the review is not recorded as kept: the hourly
	// check counts it again, and the sweep that then runs retires it.
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}})
	// The scenario keeps the machine's own lsof. A stand-in that fails takes its place.
	if err := os.Remove(filepath.Join(s.Stand.Path(), "lsof")); err != nil {
		t.Fatal(err)
	}
	s.Stand.Add("lsof", standin.Answer{Status: 2})
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `- kept acme/widget#7 worktree .*review-wi-7 — could not check it: lsof failed: lsof exited with status 2`)
	if got := sweepStateOf(t, s.box).kept; len(got) != 0 {
		t.Errorf("the kept reviews of the state = %+v, want none", got)
	}
	if status, _, errOut := checkRun(s.box); status != 0 || errOut != "" {
		t.Errorf("the check after that sweep: status %d, stderr %q, want 0", status, errOut)
	}
}

func TestAProcessInAMergedReviewsTreeIsOnRecordUnlessThisSweepClosedItsTab(t *testing.T) {
	// holder makes lsof name a process whose working folder is the review's worktree.
	holder := func(s *sweepScene) string {
		tree := filepath.Join(s.ws, "review-wi-7")
		if err := os.Remove(filepath.Join(s.Stand.Path(), "lsof")); err != nil {
			t.Fatal(err)
		}
		s.Stand.Add("lsof", standin.Answer{Stdout: "p41\nfcwd\nn" + tree + "\n"})
		return tree
	}

	// loupe has no round of the pull request, so the agent's tab stays open until a person closes it, and
	// the agent's process stays in the tree. No hour clears that. The review is on record, and the hourly
	// check leaves it alone for the day: it would start an agent every hour otherwise.
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED"}})
	tree := holder(s)
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `- kept acme/widget#7 review tab \(review-wi-7\) — no loupe round for this PR`)
	sweepMatch(t, "stdout", s.Out.String(), `- kept acme/widget#7 worktree .*review-wi-7 — a process has its cwd inside it \(pid 41\)`)
	want := []sweepKept{{Ref: "acme/widget#7", Worktree: tree, Reason: "a process has its cwd inside it (pid 41)", Day: sweepDay(s.Now)}}
	if got := sweepStateOf(t, s.box).kept; !reflect.DeepEqual(got, want) {
		t.Errorf("the kept reviews of the state = %+v, want %+v", got, want)
	}
	if status, _, errOut := checkRun(s.box); status != 1 || errOut != "" {
		t.Errorf("the check after that sweep: status %d, stderr %q, want 1", status, errOut)
	}

	// Every round is published, so this sweep closes the agent's tab, and the process is on its way out. The
	// review is kept for this hour and not recorded: the next sweep retires it, so the check counts it.
	s = sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}})
	holder(s)
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `- closed acme/widget#7 review tab \(review-wi-7\)`)
	sweepMatch(t, "stdout", s.Out.String(), `- kept acme/widget#7 worktree .*review-wi-7 — a process has its cwd inside it \(pid 41\)`)
	if got := sweepStateOf(t, s.box).kept; len(got) != 0 {
		t.Errorf("the kept reviews of the state = %+v, want none", got)
	}
	if status, _, errOut := checkRun(s.box); status != 0 || errOut != "" {
		t.Errorf("the check after that sweep: status %d, stderr %q, want 0", status, errOut)
	}

	// An earlier sweep closed the agent's pane, and this one closes the loupe pane that it left. That pane's
	// process is on its way out as well.
	ps := sweepPS("acme/widget#7@1")
	s = sweepScenarioWith(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}}, sweepSetup{
		ps: &ps, vars: map[string]string{"LOUPE_HOME": sweepLoupeHome},
		extra: []standin.Answer{{When: []string{"terminal", "list"}, Stdout: orcaOK(`{"terminals":[{"handle":"term-loupe7","tabId":"tab7","leafId":"loupe7","orphaned":false}]}`)}},
	})
	holder(s)
	s.sweep()
	sweepMatch(t, "stdout", s.Out.String(), `- closed acme/widget#7@1 loupe tab \(review-wi-7\)`)
	sweepMatch(t, "stdout", s.Out.String(), `- kept acme/widget#7 worktree .*review-wi-7 — a process has its cwd inside it \(pid 41\)`)
	if got := sweepStateOf(t, s.box).kept; len(got) != 0 {
		t.Errorf("the kept reviews of the state after the loupe tab closed = %+v, want none", got)
	}
}

func TestWithQuietRepeatsAThingThatIsKeptAndAnAgentThatIsHeldAreNamedOnceOnADay(t *testing.T) {
	// Pull request 7 is merged and holds uncommitted work. Pull request 20 is open, and its agent stopped on
	// a session limit that ends in three hours. Neither changes from one hour to the next.
	s := sweepScenario(t, map[int]sweepCase{7: {state: "MERGED", runs: []string{"published"}}, 20: {state: "OPEN"}})
	writeFile(t, filepath.Join(s.ws, "review-wi-7", "scratch"), "scratch\n")
	sweepAged(t, filepath.Join(s.ws, "review-wi-7"), s.Now.Add(-sweepOld))
	sweepPlanOf(t, s.box, "aaaaaa", s.launch(20))
	s.screen(20, "⏺ Reading the diff.", "  ⎿  You've hit your session limit · resets 3pm (UTC)", "", "│ >  │")
	held := "- widget#20 — held until " + time.Date(2026, 8, 28, 15, 0, 0, 0, time.UTC).Local().Format("2006-01-02 15:04 MST") + " (term-tab20:leaf20)"
	kept := "- kept acme/widget#7 worktree " + filepath.Join(s.ws, "review-wi-7") + " — uncommitted changes"
	tab := "- kept acme/widget#20 review tab (review-wi-20) — no loupe round for this PR"

	s.sweep("--quiet-repeats")
	first := s.Out.String()
	for _, line := range []string{held, kept, tab} {
		if !strings.Contains(first, line+"\n") {
			t.Errorf("the first sweep did not print %q:\n%s", line, first)
		}
	}
	// An hour later each of them is as it was, and the sweep has nothing to say of them. What it does is
	// still printed: the stand-in Orca lists the tab of pull request 7 again, and the sweep closes it again.
	// The heading counts the kept things that are named.
	s.Now = s.Now.Add(time.Hour)
	s.sweep("--quiet-repeats")
	second := sweepNothing + "\n## Closed finished review tabs — 1 closed, 0 kept\n\n- closed acme/widget#7 review tab (review-wi-7)\n"
	if got := s.Out.String(); got != second {
		t.Errorf("the second sweep printed\n%s\nwant\n%s", got, second)
	}
	// A sweep with no such flag prints them, as the script did.
	s.sweep()
	for _, line := range []string{held, kept, tab} {
		if !strings.Contains(s.Out.String(), line+"\n") {
			t.Errorf("a sweep with no --quiet-repeats did not print %q:\n%s", line, s.Out)
		}
	}
	// A reason that changed is a new line: the work is committed away, and the tree is now only young.
	if err := os.Remove(filepath.Join(s.ws, "review-wi-7", "scratch")); err != nil {
		t.Fatal(err)
	}
	sweepAged(t, filepath.Join(s.ws, "review-wi-7"), s.Now.Add(-10*time.Minute))
	s.sweep("--quiet-repeats")
	sweepMatch(t, "stdout", s.Out.String(), `- kept acme/widget#7 worktree .*review-wi-7 — modified 10m ago`)
	// On the next day each is named again.
	s.Now = s.Now.Add(24 * time.Hour)
	sweepAged(t, filepath.Join(s.ws, "review-wi-7"), s.Now.Add(-10*time.Minute))
	s.screen(20, "⏺ Reading the diff.", "  ⎿  You've hit your session limit · resets 3pm (UTC)", "", "│ >  │")
	s.sweep("--quiet-repeats")
	if got := s.Out.String(); !strings.Contains(got, tab+"\n") {
		t.Errorf("the sweep of the next day did not print %q:\n%s", tab, got)
	}
}

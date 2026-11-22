package batch

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The verb `wait` had no node test of its own. Each case here that runs the verb was first run through the
// script, against the same stand-ins and with a clock that only a `sleep` moves, and the lines that a case
// requires are the ones that the script printed. The one exception is a plan that is missing, where the
// script stopped with Node's trace.

// waitPsCall is the one call that every poll makes.
const waitPsCall = "worktree ps --limit 10000 --json"

// waitLaunched is the record of the agent that a launch started for acme/widget#<n>, in wave 1.
func waitLaunched(n int) string {
	return fmt.Sprintf(`{"ref":"acme/widget#%[1]d","wave":1,"terminal_handle":"term_%[1]d","pane_key":"tab%[1]d:leaf%[1]d","launched_at":"2026-08-28T11:59:00Z","worktree_id":"wt_%[1]d","worktree":"/w/review-widget-%[1]d","tab_label":"w#%[1]d","head_sha":"head%[1]d","review_cmd":"/gadfly:gadfly-review-pr","untrusted":false}`, n)
}

// waitEntry is the plan's entry for acme/widget#<n>, in wave 1, with no round that is owed an answer.
func waitEntry(n int) string {
	return fmt.Sprintf(`{"ref":"acme/widget#%[1]d","repo":"acme/widget","number":%[1]d,"wave":1,"headSha":"head%[1]d","trusted":true,"answerRun":null}`, n)
}

// waitPlanOf is a plan's text with the given entries and records, in loupe mode. PLAN stands for the plan's
// own path.
func waitPlanOf(launch, launched []string) string {
	return `{"batch_id":"b7938c","plan_path":"PLAN","viewer":"octo","review_cmd":"/gadfly:gadfly-review-pr","loupe":"0.26.1","launch":[` +
		strings.Join(launch, ",") + `],"skipped":[],"launched":[` + strings.Join(launched, ",") + `]}`
}

// waitPlan is a plan in loupe mode for the pull requests of the numbers, each launched in wave 1.
func waitPlan(numbers ...int) string {
	var launch, launched []string
	for _, n := range numbers {
		launch = append(launch, waitEntry(n))
		launched = append(launched, waitLaunched(n))
	}
	return waitPlanOf(launch, launched)
}

// waitNoLoupe turns a plan into one whose review command writes no loupe runs.
func waitNoLoupe(plan string) string {
	plan = strings.Replace(plan, `"loupe":"0.26.1"`, `"loupe":null`, 1)
	return strings.Replace(plan, `"review_cmd":"/gadfly:gadfly-review-pr","loupe"`, `"review_cmd":"/code-review","loupe"`, 1)
}

// waitRow is the worktree of acme/widget#<n> in one answer of `orca worktree ps`. agent holds the members of
// its agent's row beside the pane key, and no text is a worktree with no agent's row.
func waitRow(n int, agent string) string {
	if agent != "" {
		agent = fmt.Sprintf(`{"paneKey":"tab%[1]d:leaf%[1]d",%s}`, n, agent)
	}
	return fmt.Sprintf(`{"worktreeId":"wt_%d","agents":[%s]}`, n, agent)
}

// The members of an agent's row for each state that the cases use.
const (
	waitWorking    = `"state":"working"`
	waitDone       = `"state":"done"`
	waitMonitoring = `"state":"working","workingMode":"monitoring"`
)

// waitPs is one answer of `orca worktree ps` that lists the given worktrees.
func waitPs(rows ...string) standin.Answer {
	return standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"worktrees":[` + strings.Join(rows, ",") + `]}`)}
}

// waitDown is an `orca worktree ps` that Orca refuses.
func waitDown() standin.Answer {
	return standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaRefusal("runtime_unavailable", "the runtime is down"), Status: 1}
}

// waitScreen is an answer of `orca terminal read` for one terminal, with the given lines at the end of its
// screen.
func waitScreen(terminal string, tail []string) standin.Answer {
	return standin.Answer{When: []string{"terminal", "read", "--terminal", terminal}, Stdout: orcaOK(`{"terminal":{"tail":` + string(jscompat.Compact(tail)) + `}}`)}
}

// waitLoupe is an answer of loupe with the given members.
func waitLoupe(members string) string {
	return `{"loupe":1,"ok":true,` + members + "}\n"
}

// waitVersion is the answer of a loupe that meets the floor.
func waitVersion() standin.Answer {
	return standin.Answer{When: []string{"--version"}, Stdout: waitLoupe(`"loupeVersion":"0.26.1"`)}
}

// waitList is one answer of `loupe list` with the given runs.
func waitList(runs ...string) standin.Answer {
	return standin.Answer{When: []string{"list"}, Stdout: waitLoupe(`"runs":[` + strings.Join(runs, ",") + `]`)}
}

// waitRun is a draft round of acme/widget#<n> that was captured at the given time. The agents of the cases
// were launched at 11:59:00 on 2026-08-28.
func waitRun(n, round int, capturedAt string) string {
	return fmt.Sprintf(`{"ref":"acme/widget#%d@%d","state":"draft","round":%d,"capturedAt":"%s"}`, n, round, round, capturedAt)
}

// waitAfter is a time of capture after the launch, and so the time of a round that is the agent's own.
const waitAfter = "2026-08-28T12:00:05Z"

// waitShow is one answer of `loupe show` for a round: its head, its summary, and its notes as JSON.
func waitShow(ref, head, summary, notes string) standin.Answer {
	return standin.Answer{
		When:   []string{"show", "--run", ref},
		Stdout: waitLoupe(fmt.Sprintf(`"target":{"headSha":"%s"},"summary":"%s","notes":%s,"replies":[]`, head, summary, notes)),
	}
}

// waitBox is the end of the screen of an agent that stopped on a permission prompt.
var waitBox = []string{
	"⏺ I will read the diff now.",
	"",
	"╭──────────────────────────────────────────────╮",
	"│ Bash command                                 │",
	"│                                              │",
	"│   gh pr diff 795 --repo acme/widget          │",
	"│   Show the PR diff                           │",
	"│                                              │",
	"│ Do you want to proceed?                      │",
	"│ ❯ 1. Yes                                     │",
	"│   2. No, and tell Claude what to do          │",
	"╰──────────────────────────────────────────────╯",
}

// waitCase is one run of `wait` against stand-ins.
type waitCase struct {
	name string
	// plan is the plan's text, where PLAN stands for the plan's own path.
	plan string
	// args follow `wait <plan> --wave 1`.
	args []string
	// orca and loupe are the answers of the two stand-ins. No answers of loupe means no loupe on PATH.
	orca  []standin.Answer
	loupe []standin.Answer
	// status, stdout and stderr are what the verb must give. PLAN in stderr stands for the plan's path.
	status int
	stdout string
	stderr string
	// polls is how many times the wave was read, and reads holds the other calls to Orca, in their order.
	polls int
	reads []string
	// loupeCalls holds the calls to loupe, in their order, without the --json at the end of each.
	loupeCalls []string
}

// run writes the plan, runs `wait` for wave 1, and checks what the verb printed and what it called.
func (c waitCase) run(t *testing.T) {
	t.Helper()
	b := newBox(t)
	if len(c.orca) > 0 {
		b.Stand.Add("orca", c.orca...)
	}
	if len(c.loupe) > 0 {
		b.Stand.Add("loupe", c.loupe...)
	}
	planPath := waitWrite(t, b, c.plan)
	status := b.run(append([]string{"wait", planPath, "--wave", "1"}, c.args...)...)

	if status != c.status {
		t.Errorf("status = %d, want %d", status, c.status)
	}
	if got := b.Out.String(); got != c.stdout {
		t.Errorf("stdout:\n%s\nwant:\n%s", got, c.stdout)
	}
	if got, want := b.Err.String(), strings.ReplaceAll(c.stderr, "PLAN", planPath); got != want {
		t.Errorf("stderr:\n%s\nwant:\n%s", got, want)
	}

	polls, reads := 0, []string{}
	for _, call := range b.Stand.Calls("orca") {
		if line := strings.Join(call, " "); line == waitPsCall {
			polls++
		} else {
			reads = append(reads, line)
		}
	}
	if polls != c.polls {
		t.Errorf("the wave was read %d times, want %d", polls, c.polls)
	}
	if got, want := strings.Join(reads, "\n"), strings.Join(c.reads, "\n"); got != want {
		t.Errorf("other calls to orca:\n%s\nwant:\n%s", got, want)
	}
	asked := []string{}
	for _, call := range b.Stand.Calls("loupe") {
		asked = append(asked, strings.TrimSuffix(strings.Join(call, " "), " --json"))
	}
	if got, want := strings.Join(asked, "\n"), strings.Join(c.loupeCalls, "\n"); got != want {
		t.Errorf("calls to loupe:\n%s\nwant:\n%s", got, want)
	}
	// A wave rests 15 seconds between two polls, and not after its last one.
	if want := max(polls-1, 0); len(b.Slept) != want {
		t.Errorf("rested %d times, want %d", len(b.Slept), want)
	}
	for _, d := range b.Slept {
		if d != 15*time.Second {
			t.Errorf("a rest of %s, want 15s", d)
		}
	}
}

// waitWrite writes a plan into the machine's plan folder, with its own path in the place of PLAN, and returns
// the path.
func waitWrite(t *testing.T, b *box, plan string) string {
	t.Helper()
	planPath := filepath.Join(b.Env.PlanDir, "review-batch-plan-b7938c.json")
	writeFile(t, planPath, strings.ReplaceAll(plan, "PLAN", planPath))
	return planPath
}

func TestWaitPrintsOneLineForEachPaneThatSettles(t *testing.T) {
	version := []string{"--version"}
	cases := []waitCase{
		{
			// The agent worked, stopped, and left a round that it captured after its launch, with a summary
			// and no note that is owed an answer.
			name:   "an agent that stopped with a finished loupe run is done",
			plan:   waitPlan(795),
			orca:   []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, waitDone))},
			loupe:  []standin.Answer{waitVersion(), waitList(waitRun(795, 1, waitAfter), waitRun(796, 1, waitAfter)), waitShow("acme/widget#795@1", "x", "Two notes.", `[]`)},
			stdout: "acme/widget#795: done, loupe run acme/widget#795@1 (term_795)\n",
			polls:  2,
			// Only the rounds of this pull request are shown.
			loupeCalls: []string{"--version", "list", "show --run acme/widget#795@1"},
		},
		{
			name:   "without loupe a stopped pane is done, and loupe is not asked",
			plan:   waitNoLoupe(waitPlan(795)),
			orca:   []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, `"state":"idle"`))},
			stdout: "acme/widget#795: done (term_795)\n",
			polls:  2,
		},
		{
			// Each row is read by itself. A member of another type than Orca gives today, in the row of a
			// worktree that the wave does not watch, is that row's alone. Read as one list, it would empty
			// the list, and every pane of the wave would read as gone while its agent runs.
			name: "an odd row of another worktree does not hide the wave's panes",
			plan: waitNoLoupe(waitPlan(795)),
			orca: []standin.Answer{
				waitPs(`{"worktreeId":"wt_1","liveTerminalCount":1.5,"agents":[{"paneKey":"t:l","prompt":{"a":1}}]}`, waitRow(795, waitWorking)),
				waitPs(`{"worktreeId":"wt_1","liveTerminalCount":1.5}`, waitRow(795, `"state":"idle"`)),
			},
			stdout: "acme/widget#795: done (term_795)\n",
			polls:  2,
		},
		{
			// A pane whose own row cannot be read is a pane that is not there: one miss for each poll.
			name:   "a pane whose own row cannot be read is gone at the third miss",
			plan:   waitNoLoupe(waitPlan(795)),
			orca:   []standin.Answer{waitPs(`{"worktreeId":"wt_795","liveTerminalCount":"one","agents":[]}`)},
			stdout: "acme/widget#795: pane term_795 is gone\n",
			status: 1,
			polls:  3,
		},
		{
			// A turn that ended on a background watch. The first poll finds a round with no summary, so the
			// pane stays pending, and the second finds the summary.
			name: "a monitoring pane is done once its loupe run is finished",
			plan: waitPlan(795),
			orca: []standin.Answer{waitPs(waitRow(795, waitMonitoring))},
			loupe: []standin.Answer{
				waitVersion(), waitList(waitRun(795, 1, waitAfter)),
				waitShow("acme/widget#795@1", "x", "", `[]`), waitShow("acme/widget#795@1", "x", "Handed off.", `[]`),
			},
			stdout:     "acme/widget#795: done, loupe run acme/widget#795@1, handed off and waiting on your notes (term_795)\n",
			polls:      2,
			loupeCalls: []string{"--version", "list", "show --run acme/widget#795@1", "list", "show --run acme/widget#795@1"},
		},
		{
			// Orca's `waiting` is a turn that is parked on a person, as `blocked` is.
			name:   "a blocked pane is reported with what it asks",
			plan:   waitPlan(795),
			orca:   []standin.Answer{waitPs(waitRow(795, `"state":"waiting"`)), waitScreen("term_795", waitBox)},
			loupe:  []standin.Answer{waitVersion()},
			status: 1,
			stdout: "acme/widget#795: blocked — needs a human in term_795\n" +
				"    asking: Bash command · gh pr diff 795 --repo acme/widget · Show the PR diff\n",
			polls:      1,
			reads:      []string{"terminal read --terminal term_795 --json"},
			loupeCalls: version,
		},
		{
			// The first screen cannot be read, the second is empty, and the third holds its prompt above its
			// last twenty lines, which are all that is read.
			name: "a blocked pane whose screen says nothing keeps the plain line",
			plan: waitPlan(795, 796, 797),
			orca: []standin.Answer{
				waitPs(waitRow(795, `"state":"blocked"`), waitRow(796, `"state":"blocked"`), waitRow(797, `"state":"blocked"`)),
				{When: []string{"terminal", "read", "--terminal", "term_795"}, Stdout: orcaRefusal("terminal_not_found", "no such terminal"), Status: 1},
				waitScreen("term_796", []string{}),
				waitScreen("term_797", append(append([]string{}, waitBox[2:]...), waitFiller(20)...)),
			},
			loupe:  []standin.Answer{waitVersion()},
			status: 1,
			stdout: "acme/widget#795: blocked — needs a human in term_795\n" +
				"acme/widget#796: blocked — needs a human in term_796\n" +
				"acme/widget#797: blocked — needs a human in term_797\n",
			polls:      1,
			reads:      []string{"terminal read --terminal term_795 --json", "terminal read --terminal term_796 --json", "terminal read --terminal term_797 --json"},
			loupeCalls: version,
		},
		{
			// Orca reports an Esc or a crash as `done` with a flag.
			name:       "an interrupted agent fails the wave",
			plan:       waitPlan(795),
			orca:       []standin.Answer{waitPs(waitRow(795, `"state":"done","interrupted":true`))},
			loupe:      []standin.Answer{waitVersion()},
			status:     1,
			stdout:     "acme/widget#795: interrupted — the agent stopped before its review finished (term_795)\n",
			polls:      1,
			loupeCalls: version,
		},
		{
			// One pane has no agent's row and the other an agent that rests. Neither ever worked, so both
			// stay pending through the grace time of 20 seconds, and fail at the poll after it.
			name:   "a pane that never works inside the grace time never started",
			plan:   waitPlan(795, 796),
			args:   []string{"--start-grace", "20"},
			orca:   []standin.Answer{waitPs(waitRow(795, ""), waitRow(796, `"state":"idle"`))},
			loupe:  []standin.Answer{waitVersion()},
			status: 1,
			stdout: "acme/widget#795: never started (still 'unknown' after 30s in term_795)\n" +
				"acme/widget#796: never started (still 'idle' after 30s in term_796)\n",
			polls:      3,
			loupeCalls: version,
		},
		{
			name:       "an agent whose row is gone after it worked is lost at the third miss",
			plan:       waitPlan(795),
			orca:       []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, ""))},
			loupe:      []standin.Answer{waitVersion()},
			status:     1,
			stdout:     "acme/widget#795: lost — its agent vanished after working, so the review may not have finished (term_795)\n",
			polls:      4,
			loupeCalls: version,
		},
		{
			name:       "a pane whose worktree is gone is gone at the third miss",
			plan:       waitPlan(795),
			orca:       []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs()},
			loupe:      []standin.Answer{waitVersion()},
			status:     1,
			stdout:     "acme/widget#795: pane term_795 is gone\n",
			polls:      4,
			loupeCalls: version,
		},
		{
			// Orca refuses one poll and crashes in the next, and the pane is seen at work again. Then its
			// worktree is missing once and its row once, and it is seen done. No run of misses reaches three.
			name: "a missing answer from Orca is one miss and no failure",
			plan: waitPlan(795),
			orca: []standin.Answer{
				waitPs(waitRow(795, waitWorking)),
				waitDown(),
				{When: []string{"worktree", "ps"}, Stderr: "orca: socket hung up\n", Status: 1},
				waitPs(waitRow(795, waitWorking)),
				waitPs(), waitPs(waitRow(795, "")),
				waitPs(waitRow(795, waitDone)),
			},
			loupe:      []standin.Answer{waitVersion(), waitList(waitRun(795, 1, waitAfter)), waitShow("acme/widget#795@1", "x", "Done.", `[]`)},
			stdout:     "acme/widget#795: done, loupe run acme/widget#795@1 (term_795)\n",
			polls:      7,
			loupeCalls: []string{"--version", "list", "show --run acme/widget#795@1"},
		},
		{
			// The round has a summary and a note that nobody answered, so the review did not finish.
			name:       "an agent that stopped with an unfinished run fails the wave",
			plan:       waitPlan(795),
			orca:       []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, waitDone))},
			loupe:      []standin.Answer{waitVersion(), waitList(waitRun(795, 1, waitAfter)), waitShow("acme/widget#795@1", "x", "Draft.", `[{"id":"n1","status":"open"}]`)},
			status:     1,
			stdout:     "acme/widget#795: stopped with loupe run acme/widget#795@1 unfinished (term_795)\n",
			polls:      2,
			loupeCalls: []string{"--version", "list", "show --run acme/widget#795@1"},
		},
		{
			name:       "an agent that stopped with no run fails the wave",
			plan:       waitPlan(795),
			orca:       []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, waitDone))},
			loupe:      []standin.Answer{waitVersion(), waitList(waitRun(796, 1, waitAfter))},
			status:     1,
			stdout:     "acme/widget#795: stopped with no loupe run (term_795)\n",
			polls:      2,
			loupeCalls: []string{"--version", "list"},
		},
		{
			// One agent works for ever, and the other watches with no round to show. The deadline of 20
			// seconds has passed at the third poll, 30 seconds in.
			name:   "a wave that runs past its deadline is given up",
			plan:   waitPlan(795, 796),
			args:   []string{"--deadline", "20"},
			orca:   []standin.Answer{waitPs(waitRow(795, waitWorking), waitRow(796, waitMonitoring))},
			loupe:  []standin.Answer{waitVersion(), waitList()},
			status: 1,
			stdout: "acme/widget#795: still running after 30s — giving up on term_795\n" +
				"acme/widget#796: still running after 30s — giving up on term_796\n",
			polls:      3,
			loupeCalls: []string{"--version", "list", "list", "list"},
		},
		{
			// The plan was made in loupe mode, and no loupe is on PATH now. A stopped pane is then done, and a
			// monitoring pane stays pending until the deadline.
			name: "a loupe that left PATH after the plan settles on pane state alone",
			plan: waitPlan(795, 796),
			args: []string{"--deadline", "40"},
			orca: []standin.Answer{
				waitPs(waitRow(795, waitWorking), waitRow(796, waitMonitoring)),
				waitPs(waitRow(795, waitDone), waitRow(796, waitMonitoring)),
			},
			status: 1,
			stdout: "acme/widget#795: done (term_795)\n" +
				"acme/widget#796: still running after 45s — giving up on term_796\n",
			stderr: "review-batch: loupe is not on PATH, so wait settles on pane state alone; a monitoring pane stays pending until it stops or the deadline passes\n",
			polls:  4,
		},
		{
			// Three agents of wave 1, with three records that are not watched: one of wave 2, one whose ref
			// was trimmed from the plan, and one with no terminal.
			//
			// The first agent took up a draft at the plan's head again, which was captured before the launch.
			// The second answered a round at an older head in place, which the plan names. The third is
			// blocked, so the wave fails, and the other two are still waited for.
			name: "a wave of several settles each pane as it stops",
			plan: waitPlanOf(
				[]string{
					waitEntry(795),
					strings.Replace(waitEntry(796), `"answerRun":null`, `"answerRun":{"ref":"acme/widget#796@1"}`, 1),
					waitEntry(797),
					strings.Replace(waitEntry(798), `"wave":1`, `"wave":2`, 1),
				},
				[]string{
					waitLaunched(795), waitLaunched(796), waitLaunched(797),
					strings.Replace(waitLaunched(798), `"wave":1`, `"wave":2`, 1),
					waitLaunched(799),
					strings.Replace(waitLaunched(800), `"terminal_handle":"term_800"`, `"terminal_handle":""`, 1),
				}),
			orca: []standin.Answer{
				waitPs(waitRow(795, waitWorking), waitRow(796, waitWorking), waitRow(797, waitWorking)),
				waitPs(waitRow(795, waitDone), waitRow(796, waitWorking), waitRow(797, `"state":"waiting"`)),
				waitPs(waitRow(795, waitDone), waitRow(796, waitDone), waitRow(797, `"state":"waiting"`)),
			},
			loupe: []standin.Answer{
				waitVersion(),
				waitList(
					waitRun(795, 1, "2026-08-28T11:00:00Z"), waitRun(795, 2, "2026-08-28T11:30:00Z"),
					waitRun(796, 1, "2026-08-27T09:00:00Z"),
					strings.Replace(waitRun(796, 2, "2026-08-26T09:00:00Z"), `"state":"draft"`, `"state":"published"`, 1),
				),
				waitShow("acme/widget#795@1", "old", "Old.", `[]`),
				waitShow("acme/widget#795@2", "head795", "Resumed.", `[]`),
				waitShow("acme/widget#796@1", "older", "Answered in place.", `[]`),
				waitShow("acme/widget#796@2", "oldest", "", `[]`),
			},
			status: 1,
			stdout: "acme/widget#795: done, loupe run acme/widget#795@2 (term_795)\n" +
				"acme/widget#797: blocked — needs a human in term_797\n" +
				"acme/widget#796: done, loupe run acme/widget#796@1 (term_796)\n",
			polls: 3,
			reads: []string{"terminal read --terminal term_797 --json"},
			loupeCalls: []string{
				"--version",
				"list", "show --run acme/widget#795@1", "show --run acme/widget#795@2",
				"list", "show --run acme/widget#796@1", "show --run acme/widget#796@2",
			},
		},
		{
			// The later record of one terminal is the one that is watched, in the place of the first.
			name: "two records of one terminal are one pane",
			plan: waitNoLoupe(waitPlanOf(
				[]string{waitEntry(795), waitEntry(796), waitEntry(797)},
				[]string{waitLaunched(795), strings.Replace(waitLaunched(796), `"terminal_handle":"term_796"`, `"terminal_handle":"term_795"`, 1), waitLaunched(797)})),
			orca: []standin.Answer{
				waitPs(waitRow(795, waitWorking), waitRow(796, waitWorking), waitRow(797, waitWorking)),
				waitPs(waitRow(795, waitWorking), waitRow(796, waitDone), waitRow(797, waitDone)),
			},
			stdout: "acme/widget#796: done (term_795)\nacme/widget#797: done (term_797)\n",
			polls:  2,
		},
		{
			// A state that Orca's table does not hold is a rest, as it is in the script.
			name:   "an agent in a state that is not known has stopped",
			plan:   waitNoLoupe(waitPlan(795)),
			orca:   []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, `"state":"paused"`))},
			stdout: "acme/widget#795: done (term_795)\n",
			polls:  2,
		},
		{
			// The script took a status that is an empty text for a failure with no line, and printed the word
			// that JavaScript has for a value that is not there. The port keeps that.
			name:   "a state that is an empty text prints the script's word",
			plan:   waitNoLoupe(waitPlan(795)),
			orca:   []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, `"state":""`))},
			status: 1,
			stdout: "undefined\n",
			polls:  2,
		},
		{
			// The two limits are numbers of seconds that can be fractions, in any form that JavaScript reads.
			name:   "a deadline of half a second has passed at the second poll",
			plan:   waitNoLoupe(waitPlan(795)),
			args:   []string{"--deadline", "0.5", "--start-grace", "1e3"},
			orca:   []standin.Answer{waitPs(waitRow(795, ""))},
			status: 1,
			stdout: "acme/widget#795: still running after 15s — giving up on term_795\n",
			polls:  2,
		},
	}
	for _, c := range cases {
		t.Run(c.name, c.run)
	}
}

// waitFiller returns lines of a screen that hold no prompt.
func waitFiller(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	return lines
}

func TestWaitRefusesAPlanThatItCannotWatch(t *testing.T) {
	version := []string{"--version"}
	cases := []waitCase{
		{
			name:   "the plan of another batch",
			plan:   strings.Replace(waitPlan(795), `"plan_path":"PLAN"`, `"plan_path":"/tmp/review-batch-plan-000000.json"`, 1),
			status: 1,
			stderr: "review-batch: PLAN holds a plan whose own plan_path is /tmp/review-batch-plan-000000.json — one batch's wave MUST NOT be launched against another batch's plan\n",
		},
		{
			// The first record is of wave 2, and the second names a ref that this plan no longer holds, so
			// nothing is left to watch in wave 1. Loupe is asked for its version first, as in the script.
			name:       "a plan with no agent to watch in the wave",
			plan:       waitPlanOf([]string{waitEntry(795)}, []string{strings.Replace(waitLaunched(795), `"wave":1`, `"wave":2`, 1), waitLaunched(796)}),
			loupe:      []standin.Answer{waitVersion()},
			status:     1,
			stderr:     "review-batch: no launched agents recorded for wave 1 in PLAN — each launch-tab line must carry terminal_handle and wave\n",
			loupeCalls: version,
		},
		{
			// The first record is whole, so the refusal names the second.
			name: "a record with no pane key",
			plan: waitPlanOf([]string{waitEntry(795), waitEntry(796)},
				[]string{waitLaunched(795), strings.Replace(waitLaunched(796), `"pane_key":"tab796:leaf796"`, `"pane_key":""`, 1)}),
			loupe:      []standin.Answer{waitVersion()},
			status:     1,
			stderr:     "review-batch: launched agent term_796 in PLAN has no ref, launched_at, worktree_id or pane_key — record launch-tab's output line as printed\n",
			loupeCalls: version,
		},
		{
			// A record with no ref is kept among the targets, so that this refusal names it.
			name:       "a record with no ref",
			plan:       waitPlanOf([]string{waitEntry(795)}, []string{strings.Replace(waitLaunched(795), `"ref":"acme/widget#795"`, `"ref":""`, 1)}),
			loupe:      []standin.Answer{waitVersion()},
			status:     1,
			stderr:     "review-batch: launched agent term_795 in PLAN has no ref, launched_at, worktree_id or pane_key — record launch-tab's output line as printed\n",
			loupeCalls: version,
		},
		{
			name:       "a record with no worktree",
			plan:       waitPlanOf([]string{waitEntry(795)}, []string{strings.Replace(waitLaunched(795), `"worktree_id":"wt_795",`, ``, 1)}),
			loupe:      []standin.Answer{waitVersion()},
			status:     1,
			stderr:     "review-batch: launched agent term_795 in PLAN has no ref, launched_at, worktree_id or pane_key — record launch-tab's output line as printed\n",
			loupeCalls: version,
		},
		{
			name:       "a record with a time of launch that is no time",
			plan:       waitPlanOf([]string{waitEntry(795)}, []string{strings.Replace(waitLaunched(795), `"launched_at":"2026-08-28T11:59:00Z"`, `"launched_at":"yesterday"`, 1)}),
			loupe:      []standin.Answer{waitVersion()},
			status:     1,
			stderr:     "review-batch: launched agent term_795 in PLAN has no ref, launched_at, worktree_id or pane_key — record launch-tab's output line as printed\n",
			loupeCalls: version,
		},
		{
			// loupe stops the verb with its own line where a list cannot be read: a store that is half read
			// would call a review finished that is not.
			name:       "a loupe whose list fails in the middle of the wave",
			plan:       waitPlan(795),
			orca:       []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, waitDone))},
			loupe:      []standin.Answer{waitVersion(), {When: []string{"list"}, Stderr: "loupe: the store is locked\n", Status: 1}},
			status:     1,
			stderr:     "review-batch: loupe list failed: loupe: the store is locked\n",
			polls:      2,
			loupeCalls: []string{"--version", "list"},
		},
		{
			name: "a loupe that refuses to show a round",
			plan: waitPlan(795),
			orca: []standin.Answer{waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, waitDone))},
			loupe: []standin.Answer{
				waitVersion(), waitList(waitRun(795, 1, waitAfter)),
				{When: []string{"show"}, Stdout: `{"loupe":1,"ok":false,"error":{"message":"no such run","fix":"run loupe list"}}` + "\n", Status: 1},
			},
			status:     1,
			stderr:     "review-batch: loupe show --run acme/widget#795@1 refused: no such run — fix: run loupe list\n",
			polls:      2,
			loupeCalls: []string{"--version", "list", "show --run acme/widget#795@1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, c.run)
	}
}

func TestAnOrcaThatHangsStopsTheWait(t *testing.T) {
	// An Orca that hangs answers no later call either. So a poll that outlives the limit stops the wave,
	// where a poll that fails is one miss.
	b := newBox(t)
	b.Vars["REVIEW_BATCH_ORCA_TIMEOUT_S"] = "0.2"
	b.Stand.Add("orca", standin.Answer{Run: "/bin/sleep 3"})
	planPath := waitWrite(t, b, waitNoLoupe(waitPlan(795)))
	hangs := " did not answer within 0.2s — check `orca status`, restart Orca if it is wedged, or raise REVIEW_BATCH_ORCA_TIMEOUT_S"
	if status := b.run("wait", planPath, "--wave", "1"); status != 1 || b.Out.Len() != 0 || b.Err.String() != "review-batch: orca worktree ps --limit 10000"+hangs+"\n" {
		t.Errorf("status %d, stdout %q, stderr %q", status, b.Out, b.Err)
	}
	if len(b.Slept) != 0 {
		t.Errorf("the wave rested %d times after an Orca that hangs", len(b.Slept))
	}
	// The read of a blocked pane's screen stops the wave in the same way, before the pane's line is printed.
	pane := &waitPane{paneState: paneState{Ref: "acme/widget#795"}, terminal: "term_795"}
	line, failed, err := b.verbs().waitJudge(pane, &paneRead{AgentStatus: "blocked"}, nil, false, 0, 180000)
	if got, want := failureOf(t, err), "orca terminal read --terminal term_795"+hangs; got != want || line != "" || failed {
		t.Errorf("line %q, failed %v, failure %q, want %q", line, failed, got, want)
	}
}

func TestWaitNeedsAPlanAndAWave(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("loupe", waitVersion())
	planPath := waitWrite(t, b, waitPlan(795))
	for _, args := range [][]string{{"wait", planPath}, {"wait", "--wave", "1"}, {"wait"}} {
		b.reset()
		if status := b.run(args...); status != 1 || b.Out.Len() != 0 || b.Err.String() != "review-batch: wait needs <plan.json> --wave N\n" {
			t.Errorf("%q: status %d, stdout %q, stderr %q", args, status, b.Out, b.Err)
		}
	}

	// A wave is a number as JavaScript reads one. A text that is no number names no wave, and the refusal
	// prints it as the script did.
	for wave, want := range map[string]string{
		"2":   "review-batch: no launched agents recorded for wave 2 in " + planPath + " — each launch-tab line must carry terminal_handle and wave\n",
		"two": "review-batch: no launched agents recorded for wave NaN in " + planPath + " — each launch-tab line must carry terminal_handle and wave\n",
		"1.5": "review-batch: no launched agents recorded for wave 1.5 in " + planPath + " — each launch-tab line must carry terminal_handle and wave\n",
	} {
		b.reset()
		if status := b.run("wait", planPath, "--wave", wave); status != 1 || b.Out.Len() != 0 || b.Err.String() != want {
			t.Errorf("--wave %s: status %d, stdout %q, stderr %q, want %q", wave, status, b.Out, b.Err, want)
		}
	}

	// A plan that is missing stops the verb with one line, where the script stopped with Node's trace.
	b.reset()
	missing := filepath.Join(b.Env.PlanDir, "review-batch-plan-000000.json")
	if status := b.run("wait", missing, "--wave", "1"); status != 1 || !strings.HasPrefix(b.Err.String(), "review-batch: cannot read the plan at "+missing+" — ") {
		t.Errorf("a missing plan: status %d, stderr %q", status, b.Err)
	}
	if calls := b.Stand.Calls("orca"); len(calls) != 0 {
		t.Errorf("orca was called %d times by a wait that was refused", len(calls))
	}
}

func TestWaitStopsOnALoupeThatIsTooOld(t *testing.T) {
	// A loupe that is there and too old is no loupe that left PATH: the verb stops in the probe.
	b := newBox(t)
	b.Stand.Add("loupe", standin.Answer{When: []string{"--version"}, Stdout: waitLoupe(`"loupeVersion":"0.20.0"`)})
	b.Stand.Add("orca", waitPs(waitRow(795, waitDone)))
	planPath := waitWrite(t, b, waitPlan(795))
	if status := b.run("wait", planPath, "--wave", "1"); status != 1 || !strings.HasPrefix(b.Err.String(), "review-batch: loupe 0.20.0 is older than 0.26.0 — ") {
		t.Errorf("status %d, stderr %q", status, b.Err)
	}
	if b.Out.Len() != 0 || len(b.Stand.Calls("orca")) != 0 {
		t.Errorf("stdout %q, and %d calls to orca", b.Out, len(b.Stand.Calls("orca")))
	}
}

func TestAWaveGivenAsATextWithSpacesIsThatWave(t *testing.T) {
	// The script read the wave with Number(), which drops the space around a number.
	b := newBox(t)
	b.Stand.Add("orca", waitPs(waitRow(795, waitWorking)), waitPs(waitRow(795, waitDone)))
	plan := strings.ReplaceAll(waitNoLoupe(waitPlan(795)), `"wave":1`, `"wave":2`)
	planPath := waitWrite(t, b, plan)
	if status := b.run("wait", planPath, "--wave", " 2 "); status != 0 || b.Out.String() != "acme/widget#795: done (term_795)\n" || b.Err.Len() != 0 {
		t.Errorf("status %d, stdout %q, stderr %q", status, b.Out, b.Err)
	}
}

func TestTheEvidenceOfLoupeIsReadForOnePullRequest(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("loupe",
		waitList(waitRun(795, 1, "2026-08-28T11:00:00Z"), waitRun(7950, 1, waitAfter), strings.Replace(waitRun(795, 2, waitAfter), "acme/widget", "Acme/Widget", 1)),
		waitShow("acme/widget#795@1", "head795", "At the head.", `[]`),
		waitShow("Acme/Widget#795@2", "head795", "", `[]`),
	)
	r := b.verbs()
	launchedAt := dateParse("2026-08-28T11:59:00Z")

	// The round that was captured after the launch decides alone, and it has no summary. Its ref differs in
	// case, and is still a round of this pull request. The round of #7950 is not.
	hit, err := r.loupeEvidenceFor("acme/widget#795", "head795", launchedAt, "")
	if err != nil || hit == nil || hit.Ref != "Acme/Widget#795@2" || hit.Done {
		t.Errorf("evidence = %+v, err %v", hit, err)
	}
	var asked []string
	for _, call := range b.Stand.Calls("loupe") {
		asked = append(asked, strings.Join(call, " "))
	}
	if got, want := strings.Join(asked, "\n"), "list --json\nshow --run acme/widget#795@1 --json\nshow --run Acme/Widget#795@2 --json"; got != want {
		t.Errorf("calls to loupe:\n%s\nwant:\n%s", got, want)
	}
	// A pull request with no round has no evidence.
	if hit, err = r.loupeEvidenceFor("acme/widget#1", "head1", launchedAt, ""); err != nil || hit != nil {
		t.Errorf("evidence = %+v, err %v", hit, err)
	}
}

func TestWhatABlockedPaneAsksIsReadFromTheEndOfItsScreen(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("orca",
		waitScreen("term_1", waitBox),
		waitScreen("term_2", append(waitFiller(30), "─────────", "Where should the fix land?", "❯ 1. In the batch code", "Enter to select · Esc to cancel")),
		standin.Answer{When: []string{"terminal", "read", "--terminal", "term_3"}, Stdout: orcaOK(`{"terminal":null}`)},
		standin.Answer{When: []string{"terminal", "read", "--terminal", "term_4"}, Stdout: orcaOK(`{"terminal":{"tail":"no list"}}`)},
		standin.Answer{When: []string{"terminal", "read", "--terminal", "term_5"}, Stdout: orcaOK(`null`)},
	)
	r := b.verbs()
	for terminal, want := range map[string]string{
		"term_1": "Bash command · gh pr diff 795 --repo acme/widget · Show the PR diff",
		"term_2": "Where should the fix land?",
		"term_3": "",
		"term_4": "",
		"term_5": "",
	} {
		if got, err := r.paneAsk(terminal); err != nil || got != want {
			t.Errorf("%s: asks %q, err %v, want %q", terminal, got, err, want)
		}
	}
}

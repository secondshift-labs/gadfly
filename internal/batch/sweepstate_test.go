package batch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/lock"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The sweep's state file and its lock. The script has no test of either, so these are not a port of a node
// case.

// sweepBare makes a machine with nothing to tidy up: Orca tracks no repository and lists no worktree, loupe
// is not there, and the queue is empty. A sweep of it prints one line.
func sweepBare(t *testing.T) *box {
	t.Helper()
	b := newBox(t)
	b.Stand.Add("orca",
		standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"worktrees":[],"truncated":false}`)},
		standin.Answer{When: []string{"repo", "list"}, Stdout: orcaOK(`{"repos":[]}`)},
	)
	b.Env.Queue = func(context.Context) ([]byte, error) { return []byte(`{"reviews":[]}`), nil }
	return b
}

// sweepNothing is what a sweep prints when no pull request waits and nothing was tidied up.
const sweepNothing = "Nothing is waiting on your review.\n"

// sweepStatePath and sweepLockPath are the two files of a box's state folder.
func sweepStatePath(b *box) string { return filepath.Join(b.stateDir(), stateName) }
func sweepLockPath(b *box) string  { return filepath.Join(b.stateDir(), lock.Name) }

// sweepDeadPid is the id of no process: it is past the largest id that a system gives one.
const sweepDeadPid = 2147483632

// sweepLockOf writes a lock that a process took at a time, as the script and the binary write one.
func sweepLockOf(t *testing.T, b *box, pid int, startedAt string) {
	t.Helper()
	writeFile(t, sweepLockPath(b), `{"pid":`+strconv.Itoa(pid)+`,"started_at":"`+startedAt+`"}`+"\n")
}

func TestAFirstSweepWritesTheScriptsFourKeysAndThenItsOwnFour(t *testing.T) {
	b := sweepBare(t)
	if status := b.run("sweep"); status != 0 || b.Out.String() != sweepNothing {
		t.Fatalf("status %d, stdout %q, stderr %q", status, b.Out, b.Err)
	}
	// The script's file, as JSON.stringify(state, null, 2) writes it, ends at updated_at.
	want := `{
  "queue": [],
  "nudges": {},
  "held": {},
  "updated_at": "2026-08-28T12:00:00.000Z",
  "kept": [],
  "said": {
    "day": null,
    "lines": []
  },
  "queue_at": "2026-08-28T12:00:00.000Z",
  "waiting": 0
}
`
	if got := readFile(t, sweepStatePath(b)); got != want {
		t.Errorf("the state file is\n%s\nwant\n%s", got, want)
	}
	if exists(sweepStatePath(b) + ".tmp") {
		t.Error("the temporary file of the state was left behind")
	}
}

func TestAStateFileThatTheScriptWroteStillReads(t *testing.T) {
	// The script's file has four keys. The queue of before gives the section of what left the queue, and the
	// books of the terminals that no plan names any more are emptied, as in the script.
	b := sweepBare(t)
	writeFile(t, sweepStatePath(b), `{
  "queue": [
    {
      "ref": "acme/widget#3",
      "title": "Retire the old importer"
    },
    {
      "ref": "acme/gizmo#4",
      "title": null
    }
  ],
  "nudges": {
    "term-2@0202": {
      "ref": "acme/widget#2",
      "sent_at": "2026-08-27T09:00:00.000Z",
      "why": "stopped on an API error (⎿ API Error: 500)",
      "text": "/gadfly:gadfly-review-pr 2"
    }
  },
  "held": {},
  "updated_at": "2026-08-28T11:00:00.000Z"
}
`)
	if status := b.run("sweep"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, b.Err)
	}
	want := "Nothing is waiting on your review.\n\n## Left the queue since the last sweep (2)\n\n- widget#3 — Retire the old importer\n- gizmo#4\n"
	if got := b.Out.String(); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	state, err := b.verbs().readSweepState()
	if err != nil {
		t.Fatal(err)
	}
	if !state.hasQueue || len(state.queue) != 0 || len(state.nudges) != 0 || len(state.held) != 0 {
		t.Errorf("the state after the sweep = %+v, want an empty queue and empty books", state)
	}
}

func TestTheStateKeepsTheOrderOfItsKeysAndWhatAnEntryHolds(t *testing.T) {
	// A book is written as it was read: each key in its place, and each entry with every member that it
	// has, also one that no sweep writes.
	b := newBox(t)
	r := b.verbs()
	writeFile(t, sweepStatePath(b), `{"held":{"b@2":{"ref":"acme/widget#2","reset_at":"2026-08-28T15:00:00.000Z"},"a@1":{"reset_at":"2026-08-28T16:00:00.000Z","ref":"acme/widget#1","note":7}},"queue":null,"extra":true}`)
	state, err := r.readSweepState()
	if err != nil {
		t.Fatal(err)
	}
	if state.hasQueue {
		t.Error("a queue that is null reads as a queue")
	}
	if err := r.writeSweepState(state); err != nil {
		t.Fatal(err)
	}
	want := `{
  "queue": null,
  "nudges": {},
  "held": {
    "b@2": {
      "ref": "acme/widget#2",
      "reset_at": "2026-08-28T15:00:00.000Z"
    },
    "a@1": {
      "reset_at": "2026-08-28T16:00:00.000Z",
      "ref": "acme/widget#1",
      "note": 7
    }
  },
  "updated_at": "2026-08-28T12:00:00.000Z",
  "kept": [],
  "said": {
    "day": null,
    "lines": []
  },
  "queue_at": null,
  "waiting": null
}
`
	if got := readFile(t, sweepStatePath(b)); got != want {
		t.Errorf("the state file is\n%s\nwant\n%s", got, want)
	}
}

func TestOnlyAMissingStateFileIsAFirstSweep(t *testing.T) {
	const advice = " — delete it to start over; the next sweep then lists nothing as left the queue and may nudge a stalled agent a second time"
	for name, c := range map[string]struct {
		text string
		// want is the failure's line, with PATH for the state file's path. wantStart is its start, for a
		// line that ends with the runtime's own words.
		want, wantStart string
	}{
		"no JSON":             {text: "{not json", wantStart: "the sweep state at PATH is not valid JSON ("},
		"cut short":           {text: `{"queue": [`, wantStart: "the sweep state at PATH is not valid JSON ("},
		"empty":               {text: "", wantStart: "the sweep state at PATH is not valid JSON ("},
		"null":                {text: "null", want: "the sweep state at PATH is not valid JSON (the file holds null)" + advice},
		"nudges that is list": {text: `{"nudges": []}`, want: "the sweep state at PATH holds a `nudges` that is no object" + advice},
		"held that is text":   {text: `{"held": "x"}`, want: "the sweep state at PATH holds a `held` that is no object" + advice},
	} {
		t.Run(name, func(t *testing.T) {
			b := sweepBare(t)
			writeFile(t, sweepStatePath(b), c.text)
			status := b.run("sweep")
			got := b.Err.String()
			want := "review-batch: " + strings.ReplaceAll(c.want+c.wantStart, "PATH", sweepStatePath(b))
			if status != 1 || b.Out.Len() != 0 {
				t.Errorf("status %d, stdout %q", status, b.Out)
			}
			if c.want != "" && got != want+"\n" {
				t.Errorf("stderr = %q, want %q", got, want)
			}
			if c.wantStart != "" && (!strings.HasPrefix(got, want) || !strings.HasSuffix(got, ")"+advice+"\n")) {
				t.Errorf("stderr = %q, want it to start with %q and to end with the advice", got, want)
			}
			// The state is read before anything is asked of Orca, and the file is left as it was.
			if calls := b.Stand.Calls("orca"); len(calls) != 0 {
				t.Errorf("orca was called: %q", calls)
			}
			if readFile(t, sweepStatePath(b)) != c.text {
				t.Error("the state file was changed")
			}
			if exists(sweepLockPath(b)) {
				t.Error("the lock was left behind")
			}
		})
	}
}

func TestAStateFileThatCannotBeReadStopsTheSweep(t *testing.T) {
	b := sweepBare(t)
	if err := os.MkdirAll(sweepStatePath(b), 0o755); err != nil {
		t.Fatal(err)
	}
	status := b.run("sweep")
	if want := "review-batch: cannot read the sweep state at " + sweepStatePath(b) + " — "; status != 1 || !strings.HasPrefix(b.Err.String(), want) {
		t.Errorf("status %d, stderr %q, want it to start with %q", status, b.Err, want)
	}
}

func TestAStateThatHoldsNoMembersReadsAsEmpty(t *testing.T) {
	// The script read each member of a text, a number or a list as missing, which is an empty state.
	for _, text := range []string{`[]`, `"text"`, `7`, `true`, `{}`, `{"queue": "x", "nudges": null, "kept": 7, "said": []}`} {
		b := sweepBare(t)
		writeFile(t, sweepStatePath(b), text)
		if status := b.run("sweep"); status != 0 || b.Out.String() != sweepNothing {
			t.Errorf("%s: status %d, stdout %q, stderr %q", text, status, b.Out, b.Err)
		}
	}
}

func TestAQueueEntryWithNoRefStopsTheSweepAfterTheHousekeeping(t *testing.T) {
	// The script met such an entry when it compared the two queues, which is after the housekeeping and
	// after the state was saved. It stopped with Node's trace there. The Go sweep stops there with one line.
	b := sweepBare(t)
	writeFile(t, sweepStatePath(b), `{"queue": [{"title": "has no ref"}]}`)
	status := b.run("sweep")
	want := "review-batch: the sweep state at " + sweepStatePath(b) + " holds a queue entry with no ref — delete it to start over; the next sweep then lists nothing as left the queue and may nudge a stalled agent a second time\n"
	if status != 1 || b.Out.Len() != 0 || b.Err.String() != want {
		t.Errorf("status %d, stdout %q, stderr %q", status, b.Out, b.Err)
	}
	if got := readFile(t, sweepStatePath(b)); !strings.Contains(got, `"updated_at": "2026-08-28T12:00:00.000Z"`) {
		t.Errorf("the state was not saved before the sweep stopped:\n%s", got)
	}
}

func TestADryRunWritesNoState(t *testing.T) {
	b := sweepBare(t)
	if status := b.run("sweep", "--dry-run"); status != 0 || b.Out.String() != sweepNothing {
		t.Fatalf("status %d, stdout %q, stderr %q", status, b.Out, b.Err)
	}
	if exists(sweepStatePath(b)) {
		t.Errorf("a dry run wrote the state file:\n%s", readFile(t, sweepStatePath(b)))
	}
}

func TestTheKeptReviewsAndTheLinesOfTheDayAreReadBack(t *testing.T) {
	b := newBox(t)
	r := b.verbs()
	state := &sweepState{nudges: jscompat.Object{}, held: jscompat.Object{}}
	today, yesterday := sweepDay(b.Now), sweepDay(b.Now.Add(-24*time.Hour))
	state.kept = []sweepKept{
		{Ref: "acme/widget#15", Worktree: "/ws/review-wi-15", Reason: "uncommitted changes", Day: today},
		{Ref: "acme/widget#27", Worktree: "/ws/review-wi-27", Reason: "locked", Day: yesterday},
	}
	state.queueAt, state.waiting, state.hasWaiting = "2026-08-28T11:59:40.000Z", 3, true
	state.listen(true, today)
	state.note("review-batch: the queue failed: the login has expired")
	state.note("review-batch: the queue failed: the login has expired")
	if err := r.writeSweepState(state); err != nil {
		t.Fatal(err)
	}
	want := `{
  "queue": null,
  "nudges": {},
  "held": {},
  "updated_at": "2026-08-28T12:00:00.000Z",
  "kept": [
    {
      "ref": "acme/widget#15",
      "worktree": "/ws/review-wi-15",
      "reason": "uncommitted changes",
      "day": "` + today + `"
    },
    {
      "ref": "acme/widget#27",
      "worktree": "/ws/review-wi-27",
      "reason": "locked",
      "day": "` + yesterday + `"
    }
  ],
  "said": {
    "day": "` + today + `",
    "lines": [
      "review-batch: the queue failed: the login has expired"
    ]
  },
  "queue_at": "2026-08-28T11:59:40.000Z",
  "waiting": 3
}
`
	if got := readFile(t, sweepStatePath(b)); got != want {
		t.Fatalf("the state file is\n%s\nwant\n%s", got, want)
	}

	read, err := r.readSweepState()
	if err != nil {
		t.Fatal(err)
	}
	// The hourly check does not count a review that was kept today for a reason that only a person can
	// clear. One that was kept on an earlier day counts again.
	if got := read.keptToday(b.Now); len(got) != 1 || got[0] != state.kept[0] {
		t.Errorf("kept today = %+v, want pull request 15 alone", got)
	}
	if got := read.keptToday(b.Now.Add(-24 * time.Hour)); len(got) != 1 || got[0].Ref != "acme/widget#27" {
		t.Errorf("kept on the day before = %+v, want pull request 27 alone", got)
	}
	// When the last sweep read its queue, and how many reviews it left that it could have started.
	if read.queueAt != "2026-08-28T11:59:40.000Z" || read.waiting != 3 || !read.hasWaiting {
		t.Errorf("queue_at %q, waiting %d (there: %v)", read.queueAt, read.waiting, read.hasWaiting)
	}
	// A count that is no whole number from zero up is no count, which the check reads as "not known".
	for _, bad := range []string{`"waiting": -1`, `"waiting": 1.5`, `"waiting": "3"`, `"waiting": null`} {
		writeFile(t, sweepStatePath(b), `{"queue": [], `+bad+`}`)
		if odd, err := r.readSweepState(); err != nil || odd.hasWaiting {
			t.Errorf("%s was read as a count: %+v, %v", bad, odd, err)
		}
	}
	// A sweep with --quiet-repeats leaves out a line of today, and one with no such flag does not.
	read.listen(true, today)
	if !read.repeated("review-batch: the queue failed: the login has expired") || read.repeated("review-batch: another line") {
		t.Error("a quiet sweep does not know the line that was said today, or knows one that was not")
	}
	read.listen(false, today)
	if read.repeated("review-batch: the queue failed: the login has expired") {
		t.Error("a sweep with no --quiet-repeats leaves a line out")
	}
	// On the next day, the lines of the day before are dropped.
	read.listen(true, sweepDay(b.Now.Add(24*time.Hour)))
	if read.repeated("review-batch: the queue failed: the login has expired") || len(read.saidLines) != 0 {
		t.Errorf("the lines of the day before are still there: %q", read.saidLines)
	}
}

func TestASweepWithNoQuietRepeatsCarriesTheLinesOfTheDayOver(t *testing.T) {
	// A sweep that a person runs by hand neither reads nor changes what the hourly sweep said.
	b := sweepBare(t)
	said := `"said": {
    "day": "2026-08-01",
    "lines": [
      "review-batch: the queue failed: the login has expired"
    ]
  }`
	writeFile(t, sweepStatePath(b), "{\n  \"queue\": [],\n  "+said+"\n}\n")
	if status := b.run("sweep"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, b.Err)
	}
	if got := readFile(t, sweepStatePath(b)); !strings.Contains(got, said) {
		t.Errorf("the lines of the day were not carried over:\n%s", got)
	}
}

func TestTheSweepHoldsTheLockWithTheScriptsTextWhileItRuns(t *testing.T) {
	for _, flags := range [][]string{nil, {"--dry-run"}} {
		b := sweepBare(t)
		var held string
		b.Env.Queue = func(context.Context) ([]byte, error) {
			held = readFile(t, sweepLockPath(b))
			return []byte(`{"reviews":[]}`), nil
		}
		if status := b.run(append([]string{"sweep"}, flags...)...); status != 0 {
			t.Fatalf("%q: status %d, stderr %q", flags, status, b.Err)
		}
		if want := `{"pid":` + strconv.Itoa(os.Getpid()) + `,"started_at":"2026-08-28T12:00:00.000Z"}` + "\n"; held != want {
			t.Errorf("%q: the lock held %q during the sweep, want %q", flags, held, want)
		}
		if exists(sweepLockPath(b)) {
			t.Errorf("%q: the lock was left behind", flags)
		}
	}
}

func TestOneSweepRunsAtATime(t *testing.T) {
	// The lock of a process that still runs, which this test's own process does.
	b := sweepBare(t)
	sweepLockOf(t, b, os.Getpid(), "2026-08-28T11:59:00.000Z")
	before := readFile(t, sweepLockPath(b))
	b.Env.Queue = func(context.Context) ([]byte, error) {
		t.Error("the queue was read by a sweep that has no lock")
		return nil, errors.New("no lock")
	}
	status := b.run("sweep")
	want := "review-batch: another sweep (pid " + strconv.Itoa(os.Getpid()) + ", started 2026-08-28T11:59:00.000Z) holds " + sweepLockPath(b) + " — let it finish before sweeping again\n"
	if status != 1 || b.Out.Len() != 0 || b.Err.String() != want {
		t.Errorf("status %d, stdout %q, stderr %q, want %q", status, b.Out, b.Err, want)
	}
	if readFile(t, sweepLockPath(b)) != before {
		t.Error("the other sweep's lock was changed")
	}
}

func TestALockWhoseHolderIsGoneIsTakenOverOutLoud(t *testing.T) {
	// A dry run takes the lock too, so it takes a stale one over as well.
	for _, flags := range [][]string{nil, {"--dry-run"}} {
		b := sweepBare(t)
		sweepLockOf(t, b, sweepDeadPid, "2026-08-27T08:00:00.000Z")
		status := b.run(append([]string{"sweep"}, flags...)...)
		want := "review-batch: taking over the sweep lock at " + sweepLockPath(b) + " from pid " + strconv.Itoa(sweepDeadPid) + " (started 2026-08-27T08:00:00.000Z), which is no longer running\n"
		if status != 0 || b.Out.String() != sweepNothing || b.Err.String() != want {
			t.Errorf("%q: status %d, stdout %q, stderr %q, want %q", flags, status, b.Out, b.Err, want)
		}
		if exists(sweepLockPath(b)) || exists(sweepLockPath(b)+".takeover") {
			t.Errorf("%q: the lock or its takeover folder was left behind", flags)
		}
	}
}

func TestEachRefusalOfTheLockHasTheScriptsWords(t *testing.T) {
	t.Run("a lock that cannot be read", func(t *testing.T) {
		b := sweepBare(t)
		writeFile(t, sweepLockPath(b), "not json\n")
		status := b.run("sweep")
		start, end := "review-batch: the sweep lock at "+sweepLockPath(b)+" is unreadable (", ") — if no sweep is running, delete it\n"
		if got := b.Err.String(); status != 1 || !strings.HasPrefix(got, start) || !strings.HasSuffix(got, end) {
			t.Errorf("status %d, stderr %q, want %q…%q", status, got, start, end)
		}
		if readFile(t, sweepLockPath(b)) != "not json\n" {
			t.Error("the lock that could not be read was changed")
		}
	})
	t.Run("another sweep is taking a stale lock over", func(t *testing.T) {
		b := sweepBare(t)
		sweepLockOf(t, b, sweepDeadPid, "2026-08-27T08:00:00.000Z")
		if err := os.Mkdir(sweepLockPath(b)+".takeover", 0o755); err != nil {
			t.Fatal(err)
		}
		status := b.run("sweep")
		want := "review-batch: another sweep is taking over the stale lock at " + sweepLockPath(b) + " — if none is running, delete " + sweepLockPath(b) + ".takeover\n"
		if status != 1 || b.Err.String() != want {
			t.Errorf("status %d, stderr %q, want %q", status, b.Err, want)
		}
	})
	t.Run("another sweep took the lock while this one checked a stale one", func(t *testing.T) {
		// The lock's own test of a takeover: this process read a holder that is gone, and before it got to
		// the takeover another process cleared that lock and took a new one.
		path := filepath.Join(t.TempDir(), lock.Name)
		writeFile(t, path, `{"pid":100,"started_at":"2026-08-27T08:00:00.000Z"}`+"\n")
		_, err := lock.Take(path, lock.Options{Pid: 200, Alive: func(pid int) bool {
			if pid == 100 {
				writeFile(t, path, `{"pid":300,"started_at":"2026-08-28T11:59:59.000Z"}`+"\n")
			}
			return false
		}})
		want := "another sweep took " + path + " while this one checked a stale lock — let it finish before sweeping again"
		if got := failureOf(t, sweepLockRefusal(path, err)); got != want {
			t.Errorf("the refusal = %q, want %q", got, want)
		}
	})
	t.Run("another sweep took the lock while this one cleared a stale one", func(t *testing.T) {
		// No test can put a second process between the lock's two tries, so this is the lock's own error
		// for that case, as lock.Take makes it.
		path := filepath.Join(t.TempDir(), lock.Name)
		err := &lock.Busy{Path: path, Why: lock.TakenWhileCleared, Reason: "another process took " + path + " while this one cleared a stale lock"}
		want := "another sweep took " + path + " while this one cleared a stale lock — let it finish before sweeping again"
		if got := failureOf(t, sweepLockRefusal(path, err)); got != want {
			t.Errorf("the refusal = %q, want %q", got, want)
		}
	})
	t.Run("a lock that cannot be created", func(t *testing.T) {
		// The state folder's parent is a file, so the folder of the lock cannot be made.
		b := sweepBare(t)
		writeFile(t, filepath.Join(b.Vars["XDG_STATE_HOME"], "gadfly-review-batch"), "a file\n")
		status := b.run("sweep")
		if want := "review-batch: cannot create the sweep lock at " + sweepLockPath(b) + " — "; status != 1 || !strings.HasPrefix(b.Err.String(), want) {
			t.Errorf("status %d, stderr %q, want it to start with %q", status, b.Err, want)
		}
	})
}

func TestASweepThatStopsGivesItsLockBack(t *testing.T) {
	b := sweepBare(t)
	b.Env.Queue = func(context.Context) ([]byte, error) { return nil, errors.New("pr-queue: no organizations are set") }
	if status := b.run("sweep"); status != 1 {
		t.Fatalf("status %d, stderr %q", status, b.Err)
	}
	if exists(sweepLockPath(b)) {
		t.Error("the lock was left behind")
	}
}

func TestASweepReleasesOnlyItsOwnLock(t *testing.T) {
	// A lock that was taken over from under a sweep that hung is not that sweep's to remove. Here another
	// process takes the lock while the sweep reads its queue.
	b := sweepBare(t)
	other := `{"pid":` + strconv.Itoa(sweepDeadPid) + `,"started_at":"2026-08-28T12:00:01.000Z"}` + "\n"
	b.Env.Queue = func(context.Context) ([]byte, error) {
		writeFile(t, sweepLockPath(b), other)
		return []byte(`{"reviews":[]}`), nil
	}
	if status := b.run("sweep"); status != 0 || b.Err.Len() != 0 {
		t.Fatalf("status %d, stderr %q", status, b.Err)
	}
	if got := readFile(t, sweepLockPath(b)); got != other {
		t.Errorf("the other process's lock is %q, want it left as it was", got)
	}
}

func TestALockThatIsGoneWhenTheSweepEndsIsSaidOnStderr(t *testing.T) {
	b := sweepBare(t)
	b.Env.Queue = func(context.Context) ([]byte, error) {
		if err := os.Remove(sweepLockPath(b)); err != nil {
			t.Error(err)
		}
		return []byte(`{"reviews":[]}`), nil
	}
	status := b.run("sweep")
	want := "review-batch: could not release the sweep lock at " + sweepLockPath(b) + " — "
	if status != 0 || b.Out.String() != sweepNothing || !strings.HasPrefix(b.Err.String(), want) {
		t.Errorf("status %d, stdout %q, stderr %q, want it to start with %q", status, b.Out, b.Err, want)
	}
}

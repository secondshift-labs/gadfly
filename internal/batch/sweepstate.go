package batch

import (
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/lock"
)

// The state that a sweep keeps between runs, and the lock that lets one sweep run at a time. These are the
// script's readSweepState, writeSweepState, takeSweepLock and releaseSweepLock. The file has the script's
// four keys, queue, nudges, held and updated_at, and after them the four that the Go sweep adds: kept, said,
// queue_at and waiting.

// sweepState is the sweep's state file, as a sweep holds it while it runs.
type sweepState struct {
	// queue is the queue of the last sweep, as the file holds it: a list of objects with a ref and a title.
	// hasQueue is false for a file with no list there, and for no file. That is a first sweep, which has
	// nothing to compare its queue with.
	queue    []any
	hasQueue bool
	// nudges holds the nudges that were sent, and held the agents that are held for a session limit, each
	// under its nudgeKey. Both are kept as the file holds them, with every key in its place, so that the file
	// is written as the script writes it.
	nudges jscompat.Object
	held   jscompat.Object
	// kept holds the reviews that the last sweep kept for a reason that only a person can clear. It is the
	// first of the two keys that the script's file has not.
	kept []sweepKept
	// saidDay and saidLines are the second: the lasting lines that a sweep with --quiet-repeats printed, and
	// the day that it printed them on.
	saidDay   string
	saidLines []string
	// queueAt is when the last sweep read its queue, in ISO form, and waiting is how many reviews that sweep
	// could have started with no pick and did not. hasWaiting is false for a file with no such count. The
	// hourly check reads both for the setting sweep.checkChangedOnly: with a count of none, and nothing
	// updated on GitHub since that time, no review is due. They are the third and the fourth key that the
	// script's file has not.
	queueAt    string
	waiting    int
	hasWaiting bool

	// quiet says that this sweep runs with --quiet-repeats, and today is its day. unsaved says that the
	// sweep printed a lasting line that the file does not hold yet. None of the three is in the file.
	quiet   bool
	today   string
	unsaved bool
}

// sweepKept is one review that a sweep kept for a reason that only a person can clear. For the review of a
// merged or closed pull request that is uncommitted work, a lock, a process that works inside the tree, or
// a commit that no other ref holds. A reason that the next hour can clear is not one of them: a check that
// could not run, or the process of a tab that the same sweep closed. The hourly check does not look inside
// a worktree, so without this record it would count such a review as due every hour, and start a sweep that
// keeps it again.
//
// A review that the sweep does not launch again is recorded here too, with no worktree and with the head
// that its launch was at: one whose earlier launch's terminal is still open, and one that was launched as
// often as the sweep launches one head. The check reads those so that the report names each once on a day.
type sweepKept struct {
	// Ref is the pull request, owner/name#number, and Worktree is its review worktree, as git names it.
	Ref      string
	Worktree string
	// Head is the head of a review that the sweep does not launch again. A kept worktree has none.
	Head string
	// Reason is why the sweep kept it, as the report printed it.
	Reason string
	// Day is the day of the sweep that kept it, as sweepDay writes one.
	Day string
}

// sweepDay names the day of a time, in the machine's own zone: 2006-01-02. "Today" and "the same day" mean
// this day wherever the sweep's state says so, because a person who reads the report counts days that way.
func sweepDay(t time.Time) string { return t.Local().Format("2006-01-02") }

// sweepISO writes a time in milliseconds as JavaScript's toISOString does: in UTC, with milliseconds.
func sweepISO(ms float64) string {
	return time.UnixMilli(int64(ms)).UTC().Format("2006-01-02T15:04:05.000Z")
}

// sweepStateAdvice is the end of the message for a state file that cannot be used. It is the script's.
const sweepStateAdvice = "delete it to start over; the next sweep then lists nothing as left the queue and may nudge a stalled agent a second time"

// readSweepState reads the queue of the last sweep and the nudges that were sent. Only a missing file is a
// first sweep: a broken one that is read as empty would send every nudge again.
//
// The script stopped with Node's trace for a file that holds null. This stops with the line for a file that
// is no JSON. A file whose nudges or held is neither missing nor an object stops the sweep too: the script
// went on with whatever was there, and for a list it never recorded a nudge, and so sent one every hour.
func (r *run) readSweepState() (*sweepState, error) {
	path := r.statePath()
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &sweepState{nudges: jscompat.Object{}, held: jscompat.Object{}}, nil
	}
	if err != nil {
		return nil, fail("cannot read the sweep state at %s — %s", path, err.Error())
	}
	value, err := jscompat.Parse(text)
	if err == nil && value == nil {
		// The script read a member of null there, which JavaScript refuses.
		err = errors.New("the file holds null")
	}
	if err != nil {
		return nil, fail("the sweep state at %s is not valid JSON (%s) — %s", path, err.Error(), sweepStateAdvice)
	}
	// A text, a number or a list has no members, and the script read each member of one as missing.
	doc, _ := value.(jscompat.Object)
	state := &sweepState{}
	state.queue, state.hasQueue = member(doc, "queue").([]any)
	for _, book := range []struct {
		name string
		into *jscompat.Object
	}{{"nudges", &state.nudges}, {"held", &state.held}} {
		switch found := member(doc, book.name).(type) {
		case nil:
			*book.into = jscompat.Object{}
		case jscompat.Object:
			*book.into = found
		default:
			return nil, fail("the sweep state at %s holds a `%s` that is no object — %s", path, book.name, sweepStateAdvice)
		}
	}
	state.kept = sweepKeptOf(member(doc, "kept"))
	state.saidDay, state.saidLines = sweepSaidOf(member(doc, "said"))
	state.queueAt, _ = member(doc, "queue_at").(string)
	if waiting, isNumber := member(doc, "waiting").(float64); isNumber && waiting >= 0 && waiting == math.Trunc(waiting) && waiting <= math.MaxInt32 {
		state.waiting, state.hasWaiting = int(waiting), true
	}
	return state, nil
}

// sweepKeptOf reads the file's kept list. The list is advice for the hourly check, so an entry that cannot be
// read is left out, and a value that is no list reads as an empty one.
func sweepKeptOf(value any) []sweepKept {
	list, _ := value.([]any)
	var kept []sweepKept
	for _, item := range list {
		entry, isObject := item.(jscompat.Object)
		if !isObject {
			continue
		}
		k := sweepKept{}
		k.Ref, _ = member(entry, "ref").(string)
		k.Worktree, _ = member(entry, "worktree").(string)
		k.Reason, _ = member(entry, "reason").(string)
		k.Day, _ = member(entry, "day").(string)
		k.Head, _ = member(entry, "head").(string)
		if k.Ref != "" && k.Day != "" {
			kept = append(kept, k)
		}
	}
	return kept
}

// sweepSaidOf reads the file's said object: the day, and the lines of that day.
func sweepSaidOf(value any) (day string, lines []string) {
	said, _ := value.(jscompat.Object)
	day, _ = member(said, "day").(string)
	list, _ := member(said, "lines").([]any)
	for _, item := range list {
		if line, isText := item.(string); isText {
			lines = append(lines, line)
		}
	}
	if day == "" {
		return "", nil
	}
	return day, lines
}

// document is the state as the file holds it: the script's four keys in the script's order, and then the
// four that the script has not. The script reads its own three keys from such a file and passes over the
// rest.
func (s *sweepState) document(updatedAt any) jscompat.Object {
	var queue any
	if s.hasQueue {
		queue = s.queue
	}
	kept := []any{}
	for _, k := range s.kept {
		entry := jscompat.Object{
			{Key: "ref", Value: k.Ref},
			{Key: "worktree", Value: k.Worktree},
			{Key: "reason", Value: k.Reason},
			{Key: "day", Value: k.Day},
		}
		if k.Head != "" {
			entry = append(entry, jscompat.Member{Key: "head", Value: k.Head})
		}
		kept = append(kept, entry)
	}
	var queueAt, waiting any
	if s.queueAt != "" {
		queueAt = s.queueAt
	}
	if s.hasWaiting {
		waiting = s.waiting
	}
	return jscompat.Object{
		{Key: "queue", Value: queue},
		{Key: "nudges", Value: s.nudges},
		{Key: "held", Value: s.held},
		{Key: "updated_at", Value: updatedAt},
		{Key: "kept", Value: kept},
		{Key: "said", Value: s.saidDocument()},
		{Key: "queue_at", Value: queueAt},
		{Key: "waiting", Value: waiting},
	}
}

// saidDocument is the said object of the file. A state that never said a thing has no day, which is null.
func (s *sweepState) saidDocument() jscompat.Object {
	var day any
	if s.saidDay != "" {
		day = s.saidDay
	}
	return jscompat.Object{{Key: "day", Value: day}, {Key: "lines", Value: slices.Clone(s.saidLines)}}
}

// writeSweepState writes the state, with the present time as the time of the sweep. It goes through a
// temporary file and a rename, as the plan does: a crash in the middle of a write would leave a file that
// every later sweep refuses.
//
// The script let a failure here escape with Node's trace. This stops with one line.
func (r *run) writeSweepState(s *sweepState) error {
	if err := r.writeSweepDocument(s.document(sweepISO(r.e.nowMs()))); err != nil {
		return err
	}
	s.unsaved = false
	return nil
}

func (r *run) writeSweepDocument(doc jscompat.Object) error {
	path := r.statePath()
	err := os.MkdirAll(r.stateDir(), 0o755)
	if err == nil {
		tmp := path + ".tmp"
		if err = os.WriteFile(tmp, append(jscompat.Marshal(doc), '\n'), 0o644); err == nil {
			err = os.Rename(tmp, path)
		}
	}
	if err != nil {
		return fail("cannot write the sweep state at %s — %s", path, err.Error())
	}
	return nil
}

// setQueue records the queue of this sweep, which the next sweep compares its own with: the ref and the title
// of each entry, and nothing else.
func (s *sweepState) setQueue(reviews []queueReview) {
	s.queue, s.hasQueue = []any{}, true
	for _, entry := range queueSnapshot(reviews) {
		var title any
		if entry.Title != nil {
			title = *entry.Title
		}
		s.queue = append(s.queue, jscompat.Object{{Key: "ref", Value: entry.Ref}, {Key: "title", Value: title}})
	}
}

// lastQueue returns the queue of the last sweep as leftQueue reads it, or nil for a first sweep.
//
// The script read the ref of each entry as a text, and stopped with Node's trace on an entry that has none.
// This stops with one line, at the same place: after the housekeeping, and after the state was saved.
func (s *sweepState) lastQueue(path string) ([]queueEntry, error) {
	if !s.hasQueue {
		return nil, nil
	}
	entries := []queueEntry{}
	for _, item := range s.queue {
		entry, _ := item.(jscompat.Object)
		ref, isText := member(entry, "ref").(string)
		if !isText {
			return nil, fail("the sweep state at %s holds a queue entry with no ref — %s", path, sweepStateAdvice)
		}
		e := queueEntry{Ref: ref}
		if title, isText := member(entry, "title").(string); isText {
			e.Title = &title
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// keptToday returns the reviews that the last sweep kept on the day of a time, for a reason that only a
// person can clear. The hourly check does not count such a review as due again on that day.
func (s *sweepState) keptToday(now time.Time) []sweepKept {
	var today []sweepKept
	for _, k := range s.kept {
		if k.Day == sweepDay(now) {
			today = append(today, k)
		}
	}
	return today
}

// listen sets the state up for a sweep on a day. With --quiet-repeats the sweep leaves out each lasting line
// that it printed earlier on that day, and records each that it prints, so the lines of an earlier day are
// dropped here. A sweep with no such flag neither reads the lines nor adds to them: it carries them over as
// they are, so that a sweep which a person runs by hand does not use up what the hourly one has to say.
func (s *sweepState) listen(quiet bool, today string) {
	s.quiet, s.today = quiet, today
	if quiet && s.saidDay != today {
		s.saidDay, s.saidLines = today, nil
	}
}

// repeated reports whether a sweep with --quiet-repeats already printed a line today.
func (s *sweepState) repeated(line string) bool {
	return s.quiet && s.saidDay == s.today && slices.Contains(s.saidLines, line)
}

// note records a line that a sweep with --quiet-repeats printed. Without the flag it records nothing.
func (s *sweepState) note(line string) {
	if s.quiet && !slices.Contains(s.saidLines, line) {
		s.saidDay, s.saidLines, s.unsaved = s.today, append(s.saidLines, line), true
	}
}

// recordSaid writes what this sweep said into the state file, for a sweep that stops before it saves its
// state. It changes the said key and nothing else: the queue, the nudges and the time of the last sweep
// stay as the file has them, because a sweep that stopped saves none of them in the script either, and the
// time of a sweep that did no work would tell the hourly check that the queue was read at that time.
func (r *run) recordSaid(s *sweepState) error {
	doc := (&sweepState{nudges: jscompat.Object{}, held: jscompat.Object{}}).document(nil)
	text, err := os.ReadFile(r.statePath())
	switch {
	case err == nil:
		value, err := jscompat.Parse(text)
		if err != nil {
			return fail("the sweep state at %s is not valid JSON (%s)", r.statePath(), err.Error())
		}
		if found, isObject := value.(jscompat.Object); isObject {
			doc = found
		}
	case !errors.Is(err, fs.ErrNotExist):
		return fail("cannot read the sweep state at %s — %s", r.statePath(), err.Error())
	}
	if err := r.writeSweepDocument(withMember(doc, "said", s.saidDocument())); err != nil {
		return err
	}
	s.unsaved = false
	return nil
}

// takeSweepLock takes the sweep's lock. One sweep runs at a time: two that overlap slow each other down, and
// race on the same plan files. A lock whose holder is gone was left by a crash, so it is taken over, with a
// line on stderr. internal/lock is the lock, which `gadfly update` takes too.
func (r *run) takeSweepLock() (*lock.Lock, error) {
	path := r.lockPath()
	taken, err := lock.Take(path, lock.Options{Now: r.e.Now, Log: sweepLockLog{r.e.Stderr}})
	if err != nil {
		return nil, sweepLockRefusal(path, err)
	}
	return taken, nil
}

// sweepLockRefusal words a refusal of the lock as the script did.
//
// The script let a state folder that cannot be made escape with Node's trace. This says that the lock
// cannot be created, as it does for the lock's own file.
func sweepLockRefusal(path string, err error) error {
	var held *lock.Held
	if errors.As(err, &held) {
		return fail("another sweep (pid %d, started %s) holds %s — let it finish before sweeping again", held.Pid, held.StartedAt, path)
	}
	var busy *lock.Busy
	if errors.As(err, &busy) {
		switch busy.Why {
		case lock.TakingOver:
			return fail("another sweep is taking over the stale lock at %s — if none is running, delete %s", path, path+".takeover")
		case lock.TakenWhileChecked:
			return fail("another sweep took %s while this one checked a stale lock — let it finish before sweeping again", path)
		case lock.TakenWhileCleared:
			return fail("another sweep took %s while this one cleared a stale lock — let it finish before sweeping again", path)
		}
		// What is left is a lock whose file cannot be read.
		return fail("%s — if no sweep is running, delete it", strings.Replace(busy.Reason, "the lock at ", "the sweep lock at ", 1))
	}
	if strings.HasPrefix(err.Error(), "cannot take over the lock at ") {
		return fail("cannot take over the sweep lock at %s — %s", path, sweepCause(err))
	}
	return fail("cannot create the sweep lock at %s — %s", path, sweepCause(err))
}

// releaseSweepLock gives the lock back. Only this process's own lock is removed: one that was taken over
// from under a sweep that hung is not this sweep's to remove.
func (r *run) releaseSweepLock(taken *lock.Lock) {
	if err := taken.Release(); err != nil {
		r.warn("could not release the sweep lock at %s — %s", r.lockPath(), sweepCause(err))
	}
}

// sweepCause is the fault under an error of the lock, which is what the script's message quotes.
func sweepCause(err error) string {
	if under := errors.Unwrap(err); under != nil {
		return under.Error()
	}
	return err.Error()
}

// sweepLockLog gives the lock's one line, which says that a lock was taken over, the script's words.
type sweepLockLog struct{ to io.Writer }

func (l sweepLockLog) Write(line []byte) (int, error) {
	text := strings.Replace(string(line), "taking over the lock at ", "taking over the sweep lock at ", 1)
	if _, err := io.WriteString(l.to, "review-batch: "+text); err != nil {
		return 0, err
	}
	return len(line), nil
}

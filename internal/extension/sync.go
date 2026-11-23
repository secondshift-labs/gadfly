package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/lock"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The sync of an extension's flavor: the `flavor` call, and the record of what it gave. A review reads the
// record and starts no program, unless the settings ask it to.

// The three times that the setting extensions.syncOn can name, beside the times when gadfly always asks:
// `gadfly extension add`, `gadfly extension sync` and `gadfly update`.
const (
	OnPrecheck = "precheck"
	OnSweep    = "sweep"
	OnReview   = "review"
)

// Record is what gadfly keeps of an extension's last sync, in extensions/<name>.json in the state folder.
// The file's name holds the extension's.
type Record struct {
	Name string `json:"-"`
	// Folder is the flavor's folder, from the last call that answered. It has no text until one did.
	Folder string `json:"path"`
	// SyncedAt is the time of that call, and ExtensionVersion the extension's own version then.
	SyncedAt         string `json:"syncedAt"`
	ExtensionVersion string `json:"extensionVersion"`
	// TriedAt and LastError are the time and the reason of a later call that failed. Both have no text
	// once a call answers again.
	TriedAt   string `json:"triedAt,omitempty"`
	LastError string `json:"lastError,omitempty"`
	// TriedBy is the version of the gadfly that failed, where every caller of that version would have
	// failed alike. It has no text where the caller's own time ended the call.
	TriedBy string `json:"triedBy,omitempty"`
}

// recordFile is a record as its file holds it, with the version of the file's own form.
type recordFile struct {
	Version int `json:"version"`
	Record
}

// RecordPath is the file of an extension's record.
func RecordPath(env settings.Env, name string) string {
	return filepath.Join(settings.StateDir(env), "extensions", name+".json")
}

// ReadRecord reads an extension's record. found is false where no sync was ever tried. A record's path that
// is no full path is not read, as the registry's is not: it would start in the working folder, and a record
// names the folder that a review takes its flavor from.
func ReadRecord(env settings.Env, name string) (rec Record, found bool, err error) {
	path := RecordPath(env, name)
	if !filepath.IsAbs(path) {
		return Record{Name: name}, false, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{Name: name}, false, nil
	}
	if err != nil {
		return Record{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	again := "remove it, and run `gadfly extension sync`"
	var file recordFile
	switch err := json.Unmarshal(b, &file); {
	case err != nil:
		return Record{}, false, &Fault{Msg: "the record " + path + " is not one JSON object: " + err.Error(), Fix: again}
	case file.Version != fileVersion:
		return Record{}, false, &Fault{Msg: "the record " + path + " has the version " + strconv.Itoa(file.Version) + ", and this gadfly reads version " + strconv.Itoa(fileVersion), Fix: again}
	}
	file.Name = name
	return file.Record, true, nil
}

// Records returns the record of each extension that has one, by the files of the state folder, in the order
// of their names. It does not read the registry, so it answers also where the registry cannot be read. A
// record that cannot be read is left out.
func Records(env settings.Env) []Record {
	dir := filepath.Dir(RecordPath(env, "x"))
	if !filepath.IsAbs(dir) {
		return nil
	}
	listed, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Record
	for _, entry := range listed {
		name, isRecord := strings.CutSuffix(entry.Name(), ".json")
		if !isRecord || !namePattern.MatchString(name) {
			continue
		}
		if rec, found, err := ReadRecord(env, name); err == nil && found {
			out = append(out, rec)
		}
	}
	return out
}

func writeRecord(env settings.Env, rec Record) error {
	path := RecordPath(env, rec.Name)
	if !filepath.IsAbs(path) {
		return fmt.Errorf("write %s: the state folder is no full path", path)
	}
	b, err := json.MarshalIndent(recordFile{Version: fileVersion, Record: rec}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make the state folder: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+rec.Name+"-*.json")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, werr := tmp.Write(append(b, '\n'))
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write %s: %w", path, werr)
	}
	return nil
}

// stamp writes a time as a record holds it.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// ErrNoFlavor is the answer of a sync for an extension that provides no flavor. Nothing is recorded for it.
var ErrNoFlavor = errors.New("the extension provides no flavor")

// Sync asks an extension for its flavor and records the answer. A call that fails keeps the folder of the
// last good answer, and records when it was tried and why it failed: the error is a *Failed, and the record
// that comes back is still the one to use. An extension of an API version that this gadfly does not speak
// is recorded the same way, and its error is a *Fault. An extension that provides no flavor gives
// ErrNoFlavor.
//
// The record that comes back holds what the call gave also where the file could not be written, which
// Codex's sandbox refuses at a review: the error is then a *NotRecorded, and a review goes on with the
// record in hand. A caller whose own time is over is told so, and nothing is recorded: the extension was
// not asked.
//
// One sync of an extension runs at a time. A sync holds the extension's lock from before it reads the
// record until it has written it, so the answers of two calls are recorded in the order of the calls, and
// each call is told the folder that the call before it left on record. A sync that finds the lock held
// waits for it, and then asks the extension itself. A caller that is Shared takes what the other sync
// recorded meanwhile in place of a call of its own: an answer that its own Usable takes, or a failure that
// a gadfly of its own version got with its whole time, which comes back as a *Failed. A lock that is still
// held after the time that a sync may take gives a *Busy: nothing is asked or written, and the record that
// comes back holds the failure in hand.
func (c Caller) Sync(ctx context.Context, env settings.Env, e Entry, now time.Time) (Record, error) {
	before, _, err := ReadRecord(env, e.Name)
	if err != nil {
		return Record{}, err
	}
	if err := ctx.Err(); err != nil {
		return before, err
	}
	release, waited, err := c.alone(ctx, env, e.Name)
	if err != nil {
		// The wait took its time, and other commands can have recorded an answer meanwhile. The record
		// that goes back is the one of now: the extension may have removed the folder of the one before.
		rec := before
		if latest, _, readErr := ReadRecord(env, e.Name); readErr == nil {
			rec = latest
		}
		var busy *Busy
		if errors.As(err, &busy) {
			// The caller hears the failure and shows it. It is not written: this sync holds no lock.
			rec.TriedAt, rec.LastError, rec.TriedBy = stamp(now), busy.Error(), ""
		}
		return rec, err
	}
	defer release()
	rec, _, err := ReadRecord(env, e.Name)
	if err != nil {
		return Record{}, err
	}
	if c.Shared && waited {
		switch {
		case rec.SyncedAt != before.SyncedAt || rec.Folder != before.Folder:
			// Another sync recorded an answer while this one waited. It is this caller's too where its
			// own judge takes the folder: the other sync can be that of another gadfly release.
			if c.Usable == nil || c.Usable(e.Name, rec.Folder) == nil {
				return rec, nil
			}
		case rec.TriedAt != before.TriedAt && rec.LastError != "" && rec.TriedBy != "" && rec.TriedBy == c.Version:
			// The other sync failed a moment ago, and this one would fail alike: it is a gadfly of the
			// same version, and it had its whole time. A call of this one's own would wait for the same
			// failure once more. A failure of another version can be its judge's alone, and one that a
			// caller's short time cut off says nothing of a call with its whole limit.
			return rec, &Failed{Name: e.Name, Call: "flavor", Reason: rec.LastError}
		}
	}
	d, err := c.Describe(ctx, e)
	if err == nil && !d.Gives(ProvidesFlavor) {
		return rec, ErrNoFlavor
	}
	folder := ""
	if err == nil {
		folder, err = c.flavorCall(ctx, e, rec.Folder)
	}
	var failed *Failed
	var bad *Fault
	switch {
	case errors.As(err, &failed):
		rec.TriedAt, rec.LastError, rec.TriedBy = stamp(now), failed.Reason, c.Version
		if failed.Short {
			rec.TriedBy = ""
		}
	case errors.As(err, &bad):
		rec.TriedAt, rec.LastError, rec.TriedBy = stamp(now), bad.Msg, c.Version
	case err != nil:
		return rec, err
	}
	if err != nil {
		// The call took its time, and a sync that could take no lock can have recorded an answer
		// meanwhile. The failure goes onto the record as it is now, and never puts back the folder that
		// this call read at its start: the extension may have removed that folder once a later call named
		// another one.
		if latest, _, readErr := ReadRecord(env, e.Name); readErr == nil {
			latest.TriedAt, latest.LastError, latest.TriedBy = rec.TriedAt, rec.LastError, rec.TriedBy
			rec = latest
		}
		// A record that cannot be written here is passed over: the failure of the call is what the caller
		// has to hear, and the record that it gets holds it.
		_ = writeRecord(env, rec)
		return rec, err
	}
	rec = Record{Name: e.Name, Folder: folder, SyncedAt: stamp(now), ExtensionVersion: d.Version}
	if err := writeRecord(env, rec); err != nil {
		return rec, &NotRecorded{Name: e.Name, Err: err}
	}
	return rec, nil
}

// lockPath is the file that a sync of an extension holds while it asks and records: extensions/<name>.lock
// in the state folder, beside the record.
func lockPath(env settings.Env, name string) string {
	return strings.TrimSuffix(RecordPath(env, name), ".json") + ".lock"
}

// alone takes the lock of an extension's sync, and returns what releases it. It waits while another process
// holds the lock, for as long as that process's two calls may take and a little more, and waited says that
// it did.
//
// A lock that was left behind is taken over. That is one whose process is gone, and one that nobody touches:
// a sync that holds the lock touches its file every second, and a sync that waits takes a lock over once it
// has watched the file stay as it is for ten seconds. That counts because a command that was killed leaves
// its lock, and another program can get its process id. The ten seconds are the waiting sync's own, by a
// clock that stands still while the machine sleeps, so a holder that slept with it is not taken for gone.
//
// Where the lock cannot be made at all, it goes on without one. That is a state folder that cannot be
// written, as in Codex's sandbox at a review, and nothing is recorded there either.
func (c Caller) alone(ctx context.Context, env settings.Env, name string) (release func(), waited bool, err error) {
	none := func() {}
	path := lockPath(env, name)
	if !filepath.IsAbs(path) {
		return none, false, nil
	}
	grace := c.grace
	if grace == 0 {
		grace = 5 * time.Second
	}
	silence := c.silence
	if silence == 0 {
		silence = 10 * time.Second
	}
	deadline := time.Now().Add(c.Limits.Describe + c.Limits.Flavor + grace)
	running := c.alive
	if running == nil {
		running = lock.Running
	}
	// seen is the time of the lock's file at the last look, and since when this sync first saw it so.
	var seen, since time.Time
	holds := func(pid int) bool {
		if !running(pid) {
			return false
		}
		info, err := os.Stat(path)
		if err != nil {
			return true
		}
		if !info.ModTime().Equal(seen) {
			seen, since = info.ModTime(), time.Now()
			return true
		}
		return time.Since(since) < silence
	}
	for {
		held, err := lock.Take(path, lock.Options{Alive: holds})
		if err == nil {
			// While the lock is held, its file is touched, so that a sync which waits sees a holder at work.
			stop, stopped := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(stopped)
				beat := time.NewTicker(silence / 10)
				defer beat.Stop()
				for {
					select {
					case <-stop:
						return
					case now := <-beat.C:
						_ = os.Chtimes(path, now, now)
					}
				}
			}()
			return func() {
				close(stop)
				<-stopped
				_ = held.Release()
			}, waited, nil
		}
		// A live holder, and a lock that another process is writing or taking over at this moment.
		var live *lock.Held
		var busy *lock.Busy
		if !errors.As(err, &live) && !errors.As(err, &busy) {
			return none, waited, nil
		}
		if !time.Now().Before(deadline) {
			return nil, waited, &Busy{Name: name, Path: path, Err: err}
		}
		if !waited && c.Waiting != nil {
			c.Waiting(name)
		}
		waited = true
		select {
		case <-ctx.Done():
			return nil, waited, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Busy is a sync that did not start: other gadfly commands held the extension's lock for as long as this
// one could wait. The extension was not asked, and nothing is written. Path is the lock's file.
type Busy struct {
	Name string
	Path string
	Err  error
}

func (b *Busy) Error() string {
	return "another gadfly command is still asking the extension " + b.Name + " for its flavor: " + b.Err.Error()
}

func (b *Busy) Unwrap() error { return b.Err }

// Fix is what a person can do where no command is running, and the lock was left behind.
func (b *Busy) Fix() string { return "if no gadfly command is running, delete " + b.Path }

// NotRecorded is a sync that answered, and whose record could not be written. The next command reads the
// record that was there before.
type NotRecorded struct {
	Name string
	Err  error
}

func (n *NotRecorded) Error() string {
	return "the answer of the extension " + n.Name + " could not be recorded: " + n.Err.Error()
}

func (n *NotRecorded) Unwrap() error { return n.Err }

// Due reports whether the setting extensions.syncOn names a time.
func Due(s *settings.Settings, when string) (bool, error) {
	times, _, err := s.List("extensions.syncOn")
	if err != nil {
		return false, err
	}
	return slices.Contains(times, when), nil
}

// OlderThan reports whether a record's last good sync is older than an age, or was never made.
func (r Record) OlderThan(age time.Duration, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, r.SyncedAt)
	return err != nil || now.Sub(at) > age
}

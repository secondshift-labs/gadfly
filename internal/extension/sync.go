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
	"time"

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
type Record struct {
	Name string `json:"name"`
	// Folder is the flavor's folder, from the last call that answered. It has no text until one did.
	Folder string `json:"folder"`
	// SyncedAt is the time of that call, and Version the extension's version then.
	SyncedAt string `json:"syncedAt"`
	Version  string `json:"version"`
	// TriedAt and LastError are the time and the reason of a later call that failed. Both have no text
	// once a call answers again.
	TriedAt   string `json:"triedAt,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

// RecordPath is the file of an extension's record.
func RecordPath(env settings.Env, name string) string {
	return filepath.Join(settings.StateDir(env), "extensions", name+".json")
}

// ReadRecord reads an extension's record. found is false where no sync was ever tried.
func ReadRecord(env settings.Env, name string) (rec Record, found bool, err error) {
	path := RecordPath(env, name)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{Name: name}, false, nil
	}
	if err != nil {
		return Record{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return Record{}, false, &Fault{Msg: "the record " + path + " is not one JSON object: " + err.Error(), Fix: "remove it, and run `gadfly extension sync`"}
	}
	rec.Name = name
	return rec, true, nil
}

func writeRecord(env settings.Env, rec Record) error {
	path := RecordPath(env, rec.Name)
	b, err := json.MarshalIndent(rec, "", "  ")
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
// that comes back is still the one to use. A record that cannot be written is an error of its own, and so
// is an extension of an API version that this gadfly does not speak. An extension that provides no flavor
// gives ErrNoFlavor.
func (c Caller) Sync(ctx context.Context, env settings.Env, e Entry, now time.Time) (Record, error) {
	rec, _, err := ReadRecord(env, e.Name)
	if err != nil {
		return Record{}, err
	}
	d, err := c.Describe(ctx, e)
	if err == nil && !d.Gives(ProvidesFlavor) {
		return rec, ErrNoFlavor
	}
	folder := ""
	if err == nil {
		folder, err = c.flavorCall(ctx, e)
	}
	var failed *Failed
	switch {
	case errors.As(err, &failed):
		rec.TriedAt, rec.LastError = stamp(now), failed.Reason
		// A record that cannot be written here is passed over: Codex's sandbox refuses the write, and the
		// failure of the call is what the caller has to hear.
		_ = writeRecord(env, rec)
		return rec, err
	case err != nil:
		return rec, err
	}
	rec = Record{Name: e.Name, Folder: folder, SyncedAt: stamp(now), Version: d.Version}
	if err := writeRecord(env, rec); err != nil {
		return rec, err
	}
	return rec, nil
}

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

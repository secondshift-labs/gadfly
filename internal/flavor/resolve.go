package flavor

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// The resolved folder: the tree in effect, written as copies into one folder that a review reads. Its name
// is the tree's ID, so the same chain over the same files gives the same folder, and a folder that is
// there is used as it is.

// ResolvedDir is the folder that holds every resolved folder. It is under the home folder whatever
// XDG_STATE_HOME says: a skill's grant to read it has to name one fixed path.
func ResolvedDir(home string) string {
	return filepath.Join(home, ".local", "state", "gadfly", "resolved")
}

// manifestName is the file of a resolved folder that says where each of its files came from.
const manifestName = "manifest.json"

// Manifest is manifest.json of a resolved folder. A skill reads the files of a slot from it, where it lists
// a folder for the default flavor alone.
type Manifest struct {
	// Version is the file's own version, which is 1.
	Version int    `json:"version"`
	ID      string `json:"id"`
	// Chain holds each flavor, from the chosen one down. The default flavor is not in it.
	Chain     []ManifestFlavor   `json:"chain"`
	Files     []ManifestFile     `json:"files"`
	Overrides []ManifestOverride `json:"overrides"`
}

// ManifestFlavor is one flavor of a manifest's chain.
type ManifestFlavor struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
}

// ManifestFile is one file of the resolved folder: its path under the folder, its slot, the flavor that
// supplied it, or default, and its hash.
type ManifestFile struct {
	Path   string `json:"path"`
	Slot   string `json:"slot"`
	From   string `json:"from"`
	SHA256 string `json:"sha256"`
}

// ManifestOverride is the record of one override.
type ManifestOverride struct {
	Path            string `json:"path"`
	Flavor          string `json:"flavor"`
	ReplacesSHA256  string `json:"replacesSha256"`
	ReplacesVersion string `json:"replacesVersion"`
	Behind          bool   `json:"behind"`
}

// manifest writes a tree's manifest.
func (t *Tree) manifest() Manifest {
	m := Manifest{Version: 1, ID: t.ID, Chain: []ManifestFlavor{}, Files: []ManifestFile{}, Overrides: []ManifestOverride{}}
	for _, layer := range t.Chain {
		m.Chain = append(m.Chain, ManifestFlavor{Name: layer.Name, Folder: layer.Dir})
	}
	for _, e := range t.Entries {
		m.Files = append(m.Files, ManifestFile{Path: e.Path, Slot: e.Slot, From: e.From, SHA256: e.Sum})
	}
	for _, r := range t.Records {
		m.Overrides = append(m.Overrides, ManifestOverride{Path: r.Path, Flavor: r.Flavor, ReplacesSHA256: r.ReplacesSum, ReplacesVersion: r.ReplacesVersion, Behind: r.Behind})
	}
	return m
}

// NotWritten is a resolved folder that is not there and that could not be written. Codex's sandbox refuses
// a write outside the working folder, so a review there needs the folder to be written ahead of time, which
// `gadfly flavor resolve` does.
type NotWritten struct {
	Dir string
	Err error
}

func (e *NotWritten) Error() string {
	return "the resolved folder " + e.Dir + " is not there and cannot be written: " + e.Err.Error()
}

func (e *NotWritten) Unwrap() error { return e.Err }

// Write puts the tree into its resolved folder under ResolvedDir(home), and returns the folder. A folder
// that is there already is used as it is, and only its time is set, which marks it as used. A new folder is
// written under a temporary name and renamed, so that two writes at one time leave one whole folder.
func (t *Tree) Write(home string, now time.Time) (string, error) {
	base := ResolvedDir(home)
	dir := filepath.Join(base, t.ID)
	if _, err := os.Stat(filepath.Join(dir, manifestName)); err == nil {
		// A refused write of the time is ignored: the folder is whole, and a review can read it.
		_ = os.Chtimes(dir, now, now)
		return dir, nil
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", &NotWritten{Dir: dir, Err: err}
	}
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", &NotWritten{Dir: dir, Err: err}
	}
	tmp := filepath.Join(base, "."+t.ID+"."+hex.EncodeToString(suffix[:])+".tmp")
	if err := t.writeInto(tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return "", &NotWritten{Dir: dir, Err: err}
	}
	if err := os.Rename(tmp, dir); err != nil {
		_ = os.RemoveAll(tmp)
		// Another resolve wrote the same folder first, which is the folder that this one would have written.
		if _, statErr := os.Stat(filepath.Join(dir, manifestName)); statErr == nil {
			return dir, nil
		}
		return "", &NotWritten{Dir: dir, Err: err}
	}
	_ = os.Chtimes(dir, now, now)
	return dir, nil
}

func (t *Tree) writeInto(dir string) error {
	for _, e := range t.Entries {
		file := filepath.Join(dir, filepath.FromSlash(e.Path))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, e.Bytes, 0o644); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(t.manifest(), "", "  ")
	if err != nil {
		return err
	}
	// The manifest is written last: a folder that has one is whole.
	return os.WriteFile(filepath.Join(dir, manifestName), append(b, '\n'), 0o644)
}

// Sweep removes each resolved folder that was not used for keep, but for the one to spare, and each
// temporary folder of a write that never finished and is older than a day. A folder that cannot be removed
// is left: a sandbox that refuses the write refuses this too, and it is no fault of a review.
func Sweep(home string, spare string, keep time.Duration, now time.Time) {
	base := ResolvedDir(home)
	listed, err := os.ReadDir(base)
	if err != nil {
		return
	}
	for _, d := range listed {
		dir := filepath.Join(base, d.Name())
		if !d.IsDir() || dir == spare {
			continue
		}
		info, err := d.Info()
		if err != nil {
			continue
		}
		limit := keep
		if filepath.Ext(d.Name()) == ".tmp" {
			limit = 24 * time.Hour
		}
		if now.Sub(info.ModTime()) > limit {
			_ = os.RemoveAll(dir)
		}
	}
}

// ReadManifest reads the manifest of a resolved folder.
func ReadManifest(dir string) (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return m, fault(dir, "is no resolved folder: it holds no "+manifestName)
		}
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fault(filepath.Join(dir, manifestName), "is not one JSON object: "+err.Error())
	}
	return m, nil
}

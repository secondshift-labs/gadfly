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

// manifestVersion is the version of the manifest's own form. It is in the hash that names a resolved folder:
// a folder is whole only with the manifest that this gadfly writes, so two releases that write another
// form for the same files have to name two folders, or each would set the other's aside at every resolve.
// It is a variable so that a test can stand in for a later release.
var manifestVersion = 1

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
	m := Manifest{Version: manifestVersion, ID: t.ID, Chain: []ManifestFlavor{}, Files: []ManifestFile{}, Overrides: []ManifestOverride{}}
	for _, layer := range t.Chain {
		m.Chain = append(m.Chain, ManifestFlavor{Name: layer.Name, Folder: layer.Real})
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
	// Root is the plugin's folder that the tree was built from, at a review. The folder's name comes from
	// those files, so the command that writes it ahead of time has to read the same ones.
	Root string
}

func (e *NotWritten) Error() string {
	return "the resolved folder " + e.Dir + " is not there and cannot be written: " + e.Err.Error()
}

func (e *NotWritten) Unwrap() error { return e.Err }

// Write puts the tree into its resolved folder under ResolvedDir(home), and returns the folder. A folder
// that is there and whole is used as it is, and only its time is set, which marks it as used. A new folder is
// written under a temporary name and renamed, so that two writes at one time leave one whole folder.
//
// A folder is whole when it has its manifest and each of the tree's files with the tree's own bytes. One
// that is not, such as a folder whose removal stopped half way or a file that somebody changed, is set
// aside and written again: a review never reads a tree that differs from the one that its name stands for.
// The files are written read-only, so that nothing changes one by accident. The folders stay open to
// writes, so that the folder can be removed like any other.
func (t *Tree) Write(home string, now time.Time) (string, error) {
	base := ResolvedDir(home)
	dir := filepath.Join(base, t.ID)
	if t.whole(dir) {
		// A refused write of the time is ignored: the folder is whole, and a review can read it.
		_ = os.Chtimes(dir, now, now)
		return dir, nil
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", &NotWritten{Dir: dir, Err: err}
	}
	tmp, err := tmpName(base, t.ID)
	if err != nil {
		return "", &NotWritten{Dir: dir, Err: err}
	}
	if err := t.writeInto(tmp); err != nil {
		removeTree(tmp)
		return "", &NotWritten{Dir: dir, Err: err}
	}
	if err := os.Rename(tmp, dir); err != nil {
		// Something of that name is in the way. Another resolve wrote the same folder first, which is the
		// folder that this one would have written, or what is there is not the tree.
		if t.whole(dir) {
			removeTree(tmp)
			return dir, nil
		}
		// What is not whole goes under a temporary name, so that what is left of it is removed whatever
		// happens next, and the rename is tried once more.
		if aside, asideErr := tmpName(base, t.ID); asideErr == nil && os.Rename(dir, aside) == nil {
			removeTree(aside)
		}
		if err = os.Rename(tmp, dir); err != nil {
			removeTree(tmp)
			if t.whole(dir) {
				return dir, nil
			}
			return "", &NotWritten{Dir: dir, Err: err}
		}
	}
	_ = os.Chtimes(dir, now, now)
	return dir, nil
}

// tmpName returns a new name under base for a folder that is being written or removed. Sweep removes a
// folder of such a name that is older than a day.
func tmpName(base, id string) (string, error) {
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return filepath.Join(base, "."+id+"."+hex.EncodeToString(suffix[:])+".tmp"), nil
}

// errNotWhole stops the walk of a folder that is not the tree.
var errNotWhole = errors.New("not the tree")

// whole reports whether a folder holds the tree and nothing else: the manifest as the tree writes it, each
// file with the bytes that the tree has for it, and no other file. A file that the tree lacks counts,
// because a skill and the routing script read a slot's folder by listing it, so a lens that somebody added
// to the folder would be routed. A link counts too, whatever it leads to.
func (t *Tree) whole(dir string) bool {
	manifest, err := t.manifestBytes()
	if err != nil {
		return false
	}
	sums := map[string]string{manifestName: sum(manifest)}
	for _, e := range t.Entries {
		sums[e.Path] = e.Sum
	}
	found := 0
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		want, listed := sums[filepath.ToSlash(rel)]
		if !listed || !d.Type().IsRegular() {
			return errNotWhole
		}
		b, err := os.ReadFile(path)
		if err != nil || sum(b) != want {
			return errNotWhole
		}
		found++
		return nil
	})
	return err == nil && found == len(sums)
}

// manifestBytes is the text of the tree's manifest.json.
func (t *Tree) manifestBytes() ([]byte, error) {
	b, err := json.MarshalIndent(t.manifest(), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func (t *Tree) writeInto(dir string) error {
	for _, e := range t.Entries {
		file := filepath.Join(dir, filepath.FromSlash(e.Path))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, e.Bytes, 0o444); err != nil {
			return err
		}
	}
	b, err := t.manifestBytes()
	if err != nil {
		return err
	}
	// The manifest is written last: a folder that has none is not whole.
	return os.WriteFile(filepath.Join(dir, manifestName), b, 0o444)
}

// removeTree removes a folder. What cannot be removed is left.
func removeTree(dir string) { _ = os.RemoveAll(dir) }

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
		if now.Sub(info.ModTime()) <= limit {
			continue
		}
		// A folder goes under a temporary name before it is removed. A removal that stops half way then
		// leaves a name that no resolve reads, and that a later sweep removes.
		if filepath.Ext(d.Name()) != ".tmp" {
			aside, err := tmpName(base, d.Name())
			if err != nil || os.Rename(dir, aside) != nil {
				continue
			}
			dir = aside
		}
		removeTree(dir)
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

package flavor

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// The tree in effect: the default flavor's review material, with each flavor of the chain applied from the
// bottom up. A flavor adds a file to a slot folder, or replaces a file of what is below it with an override,
// which records the file that it replaced.

// DefaultName is the name of the default flavor, as a file's source.
const DefaultName = "default"

// folders are the four folders of the plugin's core that hold review material. An override replaces a file
// of one of them, and nothing else: a skill's file, an agent contract, a script and a manifest are loaded
// by a harness, and no flavor reaches them.
var folders = []string{"core/checklists", "core/lenses", "core/recon", "core/references"}

// slots are the folders of a flavor that add files, each to the folder of the same name under core.
var slots = []string{"lenses", "checklists", "recon", "grounding", "after-review"}

// overridable are the folders that an override can replace a file of: the four of the default flavor, and
// the two that only a flavor fills. A child flavor replaces its parent's grounding step there.
var overridable = append(append([]string{}, folders...), "core/grounding", "core/after-review")

// overridesDir is the folder of a flavor that holds its overrides, each at the path of the file that it
// replaces.
const overridesDir = "overrides"

// Entry is one file of the tree in effect.
type Entry struct {
	// Path is the file's path from the plugin's root, such as core/lenses/security.md.
	Path string
	// Slot is the folder under core that holds it: lenses, checklists, recon, references, grounding or
	// after-review.
	Slot string
	// From is the flavor that supplies the file, or DefaultName.
	From string
	// Sum is the SHA-256 of the file's bytes, in hex.
	Sum string
	// Bytes holds the file.
	Bytes []byte
}

// Record is the record of one override: the file that it replaces, and what that file was when the
// override was written.
type Record struct {
	// Path is the file that the override replaces, from the plugin's root. Flavor holds the override.
	Path   string
	Flavor string
	// File is the override's own file.
	File string
	// ReplacesSum is the recorded SHA-256 of the file that it replaced, and ReplacesVersion the gadfly
	// version of that file. An override of another flavor's file has no version.
	ReplacesSum     string
	ReplacesVersion string
	// Behind says that the file that it replaces now has another hash than the recorded one. NowSum is that
	// file's hash now, and Below the source that holds it: DefaultName, or a flavor.
	Behind bool
	NowSum string
	Below  string
}

// Tree is the review material in effect for a chain.
type Tree struct {
	Chain Chain
	// Entries holds each file, in the order of the paths.
	Entries []Entry
	// Records holds each override's record, in the order in which the overrides were applied.
	Records []Record
	// ID names the tree: the first twelve hex digits of a hash over each file and each record. The same
	// files and records give the same ID, wherever the default flavor's files were read from.
	ID string
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// skipped reports whether a file's name is one that is left out: a name that starts with a dot or an
// underscore. Go leaves such a file out of a folder that it builds into a binary, so the plugin's files are
// read by the same rule, and both give one tree.
func skipped(name string) bool { return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") }

// Build works out the tree for a chain. source holds the default flavor's files at their paths from the
// plugin's root: the plugin's folder at a review, and the binary's own copy ahead of one.
//
// These are faults, each named with its file: an added file with the name of a file below it, an override
// with no record, an override whose `replaces` is not its own path, an override outside the four folders,
// and an override of a file that nothing below it holds. An override whose recorded hash differs from the
// file that it replaces is behind, which is no fault.
func Build(source fs.FS, chain Chain) (*Tree, error) {
	return build(source, chain, false)
}

// build is Build. With unrecorded, an override that lacks a line of its record is taken as it is, and
// counts as behind: `gadfly flavor keep` reads such a file, to write the record.
func build(source fs.FS, chain Chain, unrecorded bool) (*Tree, error) {
	tree, _, err := buildWith(source, chain, unrecorded)
	return tree, err
}

// buildWith is build. It also returns, for each record, the file that the override replaced.
func buildWith(source fs.FS, chain Chain, unrecorded bool) (*Tree, [][]byte, error) {
	var replaced [][]byte
	files, err := shippedFiles(source)
	if err != nil {
		return nil, nil, err
	}
	tree := &Tree{Chain: chain}
	// From the flavor that sits on the default one up to the chosen one.
	for i := len(chain) - 1; i >= 0; i-- {
		layer := chain[i]
		records, below, err := applyOverrides(files, layer, unrecorded, false)
		if err != nil {
			return nil, nil, err
		}
		tree.Records = append(tree.Records, records...)
		replaced = append(replaced, below...)
		if err := applyAdded(files, layer); err != nil {
			return nil, nil, err
		}
	}
	for _, e := range files {
		tree.Entries = append(tree.Entries, e)
	}
	sort.Slice(tree.Entries, func(a, b int) bool { return tree.Entries[a].Path < tree.Entries[b].Path })

	// The folder's name is a hash of its manifest, as the manifest is before it holds the name. The manifest
	// holds the chain, each file with its hash and its source, and each override's record. So two chains with
	// the same files, such as two flavors that only give defaults, are two folders, and so is a tree whose
	// override became behind. It follows the manifest's own form too, with nothing to keep in step by hand:
	// a folder is whole only with the manifest that this gadfly writes, so a release that writes another
	// form has to name another folder, or two releases would set each other's folder aside at every resolve.
	manifest, err := tree.manifestBytes()
	if err != nil {
		return nil, nil, err
	}
	named := sha256.Sum256(manifest)
	tree.ID = hex.EncodeToString(named[:])[:12]
	return tree, replaced, nil
}

// shippedFiles reads the default flavor's files from a source, each by its path.
func shippedFiles(source fs.FS) (map[string]Entry, error) {
	files := map[string]Entry{}
	for _, folder := range folders {
		err := fs.WalkDir(source, folder, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if skipped(d.Name()) && p != folder {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			b, err := fs.ReadFile(source, p)
			if err != nil {
				return err
			}
			files[p] = Entry{Path: p, Slot: strings.TrimPrefix(folder, "core/"), From: DefaultName, Sum: sum(b), Bytes: b}
			return nil
		})
		if err != nil {
			return nil, fault(folder, "the default flavor's files cannot be read: "+err.Error())
		}
	}
	return files, nil
}

// judge reads the overrides and the added files of a chain for the faults of a folder that an extension
// answered: an override outside the folders that one can replace, one with no record, one whose record names
// another file than its place, and an added file with the name of a file below it. core holds the default
// flavor's files of this binary, so a file that is added under the name of one of them is refused here, as
// every review of this release refuses it.
//
// Whether the file that an override replaces is there is not judged. It can be a file of a parent that
// another extension supplies, or one that only the plugin of a later minor release holds, which is the
// plugin that a review can run with. An added file with the name of a file of such a parent is not judged
// either.
func judge(core fs.FS, chain Chain) error {
	files, err := shippedFiles(core)
	if err != nil {
		return err
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if _, _, err := applyOverrides(files, chain[i], false, true); err != nil {
			return err
		}
		if err := applyAdded(files, chain[i]); err != nil {
			return err
		}
	}
	return nil
}

// applyOverrides puts each override of a flavor in the place of the file that it replaces. With blind, an
// override of a file that files does not hold is taken as it is: the caller does not know the files below.
func applyOverrides(files map[string]Entry, layer Layer, unrecorded, blind bool) (records []Record, replaced [][]byte, err error) {
	root := filepath.Join(layer.Dir, overridesDir)
	var found []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p == root {
				return fs.SkipAll
			}
			return err
		}
		if skipped(d.Name()) && p != root {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			found = append(found, p)
		}
		return nil
	})
	if err != nil {
		return nil, nil, fault(root, "the flavor's overrides cannot be read: "+err.Error())
	}
	sort.Strings(found)
	for _, file := range found {
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return nil, nil, fault(file, err.Error())
		}
		target := filepath.ToSlash(rel)
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, fault(file, "cannot be read: "+err.Error())
		}
		keys, _ := frontmatter(string(b))
		inFolder := false
		for _, folder := range overridable {
			inFolder = inFolder || path.Dir(target) == folder
		}
		below, exists := files[target]
		switch {
		case !inFolder:
			return nil, nil, fault(file, "an override replaces a file of "+strings.Join(overridable, ", ")+", and "+target+" is in none of them")
		case unreadable(string(b)) != "":
			return nil, nil, fault(file, unreadable(string(b)))
		case keys["replaces"] == "" && !unrecorded:
			return nil, nil, fault(file, "is in the overrides folder and records no `replaces`: an override names the file that it replaces, with `replaces`, `replaces-sha256` and `replaces-version`")
		case keys["replaces"] != target && keys["replaces"] != "":
			return nil, nil, fault(file, "records that it replaces "+keys["replaces"]+", and its place says "+target)
		case keys["replaces-sha256"] == "" && !unrecorded:
			return nil, nil, fault(file, "records no `replaces-sha256`, the hash of the file that it replaces; `gadfly flavor keep` writes it")
		case !exists && !blind:
			return nil, nil, fault(file, "replaces "+target+", which nothing below the flavor "+layer.Name+" holds")
		}
		replaced = append(replaced, below.Bytes)
		records = append(records, Record{
			Path: target, Flavor: layer.Name, File: file,
			ReplacesSum: keys["replaces-sha256"], ReplacesVersion: keys["replaces-version"],
			Behind: keys["replaces-sha256"] != below.Sum, NowSum: below.Sum, Below: below.From,
		})
		files[target] = Entry{Path: target, Slot: below.Slot, From: layer.Name, Sum: sum(b), Bytes: b}
	}
	return records, replaced, nil
}

// applyAdded adds each file of a flavor's slot folders. A file with the name of a file below it is a fault:
// two files with one name make Coverage ambiguous, and a file that is meant to replace one says so with a
// record.
func applyAdded(files map[string]Entry, layer Layer) error {
	for _, slot := range slots {
		dir := filepath.Join(layer.Dir, slot)
		listed, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fault(dir, "cannot be read: "+err.Error())
		}
		for _, d := range listed {
			if d.IsDir() || skipped(d.Name()) {
				continue
			}
			file := filepath.Join(dir, d.Name())
			target := "core/" + slot + "/" + d.Name()
			if below, taken := files[target]; taken {
				return fault(file, "has the name of a file of the "+below.From+" flavor, "+target+", and records no override: to replace that file, put this one at "+
					filepath.Join(overridesDir, filepath.FromSlash(target))+" with a record, and to add one, give it another name")
			}
			b, err := os.ReadFile(file)
			if err != nil {
				return fault(file, "cannot be read: "+err.Error())
			}
			files[target] = Entry{Path: target, Slot: slot, From: layer.Name, Sum: sum(b), Bytes: b}
		}
	}
	return nil
}

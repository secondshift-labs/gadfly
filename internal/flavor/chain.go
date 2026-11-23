// Package flavor reads flavors: a team's or an organization's review material and defaults, which sit on top
// of the default flavor that the plugin ships. A flavor is a folder. It can add a file to a slot, replace a
// file of what is below it with a recorded override, and give defaults for settings. A flavor names its
// parent, and one that names none sits on the default flavor.
//
// The package builds the chain of flavors in effect, works out the tree of review material that the chain
// gives, and writes that tree into one folder that a review reads.
package flavor

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The two names of a flavor's top file. The second is the name from before flavors, and is read where the
// first is absent.
const (
	TopFile       = "gadfly-flavor.md"
	LegacyTopFile = "gadfly-overlay.md"
)

// extensionPrefix starts the value of a flavor that a registered extension supplies.
const extensionPrefix = "extension:"

// maxDepth is the longest chain that is followed. A longer one is a mistake in some `parent`.
const maxDepth = 32

// Fault is a flavor that cannot be used: the file or folder at fault, and what is wrong with it. A review
// stops on it, and a command exits 3.
type Fault struct {
	File string
	Msg  string
	// Fix is what mends the fault, where the flavor code can say. It has text for a flavor that an
	// extension supplies: the extension is asked for its flavor again.
	Fix string
}

func (f *Fault) Error() string { return f.File + ": " + f.Msg }

func fault(file, msg string) *Fault { return &Fault{File: file, Msg: msg} }

// Layer is one flavor of a chain.
type Layer struct {
	// Name is the `name` of the flavor's top file.
	Name string
	// Dir is the flavor's folder, and Top its top file.
	Dir string
	Top string
	// Real is the folder with every link in its path followed. The name of a resolved folder is made from
	// it, so that a flavor which is reached through a link and by its own path gives one folder.
	Real string
	// Extension is the extension that supplies the flavor, for one that was named as extension:<name>.
	// Synced holds the record of that extension's last sync.
	Extension string
	Synced    extension.Record
}

// Chain holds the flavors in effect, from the chosen one down to the one that sits on the default flavor.
// An empty chain is the default flavor alone.
type Chain []Layer

// String names the chain as Coverage does: `default`, or `acme on team on default`.
func (c Chain) String() string {
	names := make([]string, 0, len(c)+1)
	for _, layer := range c {
		names = append(names, layer.Name)
	}
	return strings.Join(append(names, "default"), " on ")
}

// Major returns the major version of a version: the digits before its first dot, without a leading v.
func Major(version string) string {
	major, _, _ := strings.Cut(strings.TrimPrefix(version, "v"), ".")
	return major
}

// Chosen returns the flavor that the settings name: a folder, a value that names an extension, or no text
// for the default flavor alone. A variable that is set and empty gives no text, whatever the file says.
func Chosen(env settings.Env) (string, error) {
	s, err := settings.Load(env)
	if err != nil {
		return "", err
	}
	return s.Text("flavor")
}

// Load builds the chain from the chosen flavor through each `parent` to the default flavor. chosen is the
// value of the setting `flavor`, and major the major version of gadfly that each flavor has to support: the
// plugin's at a review, and the binary's at a terminal. env gives the home folder, which a leading ~ stands
// for, and the folders that hold the registry of extensions and their records.
//
// A value of extension:<name> is the folder that the extension of that name gave at its last sync. No
// program is started here: the folder comes from the record.
//
// These are faults: a folder that is not there, a folder with no top file, a top file with no name, a
// `supports` that differs from major, a chain that comes back to a flavor that it holds, an extension that
// is not registered, and one that has given no folder yet.
func Load(chosen, major string, env settings.Env) (Chain, error) {
	chain, _, err := load(chosen, major, env, walk{})
	return chain, err
}

// walk says how a chain is read. refresh, when it is not nil, is asked about each extension that the chain
// names. own stops the walk at the first parent that an extension supplies, and leaves that parent's folder
// unread. It is for the judge of a folder that an extension answered, and self is that extension's name.
type walk struct {
	refresh Refresh
	own     bool
	self    string
}

// Refresh is asked about each extension that a chain names, with the record of its last sync. It returns
// the record to go on with, and true where it asked the extension now. A review's first step supplies one
// when the settings say that a review refreshes a flavor. So only the extensions of the chain are asked,
// and the record of a refresh reaches the review also where its file could not be written.
type Refresh func(e extension.Entry, last extension.Record) (now extension.Record, asked bool)

// syncFix is the fix of a fault in a flavor that an extension supplies.
func syncFix(name string) string {
	return "run `gadfly extension sync`, which asks the extension " + name + " for its flavor again"
}

// supplied gives a fault its fix when its file is in a flavor that an extension supplies, and returns the
// error as it is. It is for the faults that are found after the chain was read: in a flavor's defaults, and
// in its overrides.
func (c Chain) supplied(err error) error {
	var bad *Fault
	if !errors.As(err, &bad) || bad.Fix != "" {
		return err
	}
	// One flavor's folder can lie inside another's. The file is the innermost one's: the one with the longest
	// folder that holds it.
	inner := -1
	for i, layer := range c {
		holds := bad.File == layer.Dir || strings.HasPrefix(bad.File, layer.Dir+string(filepath.Separator))
		if holds && (inner < 0 || len(layer.Dir) > len(c[inner].Dir)) {
			inner = i
		}
	}
	if inner >= 0 && c[inner].Extension != "" {
		bad.Fix = syncFix(c[inner].Extension)
	}
	return err
}

// load is Load with the way of the walk. whole is false where the walk stopped at a parent that an extension
// supplies, and the chain then holds the flavors above that parent alone.
func load(chosen, major string, env settings.Env, how walk) (chain Chain, whole bool, err error) {
	// supplier is the extension that supplies the flavor which is being read. A fault in that flavor is the
	// extension's to mend: after a major release of gadfly, the record still names the folder that the
	// extension gave for the release before, until the extension is asked again.
	supplier := ""
	defer func() {
		var bad *Fault
		if supplier != "" && errors.As(err, &bad) && bad.Fix == "" {
			bad.Fix = syncFix(supplier)
		}
	}()
	seen := map[string]bool{}
	value, namedBy, base := chosen, "the setting flavor", ""
	for value != "" {
		// What is wrong with the name of the next flavor is no fault of the extension that supplied the
		// last one, and a sync of that extension would not mend it.
		supplier = ""
		if len(chain) >= maxDepth {
			return nil, false, fault(namedBy, "the chain of parents is longer than "+strconv.Itoa(maxDepth)+" flavors")
		}
		layer := Layer{}
		if name, named := strings.CutPrefix(value, extensionPrefix); named {
			if how.own && name == how.self {
				return nil, false, fault(namedBy, "names the flavor "+extensionPrefix+name+" as its parent, and that extension supplies this flavor itself")
			}
			rec, err := extensionFolder(env, name, namedBy, how.refresh)
			if err != nil {
				return nil, false, err
			}
			if how.own {
				// The parent is an extension that is registered and that has given a folder. Whether
				// that folder can be used is its own sync's to judge: its record can still name the
				// folder of the release before.
				return chain, false, nil
			}
			layer.Extension, layer.Synced, value = name, rec, rec.Folder
		}
		supplier = layer.Extension
		dir := settings.ExpandHome(value, env.Home)
		switch {
		case filepath.IsAbs(dir):
		case base == "":
			// The chosen flavor has no flavor that names it, so a path that is not full would start in the
			// working folder. At a review that is the repository under review, and a pull request could
			// then supply the review's own lenses.
			return nil, false, fault(namedBy, "names the flavor "+value+", which is no full path: give the folder's whole path, or one that starts with ~")
		default:
			// A parent's path starts from the folder of the flavor that names it.
			dir = filepath.Join(base, dir)
		}
		dir = filepath.Clean(dir)
		info, err := os.Stat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, false, fault(dir, "the flavor's folder does not exist ("+namedBy+" names it)")
		case err != nil:
			return nil, false, fault(dir, "the flavor's folder cannot be read: "+err.Error())
		case !info.IsDir():
			return nil, false, fault(dir, "a flavor is a folder, and this is a file ("+namedBy+" names it)")
		}
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			real = dir
		}
		if seen[real] {
			return nil, false, fault(namedBy, "the chain of parents comes back to "+dir)
		}
		seen[real] = true

		top := filepath.Join(dir, TopFile)
		text, err := os.ReadFile(top)
		if errors.Is(err, fs.ErrNotExist) {
			top = filepath.Join(dir, LegacyTopFile)
			text, err = os.ReadFile(top)
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, fault(dir, "the folder holds no "+TopFile)
		}
		if err != nil {
			return nil, false, fault(top, "cannot be read: "+err.Error())
		}
		keys, has := frontmatter(string(text))
		switch {
		case unreadable(string(text)) != "":
			return nil, false, fault(top, unreadable(string(text)))
		case !has:
			return nil, false, fault(top, "has no frontmatter, which gives a flavor its name and the gadfly version that it supports")
		case keys["name"] == "":
			return nil, false, fault(top, "gives the flavor no name")
		case keys["supports"] != major:
			return nil, false, fault(top, "supports gadfly "+shown(keys["supports"])+", and this is gadfly "+major)
		}
		layer.Name, layer.Dir, layer.Top, layer.Real = keys["name"], dir, top, real
		chain = append(chain, layer)
		value, namedBy, base = keys["parent"], top, dir
	}
	return chain, true, nil
}

// extensionFolder returns the record of the extension that a value of extension:<name> names. The extension
// has to be registered, and to have answered a sync with a folder at least once.
func extensionFolder(env settings.Env, name, namedBy string, refresh Refresh) (extension.Record, error) {
	entry, registered, err := extension.Find(env, name)
	switch {
	case err != nil:
		return extension.Record{}, err
	case !registered:
		return extension.Record{}, fault(namedBy, "names the flavor "+extensionPrefix+name+", and no extension of that name is registered: `gadfly extension list` shows the ones that are")
	}
	rec, _, err := extension.ReadRecord(env, name)
	if err != nil {
		return extension.Record{}, err
	}
	if refresh != nil {
		if now, asked := refresh(entry, rec); asked {
			rec = now
		}
	}
	if rec.Folder == "" {
		why := ""
		if rec.LastError != "" {
			why = " (its last sync failed: " + rec.LastError + ")"
		}
		return extension.Record{}, fault(namedBy, "names the flavor "+extensionPrefix+name+", and that extension has given no folder yet"+why+": run `gadfly extension sync`")
	}
	return rec, nil
}

// shown writes a value, or the word nothing for no value.
func shown(value string) string {
	if value == "" {
		return "nothing"
	}
	return value
}

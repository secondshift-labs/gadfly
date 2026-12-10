// Package settings holds gadfly's settings: the table of keys, the file that stores them, and the order in which
// a value is taken from a variable, the file, a flavor or the built-in default.
package settings

import (
	"path/filepath"
	"strings"
)

// Env is what the settings read from the process: its variables and the user's home folder. A test supplies its
// own.
type Env struct {
	// Lookup returns a variable's value and whether it is set. A variable can be set and empty.
	Lookup func(name string) (value string, set bool)
	// Home is the user's home folder.
	Home string
	// Flavor gives the defaults of the chosen flavor's chain: for a key, the raw value of the first flavor
	// that gives one, with that flavor's name. chosen is the value of the setting `flavor`, and is never
	// empty. The flavor code supplies the function, because it reads the settings and so cannot be read by
	// them. With nil, no flavor has defaults.
	Flavor func(env Env, chosen string) (defaults func(key string) (raw any, flavor string, ok bool), err error)
}

// Lenient returns the environment with a flavor that cannot be read taken as no flavor at all. It is for a
// step that must not stop on such a flavor: an update, which a new major release would otherwise leave half
// done on a flavor that supports the old one, and the check of the settings file alone. said is told why
// the flavor was left out, once, when it is not nil.
func (e Env) Lenient(said func(err error)) Env {
	strict := e.Flavor
	if strict == nil {
		return e
	}
	told := false
	e.Flavor = func(env Env, chosen string) (func(key string) (any, string, bool), error) {
		defaults, err := strict(env, chosen)
		if err != nil {
			if said != nil && !told {
				said(err)
				told = true
			}
			return nil, nil
		}
		return defaults, nil
	}
	return e
}

func (e Env) get(name string) string {
	if e.Lookup == nil {
		return ""
	}
	v, _ := e.Lookup(name)
	return v
}

// ConfigDir is the folder that holds the settings file: gadfly under XDG_CONFIG_HOME, or under ~/.config when
// that variable is not set, is empty, or is no full path.
func ConfigDir(e Env) string {
	return filepath.Join(xdg(e, "XDG_CONFIG_HOME", ".config"), "gadfly")
}

// StateDir is the folder for what gadfly records between runs: gadfly under XDG_STATE_HOME, or under
// ~/.local/state when that variable is not set or is empty.
func StateDir(e Env) string {
	return filepath.Join(StateHome(e), "gadfly")
}

// StateHome is the folder that holds each program's state folder: XDG_STATE_HOME when it is a full path, or
// ~/.local/state. orca-bots finds it by the same rule, and keeps its own state in the orca-bots folder there.
func StateHome(e Env) string {
	return xdg(e, "XDG_STATE_HOME", filepath.Join(".local", "state"))
}

// BatchStateDir is the folder where the batch code keeps the sweep's state and its lock: gadfly-review-batch
// under XDG_STATE_HOME, or under ~/.local/state. It is the place that the batch skill's script used, so that
// the binary finds the state that the script left, and takes the lock that the script took.
func BatchStateDir(e Env) string {
	return filepath.Join(xdg(e, "XDG_STATE_HOME", filepath.Join(".local", "state")), "gadfly-review-batch")
}

// FilePath is the settings file. It is read from this one place only.
func FilePath(e Env) string {
	return filepath.Join(ConfigDir(e), "settings.json")
}

// xdg returns the folder that an XDG variable names, or the fallback under the home folder. A value that is
// no full path is passed over, as the XDG specification says: it would be read from the working folder,
// which at a review is the repository under review.
func xdg(e Env, name, fallback string) string {
	if dir := e.get(name); filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(e.Home, fallback)
}

// ExpandHome turns a leading ~ into the home folder, as a shell would. A value in the settings file never
// passed through a shell.
func ExpandHome(path, home string) string {
	if path == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return path
}

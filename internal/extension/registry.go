// Package extension holds gadfly's extension API: the programs that a person registered on a machine, and
// the calls that gadfly makes to them. An extension can do three things: supply a flavor, add checks to
// `gadfly doctor`, and add its own commands under `gadfly`.
//
// gadfly runs a program only when it is registered, and the registry is read only from the user's own
// configuration folder. So a repository under review can register nothing.
package extension

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/secondshift-labs/gadfly/internal/settings"
)

// Entry is one registered extension: its name, and the program with its arguments that gadfly starts for a
// call, with the call's name as one more argument.
type Entry struct {
	Name    string   `json:"name"`
	Program string   `json:"program"`
	Args    []string `json:"args"`
}

// Command writes the entry's program and arguments as one line, for a person to read.
func (e Entry) Command() string {
	return strings.Join(append([]string{e.Program}, e.Args...), " ")
}

// Refusal is a step that a command will not do, with what to do in its place. A command exits 1 on it.
type Refusal struct {
	Msg string
	Fix string
}

func (r *Refusal) Error() string { return r.Msg }

// Fault is a registry or an extension that cannot be used. A command exits 3 on it.
type Fault struct {
	Msg string
	Fix string
}

func (f *Fault) Error() string { return f.Msg }

// fileName is the registry, beside the settings file.
const fileName = "extensions.json"

// namePattern is a name: a lower-case letter, and up to 31 lower-case letters, digits or hyphens after it.
var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// FilePath is the registry file. It is read from this one place only.
func FilePath(env settings.Env) string {
	return filepath.Join(settings.ConfigDir(env), fileName)
}

type registry struct {
	Extensions []Entry `json:"extensions"`
}

// List returns the registered extensions, in the order that they were added. A file that does not exist
// gives none. The file names programs that gadfly will run, so one that is no regular file of this user's
// own, or that somebody else can write, is a fault, and so is one that is not the JSON that `add` writes.
func List(env settings.Env) ([]Entry, error) {
	path := FilePath(env)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, &Fault{Msg: "the extensions file " + path + " cannot be read: " + err.Error()}
	}
	owner, known := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !known || int(owner.Uid) != os.Getuid() || info.Mode().Perm()&0o022 != 0 {
		return nil, &Fault{Msg: "the extensions file " + path + " is not a file of your own that only you can write, so no program in it is run",
			Fix: "chmod 600 " + path + ", after you read what it holds"}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, &Fault{Msg: "the extensions file " + path + " cannot be read: " + err.Error()}
	}
	var reg registry
	if err := json.Unmarshal(b, &reg); err != nil {
		return nil, &Fault{Msg: "the extensions file " + path + " is not one JSON object: " + err.Error(),
			Fix: "mend " + path + ", or move it away and register each extension again"}
	}
	seen := map[string]bool{}
	for _, e := range reg.Extensions {
		switch {
		case !namePattern.MatchString(e.Name):
			return nil, &Fault{Msg: fmt.Sprintf("the extensions file %s holds the name %q, which is no extension's name", path, e.Name)}
		case e.Program == "":
			return nil, &Fault{Msg: "the extensions file " + path + " gives the extension " + e.Name + " no program"}
		case seen[e.Name]:
			return nil, &Fault{Msg: "the extensions file " + path + " holds the extension " + e.Name + " twice"}
		}
		seen[e.Name] = true
	}
	return reg.Extensions, nil
}

// Find returns the extension of a name.
func Find(env settings.Env, name string) (Entry, bool, error) {
	entries, err := List(env)
	if err != nil {
		return Entry{}, false, err
	}
	for _, e := range entries {
		if e.Name == name {
			return e, true, nil
		}
	}
	return Entry{}, false, nil
}

// CheckName refuses a name that is no extension's name, and one that a built-in command has: the shortcut
// `gadfly <name>` would never reach such an extension.
func CheckName(name string, builtins []string) error {
	if !namePattern.MatchString(name) {
		return &Refusal{Msg: fmt.Sprintf("%q is no name for an extension", name),
			Fix: "a name is a lower-case letter, and up to 31 lower-case letters, digits or hyphens after it"}
	}
	if slices.Contains(builtins, name) {
		return &Refusal{Msg: "gadfly has a command named " + name + ", so no extension can have that name", Fix: "register it under another name"}
	}
	return nil
}

// Add records an extension. An extension of the same name is replaced, so that a tool's setup can run the
// command again.
func Add(env settings.Env, entry Entry, builtins []string) error {
	if err := CheckName(entry.Name, builtins); err != nil {
		return err
	}
	if entry.Program == "" {
		return &Refusal{Msg: "the extension " + entry.Name + " has no program", Fix: "gadfly extension add " + entry.Name + " -- <program> [arguments]"}
	}
	entries, err := List(env)
	if err != nil {
		return err
	}
	if entry.Args == nil {
		entry.Args = []string{}
	}
	replaced := false
	for i := range entries {
		if entries[i].Name == entry.Name {
			entries[i], replaced = entry, true
		}
	}
	if !replaced {
		entries = append(entries, entry)
	}
	return write(env, entries)
}

// Remove takes an extension out of the registry, and deletes the record of its last sync. It reports
// whether the extension was registered.
func Remove(env settings.Env, name string) (bool, error) {
	entries, err := List(env)
	if err != nil {
		return false, err
	}
	kept := slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return e.Name == name })
	if len(kept) == len(entries) {
		return false, nil
	}
	if err := write(env, kept); err != nil {
		return false, err
	}
	if err := os.Remove(RecordPath(env, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return true, fmt.Errorf("remove the record of %s's last sync: %w", name, err)
	}
	return true, nil
}

// write replaces the registry through a temporary file, with a mode that only the user can write.
func write(env settings.Env, entries []Entry) error {
	path := FilePath(env)
	if entries == nil {
		entries = []Entry{}
	}
	b, err := json.MarshalIndent(registry{Extensions: entries}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make the configuration folder: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".extensions-*.json")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, werr := tmp.Write(append(b, '\n'))
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o600)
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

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
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// Entry is one registered extension: its name, and the program with its arguments that gadfly starts for a
// call, with the call's name as one more argument. The program of a registered entry is a full path.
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

// fileVersion is the version of the registry's own form, and of a record's. Each file holds it as `version`.
const fileVersion = 1

// maxFile is the most that is read of the registry or of a record. Each is a few lines.
const maxFile = 1 << 20

// namePattern is a name: a lower-case letter, and up to 31 lower-case letters, digits or hyphens after it.
var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// FilePath is the registry file. It is read from this one place only.
func FilePath(env settings.Env) string {
	return filepath.Join(settings.ConfigDir(env), fileName)
}

type registry struct {
	Version    int     `json:"version"`
	Extensions []Entry `json:"extensions"`
}

// List returns the registered extensions, in the order that they were added. A file that does not exist
// gives none. The file names programs that gadfly will run, so each of these is a fault: a file that is no
// regular file of this user's own, one that somebody else can write, one that is not the JSON that `add`
// writes, and an entry whose program is no full path.
//
// A registry's path that is no full path gives none either, and nothing is read: with no home folder the
// path would start in the working folder, which at a review is the repository under review.
func List(env settings.Env) ([]Entry, error) {
	path := FilePath(env)
	if !filepath.IsAbs(path) {
		return nil, nil
	}
	// A link, a pipe and another user's file are not mended by a mode: the file itself has to be put there.
	said := "the extensions file " + path + " is not a file of your own that only you can write, so no program in it is run"
	notOwn := &Fault{Msg: said, Fix: "move " + path + " away, and register each extension again"}
	// The file is opened once, and judged and read through that one handle: a file that was put in its
	// place between a check of the path and a read of the path would be read with no check. A link in the
	// file's place is not followed, and a pipe there does not hold the open.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, syscall.ELOOP):
		return nil, notOwn
	case err != nil:
		return nil, &Fault{Msg: "the extensions file " + path + " cannot be read: " + err.Error()}
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, &Fault{Msg: "the extensions file " + path + " cannot be read: " + err.Error()}
	}
	owner, known := info.Sys().(*syscall.Stat_t)
	switch {
	case !info.Mode().IsRegular() || !known || int(owner.Uid) != os.Getuid():
		return nil, notOwn
	case info.Mode().Perm()&0o022 != 0:
		return nil, &Fault{Msg: said, Fix: "chmod 600 " + path + ", after you read what it holds"}
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, &Fault{Msg: "the extensions file " + path + " cannot be read: " + err.Error()}
	}
	mend := "mend " + path + ", or move it away and register each extension again"
	var reg registry
	switch err := json.Unmarshal(b, &reg); {
	case len(b) > maxFile:
		return nil, &Fault{Msg: "the extensions file " + path + " is larger than gadfly reads", Fix: mend}
	case err != nil:
		return nil, &Fault{Msg: "the extensions file " + path + " is not one JSON object: " + err.Error(), Fix: mend}
	case reg.Version != fileVersion:
		return nil, &Fault{Msg: "the extensions file " + path + " has the version " + strconv.Itoa(reg.Version) + ", and this gadfly reads version " + strconv.Itoa(fileVersion),
			Fix: "update gadfly, or move the file away and register each extension again"}
	}
	seen := map[string]bool{}
	for _, e := range reg.Extensions {
		switch {
		case !namePattern.MatchString(e.Name):
			return nil, &Fault{Msg: fmt.Sprintf("the extensions file %s holds the name %q, which is no extension's name", path, e.Name), Fix: mend}
		case e.Program == "":
			return nil, &Fault{Msg: "the extensions file " + path + " gives the extension " + e.Name + " no program", Fix: mend}
		case !filepath.IsAbs(e.Program):
			// A program that is no full path would be looked for from the working folder, or on the PATH of
			// whoever runs gadfly, and either could give another file than the one that was registered.
			return nil, &Fault{Msg: "the extensions file " + path + " gives the extension " + e.Name + " the program " + e.Program + ", which is no full path, so no program in it is run", Fix: mend}
		case seen[e.Name]:
			return nil, &Fault{Msg: "the extensions file " + path + " holds the extension " + e.Name + " twice", Fix: mend}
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

// Retired lists the names of gadfly commands that are gone, which another program still asks gadfly for. No
// extension can have one, so that gadfly answers it as a command that it does not know. bot was `gadfly bot`,
// which moved to orca-bots: orca-bots runs `gadfly bot print sweep`, and takes the Orca bot over only when gadfly
// does not know the command.
var Retired = []string{"bot"}

// CheckName refuses a name that is no extension's name, one that a built-in command has, because the shortcut
// `gadfly <name>` would never reach such an extension, and a retired one.
func CheckName(name string, builtins []string) error {
	if !namePattern.MatchString(name) {
		return &Refusal{Msg: fmt.Sprintf("%q is no name for an extension", name),
			Fix: "a name is a lower-case letter, and up to 31 lower-case letters, digits or hyphens after it"}
	}
	if slices.Contains(Retired, name) {
		return &Refusal{Msg: "gadfly keeps the name " + name + " free, because another program asks gadfly for its old command", Fix: "register it under another name"}
	}
	if slices.Contains(builtins, name) {
		return &Refusal{Msg: "gadfly has a command named " + name + ", so no extension can have that name", Fix: "register it under another name"}
	}
	return nil
}

// Locate returns an entry with its program as a full path, which is the form that the registry holds. A
// name with no folder in it is looked up on PATH here, once. Every later call then starts that one file,
// whatever the PATH and the working folder of the caller are: a precheck runs with a short PATH, and a
// review runs in the repository under review, where a path from the working folder would name a file of
// the pull request.
func Locate(run proc.Runner, e Entry) (Entry, error) {
	usage := "gadfly extension add " + e.Name + " -- <program> [arguments]"
	if e.Program == "" {
		return e, &Refusal{Msg: "the extension " + e.Name + " has no program", Fix: usage}
	}
	found := e.Program
	if !strings.ContainsRune(found, filepath.Separator) {
		var err error
		if found, err = run.LookPath(e.Program); err != nil {
			return e, &Refusal{Msg: "the program " + e.Program + " is not on PATH", Fix: "give the program's full path, or install it first"}
		}
	}
	full, err := filepath.Abs(found)
	if err != nil {
		return e, &Refusal{Msg: "the program " + e.Program + " has no full path: " + err.Error(), Fix: usage}
	}
	if _, err := run.LookPath(full); err != nil {
		return e, &Refusal{Msg: "the program " + full + " is not there, or is no program that you can run", Fix: usage}
	}
	e.Program = full
	return e, nil
}

// Add records an extension. An extension of the same name is replaced, so that a tool's setup can run the
// command again. The entry's program is a full path, which Locate gives.
func Add(env settings.Env, entry Entry, builtins []string) error {
	if err := CheckName(entry.Name, builtins); err != nil {
		return err
	}
	switch {
	case entry.Program == "":
		return &Refusal{Msg: "the extension " + entry.Name + " has no program", Fix: "gadfly extension add " + entry.Name + " -- <program> [arguments]"}
	case !filepath.IsAbs(entry.Program):
		return &Refusal{Msg: "the program " + entry.Program + " is no full path", Fix: "gadfly extension add " + entry.Name + " -- <the program's full path> [arguments]"}
	case !filepath.IsAbs(FilePath(env)):
		return &Refusal{Msg: "the configuration folder " + settings.ConfigDir(env) + " is no full path, so nothing is registered there",
			Fix: "set HOME to your home folder, and run the command again"}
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
	b, err := json.MarshalIndent(registry{Version: fileVersion, Extensions: entries}, "", "  ")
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

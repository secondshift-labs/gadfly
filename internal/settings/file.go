package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// The settings file is one JSON object in which a dotted key is a nested object: the key batch.max is the
// member max of the member batch.

// readRaw reads the file as it is written. A file that does not exist is an empty object. Numbers stay as
// json.Number, so that a write puts back exactly what was read.
func readRaw(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the settings file: %w", err)
	}
	return parseRaw(path, b)
}

func parseRaw(path string, b []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("the settings file %s is not one JSON object: %w", path, err)
	}
	if raw == nil {
		return nil, fmt.Errorf("the settings file %s is not one JSON object: it holds null", path)
	}
	if dec.More() {
		return nil, fmt.Errorf("the settings file %s holds more than one JSON value", path)
	}
	return raw, nil
}

// flatten walks the nested object. It returns the raw value of each key that the table has, by the key's path,
// and the path of each member that the table lacks. A member that is an object and that holds a known key is
// walked; any other unknown member is reported whole.
func flatten(raw map[string]any) (known map[string]any, unknown []string) {
	known = map[string]any{}
	var walk func(obj map[string]any, prefix string)
	walk = func(obj map[string]any, prefix string) {
		for name, value := range obj {
			path := prefix + name
			// A member whose own name holds a dot is not a key, even when the name spells one: a key with a
			// dot is a nested object, and `set` and `unset` write it that way.
			if strings.Contains(name, ".") {
				unknown = append(unknown, path)
				continue
			}
			if _, ok := Find(path); ok {
				known[path] = value
				continue
			}
			if child, ok := value.(map[string]any); ok && isGroup(path) {
				walk(child, path+".")
				continue
			}
			unknown = append(unknown, path)
		}
	}
	walk(raw, "")
	sort.Strings(unknown)
	return known, unknown
}

// isGroup reports whether a path is the first part of some key's path, such as batch for batch.max.
func isGroup(path string) bool {
	for _, k := range Keys {
		if strings.HasPrefix(k.Path, path+".") {
			return true
		}
	}
	return false
}

// put sets the member that a dotted path names, and makes the objects on the way.
func put(raw map[string]any, path string, value any) error {
	parts := strings.Split(path, ".")
	obj := raw
	for _, name := range parts[:len(parts)-1] {
		child, ok := obj[name].(map[string]any)
		if !ok {
			if _, exists := obj[name]; exists {
				return fmt.Errorf("the member %s of the settings file is not an object", name)
			}
			child = map[string]any{}
			obj[name] = child
		}
		obj = child
	}
	obj[parts[len(parts)-1]] = value
	return nil
}

// remove deletes the member that a dotted path names, and each object that the removal leaves empty. It
// reports whether the member was there.
func remove(raw map[string]any, path string) bool {
	// A member that is named by the whole path, dots and all, goes first. A hand-written file can hold one.
	if _, literal := raw[path]; literal {
		delete(raw, path)
		return true
	}
	name, rest, nested := strings.Cut(path, ".")
	if !nested {
		_, ok := raw[name]
		delete(raw, name)
		return ok
	}
	child, ok := raw[name].(map[string]any)
	if !ok {
		return false
	}
	removed := remove(child, rest)
	if removed && len(child) == 0 {
		delete(raw, name)
	}
	return removed
}

// writeRaw replaces the file. It writes a temporary file beside it and then renames that one, so a reader sees
// the old file or the new one, and never half of either.
func writeRaw(path string, raw map[string]any) error {
	return writeWith(path, raw, os.Rename)
}

func writeWith(path string, raw map[string]any, rename func(from, to string) error) error {
	b, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	// A settings file that is a link, such as one into a folder of dotfiles, stays a link: the file that it
	// points to is the one that is replaced.
	path = throughLink(path)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("make the settings folder: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return fmt.Errorf("write the settings file: %w", err)
	}
	// On any failure below, the temporary file goes and the old file stays whole.
	done := false
	defer func() {
		if !done {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("write the settings file: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("write the settings file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write the settings file: %w", err)
	}
	if err := rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write the settings file: %w", err)
	}
	done = true
	return nil
}

// throughLink follows a path that is a symbolic link to the file that it names, through up to eight links. The
// last file need not exist. Any other path comes back as it is.
func throughLink(path string) string {
	for range 8 {
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			return path
		}
		target, err := os.Readlink(path)
		if err != nil {
			return path
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	return path
}

// Refused is a change that the settings will not make. Fix, when it has text, is the command to run instead.
type Refused struct {
	Msg string
	Fix string
}

func (e *Refused) Error() string { return e.Msg }

// BadUse reports arguments that do not fit the key.
type BadUse struct{ Msg string }

func (e *BadUse) Error() string { return e.Msg }

const modelsKey = "lensModels"

// Set replaces a key's whole value in the settings file, and creates the file when it is missing. A list key
// takes one word for each item, and no word gives an empty list. Every other key takes one word. A value of
// the lensModels object is set one at a time, by the path lensModels.<harness>.<tier>.
//
// It returns the value that it wrote. overriddenBy names a variable that is set and gives the key its value, so
// that the file's value has no effect while the variable stays.
func Set(env Env, path string, words []string) (written any, overriddenBy string, err error) {
	s, err := Load(env)
	if err != nil {
		return nil, "", err
	}
	if rest, ok := strings.CutPrefix(path, modelsKey+"."); ok {
		written, err = setModel(s, rest, words)
		return written, "", err
	}
	key, ok := Find(path)
	if !ok {
		return nil, "", &Refused{Msg: path + " is not a setting", Fix: "run `gadfly settings` for the keys"}
	}
	if key.Kind == Models {
		return nil, "", &Refused{Msg: path + " is set one value at a time", Fix: "gadfly settings set " + path + ".<harness>.<tier> <model>"}
	}
	if key.Kind != List && len(words) != 1 {
		return nil, "", &BadUse{Msg: fmt.Sprintf("%s takes one value, and got %d", path, len(words))}
	}
	value, err := fromText(key, words)
	if err == nil {
		value, err = s.checked(key, absolute(key, value))
	}
	if err != nil {
		return nil, "", &Refused{Msg: "the value for " + path + " is not valid: " + err.Error()}
	}
	if err := s.checkOrder(key, value, "the command line"); err != nil {
		var invalid *Invalid
		if errors.As(err, &invalid) && invalid.Key == path {
			return nil, "", &Refused{Msg: "the value for " + path + " is not valid: " + invalid.Reason}
		}
		return nil, "", err
	}
	if err := s.change(func(raw map[string]any) (bool, error) { return true, put(raw, path, value) }); err != nil {
		return nil, "", err
	}
	if _, name, ok, err := s.fromVariable(key); err == nil && ok {
		overriddenBy = name
	}
	return value, overriddenBy, nil
}

// IsKey reports whether a path is one that `set` takes: a key of the table, or one model of the lensModels
// object.
func IsKey(path string) bool {
	if _, ok := Find(path); ok {
		return true
	}
	rest, ok := strings.CutPrefix(path, modelsKey+".")
	if !ok {
		return false
	}
	harness, tier, ok := strings.Cut(rest, ".")
	return ok && slices.Contains(LensHarnesses, harness) && slices.Contains(LensTiers, tier)
}

// setModel sets one model of the lensModels object. rest is the path after the key: a harness and a tier.
func setModel(s *Settings, rest string, words []string) (any, error) {
	harness, tier, ok := strings.Cut(rest, ".")
	if !ok || harness == "" || tier == "" || strings.Contains(tier, ".") {
		return nil, &Refused{Msg: modelsKey + "." + rest + " is not a setting", Fix: "gadfly settings set " + modelsKey + ".<harness>.<tier> <model>"}
	}
	if len(words) != 1 {
		return nil, &BadUse{Msg: fmt.Sprintf("%s.%s takes one value, and got %d", modelsKey, rest, len(words))}
	}
	if err := modelsCheck(s.world, map[string]map[string]string{harness: {tier: words[0]}}); err != nil {
		return nil, &Refused{Msg: "the value for " + modelsKey + "." + rest + " is not valid: " + err.Error()}
	}
	if err := s.change(func(raw map[string]any) (bool, error) { return true, put(raw, modelsKey+"."+rest, words[0]) }); err != nil {
		return nil, err
	}
	return words[0], nil
}

// Unset removes a key from the settings file, and reports whether it was there. It removes a member that the
// table lacks too, which is how a key that a newer binary wrote is taken out.
func Unset(env Env, path string) (removed bool, err error) {
	s, err := Load(env)
	if err != nil {
		return false, err
	}
	// The first part of some keys' paths names many keys, and one command removes one.
	if _, key := Find(path); !key && isGroup(path) && !slices.Contains(s.Unknown, path) {
		return false, &Refused{Msg: path + " is a group of keys, and unset removes one key", Fix: "run `gadfly settings` for the keys"}
	}
	err = s.change(func(raw map[string]any) (bool, error) {
		if !remove(raw, path) {
			return false, nil
		}
		if err := s.orderWithout(raw, path); err != nil {
			return false, err
		}
		removed = true
		return true, nil
	})
	return removed, err
}

// orderWithout refuses the removal of a key that would leave a pair of the order table out of order: the key
// would fall back to a value that the other key's value does not allow. raw is the file after the removal.
func (s *Settings) orderWithout(raw map[string]any, path string) error {
	if !slices.ContainsFunc(below, func(pair [2]string) bool { return pair[0] == path || pair[1] == path }) {
		return nil
	}
	known, _ := flatten(raw)
	after := &Settings{env: s.env, Path: s.Path, file: known, world: s.world, FlavorDefaults: s.FlavorDefaults}
	_, err := after.Resolve(path)
	var invalid *Invalid
	if errors.As(err, &invalid) {
		return &Refused{Msg: path + " cannot be removed: " + invalid.Reason, Fix: "gadfly settings set " + invalid.Key + " <value>"}
	}
	return err
}

// change reads the file as it is written, applies edit, and writes the file back when edit says that it
// changed something. It works on the whole file, so a member that the table lacks stays as it is.
func (s *Settings) change(edit func(raw map[string]any) (changed bool, err error)) error {
	raw, err := readRaw(s.Path)
	if err != nil {
		return err
	}
	changed, err := edit(raw)
	if err != nil || !changed {
		return err
	}
	return writeRaw(s.Path, raw)
}

// Init creates the settings file from the values of the variables that are set, so that a machine that was set
// up through variables behaves as before. With no variable set it writes an empty object. It refuses a file
// that exists, unless force is given. It returns the file's path and the keys that it wrote.
func Init(env Env, force bool) (path string, keys []string, err error) {
	path = FilePath(env)
	if _, err := os.Stat(path); err == nil && !force {
		// The fix is not --force, which replaces every key that was set by hand.
		return path, nil, &Refused{Msg: "the settings file " + path + " exists, and `gadfly settings init --force` would replace all of it",
			Fix: "gadfly settings set <key> <value>"}
	}
	fromVars := &Settings{env: env, Path: path, file: map[string]any{}, world: newWorld(env)}
	raw := map[string]any{}
	for _, key := range Keys {
		value, _, ok, err := fromVars.fromVariable(key)
		if err != nil {
			return path, nil, err
		}
		// A flavor's variable that is set and empty means no flavor, which is what a file with no flavor says.
		if !ok || (key.Path == "flavor" && value == "") {
			continue
		}
		value = absolute(key, value)
		if err := put(raw, key.Path, value); err != nil {
			return path, nil, err
		}
		keys = append(keys, key.Path)
	}
	// The values are held in order as a file's values are, before anything is written.
	for _, key := range keys {
		if _, err := fromVars.Resolve(key); err != nil {
			return path, nil, err
		}
	}
	return path, keys, writeRaw(path, raw)
}

// ParseDefaults reads a flavor's defaults.json, which is written as the settings file is: one JSON object,
// with a key that has a dot as a nested object. It returns the raw value of each key that the table has, by
// the key's path. A member that the table lacks is passed over.
func ParseDefaults(path string, b []byte) (map[string]any, error) {
	raw, err := parseRaw(path, b)
	if err != nil {
		return nil, err
	}
	known, _ := flatten(raw)
	return known, nil
}

// CheckDefault reports why a raw value, as a flavor's defaults.json holds it, is no value of a key on any
// machine: it has the wrong kind, or it fails a check whose answer is the same wherever the file is read. A
// flavor is shared, so three things are no fault of the file:
//
//   - a folder that is not there, which depends on the machine. The read of the key judges it, names the
//     flavor when it refuses the value, and takes a value of the machine's own before it. A folder has to be
//     a full path all the same, or start with ~/, because a flavor's file is read from every working folder.
//   - a word that is none of the key's named values, and a harness or a tier of the models that this
//     release lacks. That depends on the release: a flavor that was written for a newer one can name a value
//     that this one lacks. The read of the key takes such a word out, and what is left of the value is
//     judged here like any other, so a model with no text is a fault whatever the release. Unknown gives
//     each such word, for the commands that say it.
//   - the order that two keys are held in, which depends on what the other key's source gives.
//
// A path that is no key of the table gives nil, because such a member is passed over.
func CheckDefault(path string, raw any) error {
	key, known := Find(path)
	if !known {
		return nil
	}
	v, err := fromJSON(key, raw)
	switch {
	case err != nil:
		return err
	case key.Folder:
		return fullPaths(v)
	}
	v, _ = taken(key, v)
	_, err = (&Settings{world: newWorld(Env{})}).checked(key, v)
	return err
}

// fullPaths reports the first folder of a value that is no full path and does not start at the home folder.
func fullPaths(v any) error {
	items, _ := v.([]string)
	if s, ok := v.(string); ok {
		items = []string{s}
	}
	for _, item := range items {
		if !filepath.IsAbs(item) && item != "~" && !strings.HasPrefix(item, "~/") {
			return fmt.Errorf("%q is no full path, and a folder in a flavor's defaults starts with / or with ~/", item)
		}
	}
	return nil
}

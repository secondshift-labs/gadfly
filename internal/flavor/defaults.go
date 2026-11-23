package flavor

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/settings"
)

// defaultsName is the file of a flavor that holds its defaults for settings: one JSON object, written as
// the settings file is.
const defaultsName = "defaults.json"

// Defaults returns the lookup of a setting's default in a chain: the value of the first flavor that gives
// one, from the chosen flavor toward the default, with that flavor's name. A flavor can default any setting
// but the two that say which flavor and which release a machine is held at, so either of them in a
// defaults.json is a fault. A key that this gadfly does not know is passed over, so that a flavor which
// was written for a newer gadfly still reads.
//
// A value that is no value of its key on any machine is a fault too, with the file and the key: a review
// stops on it like on any other fault of a flavor, and does not go on with a default that every command
// would refuse. What depends on the machine or on the release is no fault, because the flavor is shared: a
// folder that is not there, and a word that this gadfly does not have among a key's named values. The read
// of the key judges those, after a value of the machine's own.
func Defaults(chain Chain) (func(key string) (raw any, flavor string, ok bool), error) {
	type layerDefaults struct {
		name   string
		values map[string]any
	}
	var layers []layerDefaults
	for _, layer := range chain {
		file := filepath.Join(layer.Dir, defaultsName)
		b, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fault(file, "cannot be read: "+err.Error())
		}
		values, err := settings.ParseDefaults(file, b)
		if err != nil {
			return nil, fault(file, err.Error())
		}
		for _, path := range sortedKeys(values) {
			if key, known := settings.Find(path); known && key.NoFlavor {
				return nil, fault(file, "sets "+path+", which a flavor cannot default: it is the machine's own choice")
			}
			if err := settings.CheckDefault(path, values[path]); err != nil {
				return nil, fault(file, "gives "+path+" a value that is not valid: "+err.Error())
			}
		}
		layers = append(layers, layerDefaults{name: layer.Name, values: values})
	}
	return func(key string) (any, string, bool) {
		for _, layer := range layers {
			if raw, has := layer.values[key]; has {
				return raw, layer.name, true
			}
		}
		return nil, "", false
	}, nil
}

// Unknown returns one line for each default of a chain that holds something which this gadfly does not know:
// a word that is none of a setting's named values, and a harness or a tier of the lens models that this
// gadfly lacks. Each line names the file. Such a word is no fault, because the flavor can be written for a
// newer gadfly, and it can as well be a typing mistake, so `gadfly flavor check` and `gadfly doctor` say it.
// A file that cannot be read gives no line here: Defaults reports it.
func Unknown(chain Chain) []string {
	var lines []string
	for _, layer := range chain {
		file := filepath.Join(layer.Dir, defaultsName)
		b, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		values, err := settings.ParseDefaults(file, b)
		if err != nil {
			continue
		}
		for _, path := range sortedKeys(values) {
			if words := settings.Unknown(path, values[path]); len(words) > 0 {
				lines = append(lines, file+" gives "+path+" "+strings.Join(words, ", ")+", which this gadfly does not know")
			}
		}
	}
	return lines
}

// SettingsDefaults is what the settings ask for a chosen flavor: the lookup of its chain's defaults. major
// is the major version that each flavor has to support.
func SettingsDefaults(major string) func(env settings.Env, chosen string) (func(key string) (any, string, bool), error) {
	return func(env settings.Env, chosen string) (func(key string) (any, string, bool), error) {
		chain, err := Load(chosen, major, env)
		if err != nil {
			return nil, err
		}
		lookup, err := Defaults(chain)
		return lookup, chain.supplied(err)
	}
}

// sortedKeys returns a map's keys in order, so that the first fault of a file is the same on every run.
func sortedKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

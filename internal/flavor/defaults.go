package flavor

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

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
		for path := range values {
			if key, known := settings.Find(path); known && key.NoFlavor {
				return nil, fault(file, "sets "+path+", which a flavor cannot default: it is the machine's own choice")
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

// SettingsDefaults is what the settings ask for a chosen flavor: the lookup of its chain's defaults. major
// is the major version that each flavor has to support.
func SettingsDefaults(major string) func(env settings.Env, chosen string) (func(key string) (any, string, bool), error) {
	return func(env settings.Env, chosen string) (func(key string) (any, string, bool), error) {
		chain, err := Load(chosen, major, env.Home)
		if err != nil {
			return nil, err
		}
		return Defaults(chain)
	}
}

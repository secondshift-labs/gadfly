package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/flavor"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/settingsui"
)

// settingsFormats are the forms that the settings print in, the default first.
var settingsFormats = []string{"text", "json"}

func newSettings(deps Deps) *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "Show each setting, its value and where the value came from",
		Long: `A value comes from an environment variable, then the settings file, then the built-in value.
The file is settings.json in the gadfly folder under XDG_CONFIG_HOME, or under ~/.config.
A key takes effect in the release whose command first reads it.`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			if !slices.Contains(settingsFormats, format) {
				return usage("--format takes text or json, and got '" + format + "'")
			}
			s, err := loadSettings(deps)
			if err != nil {
				return err
			}
			values := make([]settings.Value, len(settings.Keys))
			for i, key := range settings.Keys {
				if values[i], err = s.Resolve(key.Path); err != nil {
					return settingsError(err)
				}
			}
			if format == "json" {
				return writeSettingsJSON(deps.Stdout, s, values)
			}
			out, flush := painted(deps.Stdout, deps.styleFor(deps.StdoutIsTerminal), paintSettings)
			defer flush()
			return writeSettingsLines(out, values)
		}),
	}
	cmd.Flags().StringVar(&format, "format", settingsFormats[0], "Print text to read, or JSON for another program")
	names(cmd.Flags(), "format", "text|json")
	cmd.AddCommand(newSettingsInit(deps), newSettingsSet(deps), newSettingsUnset(deps), newSettingsEdit(deps))
	return cmd
}

func newSettingsInit(deps Deps) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create the settings file from the variables that are set",
		Long: `With no variable set, it writes an empty object.
It refuses a file that exists. --force replaces it, and every key that was set by hand goes.`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			path, keys, err := settings.Init(deps.settingsEnv(), force)
			if err != nil {
				return settingsError(err)
			}
			if len(keys) == 0 {
				_, err = fmt.Fprintf(deps.Stdout, "wrote %s with no key\n", path)
				return err
			}
			_, err = fmt.Fprintf(deps.Stdout, "wrote %s with %s\nkeep the variables set: no skill reads the settings file yet\n", path, strings.Join(keys, ", "))
			return err
		}),
	}
	cmd.Flags().BoolVar(&force, "force", false, "Replace a settings file that exists")
	return cmd
}

func newSettingsSet(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> [value...]",
		Short: "Set one key in the settings file",
		Long: `A list key takes one argument for each item, and none for an empty list.
A model for a lens tier is set by the path lensModels.<harness>.<tier>.
It refuses a key that is not a setting, and a value that fails the key's check.
It refuses a key of the bot, bot.<name>, which moved to orca-bots as gadfly-review.<name>.`,
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: settingKeys,
		RunE: run(func(_ *cobra.Command, args []string) error {
			value, variable, err := settings.Set(deps.settingsEnv(), args[0], args[1:])
			if err != nil {
				return settingsError(err)
			}
			if _, err := fmt.Fprintf(deps.Stdout, "%s = %s\n", args[0], settings.Format(value)); err != nil {
				return err
			}
			if variable != "" {
				deps.warn("the variable %s is set and wins over the file", variable)
			}
			// A new flavor's folder for a review is written now, so that a review whose harness cannot
			// write it finds it there. A flavor with a fault is said here, where its owner can mend it.
			if args[0] == "flavor" {
				deps.flavorAheadQuietly()
			}
			return nil
		}),
	}
}

func newSettingsUnset(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove one key from the settings file",
		Long: `Exits 0 when the key was not set.
It also removes a key that this gadfly does not know, such as one that a newer gadfly wrote.`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: settingKeys,
		RunE: run(func(_ *cobra.Command, args []string) error {
			removed, err := settings.Unset(deps.settingsEnv(), args[0])
			if err != nil {
				return settingsError(err)
			}
			switch {
			case removed:
				_, err = fmt.Fprintf(deps.Stdout, "removed %s\n", args[0])
			case settings.IsKey(args[0]):
				_, err = fmt.Fprintf(deps.Stdout, "%s was not set\n", args[0])
			default:
				// A mistyped key leaves the key that was meant in the file, so the answer says what it is.
				_, err = fmt.Fprintf(deps.Stdout, "%s was not set, and is not a setting\n", args[0])
			}
			return err
		}),
	}
}

func newSettingsEdit(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "edit",
		Short: "Change the settings in an editor that fills the terminal",
		Long: `Enter changes the selected key, x removes it from the file, and / searches every key.
Each change is written to the file at once.
It needs a terminal. A script or an agent uses gadfly settings set and unset.`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			if !deps.IsTerminal() {
				return refused("`gadfly settings edit` runs only with a terminal on its input and output", "gadfly settings set <key> <value>")
			}
			edit := deps.EditSettings
			if edit == nil {
				edit = settingsui.Run
			}
			return settingsError(edit(deps.settingsEnv(), deps.styleFor(deps.StdoutIsTerminal), deps.Stdin, deps.Stdout))
		}),
	}
}

// loadSettings reads the settings for a command, and warns on stderr about each key of the file that the table
// lacks. Such a key is ignored, so that an older gadfly can read a file that a newer one wrote.
func loadSettings(deps Deps) (*settings.Settings, error) {
	s, err := settings.Load(deps.settingsEnv())
	if err != nil {
		return nil, err
	}
	for _, key := range s.Unknown {
		deps.warn("the settings file %s holds the key %s, which this gadfly does not know", s.Path, key)
	}
	return s, nil
}

// settingsError gives a kind to an error of the settings package: a refusal exits 1, wrong arguments exit 2,
// and anything else, which includes a value that fails its check when it is read, is a fault.
func settingsError(err error) error {
	var refused *settings.Refused
	if errors.As(err, &refused) {
		return &Error{Kind: Refused, Msg: refused.Msg, Fix: refused.Fix}
	}
	var bad *settings.BadUse
	if errors.As(err, &bad) {
		return usage(bad.Msg)
	}
	var invalid *settings.Invalid
	if errors.As(err, &invalid) {
		return fault(invalid.Error(), "")
	}
	// A flavor that cannot be read is the answer for every setting that it could have given. Where an
	// extension supplies that flavor, its fault has a fix, which names the sync.
	var unusable *flavor.Fault
	if errors.As(err, &unusable) {
		return fault(unusable.Error(), unusable.Fix)
	}
	// A flavor that names an extension reads the registry, and a registry or a record that cannot be used
	// comes back through the settings with its fix.
	var registry *extension.Fault
	if errors.As(err, &registry) {
		return fault(registry.Msg, registry.Fix)
	}
	return err
}

// writeSettingsLines prints one line for each key: the key, its value and its source, in columns.
func writeSettingsLines(w io.Writer, values []settings.Value) error {
	// The source lines up after the values of ordinary length. A long value, such as a path, runs past it.
	const longValue = 50
	keyWidth, valueWidth := 0, 0
	texts := make([]string, len(values))
	for i, key := range settings.Keys {
		texts[i] = settings.Format(values[i].V)
		keyWidth = max(keyWidth, len(key.Path))
		if len(texts[i]) <= longValue {
			valueWidth = max(valueWidth, len(texts[i]))
		}
	}
	for i, key := range settings.Keys {
		if _, err := fmt.Fprintf(w, "%-*s  %-*s  %s\n", keyWidth, key.Path, valueWidth, texts[i], values[i].Source); err != nil {
			return err
		}
	}
	return nil
}

// writeSettingsJSON prints one object in which each key's path maps to its value and its source. A value from
// a variable also has the variable's name, because a key can have two. The keys keep the table's order, which
// the standard encoder would not.
func writeSettingsJSON(w io.Writer, s *settings.Settings, values []settings.Value) error {
	var out bytes.Buffer
	out.WriteString("{\n")
	for i, key := range settings.Keys {
		value, err := json.Marshal(jsonValue(values[i].V))
		if err != nil {
			return err
		}
		fmt.Fprintf(&out, "  %s: {\"value\": %s, \"source\": %s", strconv.Quote(key.Path), value, strconv.Quote(values[i].Source))
		if name, ok := s.Variable(key.Path); ok && values[i].Source == settings.FromVariable {
			fmt.Fprintf(&out, ", \"variable\": %s", strconv.Quote(name))
		}
		out.WriteByte('}')
		if i < len(settings.Keys)-1 {
			out.WriteByte(',')
		}
		out.WriteByte('\n')
	}
	out.WriteString("}\n")
	_, err := w.Write(out.Bytes())
	return err
}

// jsonValue turns a key with no value into null, whatever its kind.
func jsonValue(v any) any {
	switch t := v.(type) {
	case []string:
		if t == nil {
			return nil
		}
	case map[string]map[string]string:
		if t == nil {
			return nil
		}
	}
	return v
}

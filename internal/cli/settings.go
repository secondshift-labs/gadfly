package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/settingsui"
)

func newSettings(deps Deps) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "Show the settings, and change one at a time",
		Long: `settings prints each key, its value and where the value came from.

A value comes from the first of these that has it: an environment variable, the settings file, and the built-in
value. The source is "variable", "file" or "built-in". A key with no value prints "-".

The file is settings.json in the gadfly folder under XDG_CONFIG_HOME, or under ~/.config.

No skill reads the settings file yet: the skills still read the variables. A key takes effect in the release
whose command first reads it.`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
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
			if asJSON {
				return writeSettingsJSON(deps.Stdout, s, values)
			}
			out, flush := painted(deps.Stdout, deps.styleFor(deps.StdoutIsTerminal), paintSettings)
			defer flush()
			return writeSettingsLines(out, values)
		}),
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print one JSON object: each key maps to its value and its source")
	cmd.AddCommand(newSettingsInit(deps), newSettingsSet(deps), newSettingsUnset(deps), newSettingsEdit(deps))
	return cmd
}

func newSettingsInit(deps Deps) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create the settings file from the variables that are set",
		Long: `init creates the settings file. It writes the value of each settings variable that is set, so that the file
holds what the variables hold today. With no variable set, it writes an empty object.

Keep the variables set: no skill reads the settings file yet.

It refuses a file that exists. With --force it replaces the file, and every key that was set by hand goes.`,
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
	cmd.Flags().BoolVar(&force, "force", false, "replace a settings file that exists")
	return cmd
}

func newSettingsSet(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> [value...]",
		Short: "Set one key in the settings file",
		Long: `set replaces a key's whole value in the settings file, and creates the file when it is missing.

A list key takes one argument for each item, and no argument gives an empty list. Every other key takes one
argument. A model for a lens tier is set by the path lensModels.<harness>.<tier>.

It refuses a key that is not a setting, and a value that fails the key's check.`,
		Args: cobra.MinimumNArgs(1),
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
			return nil
		}),
	}
}

func newSettingsUnset(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove one key from the settings file",
		Long: `unset removes a key from the settings file. It exits 0 when the key was not set.

It also removes a key that this gadfly does not know, such as one that a newer gadfly wrote.`,
		Args: cobra.ExactArgs(1),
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
		Short: "Change the settings in an interactive editor",
		Long: `edit opens an editor that fills the terminal. It shows the settings as a menu of groups, then the keys of one
group with each value and its source, and says what the selected line is for. Enter changes the selected key, x
removes it from the settings file, and / searches every key. Each change is written to the file at once.

It needs a terminal on its input and output. A script or an agent uses "gadfly settings set" and "unset".`,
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

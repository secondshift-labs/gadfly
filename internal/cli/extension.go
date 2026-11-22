package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The extension commands. An extension is a program that a person registered on this machine. gadfly asks
// it for a flavor, for checks that `gadfly doctor` prints beside its own, and for commands of its own.

const extensionNotes = `An extension is a program of your own, or of your organization, that answers gadfly's calls.
It can supply a flavor, add checks to gadfly doctor, and add its own commands under gadfly.
gadfly runs only a program that extension add registered, with the rights that you have.
gadfly <name> <command> is short for gadfly extension run <name> <command>.
Exits 0 when done, 1 for a refusal or a sync that failed, and 3 for a fault.`

const extensionExamples = `gadfly extension add acme -- acme-cli gadfly-extension
gadfly extension list
gadfly extension sync
gadfly extension run acme deploy --to staging`

// extensionEnv is the settings' environment for the extension commands. They read the settings without a
// flavor that cannot be read: a flavor that an extension supplies cannot be read until that extension has
// answered a sync, and the sync reads its time limits from the settings.
func (d Deps) extensionEnv() settings.Env { return d.settingsEnv().Lenient(nil) }

// extensionCaller makes the calls, with the time limits of the settings.
func (d Deps) extensionCaller() (extension.Caller, error) {
	s, err := settings.Load(d.extensionEnv())
	if err != nil {
		return extension.Caller{}, err
	}
	limits, err := extension.LimitsFrom(s)
	if err != nil {
		return extension.Caller{}, err
	}
	return extension.Caller{Run: d.Run, Limits: limits}, nil
}

// extensionError gives a kind to an error of the extension package: a refusal exits 1 with its two lines,
// a fault and a call that failed exit 3, and anything else is an error of the settings.
func extensionError(err error) error {
	var refusal *extension.Refusal
	if errors.As(err, &refusal) {
		return refused(refusal.Msg, refusal.Fix)
	}
	var bad *extension.Fault
	if errors.As(err, &bad) {
		return fault(bad.Msg, bad.Fix)
	}
	var failed *extension.Failed
	if errors.As(err, &failed) {
		return fault(failed.Error(), "")
	}
	return settingsError(err)
}

func (d Deps) clock() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// syncOne asks one extension for its flavor and returns the line that says what came of it. failed says
// that the extension did not answer. An extension that provides no flavor gives no line.
func (d Deps) syncOne(ctx context.Context, caller extension.Caller, e extension.Entry) (line string, failed bool) {
	rec, err := caller.Sync(ctx, d.extensionEnv(), e, d.clock())
	switch {
	case errors.Is(err, extension.ErrNoFlavor):
		return "", false
	case err == nil:
		return e.Name + ": its flavor is " + rec.Folder, false
	}
	line = e.Name + ": its flavor was not refreshed: " + err.Error()
	if rec.Folder != "" {
		line += "; the folder of " + rec.SyncedAt + " is kept, " + rec.Folder
	}
	return line, true
}

// syncExtensions asks each registered extension for its flavor. Only the extensions whose last answer is
// older than olderThan are asked, and zero asks each one. It returns one line for each extension that was
// asked and that provides a flavor, and how many did not answer.
func (d Deps) syncExtensions(ctx context.Context, olderThan time.Duration) (lines []string, failed int, err error) {
	env := d.extensionEnv()
	entries, err := extension.List(env)
	if err != nil || len(entries) == 0 {
		return nil, 0, err
	}
	caller, err := d.extensionCaller()
	if err != nil {
		return nil, 0, err
	}
	for _, e := range entries {
		if olderThan > 0 {
			if rec, _, err := extension.ReadRecord(env, e.Name); err == nil && !rec.OlderThan(olderThan, d.clock()) {
				continue
			}
		}
		line, bad := d.syncOne(ctx, caller, e)
		if line != "" {
			lines = append(lines, line)
		}
		if bad {
			failed++
		}
	}
	return lines, failed, nil
}

// syncWhen runs the sync at one of the times that the setting extensions.syncOn can name, when it names
// that time. A sync that fails stops nothing here and prints nothing: the record keeps the failure, which
// `gadfly doctor` and a review's Coverage show. For a review, only an answer that is older than
// extensions.reviewMaxAgeHours is asked for again.
func (d Deps) syncWhen(ctx context.Context, when string) {
	s, err := settings.Load(d.extensionEnv())
	if err != nil {
		return
	}
	if due, err := extension.Due(s, when); err != nil || !due {
		return
	}
	olderThan := time.Duration(0)
	if when == extension.OnReview {
		hours, err := s.Int("extensions.reviewMaxAgeHours")
		if err != nil {
			return
		}
		olderThan = time.Duration(hours) * time.Hour
	}
	_, _, _ = d.syncExtensions(ctx, olderThan)
}

// extensionRun runs one command of an extension, with this process's input and output, and gives the
// command's exit status.
func (d Deps) extensionRun(ctx context.Context, name string, args []string) error {
	if len(args) == 0 {
		return usage("give the command of the extension " + name + " to run, as gadfly extension run " + name + " <command>")
	}
	entry, registered, err := extension.Find(d.extensionEnv(), name)
	if err != nil {
		return extensionError(err)
	}
	if !registered {
		return refused("no extension named "+name+" is registered", "gadfly extension list")
	}
	caller, err := d.extensionCaller()
	if err != nil {
		return extensionError(err)
	}
	status, err := caller.Pass(ctx, entry, args[0], args[1:])
	if err != nil {
		return extensionError(err)
	}
	if status != 0 {
		return &Error{Kind: Kind(status)}
	}
	return nil
}

func newExtension(deps Deps, builtins func() []string) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "extension",
		Short:       "Register a program that extends gadfly, and run its commands",
		Long:        extensionNotes,
		Example:     extensionExamples,
		Annotations: map[string]string{holdsCommands: "true"},
		Args:        cobra.NoArgs,
		RunE:        func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	add := &cobra.Command{
		Use:   "add <name> -- <program> [arguments...]",
		Short: "Register a program as an extension, and ask it what it provides",
		Long: `gadfly starts the program with its arguments and one more, the name of a call.
It asks describe first, and records nothing when the program does not answer.
For an extension that supplies a flavor it then asks for the flavor's folder.
The same name again replaces the program. A name that a gadfly command has is refused.`,
		Example: "gadfly extension add acme -- acme-cli gadfly-extension",
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() != 1 || len(args) < 2 {
				return usage("extension add takes a name, then --, then the program with its arguments")
			}
			return nil
		},
		RunE: run(func(cmd *cobra.Command, args []string) error {
			entry := extension.Entry{Name: args[0], Program: args[1], Args: args[2:]}
			if err := extension.CheckName(entry.Name, builtins()); err != nil {
				return extensionError(err)
			}
			caller, err := deps.extensionCaller()
			if err != nil {
				return extensionError(err)
			}
			described, err := caller.Describe(cmd.Context(), entry)
			if err != nil {
				return extensionError(err)
			}
			if err := extension.Add(deps.extensionEnv(), entry, builtins()); err != nil {
				return extensionError(err)
			}
			lines := []string{"added " + entry.Name + ": " + entry.Command(),
				"  version " + orNone(described.Version) + ", and it provides " + orNone(strings.Join(described.Provides, ", "))}
			for _, info := range described.Commands {
				lines = append(lines, "  gadfly "+entry.Name+" "+info.Name+"  "+info.Summary)
			}
			synced, failed := deps.syncOne(cmd.Context(), caller, entry)
			if synced != "" {
				lines = append(lines, "  "+strings.TrimPrefix(synced, entry.Name+": "))
			}
			if _, err := fmt.Fprintln(deps.Stdout, strings.Join(lines, "\n")); err != nil {
				return err
			}
			if failed {
				deps.warn("the extension %s is registered with no flavor folder: `gadfly extension sync` asks it again", entry.Name)
				return nil
			}
			// A flavor that the settings already name is ready for the next review.
			deps.flavorAheadQuietly()
			return nil
		}),
	}
	remove := &cobra.Command{
		Use:   "remove <name>",
		Short: "Take an extension out of the registry",
		Long: `It also removes the record of the extension's last sync. Exits 0 when the name was not registered.
A setting flavor that names the extension is a fault from then on: set another flavor, or none.`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usage("extension remove takes the name of one extension")
			}
			return nil
		},
		RunE: run(func(_ *cobra.Command, args []string) error {
			removed, err := extension.Remove(deps.extensionEnv(), args[0])
			if err != nil {
				return extensionError(err)
			}
			if removed {
				_, err = fmt.Fprintf(deps.Stdout, "removed %s\n", args[0])
			} else {
				_, err = fmt.Fprintf(deps.Stdout, "%s was not registered\n", args[0])
			}
			return err
		}),
	}
	list := &cobra.Command{
		Use:   "list",
		Short: "List each registered extension, its program, and its flavor's last sync",
		Long: `It reads the registry and the records, and starts no program.
It names an extension whose shortcut a gadfly command has taken.`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			env := deps.extensionEnv()
			entries, err := extension.List(env)
			if err != nil {
				return extensionError(err)
			}
			if len(entries) == 0 {
				_, err = fmt.Fprintln(deps.Stdout, "no extension is registered")
				return err
			}
			var lines []string
			for _, e := range entries {
				lines = append(lines, e.Name+": "+e.Command())
				rec, found, err := extension.ReadRecord(env, e.Name)
				switch {
				case err != nil:
					lines = append(lines, "  its record cannot be read: "+err.Error())
				case found && rec.Folder != "":
					lines = append(lines, "  flavor: "+rec.Folder+", synced "+rec.SyncedAt+" at version "+orNone(rec.Version))
				}
				if found && rec.LastError != "" {
					lines = append(lines, "  the sync of "+rec.TriedAt+" failed: "+rec.LastError)
				}
				if slices.Contains(builtins(), e.Name) {
					lines = append(lines, "  gadfly has a command named "+e.Name+", so run its commands with gadfly extension run "+e.Name+" <command>")
				}
			}
			_, err = fmt.Fprintln(deps.Stdout, strings.Join(lines, "\n"))
			return err
		}),
	}
	sync := &cobra.Command{
		Use:   "sync",
		Short: "Ask each extension for its flavor's folder, and record the answer",
		Long: `An extension brings its flavor up to date before it answers. gadfly update runs this too.
The setting extensions.syncOn names more times: the daily precheck, a sweep, and a review.
When an extension does not answer, the folder of its last answer is kept.
Exits 1 when an extension did not answer.`,
		Args: cobra.NoArgs,
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			lines, failed, err := deps.syncExtensions(cmd.Context(), 0)
			if err != nil {
				return extensionError(err)
			}
			if len(lines) == 0 {
				lines = []string{"no extension supplies a flavor"}
			}
			if _, err := fmt.Fprintln(deps.Stdout, strings.Join(lines, "\n")); err != nil {
				return err
			}
			// The folder that a review reads is written now, from what the extensions gave.
			deps.flavorAheadQuietly()
			if failed > 0 {
				return &Error{Kind: Refused}
			}
			return nil
		}),
	}
	runCmd := &cobra.Command{
		Use:   "run <name> <command> [arguments...]",
		Short: "Run a command of an extension, and exit with its status",
		Long: `Everything after the extension's name goes to the extension as it is, flags too.
gadfly asks the extension to describe itself first, and refuses a command that it does not name.`,
		Example:            "gadfly extension run acme deploy --to staging",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		ValidArgsFunction:  extensionNames(deps),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
				return cmd.Help()
			}
			return run(func(cmd *cobra.Command, args []string) error {
				return deps.extensionRun(cmd.Context(), args[0], args[1:])
			})(cmd, args)
		},
	}
	cmd.AddCommand(add, remove, list, sync, runCmd)
	return cmd
}

// orNone writes a text, or the word none for no text.
func orNone(text string) string {
	if text == "" {
		return "none"
	}
	return text
}

// extensionNames completes the name of a registered extension.
func extensionNames(deps Deps) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		entries, _ := extension.List(deps.extensionEnv())
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}

// shortcuts returns one command for each registered extension whose name no gadfly command has:
// `gadfly <name> <command>` is `gadfly extension run <name> <command>`. A registry that cannot be read
// gives a warning and no shortcut, so that one bad file does not stop every command.
func (d Deps) shortcuts(builtins []string) []*cobra.Command {
	entries, err := extension.List(d.extensionEnv())
	if err != nil {
		d.warn("%s", err)
		return nil
	}
	var out []*cobra.Command
	for _, e := range entries {
		if slices.Contains(builtins, e.Name) {
			continue
		}
		name := e.Name
		out = append(out, &cobra.Command{
			Use:                name + " <command> [arguments...]",
			Short:              "Run a command of the extension " + name,
			Long:               "It is short for gadfly extension run " + name + " <command>.\nEverything after the name goes to the extension as it is.",
			DisableFlagParsing: true,
			Args:               cobra.ArbitraryArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
					return cmd.Help()
				}
				return run(func(cmd *cobra.Command, args []string) error {
					return d.extensionRun(cmd.Context(), name, args)
				})(cmd, args)
			},
		})
	}
	return out
}

// builtinsOf returns the names of gadfly's own commands: every command of the root but the shortcuts of the
// extensions, with cobra's own help command.
func builtinsOf(root *cobra.Command) []string {
	names := []string{"help"}
	for _, cmd := range root.Commands() {
		if cmd.GroupID != extensions {
			names = append(names, cmd.Name())
		}
	}
	return names
}

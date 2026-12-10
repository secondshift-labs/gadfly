package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	shipped "github.com/secondshift-labs/gadfly"
	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/flavor"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The extension commands. An extension is a program that a person registered on this machine. gadfly asks
// it for a flavor, for checks that `gadfly doctor` prints beside its own, and for commands of its own.

const extensionNotes = `An extension is a program of your own, or of your organization, that answers gadfly's calls.
It can supply a flavor, add checks to gadfly doctor, and add its own commands under gadfly.
gadfly runs only a program that extension add registered, with the rights that you have.
gadfly <name> <command> is short for gadfly extension run <name> <command>.
Exits 0 when done, 1 for a refusal or a flavor that was not refreshed, and 3 for a fault.`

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
	env := d.extensionEnv()
	s, err := settings.Load(env)
	if err != nil {
		return extension.Caller{}, err
	}
	// The version that a call is told is the plugin's: its major version is the one that a flavor has to
	// support, and it is three numbers also for a build from a clone.
	caller := extension.NewCaller(d.Run, env, d.pluginVersion())
	if caller.Limits, err = extension.LimitsFrom(s); err != nil {
		return extension.Caller{}, err
	}
	// A person or an agent who waits for another command's sync is told what for.
	caller.Waiting = func(name string) {
		_, _ = fmt.Fprintf(d.Stderr, "%s: waiting for another gadfly command that is asking this extension for its flavor\n", name)
	}
	// A folder that no review could use is no answer: it is judged against this binary's default files.
	caller.Usable = func(name, folder string) error {
		return flavor.Usable(name, folder, d.pluginVersion(), env, shipped.Core)
	}
	return caller, nil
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
		return fault(failed.Error(), failed.Fix())
	}
	return settingsError(err)
}

// isRegistryFault reports whether an error is the fault of the registry itself. Execute says that fault
// once, after the command ran, so a step that met it on the way does not say it again.
func (d Deps) isRegistryFault(err error) bool {
	var met *extension.Fault
	if !errors.As(err, &met) {
		return false
	}
	_, listErr := extension.List(d.extensionEnv())
	var registry *extension.Fault
	return errors.As(listErr, &registry) && registry.Msg == met.Msg
}

func (d Deps) clock() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// syncOne asks one extension for its flavor and returns the line that says what came of it, with the
// record. failed says that the flavor was not refreshed. An extension that provides no flavor gives no line.
func (d Deps) syncOne(ctx context.Context, caller extension.Caller, e extension.Entry) (line string, rec extension.Record, failed bool) {
	rec, err := caller.Sync(ctx, d.extensionEnv(), e, d.clock())
	var notRecorded *extension.NotRecorded
	var overtaken *extension.Overtaken
	switch {
	case errors.Is(err, extension.ErrNoFlavor):
		return "", rec, false
	case err == nil:
		return e.Name + ": its flavor is " + rec.Folder, rec, false
	case errors.As(err, &notRecorded):
		// The extension answered, and the next command reads the record that was there before.
		return e.Name + ": its flavor is " + rec.Folder + ", and " + err.Error(), rec, true
	case errors.As(err, &overtaken):
		// The record is the other command's, or the one from before where that command has not written
		// its own yet, so the line does not say that the folder is kept.
		line = e.Name + ": its flavor was not refreshed: " + err.Error()
		if rec.Folder != "" {
			line += "; the folder on record now is " + rec.Folder + ", and another command can record a later one"
		}
		return line, rec, true
	}
	line = e.Name + ": its flavor was not refreshed: " + err.Error()
	if rec.Folder != "" {
		line += "; the folder of " + rec.SyncedAt + " is kept, " + rec.Folder
	}
	// A call that failed and a sync that found the extension's lock held each say what mends them, where
	// gadfly can say.
	var mendable interface{ Fix() string }
	if errors.As(err, &mendable) && mendable.Fix() != "" {
		line += "; fix: " + mendable.Fix()
	}
	return line, rec, true
}

// syncExtensions asks each registered extension for its flavor. It returns one line for each extension
// that was asked and that provides a flavor, and how many flavors were not refreshed. Once the caller's own
// time is over, the sync of each extension that is left starts no program and records nothing.
//
// shared says that the result of another command's sync will do, as at the times of extensions.syncOn. A
// command that a person ran to ask the extensions asks each one itself.
func (d Deps) syncExtensions(ctx context.Context, shared bool) (lines []string, failed int, err error) {
	entries, err := extension.List(d.extensionEnv())
	if err != nil || len(entries) == 0 {
		return nil, 0, err
	}
	caller, err := d.extensionCaller()
	if err != nil {
		return nil, 0, err
	}
	caller.Shared = shared
	if shared {
		// A sync at a time of extensions.syncOn prints nothing.
		caller.Waiting = nil
	}
	for _, e := range entries {
		line, _, bad := d.syncOne(ctx, caller, e)
		if line != "" {
			lines = append(lines, line)
		}
		if bad {
			failed++
		}
	}
	return lines, failed, nil
}

// syncWhen runs the sync of every extension at the daily precheck or before a sweep, when the setting
// extensions.syncOn names that time, and reports whether an extension was there to ask. A sync that fails
// stops nothing here and prints nothing: the record keeps the failure, which `gadfly doctor` and a review's
// Coverage show.
func (d Deps) syncWhen(ctx context.Context, when string) (asked bool) {
	env := d.extensionEnv()
	if entries, err := extension.List(env); err != nil || len(entries) == 0 {
		return false
	}
	s, err := settings.Load(env)
	if err != nil {
		return false
	}
	if due, err := extension.Due(s, when); err != nil || !due {
		return false
	}
	_, _, _ = d.syncExtensions(ctx, true)
	return true
}

// reviewRefreshTime is the time that a review gives the refresh of its flavor's extensions, all of them
// together and the wait for another command's sync with it. A harness gives one command two minutes, and a
// resolve that does not end stops the review, so the refresh ends well before that, whatever the limits of
// the calls are.
var reviewRefreshTime = 90 * time.Second

// reviewRefresh is what a review's first step hands the flavor code when the setting extensions.syncOn
// holds review, and nil when it does not. It is asked about each extension that the flavor's chain names,
// so an extension that supplies no part of the review's flavor is not started. An extension whose last
// answer is older than extensions.reviewMaxAgeHours is asked for its flavor now, and the review waits for
// it, for reviewRefreshTime at most. One that does not answer stops nothing: the record that comes back
// holds the folder of its last answer and the failure, which Coverage says, also where the record's file
// cannot be written.
func (d Deps) reviewRefresh(ctx context.Context) flavor.Refresh {
	env := d.extensionEnv()
	s, err := settings.Load(env)
	if err != nil {
		return nil
	}
	if due, err := extension.Due(s, extension.OnReview); err != nil || !due {
		return nil
	}
	hours, err := s.Int("extensions.reviewMaxAgeHours")
	if err != nil {
		return nil
	}
	caller, err := d.extensionCaller()
	if err != nil {
		return nil
	}
	// Reviews that start together ask an extension once: the others wait and take that answer.
	caller.Shared = true
	end := time.Now().Add(reviewRefreshTime)
	return func(e extension.Entry, last extension.Record) (extension.Record, bool) {
		if !last.OlderThan(time.Duration(hours)*time.Hour, d.clock()) {
			return last, false
		}
		within, cancel := context.WithDeadline(ctx, end)
		defer cancel()
		rec, err := caller.Sync(within, env, e, d.clock())
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			// The review's time was over before the extension could be asked: while this sync waited
			// for another command's, or with an extension earlier in the chain. A call that the time
			// cut off comes back as a call that failed, and is not this case.
			rec.TriedAt = d.clock().UTC().Format(time.RFC3339)
			rec.LastError = "the " + reviewRefreshTime.String() + " that a review gives the refresh of its flavor were over before this extension could be asked"
			return rec, true
		}
		return refreshed(last, rec, err)
	}
}

// refreshed is what a review's refresh makes of a sync: the record that the review goes on with, and whether
// Coverage has something to say of the refresh. A sync that failed says so with the record that it gave,
// which holds the failure: a call that did not answer, an extension of another API version, a record that
// could not be written, and a lock that other commands held for as long as the sync could wait. A sync
// whose lock another command took over gives the record that the other command left.
func refreshed(last, rec extension.Record, err error) (extension.Record, bool) {
	var failed *extension.Failed
	var bad *extension.Fault
	var notRecorded *extension.NotRecorded
	var busy *extension.Busy
	var overtaken *extension.Overtaken
	if err != nil && !errors.As(err, &failed) && !errors.As(err, &bad) && !errors.As(err, &notRecorded) && !errors.As(err, &busy) && !errors.As(err, &overtaken) {
		// It provides no flavor, or the record cannot be read: the chain's own check says which.
		return last, false
	}
	if err != nil && rec == (extension.Record{}) {
		// The sync gave no record at all, as where the record's file could not be read at that moment.
		// The review goes on with the record that it read before the refresh: with none, it would stop
		// and say that the extension has given no folder yet, which is not what happened.
		return last, false
	}
	return rec, true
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
It records the program's full path: a name with no folder is looked up on PATH now, once.
It asks describe first, and records nothing when the program does not answer.
For an extension that supplies a flavor it then asks for the flavor's folder.
The same name again replaces the program. A name that a gadfly command has is refused, and so is bot.
Exits 1 when the extension was registered and its flavor's folder did not come.`,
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
			// The registry holds the program's full path, found now. Each later call starts that file,
			// whatever the PATH and the working folder of the caller are.
			entry, err := extension.Locate(deps.Run, entry)
			if err != nil {
				return extensionError(err)
			}
			caller, err := deps.extensionCaller()
			if err != nil {
				return extensionError(err)
			}
			// The calls run in the configuration folder, which a first registration makes.
			if filepath.IsAbs(caller.Dir) {
				if err := os.MkdirAll(caller.Dir, 0o755); err != nil {
					return fault("the configuration folder "+caller.Dir+" cannot be made: "+err.Error(), "")
				}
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
			synced, rec, failed := deps.syncOne(cmd.Context(), caller, entry)
			if synced != "" {
				lines = append(lines, "  "+strings.TrimPrefix(synced, entry.Name+": "))
			}
			if _, err := fmt.Fprintln(deps.Stdout, strings.Join(lines, "\n")); err != nil {
				return err
			}
			if failed {
				// The extension is registered, and its flavor is not what was asked for: a setup that
				// reads the status has to hear that.
				if rec.Folder == "" {
					deps.warn("the extension %s is registered with no flavor folder: `gadfly extension sync` asks it again", entry.Name)
				}
				return &Error{Kind: Refused}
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
					lines = append(lines, "  flavor: "+rec.Folder+", synced "+rec.SyncedAt+" at version "+orNone(rec.ExtensionVersion))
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
Exits 1 when a flavor was not refreshed, whatever the reason.`,
		Args: cobra.NoArgs,
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			lines, failed, err := deps.syncExtensions(cmd.Context(), false)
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

// shortcuts returns one command for each registered extension whose name no gadfly command has, and that is
// not retired:
// `gadfly <name> <command>` is `gadfly extension run <name> <command>`. A registry that cannot be read
// gives no shortcut and its error, which is said as a warning, so that one bad file does not stop every
// command.
func (d Deps) shortcuts(builtins []string) ([]*cobra.Command, error) {
	entries, err := extension.List(d.extensionEnv())
	if err != nil {
		return nil, err
	}
	var out []*cobra.Command
	for _, e := range entries {
		if slices.Contains(builtins, e.Name) || slices.Contains(extension.Retired, e.Name) {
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
	return out, nil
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

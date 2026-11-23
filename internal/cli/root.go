// Package cli holds gadfly's commands, one file for each, and the rules that they share: how a command is wired
// to the process, and how an error becomes an exit status.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	shipped "github.com/secondshift-labs/gadfly"
	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/flavor"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/style"
)

// version is the binary's version. The build sets it from the tag, and a build that does not set it reports dev.
var version = "dev"

// pluginVersion is the plugin's version at build time, which the build reads from package.json. It is three
// numbers in every build that the build task or a release makes. Every comparison of major versions uses it,
// because version is not three numbers in a build from a clone.
var pluginVersion = ""

// Deps is what a command needs from the process that runs it. A test supplies its own.
type Deps struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Run starts every child process.
	Run proc.Runner
	// IsTerminal reports whether a person is at both the input and the output.
	IsTerminal func() bool
	// StdoutIsTerminal and StderrIsTerminal report whether each output is a terminal, which is when its lines
	// get color. Nil means that it is not.
	StdoutIsTerminal func() bool
	StderrIsTerminal func() bool
	// LookupEnv returns an environment variable's value and whether it is set. Nil means that none is set.
	LookupEnv func(name string) (string, bool)
	// Home is the user's home folder.
	Home string
	// Executable returns the path of the binary that runs, which an update replaces. Nil means os.Executable.
	Executable func() (string, error)
	// GOOS and GOARCH, when set, replace the platform that this binary was built for, so that a test can
	// act as another one.
	GOOS, GOARCH string
	// Now is the present time. Nil means time.Now. A test supplies its own, for a command that prints a time.
	Now func() time.Time
	// EditSettings opens the interactive editor of the settings. Nil means the real one. A test supplies its
	// own, because the real one needs a terminal.
	EditSettings func(env settings.Env, st style.Style, in io.Reader, out io.Writer) error
	// Version and PluginVersion, when set, replace the values that the build stamped, so that a test can act as
	// a release.
	Version       string
	PluginVersion string
}

// Process wires the commands to this process.
func Process() Deps {
	// With no home folder, the settings and the state resolve under the working folder, and the commands say
	// where they looked.
	home, _ := os.UserHomeDir()
	return Deps{
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		Run:       proc.OS{},
		LookupEnv: os.LookupEnv,
		Home:      home,
		IsTerminal: func() bool {
			return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
		},
		StdoutIsTerminal: func() bool { return term.IsTerminal(int(os.Stdout.Fd())) },
		StderrIsTerminal: func() bool { return term.IsTerminal(int(os.Stderr.Fd())) },
	}
}

func (d Deps) version() string {
	if d.Version != "" {
		return d.Version
	}
	return version
}

// settingsEnv is what the settings read from the process.
// The flavor that the settings choose gives its defaults to every key that no variable and no file sets, so
// each command reads them. A flavor has to support the major version of the plugin that this binary was
// built with.
func (d Deps) settingsEnv() settings.Env {
	return settings.Env{Lookup: d.LookupEnv, Home: d.Home, Flavor: flavor.SettingsDefaults(flavor.Major(d.pluginVersion()))}
}

// pluginVersion is the version of the plugin that this binary was built with: the one that the build
// stamped, or else the one of the package.json that the binary carries, for a build that stamped none.
func (d Deps) pluginVersion() string {
	if d.PluginVersion != "" {
		return d.PluginVersion
	}
	if pluginVersion != "" {
		return pluginVersion
	}
	return shipped.PluginVersion()
}

// Execute runs the command that args name and returns the exit status: 0 when the command did what was asked,
// 1 for a failed check or a refusal, 2 for wrong arguments and 3 for a fault.
func Execute(deps Deps, args []string) int {
	root := newRoot(deps)
	root.SetArgs(args)
	stderr, flush := painted(deps.Stderr, deps.styleFor(deps.StderrIsTerminal), paintLabel)
	ctx := context.Background()
	cmd, err := root.ExecuteContextC(ctx)
	// A registry of extensions that cannot be read took the shortcuts away. That is a warning for every
	// command but one that says it itself: a command whose own error it is, and doctor, which has a row
	// for it.
	if msg := root.Annotations[registryFault]; msg != "" && !saysRegistryFault(cmd, err, msg) {
		deps.warn("%s", msg)
		if fix := root.Annotations[registryFix]; fix != "" {
			warned, flushWarned := painted(deps.Stderr, deps.styleFor(deps.StderrIsTerminal), paintLabel)
			_, _ = fmt.Fprintf(warned, "fix: %s\n", fix)
			flushWarned()
		}
	}
	status := report(stderr, err)
	// The error's lines go out whole before the notice, which is written to the same stream.
	flush()
	notice(ctx, deps, cmd)
	return status
}

// registryFault is the annotation of the first command that holds why the registry of extensions could not
// be read, and registryFix what mends it. saysRegistry marks a command that has reported such a registry in
// its own output. A command sets it as it runs, at the step that does the reporting, so that a command which
// stopped before that step still gets the warning.
const (
	registryFault = "gadfly/registry-fault"
	registryFix   = "gadfly/registry-fix"
	saysRegistry  = "gadfly/says-registry"
)

// saidRegistry marks a command as one that has reported a registry which cannot be read.
func saidRegistry(cmd *cobra.Command) {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[saysRegistry] = "true"
}

// saysRegistryFault reports whether the command that ran has said that the registry cannot be read: its own
// error is that one, or the command reports the registry itself.
func saysRegistryFault(cmd *cobra.Command, err error, msg string) bool {
	var e *Error
	if errors.As(err, &e) && e.Msg == msg {
		return true
	}
	return cmd != nil && cmd.Annotations[saysRegistry] == "true"
}

// The groups that the first command's help lists the commands under.
const (
	setup        = "setup"
	pullRequests = "pull-requests"
	orcaBot      = "bot"
	skillGuides  = "skills"
	extensions   = "extensions"
)

// The help lists commands and flags in the order that the code adds them, which is the order to read them
// in, and not by the alphabet. cobra keeps that choice in one variable for the whole process, so it is set
// once, and not by each command line that is built.
func init() { cobra.EnableCommandSorting = false }

func newRoot(deps Deps) *cobra.Command {
	root := &cobra.Command{
		Use:   "gadfly",
		Short: "The command-line program of the gadfly review skills",
		Long: `Run gadfly doctor first. It says what this machine is missing, and how to mend each gap.
gadfly skills get gadfly-cli prints a guide that describes each command at length.`,
		Version: deps.version(),
		// Each error is printed once, by Execute, in gadfly's own two lines.
		SilenceErrors: true,
		SilenceUsage:  true,
		// No Args rule here: with none, cobra itself refuses a first word that names no command.
		// cobra's own completion command stays off: gadfly has one of its own, with a help page in the
		// shape of every other.
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
	}
	root.SetIn(deps.Stdin)
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	root.SetVersionTemplate("gadfly {{.Version}}\n")
	// The first command's help lists every command under the heading of its group.
	// The bot's commands have a heading of their own: they manage an Orca bot, and a person who reviews
	// by hand never needs one of them.
	root.AddGroup(&cobra.Group{ID: setup, Title: "Setup:"}, &cobra.Group{ID: pullRequests, Title: "Pull requests:"},
		&cobra.Group{ID: orcaBot, Title: "Bot:"}, &cobra.Group{ID: skillGuides, Title: "Skills:"})
	// builtins holds the names of gadfly's own commands, once they are added. No extension can have one of
	// them as its name, and an extension gets a shortcut only under a name that none of them has.
	var builtins []string
	for _, group := range []struct {
		id       string
		commands []*cobra.Command
	}{
		{setup, []*cobra.Command{newDoctor(deps), newSettings(deps), newFlavor(deps), newExtension(deps, func() []string { return builtins }),
			newUpdate(deps), newCompletion(deps)}},
		{pullRequests, []*cobra.Command{newQueue(deps), newBatch(deps), newSweep(deps)}},
		{orcaBot, []*cobra.Command{newBot(deps)}},
		{skillGuides, []*cobra.Command{newSkills(deps), newMethod(deps)}},
	} {
		for _, cmd := range group.commands {
			cmd.GroupID = group.id
			root.AddCommand(cmd)
		}
	}
	builtins = builtinsOf(root)
	// Each registered extension is a command of its own, under a heading of its own. A registry that cannot
	// be read gives none, and Execute says so once the command has run.
	shortcuts, err := deps.shortcuts(builtins)
	if err != nil {
		root.Annotations = map[string]string{registryFault: err.Error()}
		var bad *extension.Fault
		if errors.As(err, &bad) {
			root.Annotations[registryFix] = bad.Fix
		}
	}
	if len(shortcuts) > 0 {
		root.AddGroup(&cobra.Group{ID: extensions, Title: "Extensions:"})
		for _, cmd := range shortcuts {
			cmd.GroupID = extensions
			root.AddCommand(cmd)
		}
	}
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) { deps.help(cmd) })
	completes(root)
	return root
}

// run wraps a command's function so that every error it returns has a kind. An error with none is a fault.
func run(f func(cmd *cobra.Command, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		err := f(cmd, args)
		if err == nil {
			return nil
		}
		var e *Error
		if errors.As(err, &e) {
			return e
		}
		return fault(err.Error(), "")
	}
}

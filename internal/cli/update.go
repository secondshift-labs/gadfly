package cli

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/doctor"
	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/update"
)

// noNotice marks a command that prints no notice of a newer release after its own output. noUpdate marks
// one after which gadfly does not look for a release at all, and so starts no update in the background.
const (
	noNotice = "no-notice"
	noUpdate = "no-update"
)

func newUpdate(deps Deps) *cobra.Command {
	var check, plugins, finish bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Install the latest release of gadfly and its plugin",
		Long: `The setting update.version holds this machine at one release.
A release is checked first: its checksum, on macOS its signer, and its attestation when it has one.
The binary before it is kept beside the new one as gadfly.previous, and comes back when the new one fails.
With nothing newer, update only brings each harness's plugin to this binary's version.
--check is the precheck of the daily automation. It exits 0 on an error too, so that a fault never skips a run.
Exits 0 when done, 1 for a refusal or a plugin that was not installed, and 3 for a fault.`,
		Args: cobra.NoArgs,
		// The command is the update. One that started another in the background would wait for itself.
		Annotations: map[string]string{noNotice: "true", noUpdate: "true"},
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			if n := count(check, plugins, finish); n > 1 {
				return usage("--check and --plugins are each used alone")
			}
			env := deps.updateEnv()
			switch {
			case check:
				return updateCheck(cmd.Context(), deps, env)
			case plugins:
				return updatePlugins(cmd.Context(), env)
			case finish:
				// The update that started this binary is the first command, and says a registry of
				// extensions that cannot be read. This one would say it a second time.
				saidRegistry(cmd)
				// With nobody at a terminal, such as under the daily automation, whose report holds only the
				// last line of the update, the next command at a terminal says that gadfly updated itself.
				// What records it reads the state first, before the steps.
				record := env.RecordUnwatched()
				err := updateFinish(cmd.Context(), deps, env)
				deps.warnBotHandover()
				if deps.IsTerminal == nil || !deps.IsTerminal() {
					record()
				}
				return err
			}
			result, err := update.Install(cmd.Context(), env)
			if err != nil {
				return updateError(err)
			}
			if result.Installed {
				// The new binary did the steps that follow, and printed their lines.
				_, err = fmt.Fprintf(deps.Stdout, "updated gadfly from %s to %s\n", result.From, result.To)
				return err
			}
			if result.Replaced {
				// The other update did the steps that follow too, with the binary that it installed. This
				// process is the older binary, and would put the plugin back at its own version.
				_, err = fmt.Fprintln(deps.Stdout, "another update replaced gadfly while this one waited for the lock; nothing was installed")
				return err
			}
			err = updateFinish(cmd.Context(), deps, env)
			if err == nil {
				_, err = fmt.Fprintf(deps.Stdout, "gadfly %s is the release for this machine; no binary was installed\n", result.From)
			}
			deps.warnBotHandover()
			return err
		}),
	}
	cmd.Flags().BoolVar(&check, "check", false, "Exit 0 when a release is there to install, and 1 when there is nothing to do")
	cmd.Flags().BoolVar(&plugins, "plugins", false, "Install the plugin at this binary's version in each harness, and no binary")
	cmd.Flags().BoolVar(&finish, "finish", false, "do the steps that follow a new binary")
	// The binary that was just installed is started with it. A person has no use for it.
	_ = cmd.Flags().MarkHidden("finish")
	return cmd
}

func count(flags ...bool) int {
	n := 0
	for _, f := range flags {
		if f {
			n++
		}
	}
	return n
}

// updateEnv is what an update reads from this process.
func (d Deps) updateEnv() update.Env {
	goos, goarch := d.GOOS, d.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	// An update does not stop on a flavor that cannot be read. A new major release would otherwise stop
	// half way, on a flavor that supports the old one. It runs without the flavor's defaults, and its last
	// step says that the flavor could not be resolved.
	return update.Env{Run: d.Run, Settings: d.settingsEnv().Lenient(nil), Version: d.version(), GOOS: goos, GOARCH: goarch, Executable: d.Executable, Out: d.Stdout,
		Handover: d.botHandover}
}

// updateCheck is the daily precheck. No error inside gadfly may skip a run, so every error is printed and the
// status is 0, which lets the run go ahead and meet the same error where a person reads it.
func updateCheck(ctx context.Context, deps Deps, env update.Env) error {
	seconds := 45
	if s, err := settings.Load(env.Settings); err == nil {
		if n, err := s.Int("update.checkSeconds"); err == nil {
			seconds = n
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	// With precheck in the setting extensions.syncOn, which is the default, each extension is asked for its
	// flavor first. On a machine where an automation runs this check every day, a flavor is then as old as
	// the last day of its schedule. The sync gets two thirds of the check's time at most, so that the decision below keeps
	// the rest, and a sync that fails or runs out changes nothing of the answer.
	syncCtx, stop := context.WithTimeout(ctx, time.Duration(seconds)*time.Second*2/3)
	asked := deps.syncWhen(syncCtx, extension.OnPrecheck)
	stop()
	if asked {
		// The folder that a review of the flavor reads is written now, from what the extensions gave. On
		// a day with no release the run stops at this precheck, and a review in Codex cannot write the
		// folder itself. A flavor that cannot be resolved is not said here: a review says it.
		_, _ = deps.flavorAhead()
	}
	due, err := update.Check(ctx, env)
	if err != nil {
		stderr, flush := painted(deps.Stderr, deps.styleFor(deps.StderrIsTerminal), paintLabel)
		_, _ = fmt.Fprintf(stderr, "error: %s\n", err)
		flush()
		return nil
	}
	if due.Install {
		return nil
	}
	return &Error{Kind: Refused}
}

// updateFinish does the steps that follow a binary: the plugin in each harness, and then the extensions. A
// harness that failed does not stop the extensions' step, and its status is the one that counts.
func updateFinish(ctx context.Context, deps Deps, env update.Env) error {
	plugins := updatePlugins(ctx, env)
	// An update always asks each extension for its flavor. One that does not answer is said in a line, and
	// stops nothing: the folder of its last answer is kept.
	if lines, _, err := deps.syncExtensions(ctx, false); err != nil {
		if !deps.isRegistryFault(err) {
			deps.warn("the extensions were not asked for their flavors: %s", err)
		}
	} else if len(lines) > 0 {
		_, _ = fmt.Fprintln(deps.Stdout, strings.Join(lines, "\n"))
	}
	// The folder that a review of the flavor reads is written now, from this binary's copy of the default
	// flavor's files, so that the first review after an update finds it there.
	deps.flavorAheadQuietly()
	return plugins
}

// warnBotHandover ends an update with one warning on a machine whose Orca bot, which `gadfly bot` set up, waits
// for orca-bots to take it over. An update that installed a binary says it from that binary's --finish, so it
// is said once.
func (d Deps) warnBotHandover() {
	if text := d.botHandover(); text != "" {
		d.warn("%s", text)
	}
}

// botHandover is the sentence that the warning of an update and the notice of an update in the background
// say, or no text. doctor.BotHandover holds when it is said, and what to run.
func (d Deps) botHandover() string {
	if text := doctor.BotHandover(d.settingsEnv()); text != "" {
		return "gadfly bot moved to orca-bots, and " + text
	}
	return ""
}

// updatePlugins brings the plugin in each harness to this binary's version. A harness that failed has
// printed its line, so the status alone says so.
func updatePlugins(ctx context.Context, env update.Env) error {
	failed, err := update.Plugins(ctx, env)
	if err != nil {
		return updateError(err)
	}
	if failed > 0 {
		return &Error{Kind: Refused}
	}
	return nil
}

// updateError gives a kind to an error of the update package: a refusal exits 1 with its two lines, a step
// that printed its own lines keeps its status, and anything else is a fault.
func updateError(err error) error {
	var refusal *update.Refusal
	if errors.As(err, &refusal) {
		return refused(refusal.Msg, refusal.Fix)
	}
	var exit *update.Exit
	if errors.As(err, &exit) {
		if exit.Status == int(Refused) || exit.Status == int(Usage) {
			return &Error{Kind: Kind(exit.Status)}
		}
		return &Error{Kind: Fault}
	}
	return err
}

// notice does what follows a command about releases, after the command's own output. It looks for a newer
// release, and with the setting update.auto it starts the update in the background. It prints its lines on
// stderr only when stderr is a terminal, and never after a command that is marked as printing none. After
// a command that is marked noUpdate it does nothing at all.
func notice(ctx context.Context, deps Deps, cmd *cobra.Command) {
	// A shell asks what can follow at each press of the tab key. That is no command that a person ran.
	if cmd == nil || cmd.Annotations[noUpdate] != "" || completing(cmd) {
		return
	}
	// gadfly with no command is `gadfly --version` and `gadfly --help`. An update runs the binary with
	// --version, the old one too, to see that it works. A look there would start a second update inside
	// the first.
	if !cmd.HasParent() {
		return
	}
	tell := cmd.Annotations[noNotice] == "" && deps.StderrIsTerminal != nil && deps.StderrIsTerminal()
	env := deps.updateEnv()
	env.Out = nil
	st := deps.styleFor(deps.StderrIsTerminal)
	for _, line := range update.AfterCommand(ctx, env, tell) {
		_, _ = fmt.Fprintf(deps.Stderr, "%s %s\n", st.Paint(st.Accent, "notice:"), line)
	}
}

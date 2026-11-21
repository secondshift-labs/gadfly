package cli

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/update"
)

// noNotice marks a command that prints no notice of a newer release after its own output.
const noNotice = "no-notice"

func newUpdate(deps Deps) *cobra.Command {
	var check, plugins, finish bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Install the latest release of gadfly and its plugin",
		Long: `update installs the latest release of gadfly over the one that runs, and then the plugin at the same release
in each harness. The setting update.version holds this machine at one release.

It checks a release before it installs it: the archive against the release's checksums, on macOS the Developer
ID against the running binary's, and the attestation when the release has one. It runs the new binary before
the swap, keeps the previous one beside it as gadfly.previous, and puts that one back when the new binary fails
in its place.

With nothing newer, it only brings the plugin in each harness to this binary's version.

It exits 0 when it did that, 1 when it refused or a harness's plugin was not installed, and 3 for a fault.

--check is the precheck of the daily automation. It exits 0 when a release is there to install, and also on
any error, so that a fault never skips a run. It exits 1 when there is nothing to do.`,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{noNotice: "true"},
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			if n := count(check, plugins, finish); n > 1 {
				return usage("--check and --plugins are each used alone")
			}
			env := deps.updateEnv()
			switch {
			case check:
				return updateCheck(cmd.Context(), deps, env)
			case plugins, finish:
				return updatePlugins(cmd.Context(), env)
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
			if err := updatePlugins(cmd.Context(), env); err != nil {
				return err
			}
			_, err = fmt.Fprintf(deps.Stdout, "gadfly %s is the release for this machine; no binary was installed\n", result.From)
			return err
		}),
	}
	cmd.Flags().BoolVar(&check, "check", false, "exit 0 when a release is there to install or on any error, and 1 when there is nothing to do")
	cmd.Flags().BoolVar(&plugins, "plugins", false, "install the plugin at this binary's version into each harness, and download no binary")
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
	return update.Env{Run: d.Run, Settings: d.settingsEnv(), Version: d.version(), GOOS: goos, GOARCH: goarch, Executable: d.Executable, Out: d.Stdout}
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

// notice prints, on stderr, that a newer release exists. It runs after a command's own output, only when
// stderr is a terminal, and never after a command that is marked as printing none.
func notice(ctx context.Context, deps Deps, cmd *cobra.Command) {
	if cmd == nil || cmd.Annotations[noNotice] != "" || deps.StderrIsTerminal == nil || !deps.StderrIsTerminal() {
		return
	}
	env := deps.updateEnv()
	env.Out = nil
	if line := update.Notice(ctx, env); line != "" {
		st := deps.styleFor(deps.StderrIsTerminal)
		_, _ = fmt.Fprintf(deps.Stderr, "%s %s\n", st.Paint(st.Accent, "notice:"), line)
	}
}

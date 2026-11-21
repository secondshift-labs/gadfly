package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/doctor"
)

func newDoctor(deps Deps) *cobra.Command {
	var (
		fix    bool
		target string
	)
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check what this machine is missing for gadfly",
		Long: `doctor checks what this machine is missing for gadfly.

It prints one line for each check: ok, gap, skip or note, the check's id and what it looked for. A gap is followed
by an "error:" line and a "fix:" line. A check is skipped when the check that it depends on has a gap.

It exits 0 when no check has a gap, 1 when one has, 2 for wrong arguments, and 3 when a program that is present
fails in a way that its check does not expect.`,
		Args: cobra.NoArgs,
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			env := doctor.Env{Run: deps.Run, Version: deps.version(), PluginVersion: deps.pluginVersion(), Settings: deps.settingsEnv()}
			// A wrong name is refused before anything is installed.
			if err := doctor.CheckTarget(target); err != nil {
				return usage(err.Error())
			}
			if fix {
				if err := doctor.Fix(cmd.Context(), deps.Stdout, env, deps.IsTerminal()); err != nil {
					var refusal *doctor.Refusal
					if errors.As(err, &refusal) {
						return refused(refusal.Msg, refusal.Fix)
					}
					var f *doctor.Fault
					if errors.As(err, &f) {
						return fault(f.Msg, f.Fix)
					}
					return err
				}
			}
			out, flush := painted(deps.Stdout, deps.styleFor(deps.StdoutIsTerminal), paintDoctor)
			gaps, err := doctor.Run(cmd.Context(), out, env, target)
			flush()
			if err != nil {
				var f *doctor.Fault
				if errors.As(err, &f) {
					return fault(f.Msg, f.Fix)
				}
				return err
			}
			if gaps > 0 {
				// The gaps are printed already, each with its two lines.
				return &Error{Kind: Refused}
			}
			return nil
		}),
	}
	cmd.Flags().BoolVar(&fix, "fix", false, "install loupe when it is missing, then run the checks; needs a terminal")
	cmd.Flags().StringVar(&target, "for", "", "run only the checks that one skill needs, or the bot")
	return cmd
}

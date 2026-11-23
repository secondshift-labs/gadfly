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
		Short: "Check what this machine is missing for the skills",
		Long: `Each line is ok, gap, skip or note, then the check and what it looked for.
A gap is followed by an error line and a fix line.
--fix needs a terminal.
Exits 0 with no gap, 1 with a gap, 2 for wrong arguments, and 3 for a fault.`,
		Args: cobra.NoArgs,
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			env := doctor.Env{Run: deps.Run, Version: deps.version(), PluginVersion: deps.pluginVersion(), Settings: deps.settingsEnv(),
				Now: deps.Now, Builtins: builtinsOf(cmd.Root())}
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
			// The rows hold one for a registry of extensions that cannot be read, so the first command's
			// warning of it is left out from here on.
			saidRegistry(cmd)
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
	cmd.Flags().BoolVar(&fix, "fix", false, "Install loupe when it is missing, then run the checks")
	cmd.Flags().StringVar(&target, "for", "", "Run only the checks that one skill needs, or bot")
	names(cmd.Flags(), "for", "skill")
	return cmd
}

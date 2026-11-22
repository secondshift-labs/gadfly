package cli

import (
	"github.com/spf13/cobra"
)

// newSweep is `gadfly sweep`, which is `gadfly batch sweep` under a shorter name: the hourly automation and
// its precheck call it.
func newSweep(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:                "sweep",
		Short:              "Tidy up after earlier reviews, and plan what the review queue holds",
		Long:               sweepNotes + "\nIt is gadfly batch sweep, under a shorter name.",
		Example:            "gadfly sweep --dry-run\ngadfly sweep --check --timing\ngadfly sweep --quiet-repeats",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		ValidArgsFunction:  batchWords(false),
		RunE: func(cmd *cobra.Command, args []string) error {
			return deps.batchRun(cmd, append([]string{"sweep"}, args...))
		},
	}
	define(cmd.Flags(), sweepFlags)
	return cmd
}

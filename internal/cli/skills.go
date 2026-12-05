package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/skills"
)

const skillsNotes = `A skill's file in a harness is a stub. It sends the agent here for the guide.
So the guide that an agent follows is the guide of the gadfly that it runs.
These commands read the binary alone: no file, no setting and no other program.`

const skillsExamples = `gadfly skills list
gadfly skills get gadfly-pr-queue`

func newSkills(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "skills",
		Short:   "Read the guides of gadfly's skills, as this version has them",
		Long:    skillsNotes,
		Example: skillsExamples,
		// The command holds two commands and does nothing itself. With a rule for its words and a function
		// to run, a word that names no command is a usage error, and not a help page with status 0.
		Annotations: map[string]string{holdsCommands: "true", noNotice: "true", noUpdate: "true"},
		Args:        cobra.NoArgs,
		RunE:        func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "List the guides that this gadfly carries",
			// No look for a newer release: that reads the settings and can call GitHub, and these commands
			// read the binary alone.
			Annotations: map[string]string{noNotice: "true", noUpdate: "true"},
			Args:        cobra.NoArgs,
			RunE: run(func(*cobra.Command, []string) error {
				guides, err := skills.All()
				if err != nil {
					return guideFault(err)
				}
				rows := make([][2]string, 0, len(guides))
				width := 0
				for _, g := range guides {
					rows = append(rows, [2]string{g.Name, g.Summary})
					width = max(width, len(g.Name))
				}
				var b strings.Builder
				for _, r := range rows {
					fmt.Fprintf(&b, "%-*s  %s\n", width, r[0], r[1])
				}
				_, err = fmt.Fprint(deps.Stdout, b.String())
				return err
			}),
		},
		&cobra.Command{
			Use:   "get <name>",
			Short: "Print a skill's guide as Markdown",
			Long: `The first line starts with ` + skills.StartPrefix + `, and the last with ` + skills.EndPrefix + `.
Output without both was cut short. The last line names the gadfly that printed the guide.`,
			Example:           `gadfly skills get gadfly-review-pr`,
			Annotations:       map[string]string{noNotice: "true", noUpdate: "true"},
			ValidArgsFunction: skillNames,
			Args: func(_ *cobra.Command, args []string) error {
				if len(args) != 1 {
					return &Error{Kind: Usage, Msg: "skills get takes the name of one skill, and got " + fmt.Sprint(len(args)),
						Fix: "gadfly skills list prints the names"}
				}
				return nil
			},
			RunE: run(func(_ *cobra.Command, args []string) error {
				guide, err := skills.Get(args[0])
				var unknown *skills.Unknown
				if errors.As(err, &unknown) {
					return &Error{Kind: Usage, Msg: unknown.Error(), Fix: "gadfly skills list prints the names"}
				}
				if err != nil {
					return guideFault(err)
				}
				_, err = fmt.Fprint(deps.Stdout, guide.Print(deps.version()))
				return err
			}),
		},
	)
	return cmd
}

// guideFault is a guide in the binary that cannot be read. A test reads every guide, so a release has none.
func guideFault(err error) error {
	return fault("a guide in this gadfly cannot be read: "+err.Error(), "report it at https://github.com/secondshift-labs/gadfly/issues")
}

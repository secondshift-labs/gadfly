package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/queue"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The queue is a port of the queue skill's script. What it prints for the recorded queue is what the script
// printed. Its
// command line is gadfly's own: the script had one verb for each section as JSON and another for the report,
// and here the section is a word and the form is a flag.

// queueNotes are the notes of the queue's help. The guide gadfly-cli describes the command at length.
const queueNotes = `requested lists what waits on your review, and mine lists your own. With no word, both.
The organizations come from the setting orgs, or from GITHUB_ORGS. With none, queue stops.
The setting queue.exclude lists what to leave out on every run, such as author:app/renovate.
A line that starts with NOTE-PENDING marks an entry whose diff is worth a read.
Exits 0 when it printed the queue, 1 with one pr-queue: line when it could not, and 2 for wrong arguments.`

const queueExamples = `gadfly queue
gadfly queue requested --format json
gadfly queue mine --exclude is:draft`

// queueFormats are the forms that the queue prints in, the default first.
var queueFormats = []string{"markdown", "json"}

// queueSections maps each word that says which part of the queue to print onto the queue package's name for
// that part, which is the script's. The JSON keeps the script's key, reviews, for the first: other programs
// read it by that name.
var queueSections = map[string]string{"requested": "reviews", "mine": "mine", "all": "all"}

// queueFail prints a failure of the queue as the script printed it, and gives the status 1.
func (d Deps) queueFail(msg string) error {
	_, _ = fmt.Fprintf(d.Stderr, "pr-queue: %s\n", msg)
	return &Error{Kind: Refused}
}

// queueError turns an error of the queue package into the script's line.
func (d Deps) queueError(err error) error {
	var f *queue.Failure
	if errors.As(err, &f) {
		return d.queueFail(f.Msg)
	}
	return d.queueFail(err.Error())
}

func (d Deps) queueEnv() queue.Env {
	return queue.Env{Run: d.Run, Settings: d.settingsEnv(), Version: d.version(), Now: d.Now}
}

func newQueue(deps Deps) *cobra.Command {
	var format string
	var exclude []string
	cmd := &cobra.Command{
		Use:               "queue [requested|mine|all]",
		Short:             "Show the pull requests that wait on you, and your own that need you",
		Long:              queueNotes,
		Example:           queueExamples,
		ValidArgsFunction: words("requested", "mine", "all"),
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usage("queue takes one word, requested, mine or all, and got " + fmt.Sprint(len(args)))
			}
			return nil
		},
		RunE: run(func(cmd *cobra.Command, args []string) error {
			word := "all"
			if len(args) == 1 {
				word = args[0]
			}
			// Both are checked before anything is asked of GitHub.
			section, known := queueSections[word]
			if !known {
				return usage("queue takes requested, mine or all, and got '" + word + "'")
			}
			if !slices.Contains(queueFormats, format) {
				return usage("--format takes markdown or json, and got '" + format + "'")
			}
			for _, q := range exclude {
				if err := settings.Qualifier(q); err != nil {
					return usage("--exclude: " + err.Error())
				}
			}
			env := deps.queueEnv()
			env.Exclude = exclude
			if format == "markdown" {
				text, err := queue.Report(cmd.Context(), env, section)
				if err != nil {
					return deps.queueError(err)
				}
				_, err = fmt.Fprint(deps.Stdout, text)
				return err
			}
			get := map[string]func(context.Context, queue.Env) (*queue.Queue, error){
				"reviews": queue.Reviews, "mine": queue.Mine, "all": queue.All,
			}[section]
			q, err := get(cmd.Context(), env)
			if err != nil {
				return deps.queueError(err)
			}
			_, err = deps.Stdout.Write(q.JSON())
			return err
		}),
	}
	cmd.Flags().StringVar(&format, "format", queueFormats[0], "Print markdown to show as it is, or JSON for another program")
	names(cmd.Flags(), "format", "markdown|json")
	cmd.Flags().StringArrayVar(&exclude, "exclude", nil, "Leave out the pull requests that match a search qualifier, for this run")
	names(cmd.Flags(), "exclude", "qualifier")
	cmd.AddCommand(&cobra.Command{
		Use:   "preflight",
		Short: "Check gh's login and the organizations that the queue searches",
		Long:  "Prints who gh is logged in as, this gadfly's version, and the organizations, with where that list came from.",
		Args:  cobra.NoArgs,
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			line, err := queue.Preflight(cmd.Context(), deps.queueEnv())
			if err != nil {
				return deps.queueError(err)
			}
			_, err = fmt.Fprint(deps.Stdout, line)
			return err
		}),
	})
	return cmd
}

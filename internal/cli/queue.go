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

// The queue is a port of the queue skill's script. What it prints is the script's, byte for byte. Its
// command line is gadfly's own: the script had one verb for each section as JSON and another for the report,
// and here the section is a word and the form is a flag.

const queueLong = `queue answers two questions about pull requests, from GitHub and fixed rules:

  1. Which pull requests in your organizations wait on your review, and did anything change since you last
     looked at each one?
  2. Which of your own open pull requests need something from you now?

The word says which: requested, for the first, mine, for the second, or all for both, which is what no word
means. The first holds every pull request that asks for your review, and also each one that you reviewed or
commented on without being asked. It reads no diff and judges no change.

The organizations come from the setting orgs, or from GITHUB_ORGS. The list is the boundary of the search and
has no default: with none, queue stops and says how to set one.

It prints markdown, to show as it is. A line that starts with NOTE-PENDING marks an entry whose diff is worth
a read. --format json prints the same queue for another program.

It needs gh, logged in with the read:org and repo scopes. It exits 0 when it printed the queue, 1 with one
line that starts with "pr-queue:" when it could not, and 2 for wrong arguments.`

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
		Use:   "queue [requested|mine|all]",
		Short: "Show the pull requests that wait on you, and your own that need you",
		Long:  queueLong,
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
	cmd.Flags().StringVar(&format, "format", queueFormats[0], "the form to print: markdown, to show as it is, or json, for another program")
	cmd.Flags().StringArrayVar(&exclude, "exclude", nil, "leave out the pull requests that match a search qualifier, such as author:app/renovate, for this run")
	cmd.AddCommand(&cobra.Command{
		Use:   "preflight",
		Short: "Check gh's login and the organizations that the queue searches",
		Long: `preflight checks what the queue needs, and prints one line: who gh is logged in as, which gadfly this is, and
the organizations that the queue searches, with where that list came from. A queue that looks wrong can then
be traced to its list.`,
		Args: cobra.NoArgs,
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

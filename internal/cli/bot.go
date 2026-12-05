package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/bot"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

const botNotes = `The bot runs the review sweep every hour, and gadfly update once a day.
Orca makes a bot only from its own app, so that step is yours: gadfly bot print setup says how.
gadfly never changes a schedule, turns an automation on or off, or touches the bot's own files.
Exits 0 when done, 1 for a refusal, such as a bot that is not there, and 3 for a fault.`

const botExamples = `gadfly bot print setup
gadfly bot setup
gadfly bot status`

// botEnv is what the bot commands read from the process.
func (d Deps) botEnv() bot.Env {
	return bot.Env{Run: d.Run, Settings: d.settingsEnv(), Out: d.Stdout, Executable: d.Executable, Version: d.version()}
}

// botError gives a kind to an error of the bot package: a refusal exits 1 with its two lines, a setting that
// cannot be read is the settings' own error, and anything else is a fault.
func botError(err error) error {
	var refusal *bot.Refusal
	if errors.As(err, &refusal) {
		return refused(refusal.Msg, refusal.Fix)
	}
	return settingsError(err)
}

func newBot(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "bot",
		Short:   "Manage the Orca bot that runs the review sweep",
		Long:    botNotes,
		Example: botExamples,
		// The command holds four commands and does nothing itself. With a rule for its words and a function
		// to run, a word that names no command is a usage error, and not a help page with status 0.
		Annotations: map[string]string{holdsCommands: "true"},
		Args:        cobra.NoArgs,
		RunE:        func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "status",
			Short: "Show the bot, its automations, and how often the precheck skipped a run",
			Long: `It only reads. For each automation it says whether it is on, and whether its prompt and precheck are current.
It names a program that is no longer where a precheck looks for it.`,
			Args: cobra.NoArgs,
			RunE: run(func(cmd *cobra.Command, _ []string) error {
				return botError(bot.Status(cmd.Context(), deps.botEnv()))
			}),
		},
		&cobra.Command{
			Use:   "setup",
			Short: "Create the bot's Orca project and its two automations, both turned off",
			Long: `It finds the bot by the name of the setting bot.name. With no such bot it prints how to make one, and exits 1.
It can run again: what it finds, it leaves as it is. You turn each automation on in Orca.`,
			Args: cobra.NoArgs,
			RunE: run(func(cmd *cobra.Command, _ []string) error {
				return botError(bot.Setup(cmd.Context(), deps.botEnv()))
			}),
		},
		&cobra.Command{
			Use:   "update",
			Short: "Rewrite an automation's prompt and precheck to what this gadfly writes",
			Long: `It prints the old value of each one that it replaces, and keeps an old prompt of several lines in a file.
It rewrites the precheck's time limit too. gadfly update runs it as its last step.
With no Orca, no bot or no automation it changes nothing, says which of them it is, and exits 0.`,
			Args: cobra.NoArgs,
			RunE: run(func(cmd *cobra.Command, _ []string) error {
				done, err := bot.Update(cmd.Context(), deps.botEnv())
				if err != nil {
					return botError(err)
				}
				switch {
				case done.Nothing != "":
					// Nothing was compared, so nothing is known to be current.
					_, err = fmt.Fprintln(deps.Stdout, "nothing was updated: "+done.Nothing)
				case done.Edited == 0:
					_, err = fmt.Fprintln(deps.Stdout, "the bot's automations are current")
				}
				return err
			}),
		},
		&cobra.Command{
			Use:   "print <" + strings.Join(bot.Texts, "|") + ">",
			Short: "Print the steps that an automation follows, or how to make the bot",
			Long: `sweep and daily are the steps of the two automations, which the bot reads at each run.
setup says how to make the bot in Orca. Each text holds the settings' values and this gadfly's full path.`,
			Example: "gadfly bot print sweep",
			// A bot reads the text at each run. A notice of a newer release would be one more thing in it.
			// The daily automation reads its steps here and then runs the update itself, so this command
			// starts none beside it.
			Annotations:       map[string]string{noNotice: "true", noUpdate: "true"},
			ValidArgsFunction: words(bot.Texts...),
			Args: func(_ *cobra.Command, args []string) error {
				if len(args) != 1 || !slices.Contains(bot.Texts, args[0]) {
					return usage("bot print takes the name of one text: " + strings.Join(bot.Texts, ", "))
				}
				return nil
			},
			RunE: run(func(_ *cobra.Command, args []string) error {
				text, err := bot.Print(deps.botEnv(), args[0])
				if err != nil {
					return botError(err)
				}
				_, err = fmt.Fprint(deps.Stdout, text)
				return err
			}),
		},
		&cobra.Command{
			Use:   "image <file>",
			Short: "Write the image of gadfly's bot to a file, to give your bot in Orca",
			Long: `It writes a PNG file, and leaves a file that is already there as it is.
Orca takes a bot's image in its own app, as it makes the bot there, so gadfly sets nothing in Orca.`,
			Example: "gadfly bot image " + bot.ImageName,
			Args: func(_ *cobra.Command, args []string) error {
				if len(args) != 1 {
					return usage("bot image takes the file to write, such as " + bot.ImageName)
				}
				return nil
			},
			RunE: run(func(_ *cobra.Command, args []string) error {
				if err := bot.WriteImage(args[0]); err != nil {
					return botError(err)
				}
				_, err := fmt.Fprintf(deps.Stdout, "wrote %s\nchoose it as the bot's image in Orca\n", args[0])
				return err
			}),
		},
	)
	return cmd
}

// precheckPath adds, after the folders of this process's PATH, the folders where a precheck finds the
// programs that it calls. Orca gives a precheck a short PATH of its own, which holds gh and git and not
// orca. The process's PATH is set to the longer list, so that each program that the check starts has it
// too. With no folder to add, PATH stays as it is.
func (d Deps) precheckPath() {
	folders := bot.PrecheckPath(d.settingsEnv())
	if len(folders) == 0 {
		return
	}
	have := filepath.SplitList(os.Getenv("PATH"))
	path := have
	for _, folder := range folders {
		if !slices.Contains(path, folder) {
			path = append(path, folder)
		}
	}
	if len(path) > len(have) {
		_ = os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
	}
}

// botUpdate is the last step of an update: the bot's automations get the prompt and the precheck that this
// binary writes. A machine with no Orca, no bot or no automation has nothing to do here.
func (d Deps) botUpdate(ctx context.Context) error {
	// A flavor that cannot be read does not fail an update, and it does not run this step either. A flavor
	// can give the bot's name, its automations' names and the precheck's time limit. Without it this step
	// would compare the automations with gadfly's own defaults, and rewrite what the flavor had set.
	var dropped error
	if _, err := settings.Load(d.settingsEnv().Lenient(func(err error) { dropped = err })); err == nil && dropped != nil {
		d.warn("the bot's automations were not looked at, because the flavor cannot be read: %s", dropped)
		return nil
	}
	if _, err := bot.Update(ctx, d.botEnv()); err != nil {
		return refused("the bot's automations were not brought up to date: "+err.Error(), "run `gadfly bot update`")
	}
	return nil
}

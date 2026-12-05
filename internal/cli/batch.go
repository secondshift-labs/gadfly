package cli

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/secondshift-labs/gadfly/internal/batch"
	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/queue"
)

// The batch commands are a port of the batch skill's script. Each verb reads its own arguments, with the
// script's parser, so that a form such as --max=4 is refused as it was and each message for a bad flag is the
// script's. A failure is one line on stderr that starts with review-batch:, and status 1. The flags that are
// defined here are for the help alone: cobra parses none of them.

const batchNotes = `Each verb reads its own arguments, as the script that it replaces did: --max 4, and never --max=4.
A failure is one line on stderr that starts with review-batch:, with status 1.
plan prints the path of the plan file, which launch and wait take.
The settings batch.* hold what a flag does not give. gadfly settings lists them.`

const batchExamples = `gadfly batch preflight
gadfly batch plan 795 796 acme/widget#12
gadfly batch launch /tmp/review-batch-plan-b7938c.json --wave 1 --prompt-dir /tmp/prompts
gadfly batch wait /tmp/review-batch-plan-b7938c.json --wave 1`

// batchFlag is one flag of a verb, as the help shows it. A flag with no value name is on or off.
type batchFlag struct {
	name, value, text string
}

// The flags that the verbs take, each with its line in the help.
var (
	flagMax        = batchFlag{"max", "n", "Run at most this many reviews at one time"}
	flagReviewCmd  = batchFlag{"review-cmd", "command", "Start each agent with this review command"}
	flagNeighbors  = batchFlag{"neighbors", "repos", "Read the open pull requests of these repositories too, for ticket links"}
	flagForce      = batchFlag{"force", "", "Plan a pull request that was already reviewed at its head"}
	flagWave       = batchFlag{"wave", "n", "The wave of the plan to act on"}
	flagPromptDir  = batchFlag{"prompt-dir", "dir", "The folder that holds one prompt file for each pull request"}
	flagDryRun     = batchFlag{"dry-run", "", "Say what would happen, and start, close and remove nothing"}
	flagNoConfirm  = batchFlag{"no-confirm", "", "Return when the agents are launched, without the wait for each to start"}
	flagStartGrace = batchFlag{"start-grace", "seconds", "How long an agent may take to start work"}
	flagDeadline   = batchFlag{"deadline", "seconds", "How long to wait for the wave"}
	flagCheck      = batchFlag{"check", "", "Say whether a sweep has work, and start nothing: status 0 for work, 1 for none"}
	flagTiming     = batchFlag{"timing", "", "With --check, print how long each part of the check took"}
	flagQuiet      = batchFlag{"quiet-repeats", "", "Leave out each lasting line that a sweep already printed today"}
)

// requiredFlags are the flags that a verb which takes one cannot run without. The help shows each with no
// brackets, as the verbs' own usage line does.
var requiredFlags = []string{flagWave.name, flagPromptDir.name}

// sweepFlags are the flags of a sweep, for `gadfly batch sweep` and for `gadfly sweep`.
var sweepFlags = []batchFlag{flagMax, flagReviewCmd, flagDryRun, flagCheck, flagTiming, flagQuiet}

const sweepNotes = `A sweep tidies up after earlier reviews, and then plans what the review queue holds.
It prints a report, and the path of a plan when there are reviews to launch with no pick.
--dry-run still takes the sweep's lock and writes plan files. It nudges, closes and removes nothing.
--check takes no lock and writes no file. It answers 0 when any of its calls fails, so that the sweep runs.`

// batchVerbs are the verbs of gadfly batch, in the order of a batch.
var batchVerbs = []struct {
	use, short, notes string
	flags             []batchFlag
}{
	{"preflight", "Check gh, Orca and loupe before a batch",
		"Prints two lines: what it found, and whether the review command writes loupe runs.",
		[]batchFlag{flagReviewCmd}},
	{"plan <pr>...", "Work out how the pull requests relate, and write the plan file",
		`A pull request is a number, #N, repo#N, owner/repo#N or its URL.
Prints the path of the plan file. A second plan of the same pull requests reaches the same file.`,
		[]batchFlag{flagMax, flagNeighbors, flagForce, flagReviewCmd}},
	{"sweep", "Tidy up after earlier reviews, and plan what the review queue holds", sweepNotes, sweepFlags},
	{"launch <plan>", "Start one agent for each pull request of a wave, each in its own Orca worktree",
		`The prompt of a pull request is the file <tab label>.md in the prompt folder.
A pull request from a fork or an outside author starts with no setup and with user settings alone.`,
		[]batchFlag{flagWave, flagPromptDir, flagDryRun, flagNoConfirm}},
	{"wait <plan>", "Watch a wave until each of its agents has finished, and print one line for each",
		"Exits 1 when an agent failed, or when the deadline passed.",
		[]batchFlag{flagWave, flagStartGrace, flagDeadline}},
	{"close-session", "Close the Orca tab that this command runs in, once the session's turn has ended",
		"It takes no argument. It returns at once, and a worker that it starts closes the tab later.", nil},
}

// define gives a command its flags for the help. The verbs parse their own arguments, so no value is read
// from these.
func define(flags *pflag.FlagSet, list []batchFlag) {
	for _, f := range list {
		if f.value == "" {
			flags.Bool(f.name, false, f.text)
			continue
		}
		flags.String(f.name, "", f.text)
		names(flags, f.name, f.value)
		if slices.Contains(requiredFlags, f.name) {
			requires(flags, f.name)
		}
	}
}

// batchEnv is what the batch commands read from the process.
func (d Deps) batchEnv() batch.Env {
	// With no working folder, a verb that needs one says so in its own words.
	dir, _ := os.Getwd()
	executable := os.Executable
	if d.Executable != nil {
		executable = d.Executable
	}
	exe, _ := executable()
	env := batch.Env{
		Run: d.Run, Settings: d.settingsEnv(), Stdout: d.Stdout, Stderr: d.Stderr, Dir: dir,
		Version: d.version(), PluginVersion: d.pluginVersion(), Executable: exe, Now: d.Now,
	}
	// The sweep's queue is the queue of `gadfly queue requested --format json`, read inside the binary.
	env.Queue = func(ctx context.Context) ([]byte, error) {
		q, err := queue.Reviews(ctx, d.queueEnv())
		if err != nil {
			return nil, err
		}
		return q.JSON(), nil
	}
	env.QueueChanged = func(ctx context.Context, since time.Time) (bool, error) {
		return queue.ChangedSince(ctx, d.queueEnv(), since)
	}
	return env
}

// batchRun runs one verb with its arguments as they were typed. A verb that fails has printed its own line,
// so the error carries the status alone.
func (d Deps) batchRun(cmd *cobra.Command, args []string) error {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		return cmd.Help()
	}
	// The check runs unattended before every sweep. It prints no notice of a newer release, and it does not
	// look for one: it writes no file, and the hour's sweep is what it is there to decide.
	if slices.Contains(args, "--check") {
		if cmd.Annotations == nil {
			cmd.Annotations = map[string]string{}
		}
		cmd.Annotations[noNotice], cmd.Annotations[noUpdate] = "true", "true"
		// Orca gives a precheck a short PATH. The folders that the bot's setup recorded come after it.
		d.precheckPath()
	}
	// A sweep that can launch a review first writes the folder that a review of the flavor reads. A flavor
	// that cannot be resolved is not said here: the sweep stops on it, and says so itself.
	if len(args) > 0 && args[0] == "sweep" && !slices.Contains(args, "--check") && !slices.Contains(args, "--dry-run") {
		// With sweep in the setting extensions.syncOn, each extension is asked for its flavor first.
		d.syncWhen(cmd.Context(), extension.OnSweep)
		_, _ = d.flavorAhead()
	}
	if status := batch.Main(cmd.Context(), d.batchEnv(), args); status != 0 {
		return &Error{Kind: Kind(status)}
	}
	return nil
}

func newBatch(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "batch",
		Short:   "Review pull requests as background agents, one Orca worktree for each",
		Long:    batchNotes,
		Example: batchExamples,
		// It holds the verbs. A word that names no verb, and no word at all, go to the verbs' own parser,
		// which prints the script's line for them.
		Annotations:        map[string]string{holdsCommands: "true"},
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE:               func(cmd *cobra.Command, args []string) error { return deps.batchRun(cmd, args) },
	}
	for _, v := range batchVerbs {
		name, _, _ := strings.Cut(v.use, " ")
		verb := &cobra.Command{
			Use:                v.use,
			Short:              v.short,
			Long:               v.notes,
			DisableFlagParsing: true,
			Args:               cobra.ArbitraryArgs,
			// launch and wait take the path of a plan file as their own word.
			ValidArgsFunction: batchWords(name == "launch" || name == "wait"),
			RunE: func(cmd *cobra.Command, args []string) error {
				return deps.batchRun(cmd, append([]string{name}, args...))
			},
		}
		define(verb.Flags(), v.flags)
		cmd.AddCommand(verb)
	}
	// The worker that close-session starts, with its output in a log. No person calls it, and it prints no
	// notice of a newer release and looks for none.
	cmd.AddCommand(&cobra.Command{
		Use: "close-session-worker", Hidden: true, DisableFlagParsing: true, Args: cobra.ArbitraryArgs,
		Annotations: map[string]string{noNotice: "true", noUpdate: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return deps.batchRun(cmd, append([]string{"close-session-worker"}, args...))
		},
	})
	return cmd
}

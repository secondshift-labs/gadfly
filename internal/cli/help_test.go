package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/secondshift-labs/gadfly/internal/style"
)

// The help of every command has one shape, made to be scanned: the command, a usage line, one sentence, and
// short lists. These tests hold the shape, and two whole pages.

const rootHelp = `gadfly

Usage: gadfly <command> [options]

The command-line program of the gadfly review skills

Setup:
  doctor            Check what this machine is missing for the skills
  settings          Show each setting, its value and where the value came from
  settings init     Create the settings file from the variables that are set
  settings set      Set one key in the settings file
  settings unset    Remove one key from the settings file
  settings edit     Change the settings in an editor that fills the terminal
  flavor            Show the flavor in effect, and check and keep its overrides
  flavor check      Check every flavor in effect, and name each override that is behind
  flavor keep       Record that an override was compared with the file that it replaces, and stays
  flavor resolve    Write the folder that a review reads, ahead of the review
  extension add     Register a program as an extension, and ask it what it provides
  extension remove  Take an extension out of the registry
  extension list    List each registered extension, its program, and its flavor's last sync
  extension sync    Ask each extension for its flavor's folder, and record the answer
  extension run     Run a command of an extension, and exit with its status
  update            Install the latest release of gadfly and its plugin
  completion        Print the script that completes gadfly's commands in your shell

Pull requests:
  queue                Show the pull requests that wait on you, and your own that need you
  queue preflight      Check gh's login and the organizations that the queue searches
  batch preflight      Check gh, Orca and loupe before a batch
  batch plan           Work out how the pull requests relate, and write the plan file
  batch sweep          Tidy up after earlier reviews, and plan what the review queue holds
  batch launch         Start one agent for each pull request of a wave, each in its own Orca worktree
  batch wait           Watch a wave until each of its agents has finished, and print one line for each
  batch close-session  Close the Orca tab that this command runs in, once the session's turn has ended
  sweep                Tidy up after earlier reviews, and plan what the review queue holds

Bot:
  bot status  Show the bot, its automations, and how often the precheck skipped a run
  bot setup   Create the bot's Orca project and its two automations, both turned off
  bot update  Rewrite an automation's prompt and precheck to what this gadfly writes
  bot print   Print the steps that an automation follows, or how to make the bot
  bot image   Write the image of gadfly's bot to a file, to give your bot in Orca

Skills:
  skills list     List the guides that this gadfly carries
  skills get      Print a skill's guide as Markdown
  method resolve  Print the flavor in effect and the folder that holds its review material

Options:
  --version  Show gadfly's version
  --help     Show this help message

Notes:
  Run gadfly doctor first. It says what this machine is missing, and how to mend each gap.
  gadfly skills get gadfly-cli prints a guide that describes each command at length.

Run ` + "`gadfly <command> --help`" + ` for command-specific usage.
`

const queueHelp = `gadfly queue

Usage: gadfly queue [requested|mine|all] [--format <markdown|json>] [--exclude <qualifier>]...
       gadfly queue <command> [options]

Show the pull requests that wait on you, and your own that need you

Commands:
  preflight  Check gh's login and the organizations that the queue searches

Options:
  --format <markdown|json>  Print markdown to show as it is, or JSON for another program (default: markdown)
  --exclude <qualifier>     Leave out the pull requests that match a search qualifier, for this run
  --help                    Show this help message

Notes:
  requested lists what waits on your review, and mine lists your own. With no word, both.
  The organizations come from the setting orgs, or from GITHUB_ORGS. With none, queue stops.
  The setting queue.exclude lists what to leave out on every run, such as author:app/renovate.
  A line that starts with NOTE-PENDING marks an entry whose diff is worth a read.
  Exits 0 when it printed the queue, 1 with one pr-queue: line when it could not, and 2 for wrong arguments.

Examples:
  gadfly queue
  gadfly queue requested --format json
  gadfly queue mine --exclude is:draft

Run ` + "`gadfly queue <command> --help`" + ` for command-specific usage.
`

func TestTheHelpOfTheFirstCommandListsEveryCommandUnderItsGroup(t *testing.T) {
	// No command, --help and the help command all print the same page, on stdout, with status 0.
	for _, args := range [][]string{nil, {"--help"}, {"-h"}, {"help"}} {
		out, errOut, status := gadfly(t, Deps{}, args...)
		if out != rootHelp || errOut != "" || status != 0 {
			t.Errorf("gadfly %q: status %d, stderr %q\n%s", args, status, errOut, out)
		}
	}
}

func TestTheHelpOfACommandIsItsUsageItsListsAndItsNotes(t *testing.T) {
	for _, args := range [][]string{{"queue", "--help"}, {"queue", "-h"}, {"help", "queue"}} {
		out, errOut, status := gadfly(t, Deps{}, args...)
		if out != queueHelp || errOut != "" || status != 0 {
			t.Errorf("gadfly %q: status %d, stderr %q\n%s", args, status, errOut, out)
		}
	}
}

// everyCommand lists the first command and each command under it that a person can run.
func everyCommand(cmd *cobra.Command) []*cobra.Command {
	all := []*cobra.Command{cmd}
	for _, sub := range cmd.Commands() {
		if sub.IsAvailableCommand() && sub.Name() != "help" {
			all = append(all, everyCommand(sub)...)
		}
	}
	return all
}

func TestEveryCommandsHelpHasTheOneShape(t *testing.T) {
	commands := everyCommand(newRoot(Deps{}))
	if len(commands) < 20 {
		t.Fatalf("found %d commands, and gadfly has more", len(commands))
	}
	for _, cmd := range commands {
		path := strings.Fields(cmd.CommandPath())[1:]
		t.Run(cmd.CommandPath(), func(t *testing.T) {
			out, errOut, status := gadfly(t, Deps{}, append(path, "--help")...)
			if status != 0 || errOut != "" {
				t.Fatalf("status %d, stderr %q", status, errOut)
			}
			lines := strings.Split(out, "\n")
			// The command, a blank line, the usage, a blank line, and one sentence with no full stop.
			if lines[0] != cmd.CommandPath() || lines[1] != "" || !strings.HasPrefix(lines[2], "Usage: "+cmd.CommandPath()) {
				t.Errorf("the page starts:\n%s", strings.Join(lines[:4], "\n"))
			}
			if !strings.Contains(out, "\n\n"+cmd.Short+"\n\n") || strings.HasSuffix(cmd.Short, ".") || cmd.Short == "" {
				t.Errorf("the one sentence %q is not on a line of its own, or ends with a full stop", cmd.Short)
			}
			if !strings.Contains(out, "\nOptions:\n") || !strings.Contains(out, "  --help ") {
				t.Errorf("the page has no options, or no --help among them:\n%s", out)
			}
			// A page is made to be scanned in a terminal: no line runs past its edge, and none ends in a space.
			for _, line := range lines {
				if len(line) > 118 {
					t.Errorf("%d columns: %s", len(line), line)
				}
				if strings.HasSuffix(line, " ") {
					t.Errorf("the line %q ends with a space", line)
				}
			}
			// Each line under Options is a flag and what it does, which starts with a capital, as a sentence does.
			_, options, _ := strings.Cut(out, "\nOptions:\n")
			options, _, _ = strings.Cut(options, "\n\n")
			for _, line := range strings.Split(strings.TrimRight(options, "\n"), "\n") {
				if !strings.HasPrefix(line, "  --") {
					t.Errorf("the line %q under Options names no flag", line)
					continue
				}
				_, text, found := strings.Cut(strings.TrimSpace(line), "  ")
				text = strings.TrimSpace(text)
				if !found || text == "" || text[0] < 'A' || text[0] > 'Z' {
					t.Errorf("the option %q has no text that starts with a capital", line)
				}
			}
			// No word of cobra's own page is left.
			for _, old := range []string{"Available Commands:", "Flags:", "[flags]", "[command]", "help for "} {
				if strings.Contains(out, old) {
					t.Errorf("the page holds %q, which is cobra's wording", old)
				}
			}
			// Without a terminal the page is plain text.
			if strings.Contains(out, "\x1b") {
				t.Error("the page holds an escape sequence with no terminal")
			}
		})
	}
}

func TestTheHelpShowsAFlagsValueAndLeavesOutAHiddenFlag(t *testing.T) {
	out, _, _ := gadfly(t, Deps{}, "doctor", "--help")
	for _, want := range []string{
		"Usage: gadfly doctor [--fix] [--for <skill>]\n",
		"  --fix          Install loupe when it is missing, then run the checks\n",
		"  --for <skill>  Run only the checks that one skill needs, or bot\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the help of doctor lacks %q:\n%s", want, out)
		}
	}
	// The flag that only an update starts the new binary with is not for a person.
	if out, _, _ = gadfly(t, Deps{}, "update", "--help"); strings.Contains(out, "finish") || !strings.Contains(out, "Usage: gadfly update [--check] [--plugins]\n") {
		t.Errorf("the help of update:\n%s", out)
	}
	// A command with words of its own shows them in its usage, and a command with none under it has no
	// list of commands and no last line about them.
	out, _, _ = gadfly(t, Deps{}, "settings", "set", "--help")
	if !strings.Contains(out, "Usage: gadfly settings set <key> [value...]\n") || strings.Contains(out, "Commands:") || strings.Contains(out, "command-specific") {
		t.Errorf("the help of settings set:\n%s", out)
	}
}

func TestTheHelpsHeadingsAreBoldOnATerminal(t *testing.T) {
	deps := Deps{StdoutIsTerminal: onTerminal, LookupEnv: func(name string) (string, bool) {
		if name == "TERM" {
			return "xterm-256color", true
		}
		return "", false
	}}
	out, _, _ := gadfly(t, deps, "queue", "--help")
	if !strings.Contains(out, "\x1b[") {
		t.Fatalf("the page has no color on a terminal:\n%q", out)
	}
	// The color changes no text.
	if got := style.Strip(out); got != queueHelp {
		t.Errorf("without its color the page differs:\n%s", got)
	}
}

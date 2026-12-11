package doctor

import (
	"context"
	"os"
	"path/filepath"

	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The Orca bot that runs the review sweep was `gadfly bot` until gadfly 4.2.0, and is orca-bots' now. `gadfly bot
// setup` recorded the bot in bot.json, in gadfly's state folder. orca-bots reads that file when it takes the bot
// over, and leaves it there. Until it does, each automation of the bot still runs `gadfly bot`, which gadfly no
// longer knows, and fails at every run. So while gadfly's record is there and orca-bots' is not, `gadfly update`
// ends with a warning and `gadfly doctor` has a note, each with what to run. This file is the one place in
// gadfly that knows about the bot's handover.
//
// The contract with orca-bots, whose docs/gadfly-migration.md names both files: orca-bots keeps its record of
// the bot in gadfly-review.json, in the orca-bots folder of the state home. The state home is XDG_STATE_HOME
// when that is a full path, and ~/.local/state otherwise, by the rule of settings.StateHome, which orca-bots
// applies too. orca-bots writes that file at its first `orca-bots gadfly-review setup` or `update`.

// orcaBotsInstall is the command that installs orca-bots.
const orcaBotsInstall = "curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh"

// BotHandover says what to run on a machine where `gadfly bot` set up the Orca bot and orca-bots has not taken it
// over yet. It returns no text for every other machine, and for one whose files cannot be looked at.
//
// `gadfly bot setup` made the automations turned off, and their owner may have deleted the bot since. So the text
// says what fails only while an automation is on, and names the record to remove where no such bot is left: the
// warning and the note would else come back at every update.
func BotHandover(env settings.Env) string {
	record := filepath.Join(settings.StateDir(env), "bot.json")
	if !exists(record) || exists(filepath.Join(settings.StateHome(env), "orca-bots", "gadfly-review.json")) {
		return ""
	}
	return "each automation that gadfly bot set up on this machine fails at every run while it is turned on, until orca-bots takes it over: install orca-bots with `" +
		orcaBotsInstall + "`, then run `orca-bots gadfly-review update`; with no such bot left in Orca, remove " + record + " instead"
}

// exists reports whether a file is there. A file that cannot be looked at counts as not there.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// handoverRows returns the note of a machine whose Orca bot waits for orca-bots, or no row. The row is no gap:
// the bot is no part of what a skill needs, and orca-bots asks `gadfly doctor --for gadfly-review-batch` for the
// sweep's own needs, by its status.
func handoverRows(env Env) []Check {
	text := BotHandover(env.Settings)
	if text == "" {
		return nil
	}
	return []Check{{ID: "orca-bot", Summary: "gadfly bot moved to orca-bots", Needs: Targets,
		Probe: func(context.Context, Env) (Result, error) { return Result{Outcome: Note, Detail: text}, nil }}}
}

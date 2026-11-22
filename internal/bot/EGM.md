# The bot

## Overview

This package is `gadfly bot`: it manages the Orca bot that runs gadfly's review sweep every hour and `gadfly update` once a day. It finds the bot, makes the Orca project that the reviews nest under, creates the bot's two automations, keeps their two strings current, and holds the steps that each automation follows.

[bot.go](./bot.go) holds the four operations and the shipped texts' filling. [state.go](./state.go) holds `bot.json`. The four `.md` files are text that the binary carries: [describe.md](./describe.md) is the description that the owner gives the bot, [steps_sweep.md](./steps_sweep.md) and [steps_daily.md](./steps_daily.md) are what the two automations follow, and [steps_setup.md](./steps_setup.md) says how to make the bot. `internal/cli/bot.go` is the command, and `docs/bot.md` the guide for a person.

Orca keeps two short strings for each automation: its prompt and its precheck. The prompt is one fixed sentence that tells the bot to run `gadfly bot print <name>` and to follow what it prints. So the steps change with an update of gadfly, and Orca's copy does not have to.

## Interface

- `Env{Run, Settings, Out, Executable}` is what the commands read from the process. `Executable` gives the path of the binary that runs, and is `os.Executable` when it is nil. [bot.go:Env]
- `Print(env, name)` returns one of the three texts, `sweep`, `daily` or `setup`, with the settings' values and the binary's full path in place. `Texts` lists the names. [bot.go:Print] [bot.go:Texts] [bot.go:fill]
- `Setup(ctx, env)` makes what is missing: the project and the two automations. [bot.go:Setup] [bot.go:project]
- `Update(ctx, env)` rewrites the prompt and the precheck of each automation that differs from what this binary writes, and returns how many it edited. [bot.go:Update]
- `Stale(ctx, env)` reports whether an automation's prompt or precheck differs. `gadfly update --check` asks it. [bot.go:Stale]
- `Status(ctx, env)` prints the bot, each automation and its skipped runs. [bot.go:Status]
- `PrecheckPath(settingsEnv)` returns the folders that a precheck adds after its own `PATH`. [bot.go:PrecheckPath]
- `*Refusal{Msg, Fix}` is a step that a command will not do, with what to do in its place. The command prints its two lines and exits 1. [bot.go:Refusal]
- `State{Version, Bot, Automations, Tools}` is `bot.json` in gadfly's state folder: the bot's name, the id of each automation under `sweep` and `daily`, and the folder of each of `orca`, `gh`, `git` and `loupe` that was found. `ReadState` gives a new state for a file that is not there. `WriteState` writes through a temporary file and a rename. [state.go:State] [state.go:ReadState] [state.go:WriteState]
- **Settings.** `bot.name`, `bot.project`, `bot.projectFolder`, `bot.sweepName`, `bot.dailyName`, `bot.sweepSchedule`, `bot.dailySchedule`, `bot.precheckSeconds`, `bot.precheckPath` and `bot.statusRuns`. [bot.go:load]

## Invariants

- **gadfly never makes the bot, and never touches the bot's own files.** Orca makes a bot only from its own app. With no bot of the name `bot.name`, `Setup` prints the text of `steps_setup.md` and refuses, and `Status` refuses. The only call that reads bots is `orca bot list`. [bot.go:Setup] [bot.go:find]
- **A bot and its automations are found by their names.** An automation is the bot's when its `bot.botId` is the bot's id, so another bot's automation of the same name is not taken. Of two automations of the bot with one name, the first is gadfly's and the second is listed with the others. Two bots with the name are refused, because either could be meant. [bot.go:find]
- **`Setup` can run again.** It creates only what is not there, by name, so a lost `bot.json` gives no third automation and no second project. It edits nothing: an automation that it finds with other strings is left for `Update`, and the line says so. [bot.go:Setup]
- **An automation is created turned off.** The owner reads it and turns it on. [bot.go:Setup] [../orca/bot.go:CreateAutomation]
- **The project.** `Setup` takes the one Orca project whose `displayName` is `bot.project`. Two are refused, with their paths. With none, it makes the folder `bot.projectFolder/bot.project`, makes it a git repository on `main` when it is none, gives it one empty commit when it has none, and adds it with `orca repo add`. A folder that holds files and is no git repository is refused, and not touched. [bot.go:project]
- **The two strings hold the binary's full path,** written as one word of a command line: a path with a space or a quote in it is quoted. An automation runs with Orca's `PATH`, and not the owner's. [bot.go:wanted] [bot.go:shellWord]
- **`Update` passes Orca the id, the prompt, the precheck and the precheck's time limit, and nothing else.** An edit of the precheck resets its time limit, which a trial showed, so the limit goes with every edit. The schedule, whether an automation is on, and where its results go are the owner's. It prints the old value of each string that it replaces. [bot.go:Update] [../orca/bot.go:EditAutomation]
- **With no Orca, no bot of the name or no automation, `Update` and `Stale` do nothing and report no failure.** An update of gadfly on a machine with no bot is no fault. An Orca that answers and refuses is one. [bot.go:Update] [bot.go:Stale] [../orca/bot.go:IsMissing]
- **A program's recorded folder changes only when the program is found.** `Setup` and `Update` look for `orca`, `gh`, `git` and `loupe` on their own `PATH`, and keep the folder of one that they do not find. [bot.go:recordTools]
- **`PrecheckPath` is the setting `bot.precheckPath`, or else the recorded folders,** each once, in the order orca, gh, git, loupe. A missing `bot.json` gives none. [bot.go:PrecheckPath]
- **`Print` and `Status` change nothing.** `Print` asks Orca nothing and writes no file. `Status` calls only commands that read. [bot.go:Print] [bot.go:Status]
- **A text names no value that is a setting.** Each of the three texts gets the bot's name, the project, the automations' names and schedules, and the two prechecks from the settings. [bot.go:fill] [bot_test.go:TestPrintGivesEachTextWithTheSettingsValuesInPlace]

## Side Effects

- **Orca.** `Setup` can add a project (`orca repo add`) and create two automations (`orca automations create`). `Update` can edit an automation (`orca automations edit`). `Status`, `Stale` and the finding of the bot call `orca bot list`, `orca repo list`, `orca automations list` and `orca automations runs`, which read. [bot.go:Setup] [bot.go:Update] [bot.go:Status]
- **An automation that is turned on starts an agent on its schedule,** which spends quota. gadfly creates each one turned off, and never turns one on.
- **Files.** `Setup` can make the project's folder, a git repository in it, and one empty commit. `Setup` and `Update` write `bot.json`. [bot.go:project] [state.go:WriteState]
- **git.** `git init`, `git commit --allow-empty` and `git rev-parse` in the project's folder, through the run's runner. [bot.go:git]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/bot/`.
- The tests use a stand-in `orca` and real `git` in a temporary home folder. No test asks the real Orca, which holds the owner's own bot.
- Do not run `gadfly bot setup` or `gadfly bot update` on a real machine to verify a change: the first adds a project and automations to Orca, and the second rewrites an automation. `gadfly bot print <name>` and `gadfly bot status` only read. `gadfly doctor --for bot` checks that this machine's Orca has each command and flag of the table in `internal/orca/schema.go`.

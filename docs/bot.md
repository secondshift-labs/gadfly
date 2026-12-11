# The bot moved to orca-bots

The Orca bot that runs gadfly's review sweep every hour, and updates gadfly once a day, was `gadfly bot` until gadfly 4.2.0. It is now a bot of [orca-bots](https://github.com/secondshift-labs/orca-bots), a program of its own for Orca's bots, under the name `gadfly-review`. The sweep, the review, the queue and the flavor stay in gadfly: the bot's steps and prechecks run the `gadfly` command.

Install orca-bots:

```sh
curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh
```

Then run `orca-bots gadfly-review update` right away, as soon as gadfly is updated. It takes over what `gadfly bot` recorded and the `bot.*` settings that you set in gadfly, and rewrites each automation's prompt and precheck to orca-bots' own. Until it runs, each automation that still holds gadfly's prompt fails at every run: gadfly 4.2.0 and later have no `gadfly bot`, and answers `gadfly bot print sweep` with `error: unknown command "bot" for "gadfly"` and status 2. The skill `orca-bots-gadfly-review`, which orca-bots installs, describes the bot at length.

## What moved where

| `gadfly bot` | orca-bots |
|---|---|
| `gadfly bot status` | `orca-bots gadfly-review status` |
| `gadfly bot setup` | `orca-bots gadfly-review setup` |
| `gadfly bot update` | `orca-bots gadfly-review update` |
| `gadfly bot print <sweep\|daily\|setup>` | `orca-bots gadfly-review print <sweep\|daily\|setup>` |
| `gadfly bot image <file>` | `orca-bots gadfly-review image <file>` |
| none: the sweep's precheck was `gadfly sweep --check`, and the daily one `gadfly update --check` | `orca-bots gadfly-review precheck <sweep\|daily>`, which calls `gadfly sweep --check` or `gadfly update --check` |
| the bot's step at the end of `gadfly update` | the bot's step at the end of `orca-bots update`, for each bot |
| the bot's staleness in `gadfly update --check` | the daily precheck, which also lets the run go ahead for a newer orca-bots |
| `gadfly doctor --for bot` | `orca-bots doctor --for gadfly-review`, which runs `gadfly doctor --for gadfly-review-batch` for the sweep's own needs |
| the settings `bot.name`, `bot.project`, `bot.projectFolder`, `bot.sweepName`, `bot.dailyName`, `bot.sweepSchedule`, `bot.dailySchedule`, `bot.precheckSeconds`, `bot.precheckPath`, `bot.statusRuns` | the same names under `gadfly-review.` in orca-bots' settings file. The first setup or update copies each one that you set in gadfly's file. |
| a flavor's defaults for `bot.*` | still read, through `gadfly settings --format json`, below orca-bots' file and above the built-in values |
| `bot.json` in gadfly's state folder | `gadfly-review.json` in orca-bots' state folder. The first setup or update copies it, and leaves gadfly's as it was. |

## What gadfly still does for the bot

- `gadfly sweep --check` and `gadfly update --check` are still the checks that the bot's two prechecks run. They exit `0` when there is work and `1` when there is none, and `0` on any fault.
- `gadfly update` no longer touches the bot's automations. Each automation still holds gadfly's prompt, "Run `<path>/gadfly bot print <kind>` and follow what it prints.", until `orca-bots gadfly-review update` rewrites it, and each of its runs fails until then.
- While gadfly's state folder holds `bot.json` and orca-bots' state folder holds no `gadfly-review.json`, `gadfly update` ends with a `warning:` line, and `gadfly doctor` has a note `orca-bot`. After an update that nobody watched, such as the bot's daily one or one that `update.auto` ran in the background, the next gadfly command at a terminal says once that gadfly updated itself, with the same text on a `notice:` line. Each gives the install line above and `orca-bots gadfly-review update`. gadfly never deletes `bot.json`: orca-bots reads it when it takes the bot over. Where no such bot is left in Orca, remove `bot.json` yourself, and both go.
- Each automation's precheck loses the folders that `gadfly bot setup` put on its `PATH`. A check that then cannot start `orca` or `loupe` counts as a fault, and the run goes ahead.

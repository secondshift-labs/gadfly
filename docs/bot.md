# The bot

gadfly can run its review sweep by itself: an Orca bot starts it every hour, and updates gadfly once a day. This page says how to set the bot up, what it does, and how gadfly keeps it current. [The command reference](../skill-guides/gadfly-cli.md#gadfly-bot) describes each `gadfly bot` command.

## What you need

- Orca, with its command-line program on `PATH`.
- The `gadfly` binary, and the gadfly plugin in Claude Code. The bot starts a Claude Code worker for the sweep, whatever agent the bot itself runs, and that worker loads the `gadfly-review-batch` skill.
- What the batch skill needs: `gh` with a login, `git`, loupe and Claude Code, and the setting `orgs`. `gadfly doctor --for bot` checks each row that the batch skill needs, and the Orca commands that only the bot uses.

## Set it up

1. Run `gadfly bot print setup`. It prints a name and a description for the bot.
2. In Orca, make a new bot with that name and that description. Orca makes a bot only from its own app, so gadfly cannot do this step for you. `gadfly bot image gadfly-reviewer.png` writes the image of gadfly's own bot to a file, which you can choose as your bot's image there. To use a bot that you already have, give gadfly its name in place of this step: `gadfly settings set bot.name "<its name>"`.
3. Run `gadfly bot setup`. It finds the bot by its name and adds what is missing:
   - the Orca project `code-reviews`, which is a git repository with one empty commit in `~/orca/projects/code-reviews`. The reviews' worktrees nest under it.
   - the automation `gadfly review sweep`, every hour from 9:00 to 17:00 on weekdays.
   - the automation `gadfly daily update`, at 8:30 on weekdays, before the first sweep.
4. Read both automations in Orca, and turn each one on. `setup` creates them turned off.

`gadfly bot setup` can run again at any time. What it finds, it leaves as it is. An automation that you renamed in Orca is still found, by the id that `setup` recorded, so no second one appears beside it. To take an automation back from gadfly, rename it in Orca and give it a prompt of your own: gadfly keeps an automation under another name only while its prompt is still gadfly's sentence. `gadfly bot status` shows the bot, both automations, and how often a precheck skipped a run.

Each name and schedule is a setting: `bot.name`, `bot.project`, `bot.projectFolder`, `bot.sweepName`, `bot.dailyName`, `bot.sweepSchedule` and `bot.dailySchedule`. Set one before you run `setup`. A schedule is five cron fields. After `setup`, the schedule is yours to change in Orca, and gadfly never changes it back.

## What the bot does

Each automation has a prompt of one sentence: run `gadfly bot print sweep`, or `gadfly bot print daily`, and follow what it prints. So the steps are text inside the binary, and a new release of gadfly brings new steps with no edit in Orca.

**The sweep.** The bot starts one Orca worker in the `code-reviews` project. The worker runs the sweep of the `gadfly-review-batch` skill with `--quiet-repeats`, and launches the reviews that the sweep plans. The bot then tells you, in its chat, which pull requests got a review, which the launch tried and could not start and why, and what else waits for you: an unread review, a review whose agent is gone, an agent that is held for a session limit, a worktree or a tab that the housekeeping kept for a reason that only you can clear, a pull request whose repository has no clone that Orca tracks on this machine, a fault. It leaves out every other pull request that the sweep skipped, and what the housekeeping keeps for a while by itself. It reviews nothing itself and posts nothing on GitHub.

**The daily update.** The bot runs `gadfly update` and reports its last line. When the update failed it reports the status and the `error:` and `fix:` lines, and when the update rewrote an automation it reports those lines too.

**The prechecks.** Before a scheduled run, Orca runs the automation's precheck, and starts the agent only when the precheck exits 0:

- `gadfly sweep --check` exits 1 when a sweep would have nothing to do. Orca records that hour as `skipped_precheck`, and no agent starts.
- `gadfly update --check` exits 1 on a day with no newer release and no automation to rewrite.

Each exits 0 on any fault, so a fault never skips a run: the run goes ahead and meets the same fault where you read it. "Run now" in Orca skips the precheck.

## How gadfly keeps the bot current

Orca stores two strings for each automation: its prompt and its precheck. Both hold the binary's full path, because an automation does not run with your shell's `PATH`. Orca also stores the time that it gives the precheck, which is the setting `bot.precheckSeconds`. Orca takes from 1 to 600 seconds there, and so does the setting.

`gadfly bot update` compares the two strings and that time with what the installed gadfly writes, rewrites what differs, and prints the old value. A prompt of several lines is one that you wrote, and Orca holds the only copy. So before it replaces one, `update` writes it whole into a file under `bot-replaced` in gadfly's state folder, and prints the file's path. `gadfly update` runs `gadfly bot update` as its last step, and `gadfly update --check` lets the daily run go ahead when something differs. So a release that words a prompt differently reaches the bot within a day, and so does a `bot.precheckSeconds` that you raised.

Run `gadfly bot update` yourself after the binary moves: to another folder, or to a new one for each version, as a version manager keeps it. Until then each precheck names a file that is not there, Orca skips every run, and that includes the daily run that would repair it. `gadfly bot status` shows the skipped runs. When `gadfly bot update` finds no Orca, no bot of the name `bot.name` or neither automation, it changes nothing and says which of them it is.

`setup` and `update` write the path of the gadfly that runs them. From a build of your own they say so: `gadfly update` replaces a release only, so the automations run that build until a released gadfly's `gadfly bot update` rewrites them.

gadfly changes nothing else. It never changes a schedule, turns an automation on or off, changes where results go, or reads or writes the bot's own files. `gadfly bot status` names any other automation of the bot, and gadfly leaves it alone.

## Moving from an automation of your own

A bot that already runs the sweep from a prompt that you wrote keeps working. To hand that automation to gadfly, give gadfly the names of your bot and of your automation, let `setup` add what is missing, and let `update` rewrite the automation's two strings:

```sh
gadfly settings set bot.name "<the name of your bot>"
gadfly settings set bot.sweepName "<the name of your automation>"
gadfly bot setup
gadfly bot update
```

`setup` finds your automation by its name and leaves it as it is. It adds the `code-reviews` project when Orca has none, which gadfly's steps do not make themselves, and the daily automation, turned off. `update` then replaces your prompt with gadfly's one sentence, and keeps your prompt whole in a file whose path it prints. The automation's schedule and whether it is on stay as they are. Without `bot.sweepName`, `gadfly bot setup` adds a second automation under the built-in name, turned off, beside yours.

## Where a precheck finds its programs

Orca gives a precheck a short `PATH`. In a trial it held `gh` and `git`, and not `orca`. So `gadfly bot setup` and `gadfly bot update` record the folder where each of `orca`, `gh`, `git` and `loupe` is on your `PATH`, in `bot.json` in gadfly's state folder. A precheck adds those folders after the ones of its own `PATH`.

The setting `bot.precheckPath` takes their place when it has a value. A folder there can start with `~`. `gadfly bot status` names a program that is no longer in the folder on record.

## What the trials showed

Three behaviours of Orca were tried, with throwaway automations that were removed afterwards. The design rests on them:

- Orca makes no bot from a terminal. Only a bot's own chat can propose one, so the owner makes the bot.
- An edit of an automation's prompt and precheck leaves its schedule and its on or off state as they were. It resets the precheck's time limit, so `gadfly bot update` passes that limit with every edit.
- The `PATH` of a precheck held `gh` and `git`, and did not hold `orca`.

`gadfly bot setup` has not been run against the real Orca yet. The first run on a machine is the trial of the whole.

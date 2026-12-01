---
name: gadfly-cli
summary: Check a machine, change a setting, update gadfly, and look up any gadfly command
description: >-
  Operate the `gadfly` command-line program itself, and look up what any of its commands does: `gadfly doctor` to check what a machine is missing, `gadfly settings` to read or change a setting, `gadfly flavor` to see and check a team's flavor and its overrides, `gadfly extension` to register a program that extends gadfly, `gadfly update`, `gadfly completion`, `gadfly queue`, `gadfly batch`, `gadfly sweep`, `gadfly bot`, `gadfly skills` and `gadfly method resolve`, each with its flags, its output and its exit statuses. Trigger on: "set up gadfly", "is gadfly installed right", "what does gadfly doctor say", "why does gadfly doctor show a gap", "change the gadfly setting", "set my orgs for gadfly", "update gadfly", "how do I use the gadfly command", "what does gadfly sweep --check do", or any question about a gadfly command, flag, setting or exit status. This is the reference for the command, and it reviews nothing: to review code use gadfly-review-local, gadfly-review-pr or gadfly-review-repo, to see the review queue use gadfly-pr-queue, and to launch reviews as background agents, or to run a sweep of the review queue, use gadfly-review-batch.
allowed-tools:
  - Bash(gadfly --help)
  - Bash(gadfly --version)
  - Bash(gadfly doctor)
  - Bash(gadfly settings)
  - Bash(gadfly settings --format json)
  - Bash(gadfly flavor)
  - Bash(gadfly flavor check)
  - Bash(gadfly extension list)
  - Bash(gadfly skills list)
---

# The gadfly command

`gadfly` is the command-line program of the gadfly review skills. This guide is its reference: what each command does, what it prints, and what its exit status means. Each review skill has a guide of its own, which says when to run which of these commands for a review. Read this one to check a machine, to read or change a setting, to install an update, or to run a command by hand.

## Start here

- Run `gadfly doctor` first on a machine that is new to you. It prints one line for each thing that gadfly needs, and the fix for each gap.
- `gadfly --help` lists every command, and `gadfly <command> --help` prints one command's usage and options. Read the help before you guess a flag: a flag that a command does not know is refused.
- A command colors its lines only on a terminal, so what you read through a pipe is plain text. `gadfly settings --format json` and `gadfly queue --format json` print JSON for a program to read.
- Nothing here needs a person at the keyboard but `gadfly settings edit` and `gadfly doctor --fix`. Use `gadfly settings set` and `gadfly settings unset` to change a setting.
- Do not run `gadfly update`, `gadfly bot setup`, `gadfly bot update`, `gadfly flavor keep`, `gadfly extension add`, `remove`, `sync` or `run`, `gadfly batch launch`, `gadfly batch close-session`, or a sweep unless you were asked to: each one changes the machine or a flavor's file, starts a program or agents, or closes a tab. A sweep is `gadfly sweep` or `gadfly batch sweep`, and the one form of it that you may run unasked is `--check`. A sweep with `--dry-run` still takes the sweep's lock and writes plan files, and an hourly sweep on the same machine shares both.

## Help

`gadfly --help` lists every command. `gadfly <command> --help` prints that command's usage, its options, and a few notes. The pages are short on purpose, and this guide describes each command at length.

## Exit statuses

Every command exits with one of these:

| Status | Meaning |
|---|---|
| `0` | The command did what was asked, or the answer is yes. |
| `1` | A check failed, the answer is no, or the command refused. |
| `2` | The arguments are wrong. |
| `3` | A fault, such as a call to another program that failed. |

A command that fails prints an `error:` line on stderr. When there is a command that mends it, a `fix:` line follows.

## Color

A command colors its lines when its output is a terminal that has color. The text is the same with and without color, so a pipe, a script and an agent get plain text. Set `NO_COLOR` to turn color off on a terminal too.

The colors are loupe's: the Catppuccin palette, in its dark half unless `COLORFGBG` says that the background is light.

## `gadfly --version`

Prints the word `gadfly` and the version. A release prints three numbers, such as `3.4.0`. A build from a clone prints what `git describe` gave, such as `v3.3.0-12-gabc1234`. A build that set no version prints `dev`.

## `gadfly doctor`

```
gadfly doctor [--fix] [--for <name>]
```

`doctor` checks what the machine is missing for gadfly. Each check is for one or more skills, and `--for` runs the checks of one.

It prints one line for each check: a word, the check's id, and what the check looked for. Some lines end with a detail in brackets, such as a version.

| Word | Meaning |
|---|---|
| `ok` | The machine has it. |
| `gap` | The machine lacks it. An `error:` line and a `fix:` line follow. |
| `skip` | The check did not run, because the check that it depends on has a gap, or because it does not apply to this build. |
| `note` | The check reports a fact and can never be a gap. |

An example, from a machine with no loupe:

```
$ gadfly doctor --for gadfly-review-pr
ok    git             git runs
ok    python3         python3 runs
ok    jq              jq runs
ok    bash            bash runs
ok    gh              the GitHub CLI runs
ok    gh-login        gh is logged in with the repo and read:org scopes (octo)
gap   loupe           loupe is 0.26.0 or later
error: loupe is not on PATH
fix: gadfly doctor --fix
skip  plugin-version  the gadfly plugin in each harness is at this binary's version (this build is not a release)
ok    settings        the settings can be read and every key is known (no file)
ok    flavor          the flavor in effect can be used (default)
```

| Flag | Effect |
|---|---|
| `--for <name>` | Run only the checks that one skill needs. `<name>` is a skill's name, such as `gadfly-review-local`, or `bot` for the Orca bot that runs the sweep. The bot runs the sweep of `gadfly-review-batch`, so `bot` also runs each check of that skill. Any other name is a usage error. |
| `--fix` | Install loupe when it is missing, then run the checks. It fixes nothing else. |

The rows of each registered extension come last: `ext:<name>` for whether it answers, `<name>:<id>` for each check of its own, and `ext:<name>:flavor` when the last sync of its flavor failed or is old.

`--fix` downloads the installer of loupe's latest release with `gh`, compares it with the release's checksums, and runs it. The installer also sets up loupe's own plugin in each harness. `--fix` refuses in three cases, and prints the command to run instead:

- No terminal is attached to its input and output. Somebody must watch an install.
- A loupe is on `PATH` and is older than 0.26.0. Update that one with `loupe update`.
- That loupe was installed by mise. Update it with mise.

`doctor` exits:

- `0` when no check has a gap.
- `1` when a check has a gap, or `--fix` refused.
- `2` for wrong arguments.
- `3` when a program that is present fails in a way that its check does not expect. `doctor` stops at that check and names it.

## `gadfly settings`

```
gadfly settings [--format text|json]
gadfly settings init [--force]
gadfly settings set <key> [value...]
gadfly settings unset <key>
gadfly settings edit
```

A setting is a value in the settings file, or an environment variable that feeds the same key. The file is `settings.json` in `${XDG_CONFIG_HOME:-~/.config}/gadfly`. `gadfly settings` lists every key with its value and where the value came from, and `gadfly settings edit` shows what each key is for, what it takes, its default and its variable.

A key takes effect in the release whose command first reads it. `gadfly update` reads the keys under `update`, `gadfly queue` reads `orgs` and `queue.exclude`, and `gadfly batch` and `gadfly sweep` read `cloneRoots` and the keys under `batch` and `sweep`. The three review skills read the flavor through `gadfly method resolve`, and `gadfly-review-pr` still reads `GADFLY_CLONE_ROOT` itself.

A value comes from the first of four sources that has one: a variable, the file, the defaults of the flavor in effect, and the built-in value. A flavor's `defaults.json` can give any key but `flavor` and `update.version`. A file that sets one model of `lensModels` keeps the flavor's other models.

`gadfly settings` prints one line for each key: the key, its value and its source. The source is `variable`, `file`, `flavor <name>` or `built-in`. A key with no value prints `-`. The first lines, on a machine that sets `GADFLY_CLONE_ROOT` and whose file holds two keys:

```
$ gadfly settings
flavor                        -                                                 built-in
cloneRoots                    ["/home/octo/code"]                               variable
orgs                          ["acme"]                                          file
lensModels                    -                                                 built-in
queue.exclude                 ["author:app/dependabot"]                         built-in
batch.max                     2                                                 file
```

| Command or flag | Effect |
|---|---|
| `--format json` | Print one JSON object. Each key's path maps to an object with `value` and `source`. A key with no value has `null`. A value from a variable also has `variable`, the variable's name. |
| `init` | Create the file from the value of each settings variable that is set. With no variable set, it writes an empty object. It refuses a file that exists. |
| `init --force` | Replace a file that exists. Every key that was set by hand goes. |
| `set <key> <value>` | Replace the key's whole value, and create the file when it is missing. A list key takes one argument for each item, and no argument gives an empty list. |
| `set lensModels.<harness>.<tier> <model>` | Set one model of the `lensModels` object. |
| `unset <key>` | Remove the key from the file. It also removes a key that this `gadfly` does not know. It refuses the name of a group, such as `bot`, and a removal that would leave `sweep.checkSeconds` or `update.checkSeconds` not below `bot.precheckSeconds`. |
| `edit` | Open an interactive editor that fills the terminal. |

`set` prints the key and the value that it wrote. When a variable is set and gives the key its value, `set` also prints a `warning:` line, because the variable wins over the file for as long as it stays set.

A file can hold a key that this `gadfly` does not know, such as one that a newer `gadfly` wrote. `gadfly settings` ignores it and prints a `warning:` line on stderr, and `gadfly doctor` reports it. `set` leaves such a key in the file, and `unset` removes it.

### The editor

`gadfly settings edit` fills the terminal with a menu of nine groups of keys. A group shows each key with its value and its source, and what the selected key is for, what it takes, its default and its variable. `Enter` changes a key, `x` removes it from the file, `/` searches every key, and `Esc` goes back. Each change is written at once, and a value that fails its check is not saved. It needs a terminal: a script or an agent uses `set` and `unset`.

### Exit statuses

The commands exit:

- `0` when the command did what was asked. `unset` exits 0 when the key was not set.
- `1` when `set` refused a key that is not a setting or a value that fails its check, `unset` refused a group's name or a removal that breaks the order of two keys, `init` refused a file that exists, or `edit` has no terminal.
- `2` for wrong arguments, such as two values for a key that takes one.
- `3` when the file cannot be read, or a value from a variable, the file or a flavor fails its check. The error names the key and where the value came from. A flavor that cannot be read is the same status for every key that no variable and no file sets, and the error names the flavor's file. `set flavor` and `unset flavor` still work then.

## `gadfly flavor`

```
gadfly flavor
gadfly flavor check
gadfly flavor keep <file>
gadfly flavor resolve [--root <folder>]
```

A flavor is a folder of a team's or an organization's review material and defaults, on top of gadfly's own, the default flavor. The setting `flavor` names it, and so do `GADFLY_FLAVOR` and `GADFLY_OVERLAY`. A variable that is set and empty turns it off. A flavor's top file can name a `parent`, so flavors form a chain. `docs/flavors.md` in gadfly's repository describes the folder.

| Command | What it does |
|---|---|
| `flavor` | Prints the chain in effect, such as `flavor: team on org on default`, and each flavor's folder. |
| `check` | Prints `current` or `behind` for each override. One is behind when the file that it replaces changed since the override recorded its hash. It shows how that file changed since the recorded version, which it fetches with `gh`, or else the override against the file as it is now. It also names each word of `defaults.json` that this gadfly does not know. |
| `keep <file>` | Writes the hash and version of the file that an override replaces now into the override's record. Run it in the flavor's source, after you compared the two. |
| `resolve [--root <folder>]` | Writes the folder that a review of the flavor reads, under `~/.local/state/gadfly/resolved`. `settings set flavor`, `update` and a sweep write it too. Codex's sandbox refuses the write during a review: the review's error then gives this command with `--root`, the plugin's folder, to run in a terminal. |

It exits `0` when done, `1` when `check` found an override that is behind or such a word, and `3` for a fault in a flavor, with the file's name. `gadfly doctor` has a row `flavor`: a fault is its gap, and an override that is behind is a note.

## `gadfly method resolve`

```
gadfly method resolve --root <folder> [--harness <claude|pi|codex>]
```

A review skill runs it once, at its first step, with the plugin's folder as `--root`. It prints lines of `key: value`:

```
flavor: acme on default
core: /home/user/.local/state/gadfly/resolved/3f2a9c81b04e/core
model.second-opinion: <a model>
coverage: flavor: acme on default
coverage: override: core/lenses/security.md by acme (current)
coverage: gadfly: 4.1.0
```

`core:` names the folder that the review reads its material from. With the default flavor alone it is `<root>/core`, and no folder is written. With a flavor on top it is a folder of the files in effect, with a `manifest.json` beside it that lists each slot's files. A `model.<tier>` line appears only for a tier whose model is set for that harness. A `riskRulesDir:` line appears only where the settings or a flavor set that key, and the review passes it to the routing script. The review copies each `coverage:` line.

It exits `0` when done, `1` when the plugin and gadfly are two major versions, and `3` for a fault in a flavor or a folder that cannot be written.

## `gadfly extension`

```
gadfly extension add <name> -- <program> [arguments...]
gadfly extension remove <name>
gadfly extension list
gadfly extension sync
gadfly extension run <name> <command> [arguments...]
```

An extension is a program that a person registered on this machine. It can supply a flavor, add checks to `gadfly doctor`, and add commands. gadfly starts it with its arguments and one more, the name of a call: `describe`, `flavor`, `checks` or `run`. `docs/extensions.md` in gadfly's repository is the API.

| Command | What it does |
|---|---|
| `add` | Asks the program to describe itself, records its full path in `extensions.json` beside the settings file, and asks for its flavor's folder. The same name again replaces the program. A name that a gadfly command has is refused. |
| `remove` | Takes it out of the registry, with the record of its last sync. |
| `list` | Prints each extension, its program and its flavor's last sync. It starts no program. |
| `sync` | Asks each extension for its flavor's folder and records the answer. One that does not answer keeps the folder of its last answer, and the command exits `1`. |
| `run` | Runs one command of an extension with gadfly's input and output, and exits with its status. The extension's name works as a command of gadfly too, in the place of `extension run <name>`, while no gadfly command has that name. |

`gadfly settings set flavor extension:<name>` chooses an extension's flavor. A review reads the folder of the last sync and starts no program. `gadfly update` syncs too, and `extensions.syncOn` names more times: `precheck`, the default, `sweep`, and `review`, which asks the flavor's own extensions during a review when the answer is older than `extensions.reviewMaxAgeHours`.

It exits `0` when done, `1` for a refusal or a flavor that was not refreshed, and `3` for a fault, such as an extension of another API version.

## `gadfly update`

```
gadfly update [--check | --plugins]
```

`update` installs the latest release of gadfly over the one that runs, and then the plugin at the same release in each harness. The setting `update.version` holds a machine at one release. With nothing newer, it only brings the plugin in each harness to the binary's version, and the bot's automations to the binary's wording.

It takes these steps, and stops at the first that fails:

1. It takes the sweep's lock, and waits for a running sweep or another update for as long as `update.lockWaitSeconds` gives, 60 seconds by default. After a wait it looks again: when another update has replaced the binary meanwhile, it installs nothing and says so.
2. It downloads the release's archive and `checksums.txt` beside the binary, with `gh`.
3. It makes three checks. The archive matches `checksums.txt`. On macOS, the new binary carries a valid signature of the Developer ID team that signed the running one, which `codesign --verify` checks. When GitHub lists an attestation of build provenance for the archive, `gh attestation verify` passes.
4. It runs the new binary twice, with `--version` and with `update --check`.
5. It keeps the present binary as `gadfly.previous` in the same folder, and puts the new one in its place.
6. It runs the binary where it now is. When that fails, it puts the previous binary back, and skips that release from then on.
7. It starts the new binary, which installs the plugin in each harness, brings the bot's automations up to date, as `gadfly bot update` does, and asks each extension for its flavor.

The release workflow attests each archive. Once a machine has installed a release that had one, it installs only a release that has one, and no setting turns that off: a release with none, after releases that had one, is what a release that somebody tampered with looks like. `update.version` can still name a release from before the first one that passed on that machine, so that a machine can go back. `update.attestation` set to `required` asks for an attestation from the start, and a release that `update.version` names is installed all the same. When GitHub cannot be asked, a machine that needs an attestation refuses and says that the question failed.

A running binary that no Developer ID signed asks nothing of the new binary's signer, and `update` says so. Every release for macOS is signed, so this is a binary that was signed again by hand.

For the plugin, `update` acts on each harness on `PATH`, or on the ones that `update.harnesses` names. It holds the sweep's lock while it does, because it removes a harness's marketplace before it adds it again. In Claude Code it changes the marketplace in your own settings only: a project's settings that declare the marketplace stay as they are. It leaves alone a plugin that somebody set up by hand: one from a local folder, from another repository, or from the older marketplace `gadfly-bench`. Restart running sessions to load a plugin that it installed.

| Flag | Effect |
|---|---|
| `--plugins` | Install the plugin at the binary's own version in each harness, and download no binary. |
| `--check` | The precheck of the daily automation. Exit 0 when a release is there to install, when an automation of the bot has a prompt, a precheck or a precheck time limit that differs from what this gadfly writes, and also on any error, so that a fault never skips a run. Exit 1 when there is nothing to do. It gives up after `update.checkSeconds`, 45 seconds by default. With `precheck` in `extensions.syncOn`, it first asks each extension for its flavor. |

`update` refuses three things, and prints the command to run instead: a build from a clone, a binary that mise or Homebrew installed, and a folder that it cannot write.

`update` exits:

- `0` when it installed a release, or had nothing newer to install.
- `1` when it refused, when a sweep or another update held the lock past the wait, or when the plugin was not installed in a harness. The binary stays in that last case.
- `2` for wrong arguments.
- `3` for a fault, such as a download that failed, or a new binary that failed where it was installed.

### Updates in the background

At most once in `update.noticeHours`, 24 by default, a command looks for the release that `update` would install, a pinned one too. The look gives up after `update.noticeSeconds`, and is silent on any failure. With `update.auto`, on by default, the command then starts `gadfly update` in the background, logged to `update.log` in the state folder. A later command says once how it ended. With `update.auto` off, or where `update` would refuse, the command only says that a release is out, unless `update.notice` is off or `update.version` is set. Its lines go to stderr, to a terminal only.

No look follows `gadfly update`, `skills`, `completion`, `bot print`, `sweep --check`, `--version`, or a shell's question of what can follow.

## `gadfly completion`

```
gadfly completion <bash|zsh|fish|powershell>
```

`completion` prints a script for a person's shell. Once the shell has loaded it, the tab key completes gadfly's commands and flags, the names of the skills after `gadfly skills get`, the keys after `gadfly settings set`, and the values of the flags that take one of a few words. An agent has no use for it.

Load it where your shell starts:

- bash: `source <(gadfly completion bash)`. The script needs the bash-completion package. The bash 3.2 that macOS ships cannot read a script that way: there the line is `eval "$(gadfly completion bash)"`.
- zsh: `source <(gadfly completion zsh)`, after `compinit` has run
- fish: `gadfly completion fish | source`
- PowerShell: `gadfly completion powershell | Out-String | Invoke-Expression`

The script holds no list of commands. At each press of the tab key it asks the `gadfly` on your `PATH` what can follow, so it needs no update when gadfly gets one. That question reads no setting, calls no other program and prints no notice.

It exits `0` when it printed the script, and `2` for a word that names none of the four shells.

## `gadfly queue`

```
gadfly queue [requested|mine|all] [--format markdown|json] [--exclude <qualifier>]...
gadfly queue preflight
```

`queue` answers two questions about pull requests, from GitHub and fixed rules. It reads no diff and judges no change.

| Word | What it prints |
|---|---|
| `requested` | The pull requests that wait on your review, and whether anything changed since you last looked at each one. It holds every pull request that asks for your review, and also each one that you reviewed or commented on without being asked. |
| `mine` | Your own open pull requests, and what each one needs from you: it is ready to merge, a reviewer is silent, changes are requested, the checks fail, or it has conflicts. |
| `all` | Both. No word means the same. |

It prints markdown, to show as it is. A line that starts with `NOTE-PENDING` marks an entry whose diff is worth a read: the `gadfly-pr-queue` skill replaces each one with a line about what changed. `--format json` prints the same queue for another program. Its first section has the key `reviews`.

The organizations come from the setting `orgs`, or from `GITHUB_ORGS`. The list is the boundary of the search, and it has no default. With no list, `queue` stops and says how to set one, and never searches all of GitHub. It is never worked out from your memberships either.

```
gadfly settings set orgs my-org my-other-org
```

### Leaving pull requests out

The setting `queue.exclude` is a list of GitHub search qualifiers. The queue leaves out every pull request that matches one of them, in both sections. Write each as `name:value`, with no dash before it. Its built-in value leaves out Dependabot's pull requests.

| To leave out | Add |
|---|---|
| a bot's pull requests | `author:app/renovate`, `author:app/github-actions`, one for each bot. GitHub's search has no qualifier for every bot. |
| either of two labels | `label:bug` and `label:wip`, as two items. An item holds no comma. |
| release-please's release pull requests | `label:"autorelease: pending"` |
| drafts among your own | `is:draft`. `requested` never holds a draft. |
| one repository | `repo:my-org/noisy` |

```
gadfly settings set queue.exclude author:app/dependabot author:app/renovate 'label:"autorelease: pending"'
```

`set` replaces the whole list, so name Dependabot again to keep leaving it out. `--exclude <qualifier>` adds one for a single run, and can be given more than once.

An item is one qualifier: a name, a colon, and a value that is one word or a text in double quotes. It holds no backslash, no comma and no dash before it. Each item is negated, and no item can hold a second qualifier, so the list can only narrow the search. Should one ever reach further, the queue still drops every pull request from outside your organizations before it prints.

`queue preflight` checks what the queue needs and prints one line: who `gh` is logged in as, which `gadfly` this is, and the organizations, with where that list came from.

```
$ gadfly queue preflight
ok: gh authed as octo, gadfly 3.4.0, orgs: my-org my-other-org (from the settings file)
```

A run of `all` makes six calls to GitHub: one for your login, three searches, and one for the details of each section, or more for a section with more than 25 pull requests. A search reads at most 100 results, and `queue` stops when a search has more.

`queue` needs `gh`, logged in with the `read:org` and `repo` scopes. It exits:

- `0` when it printed the queue.
- `1` when it could not: no organizations, no `gh` or no login, or a call to GitHub that failed. It then prints one line on stderr that starts with `pr-queue:`, and nothing on stdout.
- `2` for wrong arguments.

It is the Go version of the script that the `gadfly-pr-queue` skill called before, with the same rules and the same keys in its JSON.

## `gadfly batch`

```
gadfly batch preflight [--review-cmd <command>]
gadfly batch plan <pr>... [--max <n>] [--neighbors <repos>] [--force] [--review-cmd <command>]
gadfly batch launch <plan> --wave <n> --prompt-dir <dir> [--dry-run] [--no-confirm]
gadfly batch wait <plan> --wave <n> [--start-grace <seconds>] [--deadline <seconds>]
gadfly batch sweep [--max <n>] [--review-cmd <command>] [--dry-run] [--check] [--timing] [--quiet-repeats]
gadfly batch close-session
```

`batch` reviews pull requests as background agents: one Orca worktree and one agent's terminal for each pull request. The `gadfly-review-batch` skill drives it, and writes each agent's prompt. The commands here gather the facts, place the reviews, start the agents and watch them.

| Verb | What it does |
|---|---|
| `preflight` | Checks that `gh` is logged in, that Orca's runtime answers, and that loupe is new enough when the review command writes loupe runs. Prints two lines: what it found, and which mode is in force. |
| `plan` | Reads the pull requests from GitHub, the worktrees from Orca and the rounds from loupe, works out how the pull requests relate, and writes the plan file. Prints the file's path. It starts nothing. |
| `launch` | Starts one agent for each pull request of a wave, and records each one in the plan file. Then it waits for each agent to take up its prompt. |
| `wait` | Watches a wave until each agent has finished, and prints one line for each. Exits 1 when one failed or the deadline passed. |
| `sweep` | The whole review queue. The section on `gadfly sweep` below describes it. |
| `close-session` | Closes the Orca tab that it runs in, once the session's turn has ended. It starts a worker and returns at once. |

A pull request is written as a number, `#N`, `repo#N`, `owner/repo#N` or its URL. A number alone means the repository of the folder that you are in.

**The plan file** is `/tmp/review-batch-plan-<id>.json`, where the id is made from the pull requests' names. A second plan of the same pull requests reaches the same file and keeps its record of what was launched. `launch` and `wait` take the path that `plan` printed, and refuse a file that belongs to another batch.

**An earlier launch holds a new one back while its agent can still be there.** `launch` reads the records of every plan file of yours, and not only of its own. It passes over a pull request whose newest launch on record can still be at work, with `already launched — skipping`: for fifteen minutes after that launch, for as long as that launch's terminal is open, and for as long as an agent is in the review's worktree. The head and the review command of that launch do not matter, because the worktree is the pull request's. A terminal that is open with no agent in it holds a setup that runs long or that failed, or the shell that an agent left, and the line says to close that tab. Once the terminal is gone, `launch` starts the review again. After a launch at the same head and for the same review command it says so, and the new record carries `attempt`, which is 2 for the second launch of a head. A second or later launch that fails is recorded too, with `failed` and no terminal, and the rest of the wave is launched all the same.

**A pull request from a fork, or from an author who is no owner, member or collaborator, is launched as untrusted.** Its worktree is made at the base branch and moved to the pull request's head with git hooks off, the repository's setup does not run, and the agent starts with your user settings alone. git's hooks and its file monitor are also off for the agent and for every command that the agent starts, so a `git status` there runs no script of the pull request. Two things on your machine can still run the pull request's code, and gadfly turns neither off: a mise setting that trusts a folder above the worktree (`trusted_config_paths`), and a shell prompt that runs git in the folder that it shows.

**The verbs read their own arguments,** with the rules of the script that they replace. A flag's value is the next word: `--max 4`, and never `--max=4`. A flag that no verb knows stops the command, so that a typing mistake never becomes a pull request's number. A failure prints one line on stderr that starts with `review-batch:`, and the status is 1. `--help` prints a verb's help.

What a flag does not give comes from the settings under `batch.`: how many reviews run at once, the review command, the commands that write loupe runs, and each time limit. `gadfly settings` lists them. The variables that the script read still feed them, such as `REVIEW_BATCH_REVIEW_CMD` and `REVIEW_BATCH_ORCA_TIMEOUT_S`.

`batch` needs `gh`, Orca with its command-line program on `PATH`, `git`, and loupe when the review command writes loupe runs. `gadfly doctor --for gadfly-review-batch` checks each.

## `gadfly sweep`

```
gadfly sweep [--max <n>] [--review-cmd <command>] [--dry-run] [--quiet-repeats]
gadfly sweep --check [--review-cmd <command>] [--timing]
```

`sweep` is `gadfly batch sweep` under a shorter name. It reads the queue of `gadfly queue requested`, tidies up after earlier reviews, plans what the queue holds, and prints a report as markdown. It starts no agent itself: where reviews can be launched with no pick, the report names a plan file, and `gadfly batch launch` starts them.

A review whose agent ended before it wrote a round is launched once more by the next sweep, once its terminal is gone. The sweep does that once for a head. It holds a review back, gives its place to the next one, and names it in the report under `Launched before, and no agent is left`, in two cases: the terminal of its earlier launch is still open with no agent in it, and it was launched twice at that head. Close the tab in the first case, and the next sweep launches the review. Name the pull request to `gadfly batch plan` in the second, to launch it again yourself. This holds for the reviews that the sweep launches with no pick: one that is yours to pick stays in the report as it is.

The tidying comes first, and each part is in the report only when it did something:

- It sends one message, the review command, to an earlier agent that stopped on an API error, or on a session limit whose reset time has passed. Each such message is recorded and never sent twice.
- It closes the tab of a review whose every loupe round is published and whose agent has rested for an hour.
- It removes the worktree, the branch and the fetched ref of a review whose pull request is merged or closed, unless that would lose work: an unpublished round, uncommitted changes, a commit that is on no other ref, or a process that still works there.
- It removes the leftover worktrees of the reviews' subagents, each only when it is clean and idle.

One sweep runs at a time. A second one stops while the first holds the lock, `sweep.lock` in `${XDG_STATE_HOME:-~/.local/state}/gadfly-review-batch`, and `gadfly update` waits for the same lock. `sweep-state.json` beside it holds the queue of the last sweep, the messages that were sent, what the sweep kept and said today, when it read its queue, and how many reviews it left that can start with no change on GitHub.

| Flag | What it changes |
|---|---|
| `--dry-run` | The sweep says what it would send, close and remove, and does none of it. It still takes the lock and writes plan files. |
| `--quiet-repeats` | The sweep leaves out each lasting line that a sweep already printed on the same day: the fault that stops the sweep, a warning, a step of the tidying that failed, a tab or a worktree that the tidying kept, a pull request that is skipped because this machine has no clone that Orca tracks, an agent that is held for a session limit, a review that the sweep gave up, and an unread review that holds the sweep back. A new line is printed at once, and so is a kept thing whose reason changed. A sweep that stops on a fault which was already printed that day prints nothing, and still exits 1. It is for a sweep that runs every hour. |
| `--check` | Answers whether a sweep has work, and starts nothing. See below. |

### The check

`gadfly sweep --check` is the precheck of an hourly sweep. Orca runs it first, and starts the agent only when it exits 0.

| Status | Meaning |
|---|---|
| `0` | There is work: a review that the sweep would start, a finished review's tab to close, a merged or closed pull request's review to retire, or a stalled agent to nudge. Also every case in which the check could not tell: a call that failed, a settings file that cannot be read, or the time running out. |
| `1` | The check established that there is nothing to do. |

So no fault can make an hour's sweep vanish: the run goes ahead, and the sweep meets the same fault and exits 1. It prints the fault on stderr. With `--quiet-repeats` it prints a fault once on a day, so a later sweep of that day that meets the same fault exits 1 and prints nothing.

Give the check the `--review-cmd` that the sweep gets. It changes which reviews a sweep would start, so a check with another value answers for another sweep. A value that comes from the settings is the same for both. `--max` does not change the check's answer.

Orca gives a precheck a short `PATH`, which holds `gh` and `git` and not `orca`. So the check first adds, after the folders of its own `PATH`, the folders where `gadfly bot setup` found `orca`, `gh`, `git` and `loupe`, or the folders of the setting `bot.precheckPath`. `gadfly update --check` does the same.

The check takes no lock and writes no file. It asks Orca and loupe first, then looks up the pull requests whose reviews may be due to retire, and reads the queue last, because the queue is the slow part. It looks pull requests up several at a time (`sweep.checkParallel`). It stops at the first work that it finds, and gives up after `sweep.checkSeconds`, 45 by default. It does not look inside a worktree. A review that the sweep kept today for a reason that only a person can clear, such as uncommitted work, does not count as work again on the same day.

Two more rules keep the check's answer the sweep's own:

- An earlier launch counts as it does in the sweep. A review that was launched minutes ago is no work. A review whose one launch is gone, terminal and agent, is work, because the launch starts it again. A review that the sweep holds back for you is work once on a day, so that the report names it, and no work for the rest of that day. That holds with an unread review too, which stops every launch and no line of the report.
- An agent that stopped on a session limit is work once, while no sweep has recorded when its limit ends. The sweep that then runs records that time, and from then on the agent is work again only after it.

`--timing` prints one line for each part with how long it took: the queue, Orca, loupe and the lookups of pull requests. A part that the check never reached says so, because the check stops at the first work that it finds. A part that was still running when the check's time ran out says `still ran after <time>, when the check gave up`, and it is the part to look at. With `sweep.checkChangedOnly` on, the question of what changed has a line of its own.

```
$ gadfly sweep --check --timing
timing: the queue 11.24s
timing: orca 0.31s, 2 calls
timing: loupe 0.05s, 1 call
timing: lookups 0.92s, 4 pull requests
```

Two settings make the check ask less, and both are off unless you turn them on. With `sweep.checkChangedOnly`, the check first asks GitHub whether any pull request in the queue's scope was updated since five minutes before the last sweep read its queue. When none was, no tidying is due, and that sweep left no review that can start with no change on GitHub, it answers at once, without reading the queue. Such a review is one that the sweep planned, one past the number that runs at one time, one that an unread draft holds back, one whose agent is still at work, and one whose repository has no clone or no Orca repository on this machine. So this way saves time only while no review is under way and every repository of the queue can be hosted here. With `sweep.checkLightQuery`, the check is to read the queue with a smaller query. That query is not built yet, so the setting changes nothing today. Each way trusts a smaller question than the sweep asks, so it can skip an hour that had work, and each falls back to the full check when its answer is not certain.

## `gadfly bot`

```
gadfly bot status
gadfly bot setup
gadfly bot update
gadfly bot print <sweep|daily|setup>
gadfly bot image <file>
```

`bot` manages the Orca bot that runs the review sweep every hour, and `gadfly update` once a day. `docs/bot.md` in gadfly's repository is the guide for a person who sets one up.

Orca keeps two strings for each of the bot's two automations: its prompt and its precheck. The prompt is one fixed sentence, "Run `<path>/gadfly bot print sweep` and follow what it prints." So the steps that the bot follows are text inside the binary, and change with an update of gadfly. Both strings hold the binary's full path. Orca also keeps the time that it gives the precheck, which is the setting `bot.precheckSeconds`, from 1 to 600 seconds.

| Command | What it does |
|---|---|
| `status` | Prints the bot, and for each automation its schedule, whether it is on, whether its prompt, its precheck and the precheck's time limit are current, and how many of its last runs the precheck skipped. `bot.statusRuns` gives how many runs it counts, 50 by default. It names a program that is no longer in the folder where a precheck looks for it, and any other automation of the bot. It only reads. |
| `setup` | Finds the bot named by `bot.name`. Finds the Orca project named by `bot.project`, or makes it: a git repository with one empty commit in the folder of `bot.projectFolder`. Creates the two automations, named by `bot.sweepName` and `bot.dailyName`, on the schedules of `bot.sweepSchedule` and `bot.dailySchedule`, both turned off. What it finds, it leaves as it is, so it can run again. |
| `update` | Compares each automation's prompt, precheck and precheck time limit with what this gadfly writes, rewrites what differs, and prints the old value. An old prompt of several lines is one that its owner wrote: `update` first writes it whole into a file under `bot-replaced` in gadfly's state folder, and prints its first line and that file's path. `gadfly update` runs it as its last step. |
| `print` | Prints one of three texts with the settings' values and the binary's full path in place: `sweep` and `daily` are the steps of the two automations, and `setup` says how to make the bot. It asks Orca nothing and writes nothing. |
| `image <file>` | Writes the image of gadfly's own bot to a new PNG file, to choose as your bot's image in Orca. |

Three things gadfly does not do. It does not make the bot: Orca makes one only from its own app, so with no bot `setup` prints the text of `print setup` and exits 1. It never changes a schedule, turns an automation on or off, or changes where results go: those are the owner's. And it never reads or writes the bot's own files.

`setup` refuses two bots with the name, two projects with the name, a project folder that holds files and is no git repository of its own, and a folder that Orca already tracks under another name than `bot.project`. `update` and `gadfly update --check` change nothing and report no failure on a machine with no Orca, an Orca from before bots, no bot of that name or no automation. `gadfly bot update` then prints `nothing was updated:` and which of them it is, and exits `0`. It prints `the bot's automations are current` only when it compared one.

`bot.json` in gadfly's state folder records the bot's name, the id of each automation, and the folder where each of `orca`, `gh`, `git` and `loupe` was found. An automation is found by its name. Where no automation of the bot has the name, the one with the id on record is it, for as long as its prompt is still gadfly's sentence. So an automation that you renamed in Orca stays gadfly's, and `setup` makes no second one beside it. To take an automation back, rename it in Orca and give it a prompt of your own: gadfly then leaves it alone. With that file lost, `setup` finds both automations again by their names.

`setup` and `update` write this binary's full path into Orca. From a build that is no release they say so: `gadfly update` does not replace such a build, so the automations run it until a released gadfly's `gadfly bot update` rewrites them. Run `gadfly bot update` after the binary moves to another folder too.

`bot` exits `0` when done, `1` for a refusal, `2` for wrong arguments, and `3` for a fault.

## `gadfly skills`

```
gadfly skills list
gadfly skills get <name>
```

Each gadfly skill has two files. `skills/<name>/SKILL.md` is a stub, which is what a harness loads. `skill-guides/<name>.md` is the skill's text, and the binary carries it. The stub tells the agent to run `gadfly skills get <name>` and to follow what that prints. So the guide that an agent follows is the guide of the `gadfly` that it runs, and the commands that the guide names are the commands of that binary.

`skills list` prints one line for each guide: its name, and what the skill does.

```
$ gadfly skills list
gadfly-cli             Check a machine, change a setting, update gadfly, and look up any gadfly command
gadfly-pr-description  Write or refresh the description of a pull request
gadfly-pr-feedback     Work through the review feedback on your own pull request
gadfly-pr-queue        Show the pull requests that wait on your review, and your own that need you
gadfly-review-batch    Launch a review of each pull request as its own agent in Orca
gadfly-review-local    Review the changes in the working tree or on the branch
gadfly-review-pr       Review a pull request, and prepare the findings as a loupe draft
gadfly-review-repo     Review a whole codebase, one folder at a time
```

`skills get <name>` prints one guide as Markdown. The first and the last line of the output are not part of the guide. Each is an HTML comment. The first names the guide and says how many lines the output has, and the last names the guide and the version of the binary that printed it.

A harness cuts a long output short, and each harness keeps a different part of it. So a stub tells the agent to look for both lines, and to read the rest when one is missing or the harness says that it left part out. Claude Code keeps an output over about 30 KB in a file and shows its start, which happens for the guides of `gadfly-review-pr` and `gadfly-review-batch`: the agent reads the rest from that file. No guide is larger than 45,000 bytes, which Codex and Pi deliver whole.

Both commands read the binary alone. They read no file and no setting, and they start no other program, so they work on a machine where everything else is broken.

A guide still names files of the plugin: the flow steps and checklists under `core/`, and the references of its own skill. Those are read from the plugin's folder. Keep the plugin and the binary at one version, which `gadfly update` does. `gadfly doctor` reports a plugin at another version.

Every skill needs the binary. When `gadfly` is not on `PATH`, a stub tells the agent to stop and to print the command that installs it. When the command fails for any other reason, the agent stops and prints the command's error. A stub tells the agent not to work from a copy of the guide in the plugin's folders, because the guide is what the binary prints.

`skills` exits `0` when it printed, and `2` for wrong arguments, which includes a name that no guide has.

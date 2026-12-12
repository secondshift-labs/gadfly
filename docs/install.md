# Install

## Requirements

`gadfly doctor` checks a machine for each row of this table, and prints the fix for each gap. [The command reference](../skill-guides/gadfly-cli.md) describes it.

| Check | What it looks for | Needed by |
|---|---|---|
| `git` | `git` runs | every skill but `gadfly-pr-queue` and `gadfly-cli` |
| `python3` | `python3` runs | `gadfly-review-local` and `gadfly-review-pr`, for the routing script; `gadfly-review-repo` in Codex, where it can start `review-agent.py` |
| `jq` | `jq` runs | the three review skills |
| `bash` | `bash` runs | `gadfly-review-batch`, whose terminal runs a repository's setup with it. For the three review skills it is a note and never a gap: in Claude Code, the hook that keeps gadfly's agents from writing to GitHub is a bash script, and without bash the hook is off |
| `gh` | the GitHub CLI runs | `gadfly-review-pr`, `gadfly-review-batch`, `gadfly-pr-queue`, `gadfly-pr-feedback` and `gadfly-pr-description` |
| `gh-login` | `gh` is logged in with the `repo` and `read:org` scopes | the same five |
| `loupe` | loupe is 0.26.0 or later | `gadfly-review-pr` and `gadfly-review-batch` |
| `lsof` | `lsof` runs | `gadfly-review-batch` |
| `mise` | reported as present or absent, and never a gap | `gadfly-review-batch`, which marks an untrusted pull request's mise config where mise exists |
| `claude` | Claude Code runs | `gadfly-review-batch`, which starts `claude` in each terminal |
| `orca` | Orca's CLI is on `PATH` | `gadfly-review-batch` |
| `orca-runtime` | Orca's runtime is reachable | `gadfly-review-batch` |
| `orca-schema` | Orca still has the commands and flags that gadfly uses | `gadfly-review-batch` |
| `plugin-version` | the gadfly plugin in each harness is at the binary's version; skipped for a build that is not a release | every skill |
| `settings` | the settings file can be read, every key in it is known, and every value passes its check | every skill |
| `flavor` | the flavor in effect can be used: each folder of its chain is there, each has its top file and supports this major version, and each override has its record. An override that is behind is a note and never a gap | every skill |
| `orgs` | the setting `orgs` has a value, so the queue has organizations to search | `gadfly-pr-queue`. For `gadfly-review-batch` it is a note and never a gap, because only a sweep reads the queue |
| `clone-roots` | each folder that the setting `cloneRoots` names is there. With none set it is a note: a batch then looks among Orca's repositories and under the folder that it starts in | `gadfly-review-batch` |
| `sweep-lock` | the folder that holds the sweep's lock can be written, so that a sweep and `gadfly update` can each take it | `gadfly-review-batch` |

- The Orca bot that runs the sweep every hour is orca-bots' now: `orca-bots doctor --for gadfly-review` checks it, and runs `gadfly doctor --for gadfly-review-batch` for the sweep's own needs. [The bot](bot.md) says what moved where.
- On a machine where `gadfly bot` set up the Orca bot and orca-bots has not taken it over yet, `gadfly doctor` has a note `orca-bot` after these rows, with what to run. [The bot](bot.md) says more.
- Install loupe with `gadfly doctor --fix`, or with `curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh`.
- Each repository in a batch MUST be an Orca repo.
- In Claude Code, reviewers run on Opus and verifiers on Sonnet. A team review's Correctness lens asks for Fable, and falls back to Opus where Fable is unavailable. Codex takes its models from `harnesses/codex/models.toml`.

Each skill checks its own prerequisites at its first step, and stops with the missing tool's name.

Each skill loads its guide from the `gadfly` binary: the skill's file in a harness is a stub that tells the agent to run `gadfly skills get <name>`. So every skill needs the binary. With no `gadfly` on `PATH`, a skill stops and prints the command that installs it. A harness's marketplace installs the plugin alone, so install the binary too, as the next section says. `gadfly-pr-queue` runs `gadfly queue`, and `gadfly-review-batch` runs `gadfly batch` and `gadfly sweep`. Both were scripts before, so neither skill needs Node, zsh or a `jq` of its own any longer.

## The `gadfly` binary

Install it from a release:

```
curl -fsSL https://secondshift-labs.github.io/gadfly/install.sh | sh
```

The installer downloads the archive for your machine, checks it against the release's `checksums.txt`, and puts `gadfly` in `~/.local/bin`. Then it runs `gadfly update --plugins`, which installs the plugin at the same release in each of Claude Code, Codex and Pi on `PATH`.

GitHub Pages serves the installer of the `main` branch at that address. It downloads the release's files with `curl`, so it needs neither `gh` nor a login. Where `curl` is missing or gets no file, it falls back to `gh`.

| Variable | Effect |
|---|---|
| `GADFLY_VERSION` | Install that release, such as `3.4.0`, and not the latest one. |
| `GADFLY_INSTALL_DIR` | Install into that folder, and not `~/.local/bin`. |
| `GADFLY_NO_PLUGINS` | Install the binary alone. `CI` does the same. |

A release carries the binary when its page lists `gadfly_*.tar.gz` files. The macOS binaries are signed with a Developer ID and notarized.

### Updating

`gadfly update` installs the latest release over the one that runs, and then the plugin at the same release in each harness. It asks GitHub and downloads through `gh`, which must be installed and logged in, unlike the installer. [The command reference](../skill-guides/gadfly-cli.md#gadfly-update) gives its checks.

- To hold a machine at one release, run `gadfly settings set update.version 3.4.0`. `gadfly update` then installs that release and no other. A machine that updates itself installs that release too, within a day, an earlier one as well.
- gadfly updates itself. At most once a day, a command looks for a newer release and starts `gadfly update` in the background, and a later command says how that ended. `gadfly settings set update.auto false` turns that off. A command then only says on stderr that a newer release exists, and `gadfly settings set update.notice false` turns that off too.
- `gadfly update` installs a release over a release. A binary that mise or Homebrew installed is updated with that tool, and does not update itself: at most once in `update.noticeHours`, a day by default, a command says that a newer release is out and names that tool's command. For Homebrew it is `brew upgrade gadfly`. For mise, gadfly asks mise which config asks for the gadfly that runs, and whether mise has a newer release for it, and names `mise upgrade --global --bump gadfly` for the global config, `mise upgrade --bump gadfly` with the project config that it edits, `mise -C ~ upgrade --bump gadfly` for a `mise.toml` in your home folder when you work outside it (the command names the folder's full path, in quotes if it has a space), or `mise use -g github:secondshift-labs/gadfly@latest` where no config asks for it, as after a bare `mise install`. Each uses the name that your mise config gives gadfly, an alias too, and names the release that mise would install. Where mise still holds every newer release back with `minimum_release_age`, the command says nothing. After that tool installs the release, `gadfly update` has nothing newer to install, and does its last step: it installs the plugin in each harness at the new release, and syncs the extensions. Unless mise's `pin` setting is on, `mise upgrade --bump` keeps how you asked for gadfly: `latest` stays `latest`, and an exact version moves to the new release.

### Shell completion

`gadfly completion <shell>` prints a script that completes gadfly's commands, flags, skill names and setting keys at the tab key. Load it where your shell starts: `source <(gadfly completion zsh)` after `compinit`, `source <(gadfly completion bash)` with the bash-completion package, or `gadfly completion fish | source`. The bash 3.2 that macOS ships needs `eval "$(gadfly completion bash)"`. [The command reference](../skill-guides/gadfly-cli.md#gadfly-completion) has the line for PowerShell.

### From a clone

```
mise trust && mise install
mise run build
```

The build writes `dist/gadfly`. Inside the clone, mise puts `dist/` first on `PATH`, so `gadfly` is the build of that worktree. Such a build is not a release: `gadfly update` refuses it, and it prints its version as `git describe` gives it.

## Access and release tags

gadfly is a public repository. Each harness clones it with git, and needs no login for that.

Pin a release tag. The [Releases page](https://github.com/secondshift-labs/gadfly/releases) lists each tag that release-please cut, with its notes. `CHANGELOG.md` covers every release, including 3.0.0 and 3.1.0, which have no Releases entry. The examples below use `vX.Y.Z` for the tag.

## Claude Code

```
/plugin marketplace add secondshift-labs/gadfly#vX.Y.Z
/plugin install gadfly@gadfly
```

The `#vX.Y.Z` suffix pins the marketplace to that tag. Without it, the marketplace follows `main`. Tags up to `v3.1.0` name the marketplace `gadfly-bench`, so install those as `gadfly@gadfly-bench`.

To move to a new tag, run `/plugin marketplace remove gadfly`, then add and install again with the new tag.

To try a local checkout, run `/plugin marketplace add /path/to/gadfly`, then `/plugin install gadfly@gadfly`.

The plugin gives Claude Code two hooks, which run before each call of the Bash tool. The first keeps gadfly's agents from writing to GitHub, and is always on. The second, off by default, asks for a review before a branch's first pull request: the first `gh pr create` from a branch is stopped once, with a message that tells the agent to run `gadfly-review-local` on the branch and fix what it finds, and the next one passes. To turn it on, run `gadfly settings set hooks.prNudge true`, or set the key in a flavor's `defaults.json`. It needs `jq`. Codex and Pi load neither hook.

## Codex

```
codex plugin marketplace add secondshift-labs/gadfly --ref vX.Y.Z
codex plugin add gadfly@gadfly
```

Codex reads `.agents/plugins/marketplace.json`. `gadfly-review-batch` stops at its first step in Codex.

## Pi

```
pi install npm:pi-subagents
pi install git:github.com/secondshift-labs/gadfly@vX.Y.Z
```

The skills spawn package agents, so `pi-subagents` MUST be installed. To move to a new tag, run `pi remove` with the old source, then `pi install` with the new one. `gadfly-review-batch` stops at its first step in Pi.

## Skill and agent names

Every skill's name starts with `gadfly-`. Pi and Codex keep all skills in one list, so the prefix is what tells gadfly's skills from another package's. Three skills had no prefix in the package that they came from: its `pr-queue`, `pr-feedback` and `pr-description` are `gadfly-pr-queue`, `gadfly-pr-feedback` and `gadfly-pr-description` here. The names without the prefix do not load. The batch skill's sweep no longer reads `PR_QUEUE_BIN`: it runs `gadfly queue`, so a hook that sets the variable can drop it.

The skill names differ by harness:

| Harness | Skill | Agents |
|---|---|---|
| Claude Code | `/gadfly:gadfly-review-local` | `gadfly:reviewer`, `gadfly:verifier`, `gadfly:codebase-reviewer` |
| Pi | `/skill:gadfly-review-local` | `gadfly.reviewer`, `gadfly.verifier`, `gadfly.codebase-reviewer` |
| Codex | `gadfly-review-local` | native Codex agents that read `agents/*.md`, or `harnesses/codex/review-agent.py` where those are unavailable |

## Settings

A setting is a value in a file, or an environment variable. `gadfly settings` prints each key, its value and where the value came from, and [the command reference](../skill-guides/gadfly-cli.md#gadfly-settings) describes its commands.

**A command reads the keys that it needs.** `gadfly` stores every key below, and a key takes effect in the release whose command first reads it. `gadfly update` reads the keys under `update`. `gadfly queue`, which the `gadfly-pr-queue` skill calls, reads `orgs` and `queue.exclude`. `gadfly batch` and `gadfly sweep`, which the `gadfly-review-batch` skill calls, read `cloneRoots` and the keys under `batch` and `sweep`, and a sweep's queue follows `orgs` and `queue.exclude` too. The three review skills read `flavor`, `lensModels`, `riskRulesDir` and `risk.verdict` through `gadfly method resolve`, at their first step. A flavor that only a harness's settings name, through a variable, is one that `gadfly` does not see at a terminal: `gadfly settings set flavor <folder>` gives every reader the same one.

### The variables that the skills read

| Variable | Read by | Default |
|---|---|---|
| `GADFLY_FLAVOR`, and `GADFLY_OVERLAY` after it | `gadfly`, which gives the flavor to every skill and command. It feeds the setting `flavor` | none: the review uses the default flavor alone |
| `GADFLY_CLONE_ROOT` | `gadfly-review-pr`. For `gadfly-review-batch` it feeds the setting `cloneRoots`, as a colon-separated list | `~/projects` for the PR skill, none for batch |

### The settings file

The file is `settings.json` in the `gadfly` folder under `XDG_CONFIG_HOME`, or under `~/.config` when that variable is not set. It is one JSON object, in which a key with a dot is a nested object: `batch.max` is the member `max` of the member `batch`.

```
gadfly settings init            # create the file from the variables that are set
gadfly settings set batch.max 2
gadfly settings unset batch.max
```

A value comes from the first of these that has it:

1. An environment variable, for a key that has one.
2. The settings file.
3. The defaults of the flavor in effect, for every key but `flavor` and `update.version`.
4. The built-in value.

`gadfly` reads `GADFLY_FLAVOR` before `GADFLY_OVERLAY`. A review asks `gadfly` for the flavor at its first step, so the settings and a review name the same one. [Flavors](flavors.md) describes a flavor's folder, and the defaults that it can give for the keys below.

A variable that is set and empty counts as not set, with three exceptions that keep the meaning the scripts give them. An empty `GADFLY_FLAVOR` or `GADFLY_OVERLAY` means no flavor. An empty `REVIEW_BATCH_LOUPE_CMDS` means that no review command writes loupe runs. An empty `GADFLY_CLONE_ROOT` means that no folder comes from the variable, and the older variable is not read.

A `GITHUB_ORGS` that holds only spaces is an error, as it is in the queue's script, and is never read as an empty list.

A value that fails its check is an error that names the key and where the value came from. `gadfly doctor` reports it too.

The ten keys under `bot.` belong to the Orca bot, which moved to orca-bots. No gadfly command reads them. They stay in the table so that `gadfly settings --format json` gives orca-bots a flavor's defaults for its gadfly review bot. `gadfly settings set` refuses one, and names the key to set in orca-bots, `gadfly-review.<name>`.

### The keys

| Key | Type | Variable | Default |
|---|---|---|---|
| `flavor` | text: a folder, or `extension:<name>` | `GADFLY_FLAVOR`, then `GADFLY_OVERLAY` | none |
| `cloneRoots` | list of text | `GADFLY_CLONE_ROOT`, separated by colons, then `REVIEW_BATCH_CLONE_ROOT` | none |
| `orgs` | list of text: organization logins | `GITHUB_ORGS`, separated by spaces | none |
| `lensModels` | object: harness (`claude` or `pi`), then tier (`default` or `second-opinion`), then model | none | none: each harness's own table |
| `queue.exclude` | list of text: search qualifiers for pull requests that the queue leaves out, each with no dash before it | none | `author:app/dependabot` |
| `batch.max` | whole number, at least 1 | none | `4` |
| `batch.reviewCommand` | text | `REVIEW_BATCH_REVIEW_CMD` | `/gadfly:gadfly-review-pr` |
| `batch.loupeCommands` | list of text | `REVIEW_BATCH_LOUPE_CMDS`, separated by commas | `/gadfly:gadfly-review-pr` and `/gadfly-review-pr` |
| `batch.ticketProjects` | list of text, made upper-case | `REVIEW_BATCH_TICKET_PROJECTS`, separated by spaces or commas | none |
| `batch.confirmSeconds` | number above 0 | `REVIEW_BATCH_CONFIRM_S` | `600` |
| `batch.orcaSeconds` | number above 0 | `REVIEW_BATCH_ORCA_TIMEOUT_S` | `60` |
| `batch.closeGraceSeconds` | number above 0 | `REVIEW_BATCH_CLOSE_GRACE_S` | `60` |
| `batch.closeDeadlineSeconds` | number above 0 | `REVIEW_BATCH_CLOSE_DEADLINE_S` | `1800` |
| `batch.startGraceSeconds` | number above 0 | none | `180` |
| `batch.deadlineSeconds` | number above 0 | none | `3600` |
| `batch.cleanupIdleSeconds` | number above 0 | none | `3600` |
| `batch.limitHoldSeconds` | number above 0 | none | `18000` |
| `sweep.checkSeconds` | whole number, at least 1 | none | `45` |
| `sweep.checkParallel` | whole number, 1 to 16 | none | `6` |
| `sweep.checkChangedOnly` | true or false | none | `false` |
| `sweep.checkLightQuery` | true or false | none | `false` |
| `bot.name` | text | none | `Gadfly Reviewer` |
| `bot.project` | text | none | `code-reviews` |
| `bot.projectFolder` | text: a folder, which gadfly does not look for | none | `~/orca/projects` |
| `bot.sweepName` | text | none | `gadfly review sweep` |
| `bot.dailyName` | text | none | `gadfly daily update` |
| `bot.sweepSchedule` | text: five cron fields | none | `0 9-17 * * 1-5` |
| `bot.dailySchedule` | text: five cron fields | none | `30 8 * * 1-5` |
| `bot.precheckSeconds` | whole number, from 1 to 600 | none | `60` |
| `bot.precheckPath` | list of text: folders, which gadfly does not look for | none | none |
| `bot.statusRuns` | whole number, at least 1 | none | `50` |
| `update.version` | text: `X.Y.Z`, with or without a leading `v` | none | none: the latest release |
| `update.auto` | true or false | none | `true` |
| `update.notice` | true or false | none | `true` |
| `update.noticeHours` | whole number, at least 1 | none | `24` |
| `update.noticeSeconds` | whole number, at least 1 | none | `2` |
| `update.lockWaitSeconds` | whole number, 0 or more | none | `60` |
| `update.checkSeconds` | whole number, at least 1 | none | `45` |
| `update.harnesses` | list of text: `claude`, `codex` or `pi` | none | none: each one on `PATH` |
| `update.attestation` | text: `when-present` or `required` | none | `when-present` |
| `flavors.keepDays` | whole number, at least 1 | none | `7` |
| `extensions.syncOn` | list of text: `precheck`, `sweep` or `review` | none | `precheck` |
| `extensions.reviewMaxAgeHours` | whole number, at least 1 | none | `24` |
| `extensions.syncWarnDays` | whole number, at least 1 | none | `7` |
| `extensions.describeSeconds` | whole number, at least 1 | none | `5` |
| `extensions.checksSeconds` | whole number, at least 1 | none | `30` |
| `extensions.flavorSeconds` | whole number, at least 1 | none | `120` |
| `hooks.prNudge` | true or false | none | `false` |
| `riskRulesDir` | text: a folder from the reviewed repository's root, such as `docs/policy`, with no `.` or `..` part | none | `docs/policy` |
| `risk.verdict` | text: `on` or `off` | none | `on` |

A leading `~` in a folder's value is the home folder. A folder that `gadfly settings set` is given from the working folder is stored as its full path, because the file is read from every folder. An empty item of a list is dropped.

The settings file can be a link, such as one into a folder of dotfiles. A change is written to the file that the link names.

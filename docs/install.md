# Install

## Requirements

`gadfly doctor` checks a machine for each row of this table, and prints the fix for each gap. [The command reference](cli.md) describes it.

| Check | What it looks for | Needed by |
|---|---|---|
| `git` | `git` runs | every skill but `gadfly-pr-queue` |
| `python3` | `python3` runs | `gadfly-review-local` and `gadfly-review-pr`, for the routing script; `gadfly-review-repo` in Codex, where it can start `review-agent.py` |
| `jq` | `jq` runs | the three review skills, `gadfly-review-batch` and `gadfly-pr-queue` |
| `bash` | `bash` runs | `gadfly-review-batch`, whose terminal runs a repository's setup with it, and `gadfly-pr-queue` |
| `gh` | the GitHub CLI runs | `gadfly-review-pr`, `gadfly-review-batch`, `gadfly-pr-queue`, `gadfly-pr-feedback` and `gadfly-pr-description` |
| `gh-login` | `gh` is logged in with the `repo` and `read:org` scopes | the same five |
| `loupe` | loupe is 0.26.0 or later | `gadfly-review-pr` and `gadfly-review-batch` |
| `node` | `node` runs | `gadfly-review-batch` and `gadfly-pr-queue` |
| `zsh` | `zsh` runs | `gadfly-review-batch` |
| `lsof` | `lsof` runs | `gadfly-review-batch` |
| `mise` | reported as present or absent, and never a gap | `gadfly-review-batch`, which marks an untrusted pull request's mise config where mise exists |
| `claude` | Claude Code runs | `gadfly-review-batch`, which starts `claude` in each terminal |
| `orca` | Orca's CLI is on `PATH` | `gadfly-review-batch`, and the Orca bot that runs the sweep |
| `orca-runtime` | Orca's runtime is reachable | the same two |
| `orca-schema` | Orca still has the commands and flags that gadfly uses | the same two |
| `plugin-version` | the gadfly plugin in each harness is at the binary's version; skipped for a build that is not a release | every skill |
| `settings` | the settings file can be read, every key in it is known, and every value passes its check | every skill, and the Orca bot |

- Install loupe with `gadfly doctor --fix`, or with `curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh`.
- Each repository in a batch MUST be an Orca repo.
- In Claude Code, reviewers run on Opus and verifiers on Sonnet. A team review's Correctness lens asks for Fable, and falls back to Opus where Fable is unavailable. Codex takes its models from `harnesses/codex/models.toml`.

Each skill checks its own prerequisites at its first step, and stops with the missing tool's name. The skills do not need the `gadfly` binary yet.

## The `gadfly` binary

No release carries the binary yet, so build it from a clone:

```
mise trust && mise install
mise run build
```

The build writes `dist/gadfly`. Inside the clone, mise puts `dist/` first on `PATH`, so `gadfly` is the build of that worktree. To use it elsewhere, copy `dist/gadfly` to a folder on your `PATH`.

## Access and release tags

gadfly is a private repository. Each harness clones it with your git credentials, so you MUST have read access to `secondshift-labs/gadfly` over SSH or through `gh auth setup-git`.

Pin a release tag. The [Releases page](https://github.com/secondshift-labs/gadfly/releases) lists each tag that release-please cut, with its notes. `CHANGELOG.md` covers every release, including 3.0.0 and 3.1.0, which have no Releases entry. The examples below use `vX.Y.Z` for the tag.

## Claude Code

```
/plugin marketplace add secondshift-labs/gadfly#vX.Y.Z
/plugin install gadfly@gadfly
```

The `#vX.Y.Z` suffix pins the marketplace to that tag. Without it, the marketplace follows `main`. Tags up to `v3.1.0` name the marketplace `gadfly-bench`, so install those as `gadfly@gadfly-bench`.

To move to a new tag, run `/plugin marketplace remove gadfly`, then add and install again with the new tag.

To try a local checkout, run `/plugin marketplace add /path/to/gadfly`, then `/plugin install gadfly@gadfly`.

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

The skill names differ by harness:

| Harness | Skill | Agents |
|---|---|---|
| Claude Code | `/gadfly:gadfly-review-local` | `gadfly:reviewer`, `gadfly:verifier`, `gadfly:codebase-reviewer` |
| Pi | `/skill:gadfly-review-local` | `gadfly.reviewer`, `gadfly.verifier`, `gadfly.codebase-reviewer` |
| Codex | `gadfly-review-local` | native Codex agents that read `agents/*.md`, or `harnesses/codex/review-agent.py` where those are unavailable |

## Settings

A setting is a value in a file, or an environment variable. `gadfly settings` prints each key, its value and where the value came from, and [the command reference](cli.md#gadfly-settings) describes its commands.

**The skills still read the variables.** `gadfly` stores every key below, and no skill or script reads the file yet. A key takes effect in the release whose command first reads it. Until then, keep each variable that you use today.

### The variables that the skills read today

| Variable | Read by | Default |
|---|---|---|
| `GADFLY_OVERLAY` | every skill | none: the review uses the core alone |
| `GADFLY_CLONE_ROOT` | `gadfly-review-pr`, and batch as a colon-separated list | `~/projects` for the PR skill, none for batch |
| `PR_QUEUE_BIN` | batch's `sweep` | none: `sweep` stops and asks for it |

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
3. The built-in value.

`gadfly` reads `GADFLY_FLAVOR` before `GADFLY_OVERLAY`. The skills read `GADFLY_OVERLAY` alone until the release that brings flavors, so set `GADFLY_OVERLAY` until then: with both set to different folders, `gadfly settings` names one folder and a review uses the other.

A variable that is set and empty counts as not set, with three exceptions that keep the meaning the scripts give them. An empty `GADFLY_FLAVOR` or `GADFLY_OVERLAY` means no flavor. An empty `REVIEW_BATCH_LOUPE_CMDS` means that no review command writes loupe runs. An empty `GADFLY_CLONE_ROOT` means that no folder comes from the variable, and the older variable is not read.

A `GITHUB_ORGS` that holds only spaces is an error, as it is in the queue's script, and is never read as an empty list.

A value that fails its check is an error that names the key and where the value came from. `gadfly doctor` reports it too.

### The keys

| Key | Type | Variable | Default |
|---|---|---|---|
| `flavor` | text: a folder, or `extension:<name>` | `GADFLY_FLAVOR`, then `GADFLY_OVERLAY` | none |
| `cloneRoots` | list of text | `GADFLY_CLONE_ROOT`, separated by colons, then `REVIEW_BATCH_CLONE_ROOT` | none |
| `orgs` | list of text: organization logins | `GITHUB_ORGS`, separated by spaces | none |
| `lensModels` | object: harness (`claude` or `pi`), then tier (`default` or `second-opinion`), then model | none | none: each harness's own table |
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
| `sweep.checkSeconds` | whole number, at least 1 and below `bot.precheckSeconds` | none | `45` |
| `sweep.checkParallel` | whole number, 1 to 16 | none | `6` |
| `sweep.checkChangedOnly` | true or false | none | `false` |
| `sweep.checkLightQuery` | true or false | none | `false` |
| `bot.name` | text | none | `Gadfly Reviewer` |
| `bot.project` | text | none | `code-reviews` |
| `bot.projectFolder` | text: a folder | none | `~/orca/projects` |
| `bot.sweepName` | text | none | `gadfly review sweep` |
| `bot.dailyName` | text | none | `gadfly daily update` |
| `bot.sweepSchedule` | text: five cron fields | none | `0 9-17 * * 1-5` |
| `bot.dailySchedule` | text: five cron fields | none | `30 8 * * 1-5` |
| `bot.precheckSeconds` | whole number, above `sweep.checkSeconds` and `update.checkSeconds` | none | `60` |
| `bot.precheckPath` | list of text: folders | none | none |
| `bot.statusRuns` | whole number, at least 1 | none | `50` |
| `update.version` | text: `X.Y.Z`, with or without a leading `v` | none | none: the latest release |
| `update.notice` | true or false | none | `true` |
| `update.noticeHours` | whole number, at least 1 | none | `24` |
| `update.noticeSeconds` | whole number, at least 1 | none | `2` |
| `update.lockWaitSeconds` | whole number, 0 or more | none | `60` |
| `update.checkSeconds` | whole number, at least 1 and below `bot.precheckSeconds` | none | `45` |
| `update.harnesses` | list of text: `claude`, `codex` or `pi` | none | none: each one on `PATH` |
| `update.attestation` | text: `when-present` or `required` | none | `when-present` |
| `flavors.keepDays` | whole number, at least 1 | none | `7` |
| `extensions.syncOn` | list of text: `precheck`, `sweep` or `review` | none | `precheck` |
| `extensions.reviewMaxAgeHours` | whole number, at least 1 | none | `24` |
| `extensions.syncWarnDays` | whole number, at least 1 | none | `7` |
| `extensions.describeSeconds` | whole number, at least 1 | none | `5` |
| `extensions.checksSeconds` | whole number, at least 1 | none | `30` |
| `extensions.flavorSeconds` | whole number, at least 1 | none | `120` |

A leading `~` in a folder's value is the home folder. A folder that `gadfly settings set` is given from the working folder is stored as its full path, because the file is read from every folder. An empty item of a list is dropped.

The settings file can be a link, such as one into a folder of dotfiles. A change is written to the file that the link names.

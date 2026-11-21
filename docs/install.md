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

Settings are environment variables. Set them at user level.

| Variable | Read by | Default |
|---|---|---|
| `GADFLY_OVERLAY` | every skill | none: the review uses the core alone |
| `GADFLY_CLONE_ROOT` | `gadfly-review-pr`, and batch as a colon-separated list | `~/projects` for the PR skill, none for batch |
| `PR_QUEUE_BIN` | batch's `sweep` | none: `sweep` stops and asks for it |

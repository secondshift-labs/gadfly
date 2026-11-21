# Install

## Requirements

- Every skill needs `git`.
- `gadfly-review-pr` needs `gh`, authenticated with the `repo` and `read:org` scopes, plus `jq` and loupe 0.26.0 or later. Install loupe with `curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh`.
- `gadfly-review-batch` needs Claude Code, Orca with its CLI on `PATH`, `gh`, `node`, and `jq`. Each repository in the batch MUST be an Orca repo.
- In Claude Code, reviewers run on Opus and verifiers on Sonnet. A team review's Correctness lens asks for Fable, and falls back to Opus where Fable is unavailable. Codex takes its models from `harnesses/codex/models.toml`.

Each skill checks its own prerequisites at its first step, and stops with the missing tool's name.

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

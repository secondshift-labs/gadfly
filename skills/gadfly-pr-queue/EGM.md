# gadfly-pr-queue

## Overview

This folder is the skill that answers two questions about open pull requests: which PRs in the configured organizations wait on the viewer's review, and which of the viewer's own open PRs need something from the viewer. It prints one report and stops. The skill's own text says that it writes nothing to GitHub and MUST NOT route into another skill to act on what it found.

The folder holds no code. The instructions are markdown, and they run `gadfly queue`, a command of the `gadfly` binary. The classification is rule-based and lives in that binary's code, in the repository's [internal/queue](../../internal/queue/EGM.md) folder. The session reads a diff only for the entries that the output marks with a `NOTE-PENDING` line.

Until the port to Go, this folder held a script, `pr-queue`, with two modules. `internal/queue/testdata` holds what the script printed for a fixed queue, and the Go code is tested against that.

## Subdirectories & Boundaries

- SKILL.md and the guide: [SKILL.md](./SKILL.md) is a stub, which a harness loads. The script `skill_stubs.py`, in the `scripts` folder at the repository's root, writes it. It tells the agent to run `gadfly skills get gadfly-pr-queue`, and [the guide](../../skill-guides/gadfly-pr-queue.md) is what that prints: the skill's instructions for the session that prints the queue. The binary carries the guide, and `internal/skills` holds the rules that tie the two files together. Neither has a contract file, because both are markdown. The stub's `allowed-tools` list grants `gadfly skills get gadfly-pr-queue`, `gadfly queue preflight`, `gadfly queue`, `gadfly queue requested` and `gadfly queue mine`.
- references: no contract file, because the folder holds markdown only. `references/maintainer-notes.md` is the one reference. It holds the JSON contract, the meaning of each bucket and signal, and the known limits.

## Verification

- Run: `mise run check` from the repository root. Its package check reads every markdown file here, and its Go tests run `gadfly queue` against a stand-in `gh`.

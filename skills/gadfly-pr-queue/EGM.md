# gadfly-pr-queue

## Overview

This folder is the skill that answers two questions about open pull requests: which PRs in the configured organizations wait on the viewer's review, and which of the viewer's own open PRs need something from the viewer. It prints one report and stops. The skill's own text says that it writes nothing to GitHub and MUST NOT route into another skill to act on what it found.

The instructions are markdown, and they run `gadfly queue`, a command of the `gadfly` binary. The classification is rule-based and lives in that binary's code, in the repository's `internal/queue` folder. The session reads a diff only for the entries that the output marks with a `NOTE-PENDING` line.

The `scripts` folder holds the script that the skill ran before, with its two modules. The skill no longer calls it. It stays until the batch skill's scripts become Go, because the batch skill's sweep starts it through `PR_QUEUE_BIN`. The Go code prints the same bytes as the script: the repository holds what the script printed for a fixed queue, and a test compares the two.

## Subdirectories & Boundaries

- scripts: [scripts/EGM.md](./scripts/EGM.md) - The one executable, `pr-queue` (a bash script with the verbs `reviews`, `mine`, `all`, `report` and `preflight`, plus the help), and the `lib` folder with the classifier, the report formatter and their tests. This is the only code in the skill, and only the batch skill's sweep runs it. It reads GitHub through `gh`, needs `GITHUB_ORGS` to name the organizations to search, and writes no file. The `reviews` verb prints the JSON that the sweep reads.
- SKILL.md: [SKILL.md](./SKILL.md) - The skill's instructions for the session that prints the queue. It has no contract file, because it is markdown. Its `allowed-tools` list grants `gadfly queue preflight`, `gadfly queue`, `gadfly queue requested` and `gadfly queue mine`. Each prints markdown, and the list leaves out `--format json`. The skill stops with the command that installs `gadfly` when the binary is not on `PATH`.
- references: no contract file, because the folder holds markdown only. `references/maintainer-notes.md` is the one reference. It holds the JSON contract, the meaning of each bucket and signal, and the known limits.

## Verification

- Run: `mise run check` from the repository root. It runs the package check, which reads every markdown file here, then the Python tests in the root `tests` folder, then the batch skill's script tests, then the script tests in `scripts/lib`.

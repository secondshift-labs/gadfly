# gadfly-pr-queue

## Overview

This folder is the skill that answers two questions about open pull requests: which PRs in the configured organizations wait on the viewer's review, and which of the viewer's own open PRs need something from the viewer. It prints one report and stops. The skill's own text says that it writes nothing to GitHub and MUST NOT route into another skill to act on what it found.

The folder holds no source code of its own. The instructions are markdown, and the executable that the instructions run is in `scripts/`. The classification is rule-based and lives in that code. The session reads a diff only for the entries that the report marks with a `NOTE-PENDING` line.

## Subdirectories & Boundaries

- scripts: [scripts/EGM.md](./scripts/EGM.md) - The one executable, `pr-queue` (a bash script with the verbs `reviews`, `mine`, `all`, `report` and `preflight`, plus the help), and the `lib` folder with the classifier, the report formatter and their tests. This is the only code in the skill. It reads GitHub through `gh`, needs `GITHUB_ORGS` to name the organizations to search, and writes no file. The `reviews` verb prints the JSON that the batch skill's sweep reads.
- SKILL.md: [SKILL.md](./SKILL.md) - The skill's instructions for the session that prints the queue. It has no contract file, because it is markdown. Its `allowed-tools` list grants `pr-queue preflight`, `pr-queue report`, `pr-queue report reviews` and `pr-queue report mine`, and leaves out the JSON verbs.
- references: no contract file, because the folder holds markdown only. `references/maintainer-notes.md` is the one reference. It holds the JSON contract, the meaning of each bucket and signal, and the known limits.

## Verification

- Run: `mise run check` from the repository root. It runs the package check, which reads every markdown file here, then the Python tests in the root `tests` folder, then the batch skill's script tests, then the script tests in `scripts/lib`.

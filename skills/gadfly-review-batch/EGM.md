# gadfly-review-batch

## Overview

This folder is the skill that launches PR reviews as background agents, one Orca worktree and one agent terminal per PR. It dispatches the agents, reports where each one runs, and stops. It never publishes a review and never merges. The skill runs in Claude Code only.

The folder holds no source code of its own. The instructions are markdown, and the executables that the instructions run are in `scripts/`. The skill's own text says that it is a driver and not an engine: the reviewing belongs to the review command that each agent runs, which is gadfly-review-pr by default.

## Subdirectories & Boundaries

- scripts: [scripts/EGM.md](./scripts/EGM.md) - The two executables, `review-batch` (a Node.js script with the verbs `preflight`, `plan`, `sweep`, `launch`, `wait` and `close-session`, plus the internal `close-session-worker`) and `launch-tab` (a zsh script that puts one agent in one Orca worktree and terminal), plus the `lib` folder of decision modules and their tests. This is the only code in the skill. It reads GitHub, and it changes Orca worktrees and terminals, git worktrees, branches and refs, and its own plan and state files.
- SKILL.md and the guide: [SKILL.md](./SKILL.md) is a stub, which a harness loads. The script `skill_stubs.py`, in the `scripts` folder at the repository's root, writes it. It binds the root and the arguments, and tells the agent to run `gadfly skills get gadfly-review-batch`. [the guide](../../skill-guides/gadfly-review-batch.md) is what that prints: the skill's instructions for the session that dispatches a batch. With no `gadfly` on `PATH`, the stub stops with the command that installs it, as every skill's stub does. The sweep needs the binary too: it reads the queue from `gadfly queue`. Neither file has a contract file, because both are markdown.
- references: no contract file, because the folder holds markdown only. `references/plan-contract.md` and `references/prompt-template.md` are the two references that the skill reads.

## Verification

- Run: `mise run check` from the repository root. It runs the package check, which reads every markdown file here, then the Python tests in the root `tests` folder, then the script tests in `scripts/lib`, then the queue skill's script tests, the three Go steps, the two linters, `shellcheck install.sh` and `actionlint`, and `goreleaser check`.

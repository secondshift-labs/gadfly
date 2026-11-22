# gadfly-review-batch

## Overview

This folder is the skill that launches PR reviews as background agents, one Orca worktree and one agent terminal per PR. It dispatches the agents, reports where each one runs, and stops. It never publishes a review and never merges. The skill runs in Claude Code only.

The folder holds no code. The instructions are markdown, and the commands that the instructions run are `gadfly batch` and `gadfly sweep`, which are in the `gadfly` binary. Their code and its contract are in the repository's [internal/batch](../../internal/batch/EGM.md) folder. The skill's own text says that it is a driver and not an engine: the reviewing belongs to the review command that each agent runs, which is gadfly-review-pr by default.

Until the port to Go, this folder held two scripts, `review-batch` and `launch-tab`, with twelve modules. `internal/batch/testdata` holds what they wrote and printed for fixed inputs, and the Go code is tested against that.

## Subdirectories & Boundaries

- SKILL.md and the guide: [SKILL.md](./SKILL.md) is a stub, which a harness loads. The script `skill_stubs.py`, in the `scripts` folder at the repository's root, writes it. It binds the root and the arguments, and tells the agent to run `gadfly skills get gadfly-review-batch`. [the guide](../../skill-guides/gadfly-review-batch.md) is what that prints: the skill's instructions for the session that dispatches a batch. With no `gadfly` on `PATH`, the stub stops with the command that installs it, as every skill's stub does. Neither file has a contract file, because both are markdown.
- references: no contract file, because the folder holds markdown only. `references/plan-contract.md` describes the plan file that `gadfly batch plan` writes, field by field, and `references/prompt-template.md` is the form of the prompt that the skill writes for each agent.

## Invariants

- The guide names a verb or a flag only when the binary has it. A test reads every guide for the commands that it names. `[internal/cli/plugin_test.go:TestThePluginNamesOnlyCommandsAndFlagsThatExist]`
- The plan file's fields in `references/plan-contract.md` are the ones that `gadfly batch plan` writes. A change to one is a change to both. `[internal/batch/plan.go:planEntryObject]`

## Verification

- Run: `mise run check` from the repository root. Its package check reads every markdown file here, and its Go tests run the commands that the guide names against stand-in programs.
- Do not run `gadfly batch launch` or `gadfly sweep` to verify a change to the guide: `launch` starts agents, and `sweep` closes tabs and removes worktrees.

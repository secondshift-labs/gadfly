# Harnesses

## Overview

Each folder here adapts gadfly to one harness. A harness folder holds a `runtime.md`, which a skill's guide reads at its first step to map the skills' Claude Code mechanics onto that harness. The skill's `SKILL.md` is a stub that binds the root before the guide is loaded. Its frontmatter names the harness in `harness` and gives `agent-adapters`: a path pattern with `<agent>`, or `none`. `scripts/check_package.py` refuses a `runtime.md` that lacks `agent-adapters`, and it refuses a pattern whose path does not exist for every agent contract. `[scripts/check_package.py:check_adapters]`

Only `codex/` holds source code, so it is the only folder here with a contract file. The other two folders hold prose only.

## Subdirectories & Boundaries

- **Codex:** [codex/EGM.md](./codex/EGM.md) - The Codex mapping in [codex/runtime.md](./codex/runtime.md), plus `review-agent.py`, a command-line launcher that runs one `reviewer`, `verifier` or `codebase-reviewer` contract as a read-only `codex exec` job and keeps its files in a job directory. `models.toml` and `permissions.json` are its config. `agent-adapters` is `none`.
- **Claude Code:** [claude/runtime.md](./claude/runtime.md) - Prose only, with no contract file. It binds the names that vary by harness. The agent contracts load as Claude Code agents directly, so `agent-adapters` is `none`.
- **Pi:** [pi/runtime.md](./pi/runtime.md) - Prose only, with no contract file. It maps the mechanics onto Pi. `agent-adapters` is `harnesses/pi/agents/<agent>.md`, and `harnesses/pi/agents/` holds one adapter per agent contract.

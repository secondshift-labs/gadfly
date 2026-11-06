# gadfly

Gadfly is a code-review package for Claude Code, Pi, and Codex. It reviews local changes, pull requests, whole repositories, and batches of PRs. A read-only reviewer agent finds the problems, and a panel of verifier agents on a different model tries to refute each defect before it is reported.

| Skill | Reviews |
|---|---|
| `gadfly-review-local` | uncommitted or unpushed changes in the working tree |
| `gadfly-review-pr` | one pull request, into a local loupe draft that you publish |
| `gadfly-review-repo` | a whole repository, in directory chunks |
| `gadfly-review-batch` | several PRs at once, one Orca agent each (Claude Code only) |

## Install

Each harness reads its own manifest at the repository root. Pin a commit or a release tag.

**Claude Code.** Add a marketplace entry whose `gadfly` plugin has the source `{"source": "github", "repo": "eriksaulnier/gadfly", "sha": "<40-char sha>"}`, and enable `gadfly@<marketplace>`. The skills are then `/gadfly:gadfly-review-pr` and so on, and the agents are `gadfly:reviewer`, `gadfly:verifier`, and `gadfly:codebase-reviewer`. To test a local checkout, add it as a directory marketplace: `.claude-plugin/marketplace.json` names it `gadfly-bench`.

**Pi.** Add `git:github.com/eriksaulnier/gadfly@<sha>` to your packages. The `pi-subagents` package MUST be installed, because the skills spawn the `gadfly.reviewer`, `gadfly.verifier`, and `gadfly.codebase-reviewer` package agents.

**Codex.** Run `codex plugin marketplace add eriksaulnier/gadfly`, which reads `.agents/plugins/marketplace.json`.

The batch skill runs in Claude Code only. In Pi and Codex it stops at its first step.

## Settings

Settings are environment variables. Set them at user level.

| Variable | Read by | Default |
|---|---|---|
| `GADFLY_OVERLAY` | every skill | none: the review uses the core alone |
| `GADFLY_CLONE_ROOT` | `gadfly-review-pr`, and batch as a colon-separated list | `~/projects` for the PR skill, none for batch |
| `PR_QUEUE_BIN` | batch's `sweep` | none: `sweep` stops and asks for it |

## Layout

- `skills/` holds the four skills. A reference that one skill reads stays in that skill's `references/` folder.
- `core/` holds the shared method: `references/` for the flow steps, and the slot folders `lenses/`, `checklists/`, and `recon/`.
- `agents/` holds the agent contracts. Claude Code loads them as agents. Pi and Codex read them by path.
- `hooks/` holds a Claude Code hook that denies GitHub writes, `git push`, and `loupe publish` or `loupe review` inside the reviewer, verifier, and codebase-reviewer agents. The main thread is not affected. Pi and Codex do not load it.
- `harnesses/<name>/runtime.md` maps the skills' Claude Code mechanics onto one harness. Each skill reads it at its first step.
- `scripts/check_package.py` checks the package. `bench/` runs the regression check.

## Overlays

An overlay is a folder outside this repository that adds review material for one setting, such as a team's design-system step. `GADFLY_OVERLAY` holds its path. The core never names an overlay's content.

An overlay MUST have `gadfly-overlay.md` at its top, with two frontmatter fields: `name`, and `supports`, the gadfly major version it supports, such as `3`. A review stops with an error that names the path when the folder or that file is missing, or when `supports` differs from the gadfly major version. Every Coverage section names the overlay in use, or `overlay: none`.

The overlay MAY hold any slot folder. These are the slots, and the step that lists each one:

| Slot | Frontmatter | Listed at |
|---|---|---|
| `lenses/` | `name`, `when`, `required`, `model-tier` | the fan-out step of a team review |
| `checklists/` | `applies-to` | the stack step |
| `recon/` | `skills`, `when` | the context step of the local and PR skills |
| `grounding/` | `skills`, `when` | the delegation step of the local and PR skills, before the spawn |
| `after-review/` | `skills` | the last step of the local and PR skills |

An overlay file MUST NOT have the same name as a core file in the same slot. `core/references/slots.md` gives the whole procedure.

The overlay controls review instructions, so trust it like an installed plugin. Set `GADFLY_OVERLAY` only in user-level settings or through a plugin you installed yourself.

## Extending gadfly

- **A stack checklist:** add `core/checklists/<stack>.md` with an `applies-to` list of path globs or short conditions. A checklist that loads with another one says so in its own `applies-to`.
- **A lens:** add `core/lenses/<name>.md` with `name`, `when`, `required`, and `model-tier` (`default` or `second-opinion`). Each runtime file maps the tiers to models.
- **A recon axis:** add `core/recon/<axis>.md` with `skills` (full skill names) and `when`.
- **A grounding or after-review step:** add it to an overlay. The core has none.
- **A reviewer agent:** add `agents/<agent>.md`, `harnesses/pi/agents/<agent>.md`, and an `[<agent>]` entry in `harnesses/codex/models.toml`. It runs only once a skill spawns it.
- **A harness:** add `harnesses/<name>/runtime.md` with `agent-adapters` in its frontmatter (a path pattern with `<agent>`, or `none`), its adapters, and its manifest at the root.

No other file needs an edit. You MUST NOT link to a slot file or name its path from another file. `mise run check` enforces that rule, the frontmatter, the links, the versions, and a deny list of setting-specific names.

## Releases

Gadfly uses semver tags. Each release has a `CHANGELOG.md` entry. A tag is cut only after the regression check in `bench/` passes. The versions in `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, and every `SKILL.md` MUST match, and `mise run check` fails when they differ.

## License

MIT. See `LICENSE`.

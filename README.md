# gadfly

Gadfly is a code-review package for Claude Code, Pi, and Codex. It reviews local changes, pull requests, whole repositories, and batches of PRs. A read-only reviewer agent finds the problems, and a panel of verifier agents on a different model tries to refute each defect before it is reported.

## Skills

Each skill reviews one kind of target. Ask in plain words, such as "review my changes", or name the skill.

| Skill | Use it to | It ends with |
|---|---|---|
| `gadfly-review-local` | review uncommitted or unpushed changes before you commit or push. Ask for "an in-depth review with multiple agents" to get a team of lens reviewers instead of one. | findings in the session |
| `gadfly-review-pr` | review one pull request, from inside a local clone of its repository. | a local loupe draft, which you review and publish yourself. The skill never posts to GitHub. |
| `gadfly-review-repo` | review a whole repository, one directory chunk at a time. | a report grouped by concern |
| `gadfly-review-batch` | start one PR review per pull request, each in its own Orca worktree and agent. Claude Code only. | the list of launched agents. You follow up in Orca. |

The skill names differ by harness:

| Harness | Skill | Agents |
|---|---|---|
| Claude Code | `/gadfly:gadfly-review-local` | `gadfly:reviewer`, `gadfly:verifier`, `gadfly:codebase-reviewer` |
| Pi | `/skill:gadfly-review-local` | `gadfly.reviewer`, `gadfly.verifier`, `gadfly.codebase-reviewer` |
| Codex | `gadfly-review-local` | native Codex agents that read `agents/*.md`, or `harnesses/codex/review-agent.py` where those are unavailable |

## Requirements

- Every skill needs `git`.
- `gadfly-review-pr` needs `gh`, authenticated with the `repo` and `read:org` scopes, plus `jq` and loupe 0.6.0 or later. Install loupe with `mise use -g github:eriksaulnier/loupe@latest`.
- `gadfly-review-batch` needs Claude Code, Orca with its CLI on `PATH`, `gh`, `node`, and `jq`. Each repository in the batch MUST be an Orca repo.
- In Claude Code, reviewers run on Opus and verifiers on Sonnet. A team review's Correctness lens asks for Fable, and falls back to Opus where Fable is unavailable. Codex takes its models from `harnesses/codex/models.toml`.

Each skill checks its own prerequisites at its first step, and stops with the missing tool's name.

## Install

gadfly is a private repository. Each harness clones it with your git credentials, so you MUST have read access to `eriksaulnier/gadfly` over SSH or through `gh auth setup-git`.

Pin a release tag. The [Releases page](https://github.com/eriksaulnier/gadfly/releases) lists each tag that release-please cut, with its notes. `CHANGELOG.md` covers every release, including 3.0.0 and 3.1.0, which have no Releases entry. The examples below use `vX.Y.Z` for the tag.

### Claude Code

```
/plugin marketplace add eriksaulnier/gadfly#vX.Y.Z
/plugin install gadfly@gadfly
```

The `#vX.Y.Z` suffix pins the marketplace to that tag. Without it, the marketplace follows `main`. Tags up to `v3.1.0` name the marketplace `gadfly-bench`, so install those as `gadfly@gadfly-bench`.

To move to a new tag, run `/plugin marketplace remove gadfly`, then add and install again with the new tag.

To try a local checkout, run `/plugin marketplace add /path/to/gadfly`, then `/plugin install gadfly@gadfly`.

### Codex

```
codex plugin marketplace add eriksaulnier/gadfly --ref vX.Y.Z
codex plugin add gadfly@gadfly
```

Codex reads `.agents/plugins/marketplace.json`. `gadfly-review-batch` stops at its first step in Codex.

### Pi

```
pi install npm:pi-subagents
pi install git:github.com/eriksaulnier/gadfly@vX.Y.Z
```

The skills spawn package agents, so `pi-subagents` MUST be installed. To move to a new tag, run `pi remove` with the old source, then `pi install` with the new one. `gadfly-review-batch` stops at its first step in Pi.

## Settings

Settings are environment variables. Set them at user level.

| Variable | Read by | Default |
|---|---|---|
| `GADFLY_OVERLAY` | every skill | none: the review uses the core alone |
| `GADFLY_CLONE_ROOT` | `gadfly-review-pr`, and batch as a colon-separated list | `~/projects` for the PR skill, none for batch |
| `PR_QUEUE_BIN` | batch's `sweep` | none: `sweep` stops and asks for it |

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

## Contributing

Run `mise install`, then `mise exec -- lefthook install` once per clone. `mise run check` MUST pass before each commit, and the pre-commit hook runs it. Each commit subject MUST be a Conventional Commit, such as `fix(bench): leave empty runs out of the export`, because release-please reads the subjects to pick the next version and write the changelog. The commit-msg hook refuses any other subject. `AGENTS.md` holds the repository's rules, and `docs/releasing.md` describes how a release is cut.

### Layout

- `skills/` holds the four skills. A reference that one skill reads stays in that skill's `references/` folder.
- `core/` holds the shared method: `references/` for the flow steps, and the slot folders `lenses/`, `checklists/`, and `recon/`.
- `agents/` holds the agent contracts. Claude Code loads them as agents. Pi and Codex read them by path.
- `harnesses/<name>/runtime.md` maps the skills' Claude Code mechanics onto one harness. Each skill reads it at its first step.
- `scripts/check_package.py` checks the package. `bench/` runs the regression check.

### Extending gadfly

- **A stack checklist:** add `core/checklists/<stack>.md` with an `applies-to` list of path globs or short conditions. A checklist that loads with another one says so in its own `applies-to`.
- **A lens:** add `core/lenses/<name>.md` with `name`, `when`, `required`, and `model-tier` (`default` or `second-opinion`). Each runtime file maps the tiers to models.
- **A recon axis:** add `core/recon/<axis>.md` with `skills` (full skill names) and `when`.
- **A grounding or after-review step:** add it to an overlay. The core has none.
- **A reviewer agent:** add `agents/<agent>.md`, `harnesses/pi/agents/<agent>.md`, and an `[<agent>]` entry in `harnesses/codex/models.toml`. It runs only once a skill spawns it.
- **A harness:** add `harnesses/<name>/runtime.md` with `agent-adapters` in its frontmatter (a path pattern with `<agent>`, or `none`), its adapters, and its manifest at the root.

No other file needs an edit. You MUST NOT link to a slot file or name its path from another file. `mise run check` enforces that rule, the frontmatter, the links, the versions, and a deny list of setting-specific names.

## License

MIT. See `LICENSE`.

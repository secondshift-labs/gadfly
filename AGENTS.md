# Working in the gadfly repository

This file is for agents and maintainers who change gadfly. `README.md` is for people who install and use it.

## Setup

Run these once per clone:

1. Run `mise trust && mise install`.
2. Run `mise exec -- lefthook install`. The pre-commit hook runs `mise run check`, and the commit-msg hook checks the subject.

## Layout

- `skills/` holds the four skills. A reference that one skill reads stays in that skill's `references/` folder.
- `core/` holds the shared method: `references/` for the flow steps, `scripts/` for routing, and the slot folders `lenses/`, `checklists/`, and `recon/`.
- `agents/` holds the agent contracts. Claude Code loads them as agents. Pi and Codex read them by path.
- `harnesses/<name>/runtime.md` maps the skills' Claude Code mechanics onto one harness. Each skill reads it at its first step.
- `.claude-plugin/`, `.codex-plugin/`, `.agents/plugins/`, and `package.json` are the manifests for Claude Code, Codex, and Pi.
- `scripts/check_package.py` checks the package. `scripts/release_gate.py` and `scripts/release.sh` run the release. `scripts/check_commit_msg.py` is the commit-msg hook.
- `bench/` runs the regression check, and `bench/passes.txt` records each pass. `bench/results.jsonl` is the results ledger, one row per recorded run, and `bench/RESULTS.md` is its generated view.
- `tests/` holds the tests that `mise run check` runs.

The method is `skills/`, `core/`, `agents/`, `harnesses/`, `package.json`, `.claude-plugin/plugin.json`, and `.codex-plugin/plugin.json`, except `skills/gadfly-review-batch/`, which the bench never runs. A change to the method changes what a review does.

## Rules

- You MUST run `mise run check` before a commit, and it MUST pass.
- A commit subject MUST be a Conventional Commit: `type(scope): summary`, with a lowercase imperative summary of at most 72 characters and no trailing period. release-please reads the subjects on `main` to pick the version and write the changelog. Pick the type for what a gadfly user would notice: `feat` or `fix` for a change to what a review finds or reports, and `docs`, `test`, `build`, `ci`, or `chore` for a change that users do not see. `docs/releasing.md` lists which types bump what.
- Shared text MUST NOT name a home or work setting. `scripts/deny-strings.txt` lists the patterns, and `scripts/check_package.py` refuses them in `core/`, `skills/`, `agents/`, and `harnesses/`. Setting-specific text goes in an overlay.
- Skill descriptions MUST name only gadfly skills.
- You MUST NOT link to a slot file or name its path from another file. Prose MAY name a lens or a checklist as a word.
- The versions in `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, `.release-please-manifest.json`, and every `skills/*/SKILL.md` MUST match. release-please bumps them. A SKILL.md version line MUST end with `# x-release-please-version`, or release-please skips it.
- A test that runs git MUST run it in its own temporary repository with `git -C <dir>`. git exports `GIT_DIR` and `GIT_INDEX_FILE` to a hook, so the pre-commit hook unsets them before `mise run check`. A new hook that runs the tests MUST do the same, or the tests write into this repository.
- You MUST NOT commit `REPORT.md`, `TODAY.md`, or `overlay-extracts/`. They are local working files, excluded through `.git/info/exclude`.

## Extending gadfly

Each extension MUST add exactly what its line below lists, with that frontmatter. No other file needs an edit. `mise run check` enforces the frontmatter, the links, and the rules above.

- **A stack checklist:** add `core/checklists/<stack>.md` with an `applies-to` list of path globs or short conditions. A checklist that loads with another one says so in its own `applies-to`.
- **A lens:** add `core/lenses/<name>.md` with `name`, `when`, `required`, and `model-tier` (`default` or `second-opinion`). Each runtime file maps the tiers to models.
- **A recon axis:** add `core/recon/<axis>.md` with `skills` (full skill names) and `when`.
- **A grounding or after-review step:** add it to an overlay. The core has none.
- **A reviewer agent:** add `agents/<agent>.md`, `harnesses/pi/agents/<agent>.md`, and an `[<agent>]` entry in `harnesses/codex/models.toml`. It runs only once a skill spawns it.
- **A harness:** add `harnesses/<name>/runtime.md` with `agent-adapters` in its frontmatter (a path pattern with `<agent>`, or `none`), its adapters, and its manifest at the root.
- **A skill:** add `skills/<name>/SKILL.md` with a `version:` line that matches the others and carries the release-please marker. The glob in `release-please-config.json` picks it up.

`core/references/slots.md` gives the slot frontmatter in full.

## Workflow

1. Work on a branch.
2. Commit each logical change on its own, with `mise run check` passing.
3. Get a cross-vendor review of the branch, pinned to its revision, and fix the small clear findings.
4. To merge, rebase onto `origin/main`, confirm that `origin/main` is an ancestor, and push with `git push origin HEAD:main`. `main` keeps a linear history with no merge commits and no pull requests. The engineer decides when a branch reaches `main`.

The release pull request is the one exception. release-please opens it on `release-please--branches--main`, and it MUST be merged only with `mise run release`, because the release gate runs only there. `docs/releasing.md` gives the whole procedure.

## Releases and the bench

- A change to the method MUST get a bench run before it is released. Read `bench/README.md` before `mise run bench`, because a full run costs real quota.
- You MUST NOT change or remove a past row of `bench/results.jsonl`. Add a row only with `bench/results.py record`. `bench/RESULTS.md` is generated from the ledger, so you MUST NOT edit it by hand. `mise run check` fails when it is out of date.
- You MUST NOT add a line to `bench/passes.txt` unless `pass_rule.py` printed PASS for that commit and the engineer confirmed the manual checks. The release gate trusts that file.
- You MUST NOT cut a release before a recorded pass covers it. You MUST NOT tag, create a GitHub Release, or edit `.release-please-manifest.json` by hand.
- You MUST NOT run `mise run release` without the engineer's go. It pushes to `main` and publishes a release.

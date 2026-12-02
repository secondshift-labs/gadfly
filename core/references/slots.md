# Listing a slot

A slot is a folder of review material that a skill lists at a fixed step: `lenses`, `checklists`, `recon`, `grounding`, and `after-review`. No file lists a slot's members. A skill finds them by listing the folder and reading each file's frontmatter. A slot with no files is skipped.

Every step that lists a slot follows this procedure. `<root>` is the gadfly root, which holds the agent contracts, the runtime files and the scripts under `core/scripts/`. `<core>` is the folder that holds the review material: the slot folders and the flow steps in `references/`. A skill binds it at its first step, as step 1 says, and every read of a slot file or a flow step goes through it.

1. **Bind the flavor.** Do this once per run, at the skill's first step. Run `gadfly method resolve --root <root> --harness <harness>`, where `<harness>` is `claude`, `pi` or `codex`. It prints lines of `key: value`. Bind `<core>` to the folder that the `core:` line names. With the default flavor alone, which the line `flavor: default` says, that is `<root>/core`. With a flavor on top it is a folder that holds the files in effect: the default flavor's, each of the flavor's overrides in the place of the file that it replaces, and each file that the flavor adds. Keep each `coverage:` line for step 4, each `model.<tier>:` line for the runtime file, and a `riskRulesDir:` line and a `risk.verdict:` line for routing, and the `routing.dispatchOn:` line for routing's dispatch. A command that fails stops the review with its error, which names the file at fault: MUST NOT read `<root>/core` in its place.
2. **List the slot.** With the default flavor alone, list `<core>/<slot>/`, with the listing tool that the runtime file names, where it names one. With a flavor on top, read `manifest.json` in the folder above `<core>`, and take each entry of its `files` whose `slot` is this slot: the entry's `path` starts from the folder that holds the manifest, and its `from` names the flavor that supplies the file, or `default`. A folder that does not exist has no files. The resolved folder holds the slot files and nothing else of a flavor. Where a flavor's file names a script or another file of its flavor by a path, that path starts from the flavor's own folder: the `folder` of the entry of the manifest's `chain` whose `name` is the file's `from`.
3. **Keep the files that match.** Read each file's frontmatter. A `skills` field, where the slot has one, MUST name this skill by its full name, such as `gadfly-review-pr`. A missing `when` means always. A `when` or `applies-to` value is a short plain-English condition or a list of path globs: judge it against the diff and the context gathered so far. Checklists match on `applies-to`. For lenses, the match gives the candidates, and [parallel-review.md](parallel-review.md) picks from them: every `required: true` lens and every lens that routing dispatched, unless the user named a smaller count, then the rest up to the count the review asked for, 3 to 5 by default.
4. **Record what you kept.** Record every kept file by its slot and file name. The Coverage section names them, and it copies each `coverage:` line of step 1 without that first word. The first of them starts with `flavor:`.

| Slot | Frontmatter | Listed at |
|---|---|---|
| `lenses` | `name`, `when`, `required`, `model-tier`; optional `path-patterns`, `risk-signals`, `min-depth` for [routing.md](routing.md) | routing, and the fan-out step in [parallel-review.md](parallel-review.md) |
| `checklists` | `applies-to` | the stack step in [stack-and-checklists.md](stack-and-checklists.md) |
| `recon` | `skills`, `when` | the context step of the local and PR skills |
| `grounding` | `skills`, `when` | the delegation step of the local and PR skills, before the spawn |
| `after-review` | `skills` | the last step of the local and PR skills |

A slot file MUST NOT be linked or named by path from any other file. Prose MAY use its name as a word, such as "the Correctness lens". `scripts/check_package.py` enforces both rules.

## Recon

Each recon axis is a fact that the brief hands the reviewer, so that it does not have to think to look. Each one has decided a real finding that the diff alone could not.

- Every axis is **best-effort**: an axis MUST NOT block the review.
- An axis whose trigger fired and which found nothing MUST be recorded in Coverage as looked-for-and-absent, because a silence there is indistinguishable from never having looked.
- A new axis is a new file in the `recon` slot. The skills are capped, and their context steps are not where growth goes.

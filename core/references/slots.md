# Listing a slot

A slot is a folder of review material that a skill lists at a fixed step: `lenses`, `checklists`, `recon`, `grounding`, and `after-review`. No file lists a slot's members. A skill finds them by listing the folder and reading each file's frontmatter. A slot with no files is skipped.

Every step that lists a slot follows this procedure. `<root>` is the gadfly root that the skill's first step bound.

1. **Check the overlay.** Read `GADFLY_OVERLAY` with `echo "${GADFLY_OVERLAY-}"`. An empty result means no overlay: use the core alone. Otherwise the value is the overlay folder. The folder MUST exist, it MUST hold `gadfly-overlay.md`, and the `supports` value in that file's frontmatter, a major version such as `3`, MUST equal the major version of `version` in `<root>/package.json`. On any failure, stop the review with an error that names the path and the check that failed. Check the overlay once per run, at the first slot listing.
2. **List the slot.** List `<root>/core/<slot>/` and, when an overlay is set, `<overlay>/<slot>/`. Use the listing tool that the runtime file names, where it names one. A folder that does not exist has no files. An overlay file with the same name as a core file is an error, because two files with one name make Coverage ambiguous: stop the review and name both paths.
3. **Keep the files that match.** Read each file's frontmatter. A `skills` field, where the slot has one, MUST name this skill by its full name, such as `gadfly-review-pr`. A missing `when` means always. A `when` or `applies-to` value is a short plain-English condition or a list of path globs: judge it against the diff and the context gathered so far. Checklists match on `applies-to`. For lenses, the match gives the candidates, and [parallel-review.md](parallel-review.md) picks from them: every `required: true` lens, then the rest up to the count the review asked for, 3 to 5 by default.
4. **Record what you kept.** Record every kept file, core or overlay, by its slot and file name. The Coverage section names them, and it names the overlay in use with its `name` and `supports`, or "overlay: none".

| Slot | Frontmatter | Listed at |
|---|---|---|
| `lenses` | `name`, `when`, `required`, `model-tier`; optional `path-patterns`, `risk-signals`, `min-depth` for [routing.md](routing.md) | the fan-out step in [parallel-review.md](parallel-review.md) |
| `checklists` | `applies-to` | the stack step in [stack-and-checklists.md](stack-and-checklists.md) |
| `recon` | `skills`, `when` | the context step of the local and PR skills |
| `grounding` | `skills`, `when` | the delegation step of the local and PR skills, before the spawn |
| `after-review` | `skills` | the last step of the local and PR skills |

A slot file MUST NOT be linked or named by path from any other file. Prose MAY use its name as a word, such as "the Correctness lens". `scripts/check_package.py` enforces both rules.

## Recon

Each recon axis is a fact that the brief hands the reviewer, so that it does not have to think to look. Each one has decided a real finding that the diff alone could not.

- Every axis is **best-effort**: an axis MUST NOT block the review.
- Recon itself is **not optional**. Read every recon file that the listing keeps in full, and work its check, before writing a brief. Reading the frontmatter to match is not reading the file.
- Every reviewer brief MUST carry a `## Recon facts` section with one line per kept axis: the axis name, then the fact found or `checked, none`. An axis that could not run names its reason there, such as a denied command. A listing that kept no axis, or could not run, says so in the section. MUST NOT spawn a reviewer whose brief lacks this section.
- An axis whose trigger fired and which found nothing MUST be recorded in Coverage as looked-for-and-absent, because a silence there is indistinguishable from never having looked.
- A new axis is a new file in the `recon` slot. The skills are capped, and their context steps are not where growth goes.

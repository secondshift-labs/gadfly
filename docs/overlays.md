# Overlays

An overlay teaches gadfly how your team works, without a fork. Start from what the review gets wrong.

| When the review | Add | In |
|---|---|---|
| does not know a house rule for one stack | a checklist, loaded when the change touches matching files | `checklists/` |
| should check a source of truth before the reviewers run | a grounding step | `grounding/` |
| needs context that the diff cannot show | a recon step | `recon/` |
| needs its own reviewer for an area | a lens, with a rule for when it joins a team review | `lenses/` |
| should do something after the report | an after-review step | `after-review/` |

## Spec

An overlay is a folder outside this repository that adds review material for one setting, such as a team's design-system step. `GADFLY_OVERLAY` holds its path. The core never names an overlay's content.

An overlay MUST have `gadfly-overlay.md` at its top, with two frontmatter fields: `name`, and `supports`, the gadfly major version it supports. That is `4` from the release that made every skill need the `gadfly` binary, and it was `3` before. A review stops with an error that names the path when the folder or that file is missing, or when `supports` differs from the gadfly major version. Every Coverage section names the overlay in use, or `overlay: none`.

The overlay MAY hold any slot folder. These are the slots, and the step that lists each one:

| Slot | Frontmatter | Listed at |
|---|---|---|
| `lenses/` | `name`, `when`, `required`, `model-tier` | the fan-out step of a team review |
| `checklists/` | `applies-to` | the stack step |
| `recon/` | `skills`, `when` | the context step of the local and PR skills |
| `grounding/` | `skills`, `when` | the delegation step of the local and PR skills, before the spawn |
| `after-review/` | `skills` | the last step of the local and PR skills |

An overlay MAY also hold `batch/abbrev.json`, a JSON object such as `{ "widget-api": "wap" }`. Batch labels each review with the repo's initials, and this file gives a repo whose initials collide with another's its own label. A label MUST be lowercase letters and digits. Batch stops with an error that names the file when it is malformed.

An overlay file MUST NOT have the same name as a core file in the same slot. `core/references/slots.md` gives the whole procedure.

The overlay controls review instructions, so trust it like an installed plugin. Set `GADFLY_OVERLAY` only in user-level settings or through a plugin you installed yourself.

# core

## Overview

`core` holds the shared review method that the gadfly skills read. Only the scripts folder holds code, so only that folder has a contract file. The other four folders hold Markdown that a skill reads at a fixed step.

Three of the four are slot folders: lenses, checklists, and recon. A skill finds the members of a slot by listing its folder, or with a flavor on top by the list in the resolved folder's manifest, as `core/references/slots.md` describes. Every Markdown file in a slot folder is therefore a slot member:

- The package check requires frontmatter in every `*.md` file in a slot folder. `[scripts/check_package.py:check_frontmatter]`
- The routing script loads every `*.md` file in the lenses folder as a lens, and it stops on a file with no frontmatter. `[core/scripts/route.py:load_lenses]`

So a contract file MUST NOT be added to a slot folder. The package check's `SLOT_FOLDERS` also names grounding and after-review, which `core` does not hold today. The same rule applies to either folder once it exists. `[scripts/check_package.py:SLOT_FOLDERS]`

## Subdirectories & Boundaries

- scripts: [./scripts/EGM.md](./scripts/EGM.md) - `route.py` proposes a review depth (`quick`, `standard`, or `deep`) and a lens list for a change. It applies the rules in `routing.json` to the changed paths and to the routing fields in each lens's frontmatter. It prints JSON, or one Coverage line with `--line`. It also gives the change a risk verdict, `low`, `medium`, `high`, or `unknown`, from `routing.json`'s ceiling and the reviewed repository's own rule files, read from the base. It runs `git`, and its own code writes only to a temporary folder and to the file that `--risk-out` names.
- lenses: the reviewer lens slot folder. Markdown only, no contract. The routing script reads `name`, `required`, `path-patterns`, `risk-signals`, and `min-depth` from each file's frontmatter. The package check refuses a `risk-signals` name that `routing.json` does not define. `[scripts/check_package.py:check_lens_routing]`
- checklists: the stack checklist slot folder. Markdown only, no contract.
- recon: the recon axis slot folder. Markdown only, no contract.
- references: the flow steps that the skills follow. Markdown only, no contract. `core/references/routing.md` says how the skills call the routing script.

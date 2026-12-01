# Flavors

A flavor teaches gadfly how your team works, without a fork. It is a folder outside this repository, with your own review material and your own defaults for the settings. It sits on top of the default flavor, which is what gadfly ships: the lenses, checklists, recon steps and flow steps under `core/`.

Start from what the review gets wrong.

| When the review | Add | In |
|---|---|---|
| does not know a house rule for one stack | a checklist, loaded when the change touches matching files | `checklists/` |
| should check a source of truth before the reviewers run | a grounding step | `grounding/` |
| needs context that the diff cannot show | a recon step | `recon/` |
| needs its own reviewer for an area | a lens, with a rule for when it joins a team review | `lenses/` |
| should do something after the report | an after-review step | `after-review/` |
| reads a default lens, checklist or flow step that is wrong for you | an override of that file | `overrides/` |
| runs on a setting that every machine of the team should share | a default | `defaults.json` |

## Choose a flavor

```sh
gadfly settings set flavor ~/flavors/acme
gadfly flavor
```

The setting `flavor` names the folder. The variables `GADFLY_FLAVOR` and `GADFLY_OVERLAY` name it too, and win over the settings file. A value of `extension:<name>` names the flavor that a registered [extension](extensions.md) supplies, and a top file's `parent` can hold one too. A variable that is set and empty turns the flavor off, whatever the file says. `gadfly flavor` prints the flavors in effect.

A review asks the `gadfly` binary for the flavor at its first step, so a flavor needs nothing set in a harness. A review that `gadfly sweep` or `gadfly batch launch` starts gets the flavor of the session that started it.

The flavor controls review instructions, so trust it like an installed plugin. gadfly reads a flavor only from a folder that your own settings or variables name, and never from the repository under review. So the chosen folder MUST be a full path, or one that starts with `~`: a path that starts in the working folder is refused, because at a review that folder is the repository under review. Set `GADFLY_FLAVOR` only in user-level settings or through a plugin that you installed yourself.

## The folder

A flavor MUST have `gadfly-flavor.md` at its top, with these frontmatter fields:

| Field | Meaning |
|---|---|
| `name` | the flavor's name, which Coverage prints |
| `supports` | the gadfly major version that the flavor was written for, such as `4` |
| `parent` | optional: the folder of the flavor that this one sits on. A relative path starts from this flavor's folder |

A folder that has `gadfly-overlay.md` and no `gadfly-flavor.md` is read the same way, so an overlay's folder needs no new file. [From an overlay](#from-an-overlay) says what does change.

A flavor with no `parent` sits on the default flavor. With one, flavors form a chain, such as a team's flavor on its organization's: `flavor: team on org on default`. Each flavor is applied on what is below it.

A review stops with an error that names the file when a folder of the chain is missing, has no top file, gives no `name`, or has a `supports` that differs from gadfly's major version.

## Add review material

A flavor MAY hold any slot folder. A file in one is added to the files of the same slot below it.

| Slot | Frontmatter | Listed at |
|---|---|---|
| `lenses/` | `name`, `when`, `required`, `model-tier`; optional `path-patterns`, `risk-signals`, `min-depth` for routing | routing, and the fan-out step of a team review |
| `checklists/` | `applies-to` | the stack step |
| `recon/` | `skills`, `when` | the context step of the local and PR skills |
| `grounding/` | `skills`, `when` | the delegation step of the local and PR skills, before the spawn |
| `after-review/` | `skills` | the last step of the local and PR skills |

An added file MUST NOT have the name of a file below it in the same slot. To change such a file, override it.

gadfly copies the files that sit directly in a slot folder, and nothing else of the flavor: no folder inside a slot folder, and no file beside the slot folders. A step that needs a script or a data file of the flavor names it by a path from the flavor's own folder, which the review finds in the resolved folder's `manifest.json`.

## Replace a file with an override

An override replaces one file of what is below the flavor: a lens, a checklist, a recon step, a flow step in `core/references/`, or a grounding or after-review step of a parent flavor. It sits at `overrides/<the file's path in gadfly>`, such as `overrides/core/lenses/security.md`, and its frontmatter records the file that it replaced:

```markdown
---
name: security
when: always
required: true
model-tier: default
replaces: core/lenses/security.md
replaces-sha256: 629037525db3e0d2c74845466fd7f4dc27993cdd85581ee4605b004debcd6bd6
replaces-version: 4.0.0
---
```

You do not write the three record lines by hand. Copy the file from gadfly to that place, change it, and run `gadfly flavor keep overrides/core/lenses/security.md` in the flavor's folder. It writes the path, the hash and the version of the file that the override replaces, and changes nothing else.

The record is what lets gadfly tell you when that file changes. After a gadfly release that changes the default security lens, your override is **behind**:

```sh
gadfly flavor check
```

`check` names each override that is behind and shows how the default file changed since the version on record. It fetches the older file with `gh`. When it cannot, it says so and shows your override against the file as it is now. Bring over what you want from the change, and run `gadfly flavor keep <file>` again to record that you compared the two. A review still runs with an override that is behind, and its Coverage section says `behind since <version>`.

An override without a record stops the review. So does one that names a file that nothing below the flavor holds. A flavor cannot change a skill's file, an agent contract, a script or a hook: a harness loads those itself. So no flavor can change when a skill triggers or what an agent may do, and a reviewer stays read-only under every flavor.

A child flavor can override a file that its parent overrides. Its record is then of the parent's file, by its hash alone, because a flavor carries no version.

## Give defaults for settings

`defaults.json` in the flavor's folder is written as gadfly's settings file is, and gives a default for any setting but `flavor` and `update.version`:

```json
{
  "orgs": ["acme"],
  "cloneRoots": ["~/code/acme"],
  "lensModels": { "claude": { "second-opinion": "<a model>" } }
}
```

A value comes from the first source that has one: a variable, the settings file, the flavor's defaults from the chosen flavor toward the default one, and then gadfly's built-in value. `gadfly settings` shows each value with its source, such as `flavor acme`. The models of `lensModels` are taken one by one, so your own model for one tier keeps the flavor's model for another.

`routing.dispatchOn` names the reviews that run each lens that routing selects as its own reviewer: `pr`, `pre-push` and `pre-commit`. The built-in value is `["pr", "pre-push"]`. A team that wants routing to only report, as it did before, sets `"routing": { "dispatchOn": [] }`. One that wants a team at every pre-commit review too adds `"pre-commit"`.

A value that no machine could use is a fault of the flavor, and stops a review: a text where a number belongs, a number below the key's lowest, a model with no text, or a folder that is not a full path and does not start with `~/`.

Two things are no fault, because a flavor is shared by machines that differ. A folder that one machine lacks: the commands that read that setting say so on that machine, and a value in its own settings file goes before the flavor's. And a word that an older gadfly does not know, such as a new harness in `lensModels` or a new value of `update.attestation`: that gadfly takes the word out of the value, as it passes over a setting that it does not know, so that a flavor which was written for a newer release still works on a machine that has not updated. What is left is the flavor's value: a list that names only words which that gadfly lacks is an empty list there. For `update.attestation` and `risk.verdict`, which take one word, an unknown word counts as the strictest one: `required`, and `on`.

A word with a typing mistake looks the same as a word of a later gadfly. `gadfly flavor check` names each word that it does not know, with the file, and exits 1, so run it after a change to `defaults.json`. `gadfly doctor` notes each in its `flavor` row. There a folder that the machine lacks is a gap for the commands that read that setting, such as the bot's, and a note for the others.

A flavor MAY also hold `batch/abbrev.json`, a JSON object such as `{ "widget-api": "wap" }`. A batch labels each review with the repository's initials, and this file gives a repository whose initials collide with another's its own label. A label MUST be lowercase letters and digits. The table is the one of the first flavor of the chain that has the file. A batch stops with an error that names the file when it is malformed.

## How a review reads a flavor

With a flavor on top of the default one, `gadfly` writes the files in effect into one folder under `~/.local/state/gadfly/resolved`: the default files, each override in the place of the file that it replaces, and each added file. The folder's name is a hash of those files and records, so the same flavor gives the same folder. The review reads its material from there, and its Coverage section names the chain and each override.

A review writes that folder itself where it can. `gadfly settings set flavor`, `gadfly update` and a sweep write it ahead of time, and so does `gadfly flavor resolve`. Codex's sandbox refuses the write during a review. The review then stops, and its error gives the command to run in a terminal: `gadfly flavor resolve --root <the plugin's folder>`, which names the folder from the plugin's own files, as the review does. A folder that nobody used for `flavors.keepDays` days, seven by default, is removed. The files of a resolved folder are read-only, and a resolve writes a folder again when one of them changed, or when the folder holds a file that is not its own.

`gadfly doctor` has a row `flavor`. A flavor that cannot be used is its gap, with the file's name. An override that is behind is a note.

## From an overlay

An overlay is a flavor that only adds files, and its folder works as it is. Four things change with the release that brings flavors:

- **`supports` has to be gadfly's major version.** That is `4` from the release that made every skill need the `gadfly` binary. An overlay that still says `3` stops every review, and every `gadfly` command that reads a setting, with an error that names its top file.
- **`gadfly` reads the folder, and no skill does.** `GADFLY_OVERLAY` still names it. Set it where `gadfly` sees it at a terminal too, or run `gadfly settings set flavor <folder>` once and remove the variable from each harness's settings. `gadfly flavor` shows what a review will use.
- **A review stops when its flavor cannot be resolved.** A review in Claude Code that could not read the overlay used to go on with the core alone.
- **Coverage says `flavor:`** where it said `overlay:`, with the chain of flavors and each override.

[The command reference](../skill-guides/gadfly-cli.md#gadfly-flavor) describes each `gadfly flavor` command, and `core/references/slots.md` gives the procedure that a skill follows.

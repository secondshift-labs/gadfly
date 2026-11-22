# Extensions

An extension is a program of your own, or of your organization, that gadfly asks for three things: a flavor, checks that `gadfly doctor` prints beside its own, and commands under `gadfly`. This page is version 1 of the API that such a program answers. [The command reference](../skill-guides/gadfly-cli.md#gadfly-extension) describes each `gadfly extension` command, and [Flavors](flavors.md) describes a flavor's folder.

An organization's command-line tool is the usual extension. Its setup registers it, and from then on the tool supplies the organization's flavor to every engineer's reviews, with no fork of gadfly and nothing to copy by hand.

## Register an extension

```sh
gadfly extension add acme -- acme-cli gadfly-extension
gadfly settings set flavor extension:acme
```

`add` takes a name, then `--`, then the program with the arguments that come before each call's name. A name is a lower-case letter, and up to 31 lower-case letters, digits or hyphens after it. A name that a gadfly command has is refused.

gadfly records the program in `extensions.json`, beside its settings file. Only `gadfly extension add` and `gadfly extension remove` write that file. gadfly runs a program only when that file names it, and reads the file only from your own configuration folder, so a repository under review can register nothing. The file MUST be a regular file of your own that nobody else can write, and gadfly refuses any other.

An extension is a program with your rights. To register one is to trust whoever wrote it, as with a plugin that you install.

## The calls

gadfly starts the program with its recorded arguments and one more, the name of the call. With the registration above, the first call is `acme-cli gadfly-extension describe`.

For `describe`, `flavor` and `checks` the program prints one JSON object on stdout and exits 0. Anything else is a call that failed: an exit status other than 0, output that is not one JSON object, or a call that runs past its time limit. gadfly makes `describe` before every other call.

| Call | When gadfly makes it | Time limit, a setting |
|---|---|---|
| `describe` | on `add`, and before every other call | `extensions.describeSeconds`, 5 seconds |
| `flavor` | on `add`, on `gadfly extension sync`, on `gadfly update`, and at the times that `extensions.syncOn` names | `extensions.flavorSeconds`, 120 seconds |
| `checks` | on `gadfly doctor` | `extensions.checksSeconds`, 30 seconds |
| `run <command> [arguments]` | on `gadfly extension run <name> <command>`, and on `gadfly <name> <command>` | none |

### `describe`

```json
{
  "name": "acme",
  "version": "1.4.0",
  "api": 1,
  "provides": ["flavor", "checks", "commands"],
  "commands": [{ "name": "deploy", "summary": "Deploy a thing" }]
}
```

| Field | Meaning |
|---|---|
| `name` | the extension's own name |
| `version` | its own version, which gadfly records with each sync |
| `api` | the version of this API that it answers, the number `1`. Any other number is a fault: gadfly exits 3, and `add` records nothing |
| `provides` | which of `flavor`, `checks` and `commands` it gives. gadfly makes the `flavor` and `checks` calls only where this names them |
| `commands` | each command with its `name` and a `summary` of one line. gadfly refuses to run a command that is not here |

### `flavor`

```json
{ "path": "/Users/you/.acme/gadfly-flavor" }
```

`path` is the absolute path of a folder that holds the extension's flavor. The extension brings the folder up to date before it answers: it is the one program that knows where its flavor comes from and when it changed. The folder has the layout that [Flavors](flavors.md) gives, with `gadfly-flavor.md` at its top.

gadfly records the folder, the time and the extension's version. A review reads that record and starts no program. When a later call fails, gadfly keeps the folder of the last answer and records the failure, which `gadfly doctor` and a review's Coverage section show. A failed call never stops a review, a sweep or an update.

gadfly reads the folder and never writes to it. `gadfly flavor keep` refuses a file there: an override's record is kept in the extension's own source.

### `checks`

```json
{
  "checks": [
    { "id": "vpn", "summary": "the VPN is up", "ok": true },
    { "id": "token", "summary": "the token is fresh", "ok": false, "error": "it ran out", "fix": "acme-cli login" }
  ]
}
```

Each check has an `id`, a `summary`, and `ok`. One that did not pass has an `error` line and a `fix` line, which `gadfly doctor` prints as it prints its own. `gadfly doctor` names each check `<extension>:<id>`, and counts one that did not pass as a gap.

### `run`

`gadfly extension run acme deploy --to staging` starts `acme-cli gadfly-extension run deploy --to staging`, with gadfly's own input and output, and exits with the command's status. Everything after the extension's name goes to the extension as it is, flags too. `gadfly acme deploy --to staging` is the same command, while no gadfly command is named `acme`. A gadfly command wins the name, and `gadfly doctor` and `gadfly extension list` then say that the shortcut is taken.

## When the flavor is refreshed

gadfly always asks for the flavor on `add`, on `gadfly extension sync` and on `gadfly update`. A tool can run `gadfly extension sync` whenever it updates itself.

The setting `extensions.syncOn` names more times, and holds any of three words:

| Word | When gadfly asks |
|---|---|
| `precheck`, the default | at the daily precheck, `gadfly update --check`, which starts no agent. On a machine that has the bot, a flavor is then as old as the last day of the daily schedule |
| `sweep` | before `gadfly sweep` plans |
| `review` | at a review's first step, when the last answer is older than `extensions.reviewMaxAgeHours`, 24 by default. The review waits for the extension, up to the call's time limit |

A review's Coverage section names the extension and the time of its last sync. `gadfly doctor` notes a flavor whose last sync is older than `extensions.syncWarnDays`, seven by default.

Codex's sandbox refuses a write outside the working folder. So on Codex, `review` in the setting only adds the line of a sync that failed, and the flavor is as old as the last sync from a terminal.

## What gadfly refuses

- A program that `extensions.json` does not name.
- An `extensions.json` that is no regular file of your own, or that somebody else can write.
- A name that is none, and a name that a gadfly command has.
- An extension that answers another `api` than `1`.
- A command that the extension's `describe` does not name.
- A setting `flavor` that names an extension which is not registered, or which has given no folder yet. A review then stops, and the error names `gadfly extension sync`.

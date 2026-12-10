# Extensions

An extension is a program of your own, or of your organization, that gadfly asks for three things: a flavor, checks that `gadfly doctor` prints beside its own, and commands under `gadfly`. This page is version 1 of the API that such a program answers. [The command reference](../skill-guides/gadfly-cli.md#gadfly-extension) describes each `gadfly extension` command, and [Flavors](flavors.md) describes a flavor's folder.

An organization's command-line tool is the usual extension. Its setup registers it, and from then on the tool supplies the organization's flavor to every engineer's reviews, with no fork of gadfly and nothing to copy by hand.

## Register an extension

```sh
gadfly extension add acme -- acme-cli gadfly-extension
gadfly settings set flavor extension:acme
```

`add` takes a name, then `--`, then the program with the arguments that come before each call's name. A name is a lower-case letter, and up to 31 lower-case letters, digits or hyphens after it. A name that a gadfly command has is refused, and so is `bot`, the name of the command that moved to orca-bots: orca-bots asks gadfly for it, and has to get the answer for a command that gadfly does not know.

gadfly records the program's full path. It looks a bare name such as `acme-cli` up on `PATH` once, at `add`, and makes a path from the working folder a full one. Every later call starts that one file, whatever the `PATH` and the working folder of the caller are. So a tool whose program moves, for example with a new version of its runtime, runs `gadfly extension add` again. Until it does, every call fails, and `gadfly doctor` and `gadfly extension sync` name that command as the fix. `add` with the same name replaces the program and its arguments, and keeps the flavor's folder of the last sync.

The registry is `extensions.json`, beside gadfly's settings file. Only `gadfly extension add` and `gadfly extension remove` write that file. gadfly runs a program only when that file names it, and reads the file only from your own configuration folder, so a repository under review can register nothing. The file MUST be a regular file of your own that nobody else can write, and gadfly refuses any other.

An extension is a program with your rights. To register one is to trust whoever wrote it, as with a plugin that you install.

`add` exits 0 when the extension is registered and, where it supplies a flavor, has given its folder. It exits 1 when it registered the extension and the `flavor` call failed. It registers nothing, and exits 1, for a name that it refuses and for a program that is not there, and exits 3 when `describe` gave no answer.

## The calls

gadfly starts the program with its recorded arguments and one more, the name of the call. With the registration above, the first call is `acme-cli gadfly-extension describe`.

For `describe`, `flavor` and `checks` the program prints one JSON object on stdout and exits 0. gadfly makes `describe` before every other call.

| Call | When gadfly makes it | Time limit, a setting |
|---|---|---|
| `describe` | on `add`, and before every other call | `extensions.describeSeconds`, 5 seconds |
| `flavor` | on `add`, on `gadfly extension sync`, in the last step of `gadfly update`, and at the times that `extensions.syncOn` names | `extensions.flavorSeconds`, 120 seconds |
| `checks` | on `gadfly doctor` | `extensions.checksSeconds`, 30 seconds |
| `run <command> [arguments]` | on `gadfly extension run <name> <command>`, and on `gadfly <name> <command>` | none |

### What a call gets

| | `describe`, `flavor`, `checks` | `run` |
|---|---|---|
| Working folder | gadfly's configuration folder, which holds `extensions.json`. It is never the folder that gadfly was started in, which at a review is the repository under review | the folder that the person ran gadfly in |
| Standard input | none: it reads as empty | gadfly's own, so the terminal |
| Standard output | read as the answer, up to 1 MB | gadfly's own |
| Standard error | not shown when the call answers. When the program exits with a status other than 0, the last line that has text is the reason that gadfly records and prints | gadfly's own |
| Environment | gadfly's own, and two variables more: `GADFLY_EXTENSION_API`, which is `1`, and `GADFLY_VERSION`, the version of the gadfly plugin that the calling binary was built with, as three numbers such as `4.2.0`. The `flavor` call gets one more, `GADFLY_FLAVOR_IN_USE`, which the section on that call describes | the same |

A program that needs a file of its own MUST name it by a full path, because the working folder is not the program's.

gadfly's own environment is not always a terminal's. The daily precheck of orca-bots' gadfly review bot runs with Orca's short `PATH`, and the folders of the orca-bots setting `gadfly-review.precheckPath` after it. A program that starts through `#!/usr/bin/env <interpreter>`, or that calls another tool by its bare name, fails there when that folder is not on it. Name the interpreter and each tool by a full path, or tell the people who register the extension to add the folder to `gadfly-review.precheckPath`.

gadfly makes one `flavor` call of an extension at a time, wherever it can write its state folder. A command that finds another one asking waits for it. A review's refresh and the syncs at the times of `extensions.syncOn` then take the answer that the other one recorded and ask nothing, so reviews that start together make one call. After a call of the other one that failed, they ask themselves, which can double the wait, inside the 90 seconds that a review has. A command that a person ran, such as `gadfly extension sync` or `add`, asks again once the other has ended. A review in Codex cannot write that folder, and `describe` and `checks` are not held apart at all. So two calls can still run at one time, and each call MUST bear a second one beside it.

### A call that fails

Each of these is a call that failed:

- an exit status other than 0;
- output that is not one JSON object, or that is more than one, or a field of another type than this page gives, such as a number for `version`;
- more than 1 MB on stdout or on stderr;
- a call that runs past the time that it has. gadfly then kills the program and every process that it started, at once and with no warning;
- a program that is no longer at its recorded path.

To say why a call failed, exit with a status other than 0 and print the reason as the last line on stderr. That line is what `gadfly doctor`, `gadfly extension list` and a review's Coverage section show. For every other failure of the list, gadfly records a reason of its own.

A failed call never stops a review, a sweep or an update. `gadfly extension sync` and `gadfly extension add` exit 1 after a `flavor` call that failed, so that a script can tell.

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

| Field | Type | Meaning |
|---|---|---|
| `name` | text | the extension's own name |
| `version` | text | its own version, which gadfly records with each sync |
| `api` | number | the version of this API that it answers, `1`. Any other number is a fault: `add` and `run` exit 3, and `add` records nothing. For an extension that is registered, a sync records it as a refresh that failed, and the flavor's folder of the last sync stays in use |
| `provides` | list of text | which of `flavor`, `checks` and `commands` it gives. gadfly makes the `flavor` and `checks` calls only where this names them. Any other word is a call that failed |
| `commands` | list of objects | each command with its `name` and a `summary` of one line. gadfly refuses to run a command that is not here |

### `flavor`

```json
{ "path": "/Users/you/.acme/gadfly-flavor" }
```

`path` is the absolute path of a folder that is there, and that holds the extension's flavor. The extension brings the folder up to date before it answers: it is the one program that knows where its flavor comes from and when it changed. The folder has the layout that [Flavors](flavors.md) gives, with `gadfly-flavor.md` at its top.

gadfly checks the folder, and then records the path, the time and the extension's version. A folder that no review could use is a call that failed: one with no `gadfly-flavor.md`, one whose `supports` is another major version than `GADFLY_VERSION`, one whose `defaults.json` has a fault, one with an override that has no record, or one that adds a file under the name of a file of the default flavor. A `parent` that names another extension has to name one that is registered and that has given a folder, and it cannot name the extension itself.

The check has the default flavor's files of the gadfly binary, and no more. Two things are left to a review, which stops on them with an error that names the sync. One is whether the file that an override replaces is there: that depends on the gadfly plugin that the review runs with, which can be at a later minor release than the binary. The other is anything that depends on the folder of a parent from another extension, such as a file that is added under the name of one of the parent's. That folder is judged when its own extension answers. A review reads the record and starts no program. When a later call fails, gadfly keeps the path of the last answer and records the failure, which `gadfly doctor` and a review's Coverage section show.

gadfly keeps the path, and copies nothing. A review reads whatever the folder holds when the review starts. So an update of the folder MUST never leave it half written, also when gadfly kills the program at its time limit. Build each update in a new folder, and then do one of two things:

- **Answer the new folder's path, and keep the folder that gadfly reads.** The `flavor` call gets the variable `GADFLY_FLAVOR_IN_USE`: the path that gadfly has on record now, or no text before the first answer. gadfly reads that folder until it records another answer. It can refuse an answer, or fail to record one, as in a review in Codex, and the extension is not told. So never remove a folder because a newer one was answered.

  The rule needs an order of the folders, and the order is the one in which they were completed. Build a folder under a temporary name, and give it its own name with one rename once it holds every file. A name that holds the time of that rename keeps the order. A name that holds the time when the build started does not: a build that started first can end last. Then remove only the folders that were completed before the one that the variable names. Keep that one, and every folder that was completed after it: a review in Codex can have an answer in hand that it could not record. Where the variable has no text, gadfly has no folder on record yet: remove nothing, and the next call names one. Where the variable is not set at all, gadfly did not make the call, as in a run by hand: remove nothing either.
- **Answer the path of a link to the folder, and swap the link.** Make a new link beside the old one, and put it in the old one's place with one rename: `mv -h` on macOS, `mv -T` with GNU tools, or the rename call of your language. A plain `mv` puts the new link inside the folder that the old link names, and `ln -sfn` removes the old link before it makes the new one. A folder that holds files cannot be replaced by a rename, and a link can. With a link, an answer that gadfly refuses still changes what a review reads, because the path stays the same.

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

Each check has an `id` and a `summary`, which are text, and `ok`, which is true or false. One that did not pass has an `error` line and a `fix` line, which `gadfly doctor` prints as it prints its own. A check with no `id` or no `summary` makes the whole call one that failed. `gadfly doctor` names each check `<extension>:<id>`, and counts one that did not pass as a gap.

### `run`

`gadfly extension run acme deploy --to staging` starts `acme-cli gadfly-extension run deploy --to staging`, with gadfly's own input and output, and exits with the command's status. A command that a signal ended gives 128 and the signal's number, so 130 for an interrupt. Everything after the extension's name goes to the extension as it is, flags too. `gadfly acme deploy --to staging` is the same command, while no gadfly command is named `acme`. A gadfly command wins the name, and `gadfly doctor` and `gadfly extension list` then say that the shortcut is taken.

While the command runs, an interrupt from the keyboard is the command's to answer. gadfly waits for it, and exits with its status.

## When the flavor is refreshed

gadfly asks for the flavor on `add`, on `gadfly extension sync`, and in the last step of `gadfly update`, which runs when `update` installed a release or found none newer. A tool can run `gadfly extension sync` whenever it updates itself.

`gadfly update` installs nothing on a machine where Homebrew or mise installed gadfly, and then asks nothing. There the flavor is refreshed at the times of the setting below, and by `gadfly extension sync`.

The setting `extensions.syncOn` names more times, and holds any of three words:

| Word | When gadfly asks |
|---|---|
| `precheck`, the default | at the daily precheck, `gadfly update --check`, which starts no agent. On a machine where orca-bots' gadfly review bot runs it, a flavor is then as old as the last day of the daily schedule |
| `sweep` | before `gadfly sweep` plans |
| `review` | at a review's first step, each extension that the review's flavor names, when its last answer is older than `extensions.reviewMaxAgeHours`, 24 by default. The review waits for the extension. It gives the refresh 90 seconds in all, whatever the calls' limits are, because a harness gives one command two minutes: the 90 seconds cover every extension of the flavor, and the wait for another command that is asking the same extension. An extension that has not answered by then keeps the folder on record, and the review's Coverage says so. One whose `flavor` call takes longer than that fails at every review, and each of those reviews waits the 90 seconds: for such an extension, take `review` out of the setting and use `sweep`, or run `gadfly extension sync`, which gives the call its whole limit. An extension that supplies no part of that flavor is not started |

The daily precheck has a time limit of its own, `update.checkSeconds`, 45 seconds by default, and the extensions together get two thirds of it: 30 seconds. An extension that this time does not reach is not started. One whose `flavor` call takes longer than that fails at every precheck, with a reason that names the time that it had. For such an extension, take `precheck` out of the setting and use `sweep`, or raise `update.checkSeconds`. Keep that setting below the time that Orca gives the precheck, the orca-bots setting `gadfly-review.precheckSeconds`, which is 60 by default: to go past it, raise `gadfly-review.precheckSeconds` first, and then run `orca-bots gadfly-review update`, which gives Orca the new limit.

A review's Coverage section names the extension and the time of its last sync. `gadfly doctor` notes a flavor whose last sync is older than `extensions.syncWarnDays`, seven by default.

Codex's sandbox refuses a write outside the working folder, so a review there can record nothing. With `review` in the setting, a review in Codex still asks the extension and still says a refresh that failed. It asks again at each review, because the time of the answer is not kept. The precheck, a sweep, `gadfly update` and `gadfly extension sync` write the folder that a review reads ahead of time, from a terminal or from an Orca bot.

## Follow a new release

Two versions can change under an extension, and each call names both.

- **This API.** `GADFLY_EXTENSION_API` is the version that the calling gadfly speaks. An extension answers that number as `api`. A later version of the API will say here what it changes. An extension that can answer more than one version reads the variable to choose.
- **gadfly's major version.** A flavor's `gadfly-flavor.md` says `supports: <major>`, and a review stops on a flavor that supports another major version than the gadfly plugin's. `GADFLY_VERSION` is the version of the gadfly that calls. An extension that keeps a flavor for each major version reads it to answer with the folder that fits, so that an engineer who updates gadfly before the tool, or after it, has a flavor that works.

The record of the last sync still names the folder of the old major version until something asks the extension again. On a machine where `gadfly update` installs the release, its last step asks. Where Homebrew or mise installed it, the next precheck or sweep asks, when the setting names one. Until then a review stops on `supports`, and its `fix:` line names `gadfly extension sync`.

## Try an extension

A scratch home folder keeps a trial away from your own registry and settings. The parentheses keep it away from the rest of your terminal too:

```sh
(
  export HOME="$(mktemp -d)"
  unset XDG_CONFIG_HOME XDG_STATE_HOME
  gadfly extension add acme -- /full/path/to/acme-cli gadfly-extension
  gadfly extension list
  gadfly extension sync
  gadfly settings set flavor extension:acme
  gadfly flavor
  gadfly doctor
  gadfly acme deploy --to staging
)
```

`gadfly doctor` shows `ext:acme` for whether the extension answers, a row for each of its checks, and `ext:acme:flavor` when the last sync of its flavor failed. To see a call as gadfly makes it, run it by hand in gadfly's configuration folder, with the two variables and no input:

```sh
(cd ~/.config/gadfly && GADFLY_EXTENSION_API=1 GADFLY_VERSION=4.2.0 acme-cli gadfly-extension describe < /dev/null)
```

For the `flavor` call, set `GADFLY_FLAVOR_IN_USE` too, to the `path` that `~/.local/state/gadfly/extensions/acme.json` holds. Without it the run is one that gadfly did not make, in which an extension removes no folder.

## What gadfly refuses

- A program that `extensions.json` does not name.
- An `extensions.json` that is no regular file of your own, or that somebody else can write.
- An entry of that file whose program is no full path.
- A name that is none, a name that a gadfly command has, and `bot`, which orca-bots asks gadfly for.
- An extension that answers another `api` than `1`.
- A command that the extension's `describe` does not name.
- A setting `flavor` that names an extension which is not registered, or which has given no folder yet. A review then stops. For the first, the error names `gadfly extension list`, and for the second, `gadfly extension sync`.

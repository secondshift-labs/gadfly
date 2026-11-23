# gadfly doctor

## Overview

This package checks what a machine is missing for gadfly. [checks.go](./checks.go) holds the table of checks, [doctor.go](./doctor.go) runs the rows and prints one line for each, and [fix.go](./fix.go) installs loupe on request. `internal/cli/doctor.go` is the command that calls them.

## Interface

- `Checks` is the table. Each row has an id, a summary, the skills that need it (`Needs`), the row that it depends on (`After`), and a probe. [checks.go:Checks] [checks.go:Check]
- The ids, in order: `git`, `python3`, `jq`, `bash`, `gh`, `gh-login`, `loupe`, `lsof`, `mise`, `claude`, `orca`, `orca-runtime`, `orca-schema`, `plugin-version`, `settings`, `flavor`, `orgs`, `clone-roots` and `sweep-lock`. [checks.go:Checks]
- `Targets` lists the names that `--for` takes: the eight skills and `bot`. `CheckTarget` returns an error that wraps `ErrUnknownTarget` for any other name. [checks.go:Targets] [doctor.go:CheckTarget]
- `Run(ctx, w, env, target)` runs the rows that the target selects, or every row for an empty target, and returns how many had a gap. The bot runs the sweep of the batch skill, so a run for `bot` holds each row that the batch skill needs. [doctor.go:Run] [doctor.go:needed]
- **A row's line** is the outcome, the id and the summary, with the id padded to the longest one. A detail follows in brackets when the probe gave one. A gap is followed by an `error:` line and a `fix:` line. [doctor.go:run]
- **Outcomes.** `ok`; `gap`, for something that the machine lacks; `skip`, for a row that depends on a row with a gap or that does not apply; `note`, for a fact that is never a gap. [checks.go:Outcome]
- `Fix(ctx, w, env, terminal)` installs loupe with loupe's own installer when `loupe` is not on `PATH`. Its error is a `*Refusal` for what it will not do, and any other error is a fault. [fix.go:Fix] [fix.go:Refusal]
- `IsRelease(version)` reports whether a version is three numbers and nothing else. [checks.go:IsRelease]

## Invariants

- The ids of `Checks` and the ids in the Requirements table of `docs/install.md` are the same set. `docs_test.go` fails when they differ, so a change to a row is a change to both. [docs_test.go:TestTheGuideListsTheSameChecks]
- A program that is missing is a gap. A program that is present and fails in a way that its row does not expect is a fault: the probe returns a `*Fault`, the run ends at that row, and the command exits 3. [checks.go:runs] [checks.go:Fault] [doctor.go:run]
- A row whose `After` row had a gap or was skipped is skipped, and its probe does not run. Each row comes after the row that it depends on, and every skill that needs a row also needs the row that it depends on. [doctor.go:run] [checks_test.go:TestARowComesAfterTheRowItDependsOn]
- The `mise` row only notes whether mise is present. The `orca` row only looks for the program on `PATH`. [checks.go:probeMise] [checks.go:probeOrca]
- The `orca-schema` row compares Orca's own list of commands with two lists of `orca.Uses`: what a batch uses, and what only the bot uses. A command or flag of the first list that is gone is a gap for every target. One of the second list is a gap for the bot alone, with a fix that names Orca. For the batch skill the row passes, and a run of every row notes it and counts no gap. [checks.go:probeOrcaSchema] [doctor_test.go:TestAnOrcaFromBeforeBotsIsAGapForTheBotAlone]
- The `orca-runtime` row is a gap when the runtime is not reachable, and when Orca refuses `orca status`, which it does while its runtime is not ready. The gap carries Orca's own message. [checks.go:probeOrcaRuntime]
- The `gh-login` row asks for the `repo` and `read:org` scopes. A token that reports no scopes passes, with a detail that says so, because its scopes cannot be read. The row judges the login on the host that `gh` uses, and a gap names that host when it is not `github.com`. [checks.go:probeLogin]
- The `loupe` row passes for `MinVersion` or later and for `dev`. An older loupe is a gap whose fix is `loupe update`, and a missing one is a gap whose fix is `gadfly doctor --fix`. [checks.go:probeLoupe]
- The `plugin-version` row is skipped for a build that is not a release. For a release it asks each harness on `PATH` for the gadfly plugin's version, through [harness](../harness/EGM.md), which also says which entries count. A harness without the plugin is passed over. It is a gap when a harness has another version, and when no harness has the plugin. Its fix is `gadfly update --plugins`. [checks.go:probePluginVersion]
- The `settings` row is a gap when the settings file cannot be read, when it holds a key that the table lacks, and when a value from a variable or the file fails its check. Every skill and the bot need it. With no file it passes, with a detail that says so. It reads the settings with no flavor: what a flavor gives is the `flavor` row's to report, and `gadfly settings set` and `unset` could not mend it. [checks.go:probeSettings]
- The `flavor` row runs the check of the flavor in effect, and every skill and the bot need it, because a flavor's defaults reach every command that reads a setting. A flavor that cannot be used is a gap that names its file, and so is a `defaults.json` that gives a key a value which is none. Its fix names the variable that chose the flavor, where one did, because a variable wins over the settings file. An override that is behind is a note and no gap: a review still runs with it, and only the flavor's maintainer can clear it. So is each thing that the flavor's defaults give and that this gadfly or this machine does not take: a word that only a newer gadfly knows, which is passed over, and a value that fails its check here, such as a folder that the machine lacks, with the command that gives the machine a value of its own. Such a value stops only the commands that read that setting, and a machine that only reviews has no gap for the bot's folder. It fetches no older file. It waits for the `settings` row, which reads the settings with no flavor, so that the fault is this row's alone. The `orgs` and `clone-roots` rows wait for this one. [checks.go:probeFlavor] [checks.go:defaultNotes] [checks.go:probeSettings] [doctor_test.go:TestTheFlavorRow]
- The `orgs` row is a gap when the setting `orgs` has no value, because the queue then has no organization to search. The queue skill and the bot need it. For the batch skill it is a note and no gap: that skill reads the queue only in a sweep. It waits for the `settings` row. `Env.Target` tells a probe who asks. [checks.go:probeOrgs] [checks.go:Env] [doctor_test.go:TestTheOrgsRow]
- **A list from the settings file is a list for every reader.** The queue skill and the batch skill's sweep both read the queue from `gadfly queue`, which takes the organizations from the variable `GITHUB_ORGS` or from the settings file. So the row is ok for every target when either gives a list. [checks.go:probeOrgs]
- The queue skill and the batch skill need no `jq`, no `node` and no `zsh`: their code is Go. The batch skill still needs `bash`, which its terminal runs a repository's setup with, and `lsof`, `claude` and Orca. For one of the three review skills a missing `bash` is a note: the plugin's hook for Claude Code, which keeps gadfly's agents from writing to GitHub, is a bash script, and without bash the hook is off and no review stops. [checks.go:Checks] [checks.go:probeBash]
- The `clone-roots` row is a gap when a folder that the setting `cloneRoots` names is not there, or is a file. Only the batch skill needs it. With no folder set it is a note, because a batch then looks among Orca's repositories and under the folder that it starts in. A leading `~` is the home folder. A relative entry is taken from the folder that a batch starts in, which the doctor does not know, so it is not tested. [checks.go:probeCloneRoots] [doctor_test.go:TestTheCloneRootsRow]
- The `sweep-lock` row is a gap when the folder that holds the sweep's lock cannot be written. A folder that is not there yet is made by the first sweep or update, so the row tests the nearest folder that exists. It is a gap too when something is in the way of the folder: a file where the folder or a folder above it has to be, and a link that leads nowhere. Only the batch skill needs it. [checks.go:probeSweepLock] [doctor_test.go:TestTheSweepLockRow]
- `Fix` installs nothing when loupe is on `PATH`. A good loupe is left alone, an old one is refused with `loupe update`, and one that mise installed is refused with mise's command. [fix.go:Fix]
- `Fix` runs only with a terminal on input and output, and it refuses without `gh`. [fix.go:Fix]
- `Fix` runs the installer only after its SHA-256 matched the line for `install.sh` in the release's `checksums.txt`. A mismatch, a missing file and a missing line are faults. The comparison is `ghcli.VerifyChecksum`. [fix.go:Fix]

## Side Effects

- **Processes.** Each probe starts the program that it names with a version flag, or `gh auth status`, `orca status`, `orca agent-context`, or a harness's plugin list. All of them only read. The `settings` row starts none: it reads the settings file. The `sweep-lock` row starts none either: it asks the system whether a folder can be written. [checks.go:Checks]
- **`Fix`.** It downloads `install.sh` and `checksums.txt` of loupe's latest release into a temporary folder with `gh release download`, runs `sh` on the installer with this process's input and output, and removes the folder. The installer writes the loupe binary and sets up loupe's plugin in each harness. [fix.go:Fix]
- **Output.** The rows go to the writer that the caller gives, which is stdout for the command. [doctor.go:run]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/doctor/`.
- The tests use stand-ins for every program but `git`. No test runs loupe's real installer.
- `gadfly doctor` on a real machine runs the real probes. `gadfly doctor --fix` installs loupe, so run it only when that is intended.

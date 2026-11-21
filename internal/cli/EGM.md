# gadfly commands

## Overview

This package holds the commands of the `gadfly` binary, built with cobra. [root.go](./root.go) builds the command tree and wires it to the process, [errors.go](./errors.go) holds the three kinds of failure, and each command has a file of its own. So far there are four: [doctor.go](./doctor.go), [settings.go](./settings.go), [update.go](./update.go) and [queue.go](./queue.go).

## Interface

- `Execute(deps, args)` runs the command that `args` name and returns the exit status. `Process()` returns the `Deps` of the real process. [root.go:Execute] [root.go:Process]
- **Exit statuses.** `0` when the command did what was asked. `1` for a failed check, an answer of no or a refusal. `2` for wrong arguments. `3` for a fault. [errors.go:Kind] [errors.go:report]
- **Error lines.** A failure prints `error: <message>` on stderr, and `fix: <command>` after it when the error carries a fix. An error with no message prints nothing, because the command has already printed what it found. [errors.go:report]
- `Deps.Executable` gives the path of the binary that runs, and `Deps.GOOS` and `Deps.GOARCH` replace the platform, so that a test can update a binary of its own and act as another system. [root.go:Deps] [update.go:updateEnv]
- **`gadfly --version`** prints `gadfly <version>`. The version is the package variable `version`, which the build sets and which is `dev` otherwise. `pluginVersion` holds the plugin's version at build time. `Deps.Version` and `Deps.PluginVersion` replace both in a test. [root.go:version] [root.go:pluginVersion] [root.go:newRoot]
- **`gadfly` with no command** prints the help and exits 0. A first word that names no command, an unknown flag and a stray argument each exit 2. [root.go:newRoot]
- **`gadfly doctor [--fix] [--for <name>]`** runs the checks of [doctor](../doctor/EGM.md) and prints its lines on stdout. It exits 0 with no gap and 1 with one. `--for` keeps one skill's checks, or the bot's, and any other name exits 2 before anything else runs. `--fix` first runs `doctor.Fix`, whose refusal exits 1 with its two lines. A fault exits 3, from `Fix` or from a check, and keeps its `fix:` line. [doctor.go:newDoctor]
- **`gadfly settings [--json]`** prints one line for each key of [settings](../settings/EGM.md): the key, its value and its source. `--json` prints one object in which each key's path maps to `value` and `source`, and to `variable` for a value that a variable gave, in the table's order. A value that fails its check, or a file that cannot be read, exits 3. [settings.go:newSettings] [settings.go:writeSettingsLines] [settings.go:writeSettingsJSON]
- **`gadfly settings init [--force]`**, **`set <key> [value...]`** and **`unset <key>`** change the settings file. A refusal exits 1: a key that is not a setting, a value that fails its check, a group's name or a removal that breaks the order of two keys for `unset`, or a file that exists. The wrong number of values exits 2. `set` warns on stderr when a variable is set and wins over the file. `unset` of a path that was not set exits 0, and says so when the path is not a setting. `init` says that no skill reads the file yet. [settings.go:newSettingsInit] [settings.go:newSettingsSet] [settings.go:newSettingsUnset] [settings.go:settingsError]
- **`gadfly settings edit`** opens the editor of [settingsui](../settingsui/EGM.md). With no terminal on input and output it refuses, with exit status 1, and prints `gadfly settings set <key> <value>` as the fix. `Deps.EditSettings` replaces the editor in a test. [settings.go:newSettingsEdit] [root.go:Deps]
- **`gadfly update`** runs `update.Install` of [update](../update/EGM.md). When a release was installed, the new binary has done the steps that follow, and the command ends with `updated gadfly from <old> to <new>`. With nothing newer it brings the plugin in each harness to this binary's version itself, and says that no binary was installed. When another update replaced the binary while this one waited for the lock, it says so, exits 0, and leaves the plugins to that update: this process is the older binary. A refusal exits 1 with its two lines, a harness whose plugin was not installed exits 1 after its own line, and a fault exits 3. [update.go:newUpdate] [update.go:updateError]
- **`gadfly update --check`** is the precheck of the daily automation. It exits 0 when a release is there to install and 1 when there is nothing to do. It has the time limit of `update.checkSeconds`, or 45 seconds when the settings cannot be read. [update.go:updateCheck]
- **`gadfly update --plugins`** installs the plugin at this binary's version into each harness and downloads no binary. The hidden `--finish` does the same today: it is what an update starts the new binary with, and later stages add steps to it. `--check`, `--plugins` and `--finish` are each used alone, and two of them together exit 2. [update.go:updatePlugins] [update.go:newUpdate]
- **`gadfly queue [requested|mine|all] [--format markdown|json]`** prints the queue of [queue](../queue/EGM.md). The word says which section, and no word means `all`. The form is markdown with no flag, and `--format json` prints the script's JSON. The first section's word is `requested`, and its key in the JSON is `reviews`. `--exclude <qualifier>` leaves out the pull requests that match one more search qualifier for this run, and can be given more than once. A word, a format or a qualifier that is not valid exits 2, before anything is asked of GitHub. [queue.go:newQueue] [queue.go:queueSections] [queue.go:queueFormats]
- **`gadfly queue preflight`** prints the one line of `queue.Preflight`. [queue.go:newQueue]
- **A failure of the queue is one line on stderr that starts with `pr-queue: `,** with exit status 1 and nothing on stdout, as the script printed it. It is no `error:` line, because the batch code of a later stage quotes it. [queue.go:queueFail] [queue.go:queueError]
- `Deps.Now` is the present time, for a command that prints one. Nil means the real clock. [root.go:Deps] [queue.go:queueEnv]
- **The notice.** After a command's own output, `Execute` prints `notice: gadfly <version> is out, ...` on stderr when `update.Notice` gives a line. It prints none when stderr is not a terminal, and none after a command that carries the `no-notice` annotation, which `gadfly update` does. [update.go:notice] [update.go:noNotice] [root.go:Execute]
- **Color.** The lines of `doctor`, of `settings` and of an error get color when [style](../style/EGM.md) says that their output has it. `--json` never has color. `Deps.StdoutIsTerminal` and `Deps.StderrIsTerminal` say whether each output is a terminal. [style.go:styleFor] [style.go:paintDoctor] [style.go:paintSettings] [style.go:paintLabel]
- `gadfly settings` warns on stderr about each key of the file that the table lacks, and goes on. `init`, `set` and `unset` print no such warning. A warning's label is colored as an error's is. [settings.go:loadSettings] [style.go:warn]
- `docs/cli.md` is the guide for these commands. It holds the same example of `doctor`'s output as `doctorExample` in the tests, and the first lines of `settingsExample`.

## Invariants

- `report` is the one place that turns an error into a status. A command returns an `*Error`, and `run` gives a kind to any error that has none: it becomes a fault. [errors.go:report] [root.go:run]
- An error that reaches `report` without a kind was made by cobra, for a flag or a command that does not exist, so it is a usage error. Every command's function MUST go through `run` for this to hold. [errors.go:report] [root.go:run]
- cobra prints no error and no usage text of its own. `SilenceErrors` and `SilenceUsage` are set on the root. [root.go:newRoot]
- The root has no `Args` rule. With none, cobra refuses a first word that names no command; with one, it would print the help and exit 0. [root.go:newRoot]
- Color changes no text. It is added to whole lines after the command wrote them, so the bytes without the color codes are the plain output. `style_test.go` holds each command to that. [style.go:painted]
- The bare `gadfly settings` never waits for a key. Only `edit` is interactive, because an agent in a terminal runs the other commands. [settings.go:newSettings]
- A command reads the process only through `Deps`: the streams, the runner, the terminal test, the environment variables and the home folder. [root.go:Deps]
- **A status from the steps that follow a swap is kept.** When the new binary's `--finish` exits 1, `gadfly update` exits 1, and any other status but 2 is a fault. The binary stays. [update.go:updateError] [update_test.go:TestUpdateKeepsTheBinaryWhenTheStepsThatFollowFail]
- **No error inside gadfly skips a daily run.** `update --check` prints an error on stderr and exits 0 for it, so that the run goes ahead and meets the same error where a person reads it. A settings file that cannot be read is such an error. [update.go:updateCheck] [update_test.go:TestUpdateCheckNeverSkipsARunOnAnError]
- The notice never changes a command's exit status or its stdout, and a failure of the look prints nothing. [root.go:Execute] [update.go:notice]
- **The queue command prints the script's bytes.** `queue_test.go` runs the command against the stand-in `gh` of `internal/queue/testdata` and requires the six recorded files. [queue_test.go:TestQueuePrintsWhatTheScriptPrinted]
- **The installer is tested here.** `install_script_test.go` runs `install.sh` from the repository root against stand-ins for `gh`, `curl` and the binary in an archive. Every fixture has a stand-in `curl`, so no test reaches the network. [install_script_test.go:TestTheInstallerInstallsTheLatestRelease] [install_script_test.go:TestTheInstallerUsesCurlAloneForAPublicRelease]
- The plugin's text MUST NOT name a command or a flag that the binary lacks. `plugin_test.go` reads each `skills/*/SKILL.md`, each skill's `references/*.md`, each file in `core/references`, each agent contract and each `harnesses/*/runtime.md` for code that starts with `gadfly `. [plugin_test.go:checkCommandText]

## Side Effects

- The commands write to the streams of `Deps` and start processes through `Deps.Run`. What each command changes is in its package's contract. [root.go:Deps]
- `Process` asks the terminal driver whether stdin and stdout are terminals, and reads the home folder. [root.go:Process]
- The settings commands write `settings.json`. [settings.go:newSettingsSet]
- `gadfly update` replaces the binary and changes each harness's plugins, as [update](../update/EGM.md) describes. The notice writes `update.json` in the state folder, and calls GitHub through `gh` at most once in the hours that `update.noticeHours` gives. [update.go:newUpdate] [update.go:notice]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/cli/`.
- The tests run whole command lines through `Execute`, against stand-in programs and the real `git`.

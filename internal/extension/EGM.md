# Extensions

## Overview

An extension is a program that a person registered on a machine. gadfly asks it for three things: a flavor, checks that `gadfly doctor` prints beside its own, and commands under `gadfly`. This package holds the registry of those programs, the calls that gadfly makes to them, and the record of each extension's last flavor.

[registry.go](./registry.go) holds `extensions.json`. [call.go](./call.go) holds the four calls and their answers. [sync.go](./sync.go) holds the `flavor` call's record. `internal/cli/extension.go` holds the commands, `internal/flavor/chain.go` reads a record for a flavor that is named `extension:<name>`, and `docs/extensions.md` is the API's contract for whoever writes an extension.

## Interface

- `Entry{Name, Program, Args}` is one registered extension. `List(env)` returns them, `Find(env, name)` returns one, `Add(env, entry, builtins)` records one, and `Remove(env, name)` takes one out. `FilePath(env)` is the registry file. `CheckName(name, builtins)` refuses a name. [registry.go:Entry] [registry.go:List] [registry.go:Find] [registry.go:Add] [registry.go:Remove] [registry.go:FilePath] [registry.go:CheckName]
- `Caller{Run, Limits}` makes the calls. `Limits{Describe, Checks, Flavor}` holds each call's time limit, and `LimitsFrom(settings)` reads them from `extensions.describeSeconds`, `extensions.checksSeconds` and `extensions.flavorSeconds`. [call.go:Caller] [call.go:Limits] [call.go:LimitsFrom]
- `Describe(ctx, entry)` returns a `Description{Name, Version, API, Provides, Commands}`. `Flavor(ctx, entry)` returns the folder of the extension's flavor. `Checks(ctx, entry)` returns its `Check{ID, Summary, OK, Error, Fix}` list. `Pass(ctx, entry, command, args)` runs one of its commands with gadfly's input and output and returns the status. [call.go:Describe] [call.go:Flavor] [call.go:Checks] [call.go:Pass] [call.go:Description] [call.go:Check]
- `Sync(ctx, env, entry, now)` makes the `flavor` call and writes the `Record{Name, Folder, SyncedAt, Version, TriedAt, LastError}` to `extensions/<name>.json` in the state folder. `ReadRecord(env, name)` reads it. `Record.OlderThan(age, now)` says how old the last good answer is. `Due(settings, when)` reports whether `extensions.syncOn` names a time: `OnPrecheck`, `OnSweep` or `OnReview`. [sync.go:Sync] [sync.go:Record] [sync.go:ReadRecord] [sync.go:OlderThan] [sync.go:Due]
- **Errors.** `*Refusal{Msg, Fix}` is a step that a command will not do, and exits 1. `*Fault{Msg, Fix}` is a registry or an extension that cannot be used, and exits 3. `*Failed{Name, Call, Reason}` is a call that gave no answer. `ErrNoFlavor` is the answer of a sync for an extension that provides no flavor. [registry.go:Refusal] [registry.go:Fault] [call.go:Failed] [sync.go:ErrNoFlavor]

## Invariants

- **gadfly runs a program only when the registry names it, and reads the registry only from the user's configuration folder.** It is `extensions.json` beside the settings file. A repository under review cannot register anything. [registry.go:FilePath] [registry.go:List]
- **The registry MUST be a regular file of the user's own that nobody else can write.** A link, a file of another user and a file that its group or everybody can write are a fault, and no program in such a file is run. `Add` writes it with the mode `0600`, through a temporary file and a rename. A file that is not the JSON that `Add` writes, a name that is none, an entry with no program and a name that comes twice are faults too. [registry.go:List] [registry.go:write] [extension_test.go:TestARegistryThatCannotBeTrustedIsAFault]
- **A name is a lower-case letter and up to 31 lower-case letters, digits or hyphens after it,** and no name of a gadfly command. The name becomes a file's name and a command of gadfly. [registry.go:CheckName] [registry.go:namePattern]
- **`Add` replaces an entry of the same name,** so that a tool's setup can run the command again. `Remove` also deletes the record of the extension's last sync. [registry.go:Add] [registry.go:Remove]
- **A call starts the program with its recorded arguments and one more, the call's name, through `internal/proc`.** No command line is handed to a shell. [call.go:answer] [call.go:Pass]
- **`describe`, `flavor` and `checks` print one JSON object and exit 0.** A missing program, a call past its limit, a status other than 0, output that is not one JSON object, and more than one object are each a `*Failed`. The reason of a status other than 0 holds the first line that the program printed on stderr. [call.go:answer] [extension_test.go:TestDescribeReadsWhatAnExtensionIsAndEachWayThatItDoesNotAnswer]
- **`describe` comes before every other call.** An `api` other than 1 is a `*Fault`: gadfly cannot tell what such an extension expects of it. A `provides` with a word other than `flavor`, `checks` and `commands` is a failed call. [call.go:Describe] [call.go:Flavor] [call.go:Checks] [call.go:Pass]
- **The answer of `flavor` MUST be the absolute path of a folder that is there.** An extension that provides no flavor is not asked for one. [call.go:flavorCall] [sync.go:Sync]
- **`Pass` refuses a command that `describe` does not name,** before the program is started for it. The command has no time limit, and gets gadfly's own input and output. [call.go:Pass]
- **A sync that fails keeps the folder of the last good answer.** It records `triedAt` and `lastError` and returns the `*Failed` with the record, which is still the one to use. A sync that answers again clears both. A first sync that fails records an extension with no folder. A failure record that cannot be written is passed over, because Codex's sandbox refuses the write. [sync.go:Sync] [extension_test.go:TestSyncRecordsTheFolderAndKeepsItWhenALaterCallFails]
- **No call is made by this package on its own.** A review reads the record through `ReadRecord` and starts no program. The command line decides when to sync. [sync.go:ReadRecord]

## Side Effects

- **Files.** `Add` and `Remove` write `extensions.json` in the configuration folder. `Sync` writes `extensions/<name>.json` in the state folder, and `Remove` deletes it. [registry.go:write] [sync.go:writeRecord]
- **Programs.** Each call starts the registered program, with the user's rights. `Pass` gives it the terminal. [call.go:answer] [call.go:Pass]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/extension/`.
- The tests register a stand-in program that answers each call with what the test gives it, and that can fail, hang, or answer another API version. `internal/cli/extension_test.go` runs the commands. The design names a test program in Go under `testdata` for this, and the stand-ins of `internal/testutil/standin` took its place: they are what every other package's tests use.

# Orca wrapper

## Overview

This package holds every call that gadfly makes to Orca's command-line program. [orca.go](./orca.go) holds the calls, and [schema.go](./schema.go) holds a table of each Orca command and flag that the calls use, with a function that compares the table with Orca's own list. `gadfly doctor` runs that comparison, so that a person sees a change in Orca before a command meets it.

## Interface

- `Client{Run}` makes the calls through a `proc.Runner`. [orca.go:Client]
- `Status(ctx)` runs `orca status --json` and returns whether the application runs, whether the runtime is reachable, and the runtime's state. [orca.go:Status]
- `AgentContext(ctx)` runs `orca agent-context --json` and returns the schema: each command's full name and its flags. Orca answers it without a running application. [orca.go:AgentContext] [orca.go:Schema]
- `Call(ctx, limit, command, flags...)` runs any command of `Uses`, by its name there, such as `worktree ps`, with `--json` and a time limit. It returns an `Answer{Result, Error, Code, TimedOut}`: the `result` of Orca's answer, or the reason that there is none. `With(name, value)` is a flag that takes a value, and `On(name)` is one that takes none. `Args(command, flags...)` is the call's argument list without `--json`, for a caller's message. The batch commands make their calls through it. [call.go:Call] [call.go:Answer] [call.go:With] [call.go:On] [call.go:Args]
- `Uses` lists each Orca command that this package calls and the flags that it passes. It also holds `orchestration worker-start`, which gadfly never calls: the steps that `gadfly bot print sweep` prints tell a bot to. An entry with `Bot` is one that only `gadfly bot` and the bot's steps use. [schema.go:Uses] [schema.go:Use]
- **The bot's calls.** `Bots`, `Repos` and `Automations` list what Orca has, `Runs` lists the last runs of one automation, `AddRepo` adds a folder as a project, `CreateAutomation` creates an automation for a bot, turned off, and `EditAutomation` replaces an automation's prompt and precheck with the precheck's time limit, and passes nothing else. Each goes through `Call`. A call that gave no result is a `*CallError` with Orca's reason. `IsMissing` tells an Orca that is not there to ask from one that refused: the program is not on `PATH`, or Orca's code is `runtime_unavailable`. `IsUnknown` tells an Orca that does not have the command: Orca answers it with the code `invalid_argument` and a message that starts with `Unknown command`. `SkippedPrecheck` is the status of a run that the precheck stopped. [bot.go:Bots] [bot.go:Repos] [bot.go:Automations] [bot.go:Runs] [bot.go:AddRepo] [bot.go:CreateAutomation] [bot.go:EditAutomation] [bot.go:CallError] [bot.go:IsMissing] [bot.go:IsUnknown] [bot_test.go:TestACallThatGaveNoResultSaysWhy]
- `Compare(schema, bot)` returns each entry of `Uses` that the schema does not have: a command as `orca <command>`, and a flag as `orca <command> --<flag>`. With `bot` it looks at the entries that only the bot uses, and without it at all the others, so that a caller can tell an Orca that cannot run a batch from one that only lacks the bot's commands. [schema.go:Compare] [schema_test.go:TestCompareKeepsWhatOnlyTheBotUsesApart]

## Invariants

- A function that calls a new Orca command or passes a new flag MUST add it to `Uses`. `Call` holds its callers to that: it refuses a command or a flag that the table does not hold, before Orca is asked. So the table that `gadfly doctor` compares with Orca's schema cannot fall behind the code. [schema.go:Uses] [call.go:Call] [call_test.go:TestCallRefusesACommandOrAFlagThatTheTableDoesNotHold]
- **`Call` reads an answer as the batch scripts read it.** A call that runs past its limit sets `TimedOut`, and the caller words the message, because it names the limit. A status other than 0 with nothing on stdout is an error with what Orca printed on stderr. Output that is not JSON is an error that says so. An answer with `ok` false is an error with Orca's message and its code, or with the whole answer when it has no message. Any other answer is a result. [call.go:Call] [call_test.go:TestCallReadsEachWayThatACallHasNoResult]
- Every call passes `--json`, and the output is decoded whatever the exit status was, because Orca prints JSON for a refusal too. A call that prints no JSON is an error that names the call, the status and the first line of stderr. [orca.go:call]
- Orca's schema lists no output fields. A field that is missing from an answer is found when the answer is parsed, as an error that names the field. [orca.go:missing] [orca.go:Status]
- A runtime that is not reachable is an answer of `Status`, and not an error. [orca.go:Status]
- Orca's own refusal, an answer with `ok` false, is returned as a `*Refusal` with Orca's command, code and message. It is never read as an answer that lacks a field. A runtime that is not ready refuses `orca status` this way. [orca.go:Refusal] [orca.go:call]

## Side Effects

- Starts `orca`. `Status` and `AgentContext` only read. `Call` runs what its caller names: of the commands in `Uses`, `worktree create`, `worktree set`, `worktree rm`, `terminal create`, `terminal send` and `terminal close` change Orca's state, and so do `repo add`, `automations create` and `automations edit`, which only `gadfly bot` calls. [orca.go:call] [call.go:Call]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/orca/`.
- The tests use a stand-in `orca`. `gadfly doctor --for bot` runs both calls against the real one.

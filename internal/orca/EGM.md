# Orca wrapper

## Overview

This package holds every call that gadfly makes to Orca's command-line program. [orca.go](./orca.go) holds the calls, and [schema.go](./schema.go) holds a table of each Orca command and flag that the calls use, with a function that compares the table with Orca's own list. `gadfly doctor` runs that comparison, so that a person sees a change in Orca before a command meets it.

## Interface

- `Client{Run}` makes the calls through a `proc.Runner`. [orca.go:Client]
- `Status(ctx)` runs `orca status --json` and returns whether the application runs, whether the runtime is reachable, and the runtime's state. [orca.go:Status]
- `AgentContext(ctx)` runs `orca agent-context --json` and returns the schema: each command's full name and its flags. Orca answers it without a running application. [orca.go:AgentContext] [orca.go:Schema]
- `Uses` lists each Orca command that this package calls and the flags that it passes. [schema.go:Uses]
- `Compare(schema)` returns each entry of `Uses` that the schema no longer has: a command as `orca <command>`, and a flag as `orca <command> --<flag>`. [schema.go:Compare]

## Invariants

- A function that calls a new Orca command or passes a new flag MUST add it to `Uses`. [schema.go:Uses]
- Every call passes `--json`, and the output is decoded whatever the exit status was, because Orca prints JSON for a refusal too. A call that prints no JSON is an error that names the call, the status and the first line of stderr. [orca.go:call]
- Orca's schema lists no output fields. A field that is missing from an answer is found when the answer is parsed, as an error that names the field. [orca.go:missing] [orca.go:Status]
- A runtime that is not reachable is an answer of `Status`, and not an error. [orca.go:Status]
- Orca's own refusal, an answer with `ok` false, is returned as a `*Refusal` with Orca's command, code and message. It is never read as an answer that lacks a field. A runtime that is not ready refuses `orca status` this way. [orca.go:Refusal] [orca.go:call]

## Side Effects

- Starts `orca`. The two calls of this stage only read. [orca.go:call]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/orca/`.
- The tests use a stand-in `orca`. `gadfly doctor --for bot` runs both calls against the real one.

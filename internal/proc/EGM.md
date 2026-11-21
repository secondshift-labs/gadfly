# Process runner

## Overview

This package starts child processes. It is the one package in gadfly that does, and it starts a program from a list of arguments. It never hands a command line to a shell: a pull request's title, its branch name and its file names come from another person, and a shell would read them as part of a command. The code is in [proc.go](./proc.go).

## Interface

- `Cmd` names one child: `Name`, `Args`, `Dir`, `Env` and `Limit`. [proc.go:Cmd]
- `Runner` is the interface that the other packages take. `OS` is the implementation that starts real processes. A test can supply another. [proc.go:Runner] [proc.go:OS]
- `LookPath(name)` returns the program's path, or an error that wraps `ErrNotFound`. [proc.go:LookPath]
- `Capture(ctx, cmd)` runs the child to its end with no input and returns its stdout, its stderr and its exit status. A status other than 0 is an answer and not an error. The error wraps `ErrNotFound` for a missing program and `ErrTimeout` for a child that was stopped at its limit. `Limit` of zero means `DefaultLimit`, 30 seconds. [proc.go:Capture] [proc.go:DefaultLimit]
- `Pass(ctx, cmd)` runs the child with this process's stdin, stdout and stderr and returns its status. [proc.go:Pass]
- `Detach(cmd, logPath)` starts the child in its own session, with stdout and stderr added to the log file, and returns at once. [proc.go:Detach]
- **Environment.** `Capture` and `Pass` add `Env` to this process's environment. `Detach` uses `Env` as the whole environment when it is not nil, and this process's environment when it is. [proc.go:Capture] [proc.go:Detach]

## Invariants

- No function takes a command line as one string. [proc.go:Cmd]
- A captured child leads its own process group, and the stop at the limit kills the whole group, so that a process that the child started ends with it. [proc.go:Capture]
- A child of `Pass` stays in this process's group. A child that reads the terminal from a background group would be stopped by the terminal. [proc.go:Pass]
- A child that a signal ended is an error, and not a status. [proc.go:exitStatus]
- The package uses `syscall` calls that exist on macOS and Linux only. The binary is built for those two.

## Side Effects

- Starts processes, and kills a captured child's process group at its limit. [proc.go:Capture]
- `Detach` creates the log file when it is missing, with mode `0600`, and leaves a process running after the call returns. [proc.go:Detach]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/proc/`.
- The tests start `sh`. They cover a child stopped past its limit, hostile arguments that reach a child whole, and a detached child that outlives the call.

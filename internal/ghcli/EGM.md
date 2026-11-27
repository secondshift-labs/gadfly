# gh wrapper

## Overview

This package holds gadfly's calls to GitHub. Each goes through the `gh` command, and gadfly uses no GitHub library. The code is in [ghcli.go](./ghcli.go). Each later stage of the binary adds the calls that it needs here.

## Interface

- `Client{Run}` makes the calls through a `proc.Runner`. [ghcli.go:Client]
- `AuthStatus(ctx)` runs `gh auth status --json hosts` and returns the active login on the host that `gh` uses, with that host and the login's scopes. `LoggedIn` is false when no account on that host is active with the state `success`, and `Host` is set also then. [ghcli.go:AuthStatus] [ghcli.go:Auth]
- `Auth.HasScope(scope)` reports whether the token carries a scope. For `read:org` it also accepts `write:org` and `admin:org`. [ghcli.go:HasScope]
- `Viewer(ctx)` runs `gh api graphql` with the query `{viewer{login}}` and returns the login. [ghcli.go:Viewer]
- `ReleaseDownload(ctx, repo, tag, patterns, dir)` runs `gh release download` with `--repo`, `--dir`, `--clobber` and one `--pattern` for each pattern. An empty tag means the latest release. [ghcli.go:ReleaseDownload]

## Invariants

- "Not logged in" is an answer of `AuthStatus`, and not an error. [ghcli.go:AuthStatus]
- **The login is the one on the host that `gh` takes for a call that names none.** That is `gh`'s own rule: the variable `GH_HOST` when it is set, the only host when `gh` knows exactly one, and `github.com` otherwise. A login on another host is not the answer, and the order in which `gh` lists its hosts never decides. The variable is read from this process, which is where `gh` gets it. [ghcli.go:defaultHost] [ghcli_test.go:TestAuthStatusReadsTheHostThatGhUses]
- Every function returns an error when `gh` cannot be started, when it exits with a status that the caller did not ask about, and when its output is not the JSON that the function reads. The error names the call, the status and the first line that `gh` printed. [ghcli.go:failed]
- A missing `gh` gives an error that wraps `proc.ErrNotFound`. [ghcli.go:AuthStatus]
- A token that reports no scopes gives an empty `Scopes` list. The caller decides what that means. [ghcli.go:AuthStatus]

## Side Effects

- Starts `gh`, which reads its own login and calls GitHub. `ReleaseDownload` writes the release's files into the folder that it is given. Nothing here writes to GitHub. [ghcli.go:ReleaseDownload]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/ghcli/`.
- The tests use a stand-in `gh`. No test calls GitHub.

# loupe wrapper

## Overview

This package holds gadfly's calls to the `loupe` command, loupe's minimum version, and the rule that tells whether another tool installed loupe. The code is in [loupe.go](./loupe.go).

## Interface

- `MinVersion` is `0.26.0`. Every place in gadfly that states a minimum for loupe states this one: the checks of `gadfly doctor`, `docs/install.md`, the PR skill, the batch skill and the batch commands. [loupe.go:MinVersion]
- `Client{Run, EvalSymlinks}` makes the calls through a `proc.Runner`. `EvalSymlinks` is for tests, and nil means the standard one. [loupe.go:Client]
- `Version(ctx)` runs `loupe --version --json` and returns the `loupeVersion` of the answer: three numbers, or `dev` for a loupe built from source. [loupe.go:Version] [loupe.go:Dev]
- `AtLeast(version, min)` reports whether a version is the minimum or later. `dev` always is. A version that does not start with three numbers is an error. A leading `v` and anything after the third number are ignored. [loupe.go:AtLeast]
- `Managed()` reports whether another tool installed the loupe on `PATH`. It returns the path that the program resolves to through its links, and the command of that tool that updates loupe. [loupe.go:Managed]
- `Probe(ctx)` is loupe's version as the batch commands read it. No loupe on `PATH` is an answer: an empty version and no error. A loupe that crashes, names no version, names one that is not three numbers, or is older than `MinVersion` is an error whose text is the batch scripts' message. `NeedsLoupe(reviewCommand)` is the message for a review command that writes loupe runs on a machine with no loupe. [runs.go:Probe] [runs.go:NeedsLoupe]
- `List(ctx, into)` reads `loupe list --json`, and `Show(ctx, ref, into)` reads `loupe show --run <ref> --json`, each into the caller's value. Every failure is an error with the batch scripts' text: a call that printed nothing, output that is not JSON, an answer with no `"loupe": 1`, and loupe's own refusal with its fix. [runs.go:List] [runs.go:Show] [runs.go:decode]
- `Repo` is `github.com/secondshift-labs/loupe`, where loupe's releases are. It names the host, so that `gh` does not take the repository from another host that the user is logged in to or that `GH_HOST` names. [loupe.go:Repo]

## Invariants

- `Version` reads the output whatever the exit status was, as the batch script does. A loupe that runs and names no version is an error: a stale entry on `PATH` ahead of the real one crashes or prints nothing. A missing loupe gives an error that wraps `proc.ErrNotFound`. [loupe.go:Version]
- The rule of `Managed` is loupe's own, from its self-update at `v0.26.0`. A loupe is managed when its resolved path holds `/mise/installs/`, or the folder name `-secondshift-labs-loupe/`, or the older `-eriksaulnier-loupe/`. The folder names are checked because `MISE_DATA_DIR` moves mise's root. A change to loupe's rule needs the same change here. [loupe.go:Managed]
- `Managed` adds one case to loupe's rule. loupe reads the path of the running program, and `Managed` reads the entry on `PATH`. For a tool that mise runs through a shim, that entry is a link to mise itself, so a resolved file named `mise` counts as managed. [loupe.go:Managed]

## Side Effects

- Starts `loupe` for its version and for its runs, and reads the links of the path that `loupe` resolves to. Nothing here writes. [loupe.go:Version] [loupe.go:Managed] [runs.go:decode]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/loupe/`.
- The tests use a stand-in `loupe`.

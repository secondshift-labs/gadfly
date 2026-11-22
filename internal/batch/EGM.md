# The batch review

## Overview

This package is the Go version of the batch skill's script, `skills/gadfly-review-batch/scripts/review-batch`, and of the twelve modules under that script's `lib/` folder. So far it holds the twelve modules. Each is one file with the module's name, and each function has the JavaScript function's name in Go's letter case.

A module takes facts that a caller gathered (pull requests from GitHub, Orca's worktrees and terminals, loupe's runs, the text of `git worktree list --porcelain`, the output of `lsof`, a terminal's screen) and returns a value, a decision, a list of arguments or a text. The modules start no program, write no file and read no clock. A time, the settings and a lookup of the environment arrive as arguments.

`skills/gadfly-review-batch/scripts/lib/EGM.md` says what each function answers. This file says where the Go version differs, and what holds the two together.

## Interface

Nothing is exported yet. The functions are called from inside the package.

- [cleanup.go](./cleanup.go): which leftover subagent worktrees may go. [cleanup.go:parsePorcelain] [cleanup.go:subagentTrees] [cleanup.go:keepReason] [cleanup.go:cwdHolder]
- [closer.go](./closer.go): when the pane that dispatched a sweep may be closed. [closer.go:closeStep] [closer.go:closeArgs]
- [commands.go](./commands.go): the review command, and the commands that write loupe runs. [commands.go:defaultReviewCmd] [commands.go:loupeReviewCmds]
- [env.go](./env.go): the folders of local clones, and the table of labels. [env.go:cloneRoots] [env.go:abbrevOverrides]
- [overlap.go](./overlap.go): the relations between pull requests, read from GitHub's facts alone. [overlap.go:buildOverlaps] [overlap.go:buildNeighbors] [overlap.go:assignWaves] [overlap.go:lineage] [overlap.go:descendants]
- [placement.go](./placement.go): names, the worktree that a pull request already has, and whether a review already covers a pull request at its head. [placement.go:tabLabelFor] [placement.go:worktreeNameFor] [placement.go:findReviewWorktree] [placement.go:runCollision] [placement.go:publishedCollision] [placement.go:answerRound] [placement.go:batchId] [placement.go:planPathMismatch] [placement.go:launchedFor]
- [refs.go](./refs.go): a pull request's reference, and the lookup of a clone. [refs.go:parseRef] [refs.go:originSlug] [refs.go:ownerFromClones] [refs.go:clonesOf] [refs.go:clonesNamed]
- [retire.go](./retire.go): what a sweep may close or remove once a review is finished. [retire.go:tabKeepReason] [retire.go:retireKeepReason] [retire.go:branchKeepReason]
- [settle.go](./settle.go): what one poll of a launched pane means. [settle.go:paneOutcome] [settle.go:orcaPane] [settle.go:promptAsk] [settle.go:loupeEvidence] [settle.go:pickupOutcome]
- [stall.go](./stall.go): whether an idle agent stopped on something that a second run mends. [stall.go:classifyStall] [stall.go:resetInstant] [stall.go:nudgeKey]
- [sweep.go](./sweep.go): the sweep's sorting of the queue, and the text of its report. [sweep.go:classifySweep] [sweep.go:renderSweep] [sweep.go:leftQueue] [sweep.go:renderNudges] [sweep.go:renderCleanup] [sweep.go:renderTabCloses] [sweep.go:renderRetired]
- [trust.go](./trust.go): whether a pull request's code may run with nobody watching. [trust.go:prTrust] [trust.go:trustArgs]
- [types.go](./types.go): the shapes that two or more modules read, each with the JSON key that the script reads. [types.go:orcaWorktree] [types.go:orcaAgent] [types.go:loupeRun] [types.go:planEntry]

## Invariants

- **Each case of a module's `.test.js` file is a test here,** with the same input and the same expected values, under the JavaScript title in this repository's form. The one case left out is `queueCommand`, because the Go sweep reads the queue through a package and starts no program for it. [sweep_test.go] [settle_test.go] [overlap_test.go]
- **The two constants of `commands.go` are the settings' built-in values.** A test requires that they are equal, so the two cannot drift. [commands_test.go]
- **The folders of clones come from the setting `cloneRoots`,** and then from the working folder, as in the script: the parent of the repository's root and the root itself, or the working folder where there is no repository. [env.go:cloneRoots]
- **The table of labels is read from `batch/abbrev.json`** under the folder that `GADFLY_OVERLAY` names, until flavors take its place. [env.go:abbrevOverrides]
- **A number of milliseconds is a float64,** because the script's numbers are, and a time that cannot be read is NaN there. [settle.go:dateParse]
- **A list keeps the order that a JavaScript object or `Set` gave it.** The open pull requests of each repository are a list and not a map, because the order of a plan's neighbors follows it. [overlap.go:repoPulls]

## Where the Go version differs from the script

- A number in a reference that is too large for an int is refused. The script made an inexact number of it. [refs.go:parseRef] [retire.go:prOfReviewName]
- A zone that Go's `time.LoadLocation` does not know, such as `PST` or `+05:30`, gives an error, and the screen is then held with no time. Node knew a few more names. [stall.go:resetInstant]
- A time of capture is read in RFC 3339 form or as a bare date. Any other form is NaN. [settle.go:dateParse]
- An error that carries the runtime's own words carries Go's words.
- `toLowerCase`, `toUpperCase` and `localeCompare` are Go's for a text that is not ASCII. Repository names, logins and ticket keys are ASCII.

## Side Effects

None. The one file that is read is the table of labels, by [env.go:abbrevOverrides], which a caller passes a lookup of the environment to.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/batch/`.
- `node --test 'skills/gadfly-review-batch/scripts/lib/*.test.js'` runs the JavaScript cases that the Go cases were made from, while the script exists.

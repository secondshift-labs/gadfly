# The harnesses' plugin commands

## Overview

This package holds what gadfly knows about how each harness keeps the gadfly plugin: how to read the version that is installed, and how to install the plugin at a release's tag. The harnesses are Claude Code, Codex and Pi, and each has commands of its own for this. The code is in [harness.go](./harness.go). `internal/doctor` reads the version for its `plugin-version` row, and `internal/update` installs.

## Interface

- `All` lists the harnesses in the order that the guide names them: `claude`, `codex` and `pi`. A harness's name is also its program's. `Named(name)` returns one. [harness.go:All] [harness.go:Named] [harness.go:Harness]
- `PluginID` is `gadfly@gadfly`, the name that Claude Code and Codex list the plugin by. `Marketplace` is `gadfly`. `Repo` is `secondshift-labs/gadfly`, in the form that the harnesses' commands take. [harness.go:PluginID]
- `(Harness).PluginVersion(ctx, run)` returns the version of the plugin that the user installed, or no text when the harness does not have it. It runs `claude plugin list --json`, `codex plugin list --json` or `pi list`. [harness.go:PluginVersion]
- `(Harness).Install(ctx, run, want)` puts the plugin at the version `want` into the harness and returns an `Outcome`. [harness.go:Install]
- `Outcome{Installed, Already, LeftAlone}` says what an install did: it installed, the plugin was at that version before, or nothing was changed, with the reason. [harness.go:Outcome]

## Invariants

- **Only the user's own plugins count.** An entry of Claude Code whose scope is a project, and a package under Pi's "Project packages:" heading, depend on a folder and are left out. [harness.go:claudeVersion] [harness.go:piUser]
- A Pi package that was installed from a folder or from a branch names no release, so its version is no text. [harness.go:piVersion]
- **`Install` does nothing when the plugin is at the wanted version.** It runs the list commands and no other. [harness.go:installFrom] [harness.go:installPi] [harness_test.go:TestInstallDoesNothingAtTheSameVersion]
- **Claude Code.** `claude plugin marketplace remove gadfly` when the marketplace is there, then `claude plugin marketplace add secondshift-labs/gadfly#v<version>`, then `claude plugin install gadfly@gadfly`. [harness.go:installClaude] [harness_test.go:TestInstallIntoClaudeCode]
- **Codex.** `codex plugin marketplace remove gadfly` when the marketplace is there, then `codex plugin marketplace add secondshift-labs/gadfly --ref v<version>`, then `codex plugin add gadfly@gadfly`. [harness.go:installCodex] [harness_test.go:TestInstallIntoCodex]
- **Pi.** `pi install npm:pi-subagents` when that package is absent, then `pi remove <the old source>` when gadfly is installed from git, then `pi install git:github.com/secondshift-labs/gadfly@v<version>`. [harness.go:installPi] [harness_test.go:TestInstallIntoPi]
- **A plugin that somebody set up by hand is left alone.** A marketplace named `gadfly` that points at a local folder or at another repository, a plugin that comes from the older marketplace `gadfly-bench`, and a Pi package that comes from a folder each give an `Outcome` with `LeftAlone`, and no command that changes anything runs. [harness.go:installClaude] [harness.go:installCodex] [harness.go:installFrom] [harness_test.go:TestInstallLeavesALocalFolderAndTheOlderMarketplaceAlone]
- **An error names the command that failed,** with its status and the first line that it printed on stderr. [harness.go:call] [harness_test.go:TestAnInstallThatFailsNamesItsCommand]
- A command that lists has the default time limit of `proc`. A command that installs has five minutes, because it clones a repository. [harness.go:installLimit]
- An install is not undone when a later command of it fails. The marketplace can then be gone, and the next `Install` adds it again. [harness.go:installFrom]

## Side Effects

- Starts `claude`, `codex` or `pi` through the `proc.Runner` that it is given. `PluginVersion` only reads. [harness.go:call]
- `Install` changes the harness's own settings: its marketplaces and its installed plugins or packages. The harness clones gadfly's repository from GitHub to do so. A session that is running keeps the plugin that it loaded. [harness.go:Install]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/harness/`.
- The tests use stand-ins for `claude`, `codex` and `pi`, and compare the commands that each one received with the forms in `docs/install.md`. No test runs a real harness.

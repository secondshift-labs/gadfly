# The harnesses' plugin commands

## Overview

This package holds what gadfly knows about how each harness keeps the gadfly plugin: how to read the version that is installed, and how to install the plugin at a release's tag. The harnesses are Claude Code, Codex and Pi, and each has commands of its own for this. The code is in [harness.go](./harness.go). `internal/doctor` reads the version for its `plugin-version` row, and `internal/update` installs.

## Interface

- `All` lists the harnesses in the order that the guide names them: `claude`, `codex` and `pi`. A harness's name is also its program's. `Named(name)` returns one. [harness.go:All] [harness.go:Named] [harness.go:Harness]
- `PluginID` is `gadfly@gadfly`, the name that Claude Code and Codex list the plugin by. `Marketplace` is `gadfly`. `Repo` is `secondshift-labs/gadfly`, in the form that the harnesses' commands take. [harness.go:PluginID]
- `(Harness).PluginVersion(ctx, run)` returns the version of the plugin that the user installed, or no text when the harness does not have it. It runs `claude plugin list --json`, `codex plugin list --json` or `pi list`. [harness.go:PluginVersion]
- `(Harness).Install(ctx, run, want)` puts the plugin at the version `want` into the harness and returns an `Outcome`. [harness.go:Install]
- `Outcome{Installed, Already, LeftAlone}` says what an install did: it installed, the plugin was at that version before, or nothing was changed, with the reason. [harness.go:Outcome]
- `*Failure` is the error of a harness's command that ended with a status other than 0. Its text is one line, and `More()` returns the lines that the command printed after its first. [harness.go:Failure]

## Invariants

- **Only the user's own plugins count.** An entry of Claude Code whose scope is a project, and a package under Pi's "Project packages:" heading, depend on a folder and are left out. [harness.go:claudeVersion] [harness.go:piUser]
- A Pi package that was installed from a folder or from a branch names no release, so its version is no text. [harness.go:piVersion]
- **`pi list` is read by its lines.** Each source is on a line of its own, and the folder that holds the package is on the line below it, further in. Only the lines at the least indent are sources. gadfly's source is matched whole, in each form that `pi install` takes for a repository of GitHub's: `git:github.com/...`, `git:git@github.com:...`, `ssh://...` and `https://...`. A package whose name only starts with `gadfly` is another package. [harness.go:piSources] [harness.go:piPackage] [harness.go:piGadfly]
- **`Install` does nothing when the plugin is at the wanted version.** It runs the list commands and no other. [harness.go:installFrom] [harness.go:installPi] [harness_test.go:TestInstallDoesNothingAtTheSameVersion]
- **Claude Code.** `claude plugin marketplace remove gadfly --scope user` when the marketplace is there, then `claude plugin marketplace add secondshift-labs/gadfly#v<version> --scope user`, then `claude plugin install gadfly@gadfly`. [harness.go:installClaude] [harness_test.go:TestInstallIntoClaudeCode]
- **In Claude Code only the user's settings are changed.** With no scope, Claude Code's remove takes a marketplace out of the user's settings, a project's and a checkout's, and a project's settings are a file of that project's repository. Where only a project declares the marketplace, the remove at the user's scope fails, and the install goes on with the add. That failure is reported only when the add fails after it. A trial with Claude Code 2.1.332 showed each of these. `--scope` on the remove needs Claude Code 2.1.152 or later. [harness.go:installClaude] [harness.go:installFrom] [harness_test.go:TestInstallIntoClaudeCodeWhereOnlyAProjectDeclaresTheMarketplace]
- **Codex.** `codex plugin marketplace remove gadfly` when the marketplace is there, then `codex plugin marketplace add secondshift-labs/gadfly --ref v<version>`, then `codex plugin add gadfly@gadfly`. [harness.go:installCodex] [harness_test.go:TestInstallIntoCodex]
- **Pi.** `pi install npm:pi-subagents` when that package is absent, then `pi remove <the old source>` when gadfly is installed from its repository, with the source as `pi list` printed it, then `pi install git:github.com/secondshift-labs/gadfly@v<version>`. [harness.go:installPi] [harness_test.go:TestInstallIntoPi]
- **A plugin that somebody set up by hand is left alone.** A marketplace named `gadfly` that points at a local folder or at another repository, the older plugin `gadfly@gadfly-bench`, and a Pi package named gadfly that comes from a folder or from another owner's repository each give an `Outcome` with `LeftAlone`, and no command that changes anything runs. [harness.go:installClaude] [harness.go:installCodex] [harness.go:installFrom] [harness.go:installPi] [harness_test.go:TestInstallLeavesALocalFolderAndTheOlderMarketplaceAlone]
- **The older plugin is told by the plugin, and not by its marketplace.** The marketplace `gadfly-bench` with no plugin from it is a leftover, and the install goes on. [harness.go:installFrom] [harness_test.go:TestALeftoverOlderMarketplaceDoesNotStopAnInstall]
- **A marketplace is gadfly's by its repository.** The short form `secondshift-labs/gadfly` and a URL of GitHub's over HTTPS or SSH count, and a repository whose name only starts with gadfly's does not. Claude Code's field for a marketplace that was added by a URL is read as `url`, which was not measured: when the field has another name, such a marketplace is left alone. [harness.go:repoURL] [harness.go:installClaude]
- **An error names the command that failed,** with its status and the first line that it printed on stderr. [harness.go:call] [harness_test.go:TestAnInstallThatFailsNamesItsCommand]
- **A failure keeps the lines after the first, for a log.** A program of Node that dies prints the place in its code first, then that line of code, and only then the error. So a `*Failure` holds the first sixteen lines that the command printed on stderr, with no empty line and none that only points at a column, each cut at 200 characters. Sixteen takes a dying Node's whole word: the place, the line of code, an error of up to three lines, ten places of its stack, and the version of Node. The one line of its text is the first of them. [harness.go:said] [harness_test.go:TestAFailureKeepsTheLinesAfterTheFirst]
- **A harness's command gets a file for its stderr, and not a pipe.** A program of Node that dies writes without waiting, and a pipe takes 64 KB at once. pi 1.6.0 on a Node that it cannot run on printed 125 KB, with the error in its last 1.4 KB. Through a pipe the first 64 KB came, and none of the error. `proc` reads the file when the command has ended, and gives the command a pipe where no file can be made. [harness.go:call] [harness_test.go:TestAHarnesssCommandGetsAFileForItsStderr]
- **A list of the plugins may take five minutes, as a command that installs may.** An install clones a repository. Codex can fetch its catalog of remote plugins before it lists. Measured once, with Codex 0.171.0: one list took 68 seconds and left Codex a copy of 125 MB, and the lists after it took 1 second. The list before that one was stopped at 30 seconds and left no copy, so under a limit that is shorter than the fetch, running the command again does not help. The list of the marketplaces has the default time limit of `proc`. [harness.go:listLimit] [harness.go:installLimit] [harness_test.go:TestAListOfPluginsHasMoreTimeThanTheDefault]
- An install is not undone when a later command of it fails. The marketplace can then be gone, and the next `Install` adds it again. [harness.go:installFrom]

## Side Effects

- Starts `claude`, `codex` or `pi` through the `proc.Runner` that it is given. Each command's stderr is a file in the folder for temporary files, which has no name from the moment it is made. `PluginVersion` changes nothing of a harness's plugins. Codex's list can fetch its catalog and keep a copy in Codex's home. [harness.go:call]
- `Install` changes the harness's own settings: its marketplaces and its installed plugins or packages. The harness clones gadfly's repository from GitHub to do so. A session that is running keeps the plugin that it loaded. [harness.go:Install]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/harness/`.
- The tests use stand-ins for `claude`, `codex` and `pi`, and compare the commands that each one received with the forms in `docs/install.md`. No test runs a real harness.

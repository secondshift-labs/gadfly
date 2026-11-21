# gadfly update

## Overview

This package installs a release of gadfly over the one that runs: the binary first, with three checks and a way back, and then the plugin in each harness. It also holds the look for a newer release that a command's notice comes from.

[install.go](./install.go) holds the check for a release and the install. [release.go](./release.go) names a release and its archive and takes the binary out of the archive. [verify.go](./verify.go) holds the signer check and the attestation check. [plugins.go](./plugins.go) installs the plugin into the harnesses. [notice.go](./notice.go) is the notice. [state.go](./state.go) reads and writes `update.json`. `internal/cli/update.go` is the command.

## Interface

- `Env` is what an update reads from the process: the runner, the settings' environment, this binary's version, the platform, the path of the running binary, the time, the writer for its lines, and the options of the lock. A test supplies its own. [install.go:Env]
- `Check(ctx, env)` returns a `Due`: the tag that this machine should be at, whether the setting `update.version` names it, and whether to install it. [install.go:Check] [install.go:Due]
- `Install(ctx, env)` installs that release when `Check` says so, and returns a `Result` with the versions before and after. [install.go:Install] [install.go:Result]
- `Plugins(ctx, env)` installs the plugin at this binary's version into the harnesses, and returns how many failed. [plugins.go:Plugins]
- `Notice(ctx, env)` returns the line that says that a newer release exists, or no text. [notice.go:Notice]
- `ReadState(env)` and `WriteState(env, state)` read and write `update.json` in the state folder. `State` holds whether this machine has installed a release whose attestation passed, the tags to skip, and when the notice last looked. [state.go:ReadState] [state.go:WriteState] [state.go:State]
- `Repo` is `github.com/secondshift-labs/gadfly`. It names the host, so that `gh` does not take the repository from another host that the user is logged in to. [state.go:Repo]
- **Errors.** `*Refusal` is an update that gadfly will not make, with the command to run instead. `*Exit` is the status of a step that has already printed what went wrong. Any other error is a fault. [install.go:Refusal] [install.go:Exit]

## Invariants

- **A release is three numbers.** A build from a clone carries what `git describe` prints, which is never that. `Check` finds nothing to install for such a build, `Notice` is silent, and `Install` and `Plugins` refuse with the install command. [release.go:isRelease] [install.go:Install] [plugins.go:Plugins]
- **The pin.** With `update.version` set, the release to be at is the one with that tag, and it is installed when its version differs from the running one in either direction. With no pin, the latest release is installed only when it is later. A pin that names no release is an error. [install.go:Check] [release.go:wanted] [update_test.go:TestUpdateAndTheCheckObeyThePin]
- **A release whose binary failed here is skipped.** `update.json` lists its tag, and neither `Check` nor `Notice` offers it again. A later release is tried. [install.go:Check] [state.go:State]
- **`Install` refuses where it cannot replace the binary.** A binary whose resolved path lies under mise's installs folder or under Homebrew's prefix is refused with that tool's own upgrade command. A folder that cannot be written is refused with the install command and `GADFLY_INSTALL_DIR`. [install.go:target] [update_test.go:TestTheRefusalsNameTheCommandToRun]
- **The steps of an install, in order.** Take the sweep's lock, waiting up to `update.lockWaitSeconds`. Download the archive and `checksums.txt` into a folder beside the binary. Make the three checks. Run the new binary with `--version`, which MUST print `gadfly <version>`, and with `update --check`, which MUST exit 0 or 1. Copy the present binary to `gadfly.previous` in the same folder. Rename the new one into place. Run it there with `--version`. Release the lock, and start the installed binary with `update --finish`. [install.go:Install]
- **The lock.** It is the sweep's lock, in the batch's state folder. A live holder past the wait is a refusal that names the holder. [install.go:Install] [update_test.go:TestUpdateWaitsForTheSweepsLockAndThenStops]
- **The first check: the checksum.** The archive's SHA-256 MUST equal its line in `checksums.txt`. [install.go:Install] [update_test.go:TestAnArchiveThatFailsItsChecksumIsRefused]
- **The second check: the signer.** On macOS, the team identifier that `codesign` prints for the new binary MUST equal the running binary's. A running binary that names no team asks nothing of the new one. Other systems skip the check. [verify.go:sameSigner] [verify.go:teamID]
- **The third check: the attestation.** gadfly asks GitHub whether the archive's digest has an attestation. When it has, `gh attestation verify` MUST pass, and the pass is recorded in `update.json`. When it has none, the release is refused if this machine has recorded a pass, or if `update.attestation` is `required`. A release that the pin names is never refused for having none. A question that could not be asked counts as none, with a line that says so. [verify.go:attestation] [update_test.go:TestAMachineThatHasSeenAnAttestationRefusesAReleaseWithout]
- **Nothing is replaced before the new binary has run.** A new binary that fails `--version` or `update --check` is not installed, and the running binary and `gadfly.previous` stay as they were. [install.go:Install] [update_test.go:TestANewBinaryThatFailsIsNotInstalled]
- **The way back.** An installed binary that fails `--version` in its place is replaced by `gadfly.previous`, and its tag is recorded as one to skip. [install.go:Install] [update_test.go:TestAnInstalledBinaryThatFailsIsTakenOutAndSkipped]
- **The archive gives one file.** `extract` takes the regular file named exactly `gadfly` and nothing else, so no entry of an archive can name a path of its own. [release.go:extract] [update_test.go:TestExtractTakesOnlyTheBinary]
- **The new binary does the steps that follow.** After the swap the old process starts the installed binary with the hidden flag `--finish`, so those steps use the new release's text and tag. A status other than 0 from it comes back as an `*Exit`. [install.go:Install]
- **`Plugins` acts on each harness that `update.harnesses` names,** or on each one on `PATH` when the setting has no value. It prints one line for each. One harness that fails does not stop the others: its line names the command that failed, and the count goes up. A harness that the setting names and that is not on `PATH` counts as failed. After an install it prints that running sessions must be restarted. [plugins.go:Plugins] [update_test.go:TestPlugins]
- **The notice looks at most once in `update.noticeHours`.** It records the look whether or not it worked, so that a machine with no network does not wait at every command. It gives up after `update.noticeSeconds`. It is silent on every failure, when `update.notice` is false, and on a machine that a pin holds at one release. [notice.go:Notice] [update_test.go:TestTheNoticeAppearsAtMostOnceInTheSetHours] [update_test.go:TestTheNoticeIsSilent]
- **`update.json` is written whole.** The new text goes to a temporary file in the same folder, which is then renamed onto the file. A file that does not exist reads as a new state. [state.go:WriteState] [state.go:ReadState]

## Side Effects

- **GitHub.** `gh release view`, `gh release download`, `gh api` for the attestations of a digest, and `gh attestation verify`. All of them read. [install.go:Check] [install.go:Install] [verify.go:attestation]
- **Files.** `Install` creates and removes a folder named `.gadfly-update-<random>` beside the binary, writes `gadfly.previous` there, and replaces the binary. It creates and removes the sweep's lock. `Install` and `Notice` write `update.json` in the state folder. [install.go:Install] [state.go:WriteState]
- **Processes.** `codesign` on macOS, the new binary before and after the swap, and through `Plugins` the commands of each harness, which change that harness's plugins. [verify.go:teamID] [install.go:reports] [plugins.go:Plugins]
- `Check` writes nothing.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/update/`.
- The tests build a release in a temporary folder and serve it through a stand-in `gh`. The binaries that they install are `sh` programs. No test calls GitHub, and none replaces the binary of the person who runs it.
- `gadfly update` on a real machine replaces the binary and changes each harness's plugins, so run it only when that is intended. `gadfly update --check` only reads.

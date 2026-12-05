# gadfly's Go packages

## Overview

This folder holds the Go packages of the `gadfly` binary. The module is `github.com/secondshift-labs/gadfly`. Outside the standard library it needs cobra, `golang.org/x/term`, `golang.org/x/sys`, and bubbletea with bubbles, lipgloss, colorprofile and `x/ansi`. Nothing outside this module can import these packages, because they are under `internal`.

A Go file that holds logic has a test file beside it. The tests run the real commands against stand-in programs, and against the real `git` where a test needs git.

## Subdirectories & Boundaries

- cli: [cli/EGM.md](./cli/EGM.md) - The commands, one file for each, the wiring of a command to the process, and the one place that turns an error into an exit status.
- doctor: [doctor/EGM.md](./doctor/EGM.md) - The checks table of `gadfly doctor`, the runner that prints one line for each check, and the step that installs loupe.
- batch: [batch/EGM.md](./batch/EGM.md) - `gadfly batch` and `gadfly sweep`: reviews of pull requests as background agents in Orca, as the Go version of the batch skill's two scripts and their twelve decision modules, with the recorded output of the scripts to compare with.
- queue: [queue/EGM.md](./queue/EGM.md) - The pull-request queue: the searches, the classifier and the report, as the Go version of the queue skill's script, with the script's recorded output to compare with.
- skills: [skills/EGM.md](./skills/EGM.md) - The skills' guides, which the binary carries and `gadfly skills get` prints, and the rules that tie each skill's stub to its guide.
- jscompat: [jscompat/EGM.md](./jscompat/EGM.md) - The rules that make Go print what Node prints: JSON, whitespace, lengths in UTF-16 units, and the order of two texts.
- bot: [bot/EGM.md](./bot/EGM.md) - `gadfly bot`: the Orca bot that runs the review sweep, its two automations and the steps that each follows, which the binary carries.
- update: [update/EGM.md](./update/EGM.md) - `gadfly update`: the install of a release over the binary that runs, with its three checks and its way back, the plugin in each harness, and the look for a newer release that follows a command and can start that install in the background.
- harness: [harness/EGM.md](./harness/EGM.md) - What gadfly knows about each harness's plugin commands: how to read the installed version, and how to install the plugin at a tag.
- lock: [lock/EGM.md](./lock/EGM.md) - The sweep's lock, which lets one sweep or one update run at a time. `gadfly sweep` and `gadfly update` both take it.
- extension: [extension/EGM.md](./extension/EGM.md) - Extensions: the registry of the programs that a person registered, the four calls that gadfly makes to one, and the record of its flavor's last sync.
- flavor: [flavor/EGM.md](./flavor/EGM.md) - Flavors: the chain that the settings choose, the tree of review material that it gives, the folder that a review reads, and a flavor's defaults for the settings.
- settings: [settings/EGM.md](./settings/EGM.md) - The table of settings keys, the settings file, and the order in which a value is taken from a variable, the file, a flavor or the built-in default.
- settingsui: [settingsui/EGM.md](./settingsui/EGM.md) - The interactive editor that `gadfly settings edit` opens, built with bubbletea.
- style: [style/EGM.md](./style/EGM.md) - The one place that decides appearance on a terminal: the palette, a role for each use, and when color is on.
- proc: [proc/EGM.md](./proc/EGM.md) - The one package that starts a child process, always from a list of arguments.
- ghcli: [ghcli/EGM.md](./ghcli/EGM.md) - The calls to GitHub, each through the `gh` command.
- orca: [orca/EGM.md](./orca/EGM.md) - The calls to Orca's command-line program, and the table of the commands and flags that those calls use.
- loupe: [loupe/EGM.md](./loupe/EGM.md) - The calls to the `loupe` command, loupe's minimum version, and the rule that tells whether another tool installed loupe.
- testutil/standin: [testutil/standin/EGM.md](./testutil/standin/EGM.md) - A test helper that writes small `sh` programs to stand in for `gh`, `orca`, `loupe` and other programs.

## Invariants

- Only `proc` starts a process. Every other package goes through a `proc.Runner`. `standin` is the one exception in spirit: it writes programs for a test and starts none. [proc/proc.go:Runner]
- The packages depend in one direction: `cli` on `doctor`, `update`, `queue`, `batch`, `flavor`, `extension`, `skills`, `settings`, `settingsui` and `style`; `skills` on the package at the repository's root, which holds the embedded guides and the default flavor's files, and imports nothing of gadfly; `extension` on `settings` and `proc`; `flavor` on `settings` and `extension`; `queue` on `settings`, `ghcli` and `proc`; `batch` on `settings`, `flavor`, `jscompat`, `ghcli`, `orca`, `loupe`, `lock` and `proc`; `settingsui` on `settings` and `style`; `style` on none of the others; `doctor` on `settings`, `flavor`, `extension`, the package at the root, `harness`, `ghcli`, `orca`, `loupe` and `proc`; `update` on `settings`, `harness`, `lock`, `ghcli` and `proc`; `harness` and the three wrappers on `proc`. `settings`, `lock` and `jscompat` import none of the others, and no package imports `cli`. [skills/skills.go:All] [cli/doctor.go:newDoctor] [cli/settings.go:newSettings] [cli/update.go:newUpdate] [doctor/checks.go:Checks] [update/install.go:Install]
- A wrapper returns an ordinary error. `cli` decides the exit status. [cli/errors.go:report]

## Verification

- Run: `mise run check` from the repository root. Its Go steps are `go vet ./...`, `golangci-lint run` and `go test ./...`.
- `go test ./internal/...` runs these packages' tests alone. They start `sh` programs and need `git` on `PATH`, and they call nothing on the network. Two packages hold recordings of what Node printed, `jscompat` and `queue`, and each has a script that records them again.

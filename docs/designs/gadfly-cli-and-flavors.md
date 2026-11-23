# gadfly CLI and flavors

*   **Author:** Haris Khan
*   **Status:** Proposed
*   **Date:** 2026-11-21

--------------------------------------------------------------------------------

## Overview

gadfly is a code-review package of skills and prompts for Claude Code, Codex and Pi. This document calls each of those three a harness. This design adds three things to gadfly.

1.  **A `gadfly` command-line binary, written in Go.** It gives one name to the work that needs no model: the pull-request queue, the launch of a batch of reviews, the hourly sweep, a check of the machine, the settings, the bot that runs the sweep, and its own update.
2.  **Flavors.** A flavor is a team's own set of review material and defaults. It sits on top of the default flavor that gadfly ships, and it can replace a part of it. Each replacement is declared, and gadfly reports when the file that it replaced has changed.
3.  **Extensions.** A program that is registered with gadfly supplies a flavor, checks and commands of its own. An organization's own command-line tool extends gadfly in this way.

All three serve one aim: one gadfly that every person and every team installs. Today there is a package and, beside it, a private fork that one organization keeps in step by hand.

The work is in eight stages. The binary comes first, one command at a time. The flavor model follows, and then extensions. The repository stays private while the stages are built.

### How gadfly works today

*   **The plugin.** Each harness installs gadfly as a plugin: the skills, the shared review method in `core/`, and the agent contracts. [docs/how-it-works.md](../how-it-works.md) describes a review.
*   **Slots.** A review skill finds its material by listing folders named slots: lenses, checklists, recon files, grounding steps and after-review steps. A lens is one reviewer's point of view. [core/references/slots.md](../../core/references/slots.md) gives the procedure. The other files in `core/references/` are the flow steps that a review follows.
*   **Coverage.** Every review ends with a Coverage section, which says what was and was not reviewed and which material the run loaded.
*   **The overlay.** A team can add slot files in a folder named an overlay, which the variable `GADFLY_OVERLAY` points at. [docs/overlays.md](../overlays.md) describes it. An overlay can add files and cannot replace one.
*   **loupe.** loupe is a separate command-line tool, from the repository `secondshift-labs/loupe`. A pull-request review files its findings into loupe as a local draft, which the documents call a loupe run. A person reads the draft and publishes it to GitHub. gadfly itself posts nothing.
*   **Orca.** Orca is a desktop application that runs coding agents, each in its own git worktree and terminal. It can also run a bot on a schedule. A bot has a soul, which is a file that describes it. An automation gives the bot a prompt and a schedule. An automation can have a precheck, which is a command that Orca runs first: exit status 0 lets the run go ahead, and any other status is recorded as `skipped_precheck` and starts no agent. Orca gives a precheck 60 seconds by default.
*   **The batch skill.** `gadfly-review-batch` starts one review agent for each pull request, each in its own Orca worktree. Its Node script, `review-batch`, makes a plan (which pull requests to launch and how they relate), launches them, and waits. Its zsh script, `launch-tab`, creates one worktree and starts one agent. [The scripts' contract](../../skills/gadfly-review-batch/scripts/EGM.md) lists every verb.
*   **The sweep.** `review-batch sweep` reads the queue of pull requests that wait on the user's review, launches the ones that were never reviewed or have changed, and does housekeeping: it closes the tab of a finished review, retires the worktree of a merged pull request, and nudges an agent that stopped on an error.
*   **The queue skill.** `gadfly-pr-queue` lists the pull requests that wait on the user, and the user's own pull requests that need something. Its bash script calls GitHub through `gh`. [Its contract](../../skills/gadfly-pr-queue/scripts/EGM.md) lists the verbs.
*   **Releases.** A release is cut by release-please. A release gate refuses it unless a recorded run of the regression bench covers every change to the method. [docs/releasing.md](../releasing.md) and [bench/README.md](../../bench/README.md) describe both.

## The Problem

Six things are wrong today.

1.  **gadfly's code has no stable address.** Its scripts live at a path inside each harness's plugin cache, and that path changes with every version. A prompt, an Orca automation or a person at a terminal cannot call them by name. The sweep finds the queue script only through the `PR_QUEUE_BIN` variable, which a session-start hook of the fork sets.
2.  **An idle hour costs a model turn.** The review sweep runs every hour from 9:00 to 17:00 on weekdays, which is 45 runs a week. Each run starts an agent, even when no pull request is waiting.
3.  **A bot's instructions go stale.** The bot that runs the sweep is handed to a colleague as a shared copy, and a copy stays as it was when the original changes. One colleague's bot ran an older behaviour for that reason. The automation's prompt holds the steps: where the sweep runs, how to start it and how to report. Both the soul and the prompt name the fork's plugin.
4.  **Setup is checked by hand, from four lists.** The requirements are written in `docs/install.md`, in each skill's prerequisites, in the batch script's `preflight`, and in a note that travels with a shared bot. On one machine loupe was missing, and the hook that should have installed it failed.
5.  **A team that wants a change needs a fork.** An overlay can add review material, and it cannot replace any: a review stops when an overlay file has the name of a core file. The one fork that exists also carries hooks, three skills and two edits to the method's files. It needs a three-way merge at each upstream release.
6.  **Coverage does not name the gadfly version.** It names the overlay and the files that the run loaded. Once a team can replace a file, it also has to name each replaced file.

The proposed solution has three parts. A binary on `PATH` gives the work one name, one place for settings and one way to check a machine. A flavor gives a team a declared way to change the review. An extension lets an organization's own tool supply its flavor, so that the fork has nothing left that only it can carry.

## Goals

Each goal names what a person can observe when it is met.

*   **G1. One name for the sweep.** `gadfly sweep`, `gadfly batch` and `gadfly queue` do the work of today's scripts with no variable that a hook has to set. For the same input they give the same result as the scripts, apart from the differences that the plan lists.
*   **G2. An idle hour starts no agent.** A scheduled sweep hour with nothing to start and no housekeeping due spends no model turn. Orca's run history shows the hour as skipped by the precheck.
*   **G3. One check of a machine.** `gadfly doctor` reports what a machine is missing for gadfly, and it prints the fix for each gap.
*   **G4. One place for settings.** `gadfly settings` keeps a settings file of values and paths. `init` creates it, and one value can be changed at a time. Every number, name and schedule that this design fixes is a setting, with the design's value as its default. The same settings reach every `gadfly` command, however it was started. One exception is stated: `gadfly-review-pr` finds a local clone through the `GADFLY_CLONE_ROOT` variable, which it reads itself.
*   **G5. A bot that comes from the installed gadfly.** `gadfly bot` sets up the Orca bot and its automations. The steps that the bot follows are printed by the installed binary, so they change with an update and nobody shares a copy.
*   **G6. An update that needs no person.** `gadfly update` installs the latest release of the binary and the plugin together. A person can run it, and a daily automation runs it. At most once a day, gadfly also says when a newer release exists.
*   **G7. A team changes the review without a fork.** A flavor names its parent, adds material, and overrides its parent's files. Each override is declared and records the file that it replaced. When that file changes, gadfly gives a notice. This is the author's product decision. One flavor exists to build it against: the overlay that the fork carries.
*   **G8. The fork has nothing left that only it carries.** Each thing that the fork adds has a place: the public package, a flavor, or the organization's own settings.
*   **G9. The scripts become Go.** The queue script, the batch script with its twelve modules, and the launch script become Go code. The binary runs Go code only. The reason is Problem 1: a binary that started the Node scripts would have to find them in a harness's cache, or carry Node with it. A Go command also starts in about 3 ms where the Node script takes about 36 ms (measured; see Additional Resources), and the hourly precheck pays that on every call. A ported command reaches `main` only when it meets the acceptance of G1.
*   **G10. gadfly can be extended.** A program is registered with gadfly as an extension. It supplies a flavor, adds checks to `gadfly doctor`, and adds its own commands. This is the author's product decision. One extension exists to build it against: an organization's own command-line tool.
*   **G11. The default flavor is complete in this repository.** A review with nothing on top of the default flavor reads its material from the plugin's own folders, as it does today. It needs the `gadfly` binary all the same, for its guide, as every skill does. The first plan let such a review run on a machine with no binary, and the decision under the skills' guides reversed that on 2026-11-21.

## Non-Goals

*   **A Go port of the routing script, the package check, the release gate or the bench.** The routing script is part of the review method, and a change to it needs a bench run. The others are the maintainers' tools. They stay Python.
*   **A GitHub client library.** Go code starts the `gh` command for every call to GitHub, as the scripts do.
*   **Making the repository public.** The audit, the list of strings that the package check keeps out of shared text, and the choice between a new repository and a change of visibility wait for that. Meanwhile the rule under Security holds: no organization is named in this repository.
*   **A program that nobody registered.** Beside the tools that it is built on (`gh`, `git`, Orca and loupe), gadfly runs only a program that `gadfly extension add` recorded on that machine. It never runs one that a settings value, a flavor or a repository names.
*   **A setting that turns off a safety rule.** The Settings subsection lists what is not a setting.
*   **Settings or a flavor read from the repository under review.** A pull request could add either one.
*   **A flavor's name as something that gadfly's own code or skills test.** A branch on a name would rebuild the fork inside the package.
*   **An override that updates itself.** gadfly gives a notice and changes no file.
*   **An organization's own material in this repository.**
*   **A build for Windows.** The binary is built for Linux and macOS, as loupe is.
*   **A change to the bench's pass rule, its cases or its judge.**
*   **A bench run of a flavor against the default flavor.** It depends on the other maintainer's work to make the bench something that others can run. This design leaves two things ready for it: the flavor's variable, which turns a flavor on or off for one run, and a resolve command that needs only the binary on the run's `PATH`.

## Open Questions

None remain. Each question that this design raised was answered by a trial or by the author. Additional Resources lists the trials. One number is still to be measured, the time of the whole precheck, and the Verification Plan gates the sweep stage on it.

## Critical User Journeys (CUJs)

### CUJ 1: A machine is checked and fixed

*   **Given**: a machine with the gadfly plugin and the binary, and no loupe.
*   **When**: a person runs `gadfly doctor`, and then `gadfly doctor --fix`.
*   **Then**: the first run prints an `error:` line and a `fix:` line for loupe and exits 1. The second installs loupe, runs the checks again, and exits 0.

### CUJ 2: An hour with nothing to do starts no agent

*   **Given**: the hourly automation is on, no pull request waits, and no housekeeping is due.
*   **When**: Orca runs the precheck `gadfly sweep --check`.
*   **Then**: the command exits 1, Orca records `skipped_precheck`, and no agent starts.

### CUJ 3: A fault is reported

*   **Given**: the hourly automation is on, and the `gh` login has expired.
*   **When**: Orca runs the precheck at 9:00 and again at 10:00.
*   **Then**: both times the command exits 0 and the sweep runs. The sweep meets the same fault and prints it. At 9:00 the bot says in its chat that GitHub refused the login. At 10:00 its steps tell it to end with no message, because it names a lasting fault once a day.

### CUJ 4: A colleague gets a bot from the installed gadfly

*   **Given**: a machine with Orca, the plugin and the binary, and no bot.
*   **When**: the colleague makes a bot in Orca with the name and the description that `gadfly bot print setup` gives, runs `gadfly bot setup`, and turns the automations on.
*   **Then**: the bot exists. Each automation's prompt is one fixed sentence that names `gadfly bot print`, and each precheck holds the binary's full path. `gadfly bot status` reports both automations as current.

### CUJ 5: gadfly updates itself

*   **Given**: the daily automation is on, and a newer release exists.
*   **When**: Orca runs the precheck `gadfly update --check`, which exits 0, and the bot follows the steps that `gadfly bot print daily` prints.
*   **Then**: the binary and the plugin are at the new release, the previous binary is kept beside the new one, and the bot's chat has one line that names both releases.

### CUJ 6: A team replaces a lens

*   **Given**: a team's flavor folder with its own security lens, which declares the default lens that it replaces and records that file's hash and version.
*   **When**: a person points the settings at the folder with `gadfly settings set flavor <folder>` and runs `gadfly-review-pr` on a pull request.
*   **Then**: the review uses the team's lens and not the default one. Coverage names the flavor, the override and the file that it replaced.

### CUJ 7: The default flavor changes

*   **Given**: the team of CUJ 6, and a new gadfly release that changes the default security lens.
*   **When**: a person runs `gadfly flavor check`. The flavor's maintainer reads what it prints and runs `gadfly flavor keep <file>` in the flavor's source.
*   **Then**: the first command names the override as behind. It shows how the default file changed between the recorded version and the installed one when `gh` can fetch the older file. When it cannot, it says so and names both versions. After the second command, the record holds the new hash and version, and Coverage no longer reports the override as behind.

### CUJ 8: The Go version is compared with the scripts

*   **Given**: one machine with the plugin at the last commit that holds the scripts, the new binary, and a copy of the sweep's state folder. Both read the queue through the new binary's `gadfly queue`, as the sweep has done since stage 4b, so the two reports differ only where the two sweeps do.
*   **When**: a person runs the old `review-batch sweep --dry-run` and then the new `gadfly sweep --dry-run` on the same queue. The second run reads the copy, through `XDG_STATE_HOME`.
*   **Then**: every section of the two reports matches, once the line that holds the time is left out and the listed differences are set aside. Nothing was nudged, closed or removed.

### CUJ 9: An organization's own tool extends gadfly

*   **Given**: a machine with gadfly and an organization's own command-line tool, which answers gadfly's extension calls.
*   **When**: the organization's setup runs `gadfly extension add acme -- acme-cli gadfly-extension`, and a person runs `gadfly settings set flavor extension:acme`.
*   **Then**: gadfly prints what the extension says it provides and records it. Reviews use the flavor that the extension supplied. `gadfly doctor` shows the extension's checks beside its own, and `gadfly extension run acme <command>` runs a command of the extension.

### CUJ 10: A review on a machine with no binary

*   **Given**: a machine with the gadfly plugin installed in a harness, no `gadfly` binary, and no flavor set.
*   **When**: a person asks for a review of local changes.
*   **Then**: the skill's file finds no `gadfly`. The agent stops, and prints the command that installs it. No review runs, and no file of the plugin's `core/` is read.

### CUJ 11: A flavor is set and the binary is missing

*   **Given**: a machine with the gadfly plugin, the variable `GADFLY_FLAVOR` set to a team's flavor folder, and no `gadfly` binary on `PATH`.
*   **When**: a person asks for a review of local changes.
*   **Then**: the same as in CUJ 10. The skill's file stops before the review's first step, so the flavor is never read, and the agent prints the install command.

### CUJ 12: A scheduled review gets the flavor

*   **Given**: the settings name a flavor, and the hourly automation is on.
*   **When**: `gadfly sweep` launches a review of a pull request.
*   **Then**: the agent that Orca starts has the flavor's variable set to that flavor, and the binary's folder first on its `PATH`, and can read the resolved folder. The review resolves the flavor at its first step.

### CUJ 13: A skill's guide comes from the binary

*   **Given**: a machine with `gadfly` on `PATH`, and the gadfly plugin installed in a harness at an older version than the binary.
*   **When**: a person asks for their review queue.
*   **Then**: the skill's file tells the agent to run `gadfly skills get gadfly-pr-queue`. The agent follows what that prints, which names the commands of the binary that printed it. The last line of the output names the guide and the binary's version.

## Technical Plan (Architecture)

Each point starts with **Decided**, for an answer that the author gave, or **Proposed**, for the drafting session's reading that the author has not ruled on. A mark covers the sub-points beneath it. Approval of this section approves the proposals.

### The parts

```text
 a person, an Orca automation, a skill's step
                    |
                    v
        +-----------------------+        child processes, each started
        |    gadfly  (Go)       | ----->  with an argument list:
        |  cmd/gadfly           |         gh   git   orca   loupe
        |  internal/cli         |
        +-----------------------+
          |       |       |       |        |
          v       v       v       v        v
      settings  flavor  state  extensions  the plugin's folder
      (JSON)    chain   folder (registered (skills, core, agents),
                (folders)       programs)   named by --root
```

*   **Decided.** The binary is named `gadfly` and is written in Go with cobra, as loupe is. It uses the standard library's JSON package for its files.
*   **Decided.** A command's help is a page to scan, in the shape that Orca's command-line program uses: the command, a usage line, one sentence, and then short lists of commands, options, notes and examples. It holds no paragraph. What a command does at length is in `docs/cli.md`, and what an agent needs is in the skill that calls the command. **`internal/cli/help.go`** renders the page for every command.
*   **Proposed.** `cmd/gadfly` holds the entry point, and `internal/cli` holds one file per command. Each area has its own package under `internal/`: `settings`, `settingsui`, `style`, `flavor`, `extension`, `doctor`, `queue`, `batch`, `bot`, `update`, and the four that wrap other programs: `proc`, `ghcli`, `orca` and `loupe`.
*   **Decided.** The module needs cobra, `golang.org/x/term`, `golang.org/x/sys`, and bubbletea with bubbles and lipgloss. loupe uses all of them, and the module needs nothing else outside the standard library. The second and third tell whether a terminal is attached and whether a folder can be written. The last three draw the interactive editor of the settings and color a command's lines.
*   **Proposed.** The settings file is `${XDG_CONFIG_HOME:-~/.config}/gadfly/settings.json`. gadfly's state folder is `${XDG_STATE_HOME:-~/.local/state}/gadfly/`. The batch code keeps the two places that the scripts use today, so that the two versions can be compared: the plan file in `/tmp`, and the folder `${XDG_STATE_HOME:-~/.local/state}/gadfly-review-batch/` for the sweep's state and its lock.

### Delivery

*   **Decided.** The work lands one command at a time, each as its own pull request, stacked with `gh stack` on the pull request that holds this design.
*   **Decided.** The order: the skeleton and `gadfly doctor`; `gadfly settings`; `gadfly update` and the release; `gadfly queue`; the skills' guides, as stage 4b; `gadfly batch` and `gadfly sweep`; `gadfly bot`; the flavor model; then extensions. The release work comes third so that every later stage has an install command, and so that a rollback has a release with an archive to go back to.
*   **Proposed.** Each stage reaches `main` when its own checks pass, by the repository's rule: rebase onto `origin/main` and push. A pull request is for review. A release is cut only when a recorded bench pass covers `main`, as today.
*   **Proposed.** Two releases are planned, and each needs one bench run. The first follows stage 3 and is the first with an archive. `main` then already holds method changes that no pass covers: the contracts and the three skills beneath this design, and the PR skill's loupe version from stage 1. The second follows stage 7 and covers the method files that stages 4, 4b, 5 and 7 change. A release between the two is the engineer's choice and needs a run of its own.
*   **Proposed.** This document calls the scripts at the last commit that holds them "the reference". That is the commit of the launch script's edit, the first commit of stage 5's pull request.

### The binary is Go only

*   **Decided.** The binary always runs Go code. It embeds no script and starts none of gadfly's own. This holds for the launch code too: the author chose a Go port over the zsh script's text inside the binary, after both were tried (see Additional Resources).
*   **Decided.** On the new version, the batch skill and the queue skill call `gadfly`. No caller has both versions of one command. Between stages 4 and 5, the queue skill calls the Go queue and the Node sweep still starts the queue script.
*   **Decided.** A ported command reaches `main` only after it gives the same result as the reference for the same input, apart from the listed differences.
*   **Proposed.** `gadfly batch <verb>` has the verbs of `review-batch`: `preflight`, `plan`, `launch`, `wait`, `sweep` and `close-session`, and the hidden verb `close-session-worker`, which only `close-session` starts. `gadfly sweep` is the same as `gadfly batch sweep`.
*   **Decided.** `gadfly queue [requested|mine|all] [--format markdown|json]` prints the queue, and `gadfly queue preflight` checks what it needs. The script had one verb for each section as JSON and another, `report`, for the markdown. Which pull requests and how to print them are two choices, so the section is a word and the form is a flag. No word means `all`, and no flag means markdown, which is what a person and the queue skill both want. The first section's word is `requested`. Its key in the JSON stays `reviews`, because other tools read it by that name.
*   **Proposed.** Flags, output, error prefixes and exit statuses of the ported verbs stay as the scripts have them. The plan holds one table of every difference. A difference that is not in the table is a defect.
*   **Proposed.** No commit that ports a script changes behaviour beyond the listed differences. A change that the fork carries lands in the script first, as its own commit, so that the reference holds it.
*   **Proposed.** The pull request that converts a script removes the script and its node tests, once those tests are Go tests. The queue script is the one exception. It stays one stage longer, because the Node sweep starts it.
*   **Proposed.** After the conversion, the batch and queue commands need no Node, no zsh and no `jq`. The checks table of `gadfly doctor` holds what they still need.

### How the two versions are compared

All of this subsection is **Proposed**.

*   **Tests.** Every test of a script becomes a Go test with the same cases and the same expected values. Two cases have nothing left to test and are dropped; the plan names them.
*   **Stand-ins.** A test that runs a whole command keeps the stand-ins that the node test has: small programs on `PATH` for `orca`, `gh` and `loupe`, which can run logic of their own. `git` is never stood in for. A test uses real `git` in a temporary repository.
*   **The queue in a test.** The sweep reads the queue through an interface, and a test supplies it.
*   **Recorded output.** The reference's output for fixed input is recorded before the commit that deletes a script, with the steps written down. A test compares the Go command's output with the recording: text byte for byte, and JSON byte for byte where Go's own encoder gives the recorded bytes, as it does for every recorded file of the queue, and as parsed values where it does not. The Go code takes the present time as an argument, and the comparison replaces temporary paths and times with a marker on both sides.
*   **Go's own rules, and not Node's.** Stock Go differs from Node in how it writes JSON, in which characters count as whitespace, in how it counts the length of a text, in the order that it gives two texts, and in how a pattern folds case. The port follows Go in each, and the table of listed differences names what a reader can see of that. An earlier form of this design copied Node's rules into a package of their own, `internal/jscompat`, so that every byte matched. Review took it out (the last row of Alternative C): once the scripts are deleted, nothing checks a copied rule, and it becomes a rule of gadfly's to keep. Three things of the scripts stay, because the answer depends on them and not only its bytes: a stable sort; time zone data built into the binary, so that the result does not depend on the machine; and one pattern that looks ahead, which Go's patterns cannot do and which is rewritten to an equal form.
*   **One side-by-side run on real data** (CUJ 8). A dry run still takes the sweep's lock and writes plan files. It nudges, closes and removes nothing.
*   **The launch path.** A dry run of the launch code does not reach the steps that guard an untrusted pull request. So the Go tests run the real path against real `git`, with a stand-in `orca` that creates the worktree. A test of an untrusted pull request plants git hooks in the repository and requires that none ran while the tree held the pull request's files. Another runs the command that would go to the terminal in zsh, bash and `sh`, with hostile values in it, and requires that each value arrives whole.
*   **Two attended launches.** Before the stage lands, a person watches one real launch of a trusted pull request and one of an untrusted one. It needs the engineer's go, because it starts agents.
*   **The two versions MUST NOT both run a real sweep on one machine.** They share the plan file, the state file and the lock.

### Calls to other programs

*   **Decided.** Go code calls GitHub through the `gh` command, and uses no GitHub library.
*   **Proposed.** Every program is started with a list of arguments, through the one package `internal/proc`. gadfly never hands a command line to a shell to parse. A pull request's title, its branch name and its file names come from another person, and a shell would read them as part of a command.
*   **Proposed.** One string is shell text, because Orca's terminal runs it in the user's shell: the command that the launch code gives to `orca terminal create`. It carries the path of the prompt file, the values of `LOUPE_HOME` and `XDG_DATA_HOME`, the flavor's variable, the path of the setup file, and the names of lock files from the pull request's tree. Every value goes through one quoting function, which wraps it in single quotes.
*   **Proposed.** The package `internal/orca` holds every call to Orca, and checks the status of each call. `gadfly doctor` compares the commands and flags that this package uses with the schema that `orca agent-context --json` prints. A person who runs `doctor` after an Orca update sees a change before a sweep meets it.

### `gadfly doctor`

*   **Decided.** `doctor` reports what a machine is missing for gadfly, prints the fix for each gap, and installs loupe on request.
*   **Decided.** Orca's CLI is a requirement, with loupe. loupe's minimum version is 0.26.0, in every place that states one.
*   **Proposed.** The checks come from one table in the code. Each row names the skills that need it. A test compares the table with the Requirements section of `docs/install.md`. `gadfly batch preflight` and `gadfly queue preflight` check what the scripts check today and no more. They share the table's constants, such as loupe's minimum, and not its rows: a row can ask for more than a script does, as the login row does with its scopes.
*   **Proposed.** For each gap, `doctor` prints an `error:` line and a `fix:` line with the exact command.
*   **Proposed.** `doctor --fix` installs loupe with loupe's own installer. It runs only when a terminal is attached, and it refuses a loupe that another tool manages, by loupe's own rule. It fixes nothing else.
*   **Decided.** A registered extension adds its own checks to `doctor`.
*   **Proposed.** `doctor --for <skill>` limits the checks to what one skill needs, so a person who uses only the local review is not failed for Orca.

### `gadfly settings`

*   **Decided.** The settings are a JSON file of values and paths, and never a command to run. `gadfly settings init` creates the file, and one value can be changed at a time.
*   **Decided.** As many things as possible are settings. Every number, name and schedule that this design fixes has a key, and the design's value is the key's default.
*   **Proposed.** A key is a path of names joined by dots, such as `update.version`. The verbs: `gadfly settings` prints each key, its value and where the value came from. `init` creates the file. `set <key> <value>` and `unset <key>` change one key.
*   **Decided.** `gadfly settings edit` is an interactive editor that fills the terminal, built with bubbletea as loupe's interface is. It runs only with a terminal attached. The plain commands stay as they are for a script and an agent, and `gadfly settings` with no verb never waits for a key, because an agent in an Orca terminal runs it too.
*   **Decided.** A command colors its lines only when its output is a terminal that has color and `NO_COLOR` is not set. The text is the same with and without color. The package `internal/style` decides every color, with loupe's palette and loupe's rule for when color is on.
*   **Proposed.** The groups of keys. The plan holds the full table, with each key's type, check and default.
    *   `flavor`, `cloneRoots`, `orgs` and `lensModels`: the flavor, the folders that hold local clones, the organizations that the queue searches, and the model for a lens tier on a harness.
    *   `queue.exclude`: the pull requests that the queue leaves out.
    *   `batch.*`: how many reviews run at once, the review command, and the time limits that the batch script has today.
    *   `sweep.*`: when the hourly precheck gives up, and how it looks for work.
    *   `bot.*`: the bot's name, the Orca project that reviews nest under, the two schedules that `gadfly bot setup` creates, the time that Orca gives a precheck, and the folders where a precheck looks for programs.
    *   `update.*`: a release to hold the machine at, the daily notice, the wait for the sweep's lock, which harnesses get the plugin, and whether an attestation is required.
    *   `flavors.*` and `extensions.*`: how long a resolved folder is kept, when an extension's flavor is refreshed, and the time limits of an extension's calls.
*   **Proposed.** A value comes from the first of these that has it: an environment variable, the user's settings file, the defaults of the flavor chain from the chosen flavor toward the default flavor, and the built-in value. An empty variable keeps the meaning that the script gives it, which the plan states for each. For the flavor's variable it turns the flavor off, which is how the overlay is turned off today.
*   **Proposed.** Every variable that the scripts read keeps its name and its meaning, except `PR_QUEUE_BIN`, which went away in stage 4b, when the sweep began to call `gadfly queue`. The flavor's variable is `GADFLY_FLAVOR`. `GADFLY_OVERLAY` still works, and `GADFLY_FLAVOR` wins when both are set.
*   **Proposed.** The settings file is read only from the user's configuration folder.
*   **Proposed.** These are not settings: loupe's minimum version, which the code depends on; the rules of the hook that blocks writes to GitHub; the rule that gadfly runs only a registered program; where settings and flavors are read from; the exit statuses; and the poll intervals of the batch code.

### The hourly precheck

*   **Decided.** When the precheck cannot tell whether work is waiting, the run goes ahead, and the bot reports the fault.
*   **Proposed.** The command is `gadfly sweep --check`. It exits 1 only when it has established that there is nothing to do. It exits 0 for every other outcome, which includes a fault and running out of time.
*   **Proposed.** It gives up after `sweep.checkSeconds`, 45 by default. Orca's own limit is `bot.precheckSeconds`, 60 by default, and reaching it would be recorded as a skip. `gadfly settings` refuses a first value that is not below the second.
*   **Proposed.** Work is a review that the sweep would start, or housekeeping that is due: a finished review's tab to close, a merged or closed pull request's review to retire, or a stalled agent to nudge. The precheck judges housekeeping from what GitHub, Orca and loupe answer, and does not look inside a worktree. So the sweep records each review that it kept for a reason that only a person can clear, such as uncommitted work, and the precheck does not count that review again on the same day. Leftover trees of subagents are not counted. The next sweep that runs removes them.
*   **Decided.** An earlier launch holds a new one back only while its agent can still be there. The scripts never launched a pull request again that the plan file recorded at the same head, so a review whose agent ended before it left a round was planned by every sweep and passed over by every launch, with no word to anybody, and it took one of the places of the reviews that launch with no pick. Now the launch reads the records of every plan file of the user, and passes a pull request over for fifteen minutes after its newest launch, for as long as that launch's terminal is open, and for as long as an agent is in its review worktree. The head and the review command of that launch do not matter for this: the worktree is the pull request's. Orca lists no agent while a repository's setup runs, so the terminal is what says that a launch is not over, and a second terminal beside it would share its worktree. Once the terminal is gone, the launch starts the review again. The sweep, which launches with nobody watching, has a review launched twice at one head and no more. A review whose terminal is still open, and one that was launched twice, leave the sweep's plan: the next review takes the place, and the report names the one that is held back once a day, with what clears it. A closed tab clears the first, which GitHub does not see, so the sweep still counts that review among the ones that wait. A person who names the pull request launches the second again. A second launch that fails counts as a launch, so that a worktree with uncommitted work in it is tried once and not every hour. This is the same measure as the nudge of a stalled agent: one repair, recorded, and then a person.
*   **Decided.** Two more rules keep the precheck's answer the sweep's own. An earlier launch counts for the precheck as it does for the sweep: a review that was launched minutes ago is no work, one whose first launch is gone is work, and one that the sweep holds back for a person is work once on a day, so that the report names it. That holds with an unread draft elsewhere, and with `sweep.checkChangedOnly` on a later day than the last sweep. A review with an unread draft of its own is no work: the plan skips it for the draft, so the sweep never names it. An agent that stopped on a session limit is work once, while no sweep has recorded when its limit ends: the precheck writes nothing, so it cannot keep that time itself.
*   **Proposed.** The hourly precheck takes no lock and writes no file. The daily one, `gadfly update --check`, can write: it refreshes an extension's flavor when the setting says so.
*   **Decided.** Three things keep the precheck short, and all are on. It stops at the first work that it finds. It looks up pull requests several at a time, as many as `sweep.checkParallel` gives, six by default. And `gadfly sweep --check --timing` prints how long each part took, and names the part that it was in when its time ran out, so that the time can be measured on any queue.
*   **Decided.** Three more ways are settings, and none is on by default.
    *   `sweep.checkChangedOnly` first asks GitHub one question: whether any pull request in the queue's scope changed since five minutes before the last sweep read its queue. The five minutes are for GitHub's search, which learns of a change a little after it happened. When nothing changed, no housekeeping is due, and that sweep left no review that can start with no change on GitHub, the precheck answers at once. The sweep records both facts in its state file. The count holds each review that launches with no pick, but for the ones that were reviewed at their head and the ones that the sweep gave up after two launches: the ones that it planned, because only a later launch starts them and that launch can fail, the ones past the number that runs at one time, the ones that an unread draft holds back, the ones whose agent is at work, because that agent can end with no round, the ones whose earlier terminal is still open, because a closed tab frees them, and the ones with no clone or no Orca repository on this machine. None of them changes on GitHub before the next hour, so without that count this way would never start them. The price is that this way saves time only while no review is under way and every repository of the queue can be hosted on the machine.
    *   `sweep.checkLightQuery` reads the queue with a smaller query, which leaves out what only the report prints. It is built only if the timing shows that it would save much. Stage 5 did not build it: the setting is read and changes nothing until a timing on a real queue says that it is worth it.
    *   `sweep.checkSeconds` and `bot.precheckSeconds` can both be raised.
*   **Decided in stage 5.** The precheck asks in this order: Orca's worktrees, loupe's runs, the stalled agents and the finished tabs, the state of each pull request whose review may be due to retire, and the queue last, because the queue is the slow part and any work that is found before it ends the check. A review that launches by itself is work without a lookup when loupe holds no round of it and no agent is on it. A pull request is looked up only where the answer depends on its head: for a draft that may be finished, which holds every launch back, and for a review that may already stand at the head.
*   **Proposed.** The first two of those can answer "nothing to do" when there is work, and a skipped hour gives no sign. So each falls back to the full check whenever its own answer is not certain: on any error, on an answer that lacks a field, and when the last sweep's time is not known.
*   **Proposed.** No error inside gadfly can make a precheck skip a run. `gadfly sweep --check` and `gadfly update --check` exit 0 for an error of any kind, which includes a settings file that cannot be read, a fault in a flavor and a bad extensions file. They print the error on stderr.
*   **Proposed.** A fault reaches the bot's chat through the sweep. The precheck lets the run go ahead, the sweep meets the same fault and prints it, and the bot's steps tell it to pass the line on.
*   **Proposed.** `gadfly bot setup` writes the binary's full path into each precheck, because Orca starts a precheck from the application's environment and not from the user's shell.
*   **Proposed.** A trial showed what Orca gives a precheck. The working folder is the bot's folder. The `PATH` held `gh` and `git`, and did not hold `orca`. So `gadfly bot setup` records the folder where it found each of `orca`, `gh`, `git` and `loupe`. A precheck looks in those folders after the folders of its own `PATH`. `bot.precheckPath` gives the folders in place of the recorded ones.
*   **Proposed.** A precheck that still cannot find a program has an error inside gadfly, so it exits 0 and the run goes ahead. `gadfly bot status` names a program whose recorded folder no longer holds it.

### `gadfly bot`

*   **Decided.** The binary manages the Orca bot through `gadfly bot` commands.
*   **Decided.** Each automation's stored prompt is one fixed sentence: run `gadfly bot print <name>` and follow what it prints. The steps are text inside the binary. They change with an update. Orca stores only two short strings for each automation, which `gadfly bot update` checks.
*   **Proposed.** The commands: `status` only reads, and reports the bot, each automation and its last runs. `setup` creates what is missing and can run again safely. `update` repairs the two strings of each automation. `print <name>` writes one of the shipped texts to stdout: `sweep`, `daily` or `setup`. It fills in the values of the settings and the binary's full path.
*   **Proposed.** gadfly never reads or writes the bot's soul file. `gadfly bot print setup` gives the owner a name and a description to enter when making the bot in Orca. The description states who the bot is and that its steps come from `gadfly bot print`. It states no schedule, no project and no limit.
*   **Proposed.** `update` compares two strings for each automation, its prompt and its precheck, with what the installed binary would write, and the precheck's time limit with `bot.precheckSeconds`. It rewrites what differs and prints the old value. An old prompt of several lines is the owner's own text, and Orca holds the only copy: `update` first writes it whole into a file under `bot-replaced` in the state folder, and prints the prompt's first line and that file's path. With no Orca, no bot of the name or no automation it changes nothing, reports no failure, and says which of them it was. A trial showed that such an edit leaves the schedule and the on or off state as they were, and that it resets the precheck's time limit, so `update` passes that limit too. The schedule, the on or off state and where results go are the owner's, and `update` passes none of them to Orca.
*   **Proposed.** `setup` finds or creates the Orca project that `bot.project` names. A bot's automation runs in the bot's own folder, and Orca's project flags do not apply to it. So the sweep's steps tell the bot to start one Orca worker in that project's workspace, as today's prompt does, and the worktrees of the reviews nest under it. `setup` creates both automations turned off, under the two names of the settings, with the schedules that `bot.sweepSchedule` and `bot.dailySchedule` give. Orca lets only a bot's own chat propose a new bot, which a trial confirmed, so `setup` cannot make one. With no bot named `bot.name`, it prints what `gadfly bot print setup` prints and stops with status 1. With one, it adopts it and leaves its soul as it is.
*   **Proposed.** The state folder records the bot's name and each automation's id. An automation is found by its name, and where no automation of the bot has the name, by the id on record, for as long as its prompt is still gadfly's sentence. So an automation that its owner renamed in Orca stays gadfly's, and `setup` makes no second one. An owner takes one back by renaming it and giving it a prompt of their own. When that record is lost, `setup` finds the automations again by their names.
*   **Proposed.** The behaviours of Orca that this subsection and the precheck rest on were tried, with throwaway automations that were removed afterwards.

### The daily automation

*   **Decided.** One daily automation runs `gadfly update`. `gadfly update` runs `gadfly bot update` as its last step.
*   **Proposed.** Its precheck is `gadfly update --check`. It exits 0 when a newer release exists that the `update.version` setting allows, when an automation's two strings differ from the installed gadfly's, and on a fault. On any other day it exits 1. It gives up after `update.checkSeconds`, 45 by default, and exits 0.
*   **Proposed.** `gadfly update` takes the lock that the sweep takes. It waits up to `update.lockWaitSeconds`, 60 by default, and then stops with status 1. The automation is scheduled before the first sweep of the day. It holds the lock while it replaces the binary and while it changes a harness's plugin. After a wait it looks again, because the holder may have been another update: when the binary was replaced meanwhile, it installs nothing.

### `gadfly update`

*   **Decided.** `gadfly update` installs the latest release of the binary and the plugin together. At most once a day, gadfly says when a newer release exists. macOS builds are signed with the author's Developer ID and notarized, as loupe's are.
*   **Proposed.** `gadfly update` downloads a release with `gh release download`, which works for a private repository and for a public one.
*   **Decided.** The installer downloads with `curl` first, as loupe's does, and falls back to `gh release download` when `curl` gets no file. GitHub does not serve a private repository's release to `curl`, so the fallback is the path that runs while the repository is private. Once it is public, the same script needs neither `gh` nor a login.
*   **Proposed.** Three checks. The archive MUST match the release's `checksums.txt`. On macOS, the new binary MUST carry a valid signature of the Developer ID team that signed the one that is running, which `codesign --verify` checks against a code requirement. When the release has an attestation, `gh attestation verify` MUST pass. GitHub offers attestations to a private repository only on its Enterprise Cloud plan, and this organization is on the Team plan, so releases carry none while the repository is private.
*   **Proposed.** Once a machine has installed a release with an attestation, it installs only a release that has one. The refusal offers no setting as a way past it. The pin can still go back to a release from before the first one that passed on that machine. The setting `update.attestation` can also require one from the start.
*   **Proposed.** Before the swap, `update` runs the new binary twice, with `--version` and with `update --check`, and installs nothing when either run fails. It keeps the previous binary beside the new one. After the swap it runs the installed binary once more, and on failure it puts the previous binary back and records the release as bad, so that later runs skip it.
*   **Proposed.** After the swap, the old process starts the new binary to do the rest: install the plugin, sync the extensions and update the bot. Those steps then use the new release's text and tag. When no newer release exists, `update` does those steps itself.
*   **Proposed.** `update` refuses a build that is not a release, a binary that another tool installed, and a folder that it cannot write. Each refusal prints the command that installs gadfly in that case.
*   **Proposed.** `update` installs the plugin at the same tag into each harness that `update.harnesses` names, by default each one on `PATH`. It uses the command forms that `docs/install.md` gives for each harness, and it prints that running sessions must be restarted. When the install fails for one harness, `update` finishes the others, names that harness's command, and exits 1. The binary stays.

### The skills' guides

*   **Decided.** Each skill's `SKILL.md` is a stub, and the skill's text is its guide, which the binary prints. The author asked for the model that Orca's command-line program uses: a skill's file in a harness only sends the agent to the binary for the guide. So the guide that an agent follows is the guide of the `gadfly` that it runs, and the commands that a guide names exist in that binary.
*   **Decided.** This holds for every skill, by the author's choice. The first plan was the queue skill alone, because it is the one skill whose every step is a command of the binary.
*   **Decided.** The reference for the commands is a skill too, `gadfly-cli`, by the author's choice. The first command's help named `docs/cli.md` in the repository as the place that describes each command at length, and a person who has the binary alone cannot open that file. Orca's own `orca-cli` skill is the model. The guide is the text that `docs/cli.md` held, with a short section for an agent at its start, and `docs/cli.md` is now a pointer to it. The skill loads for a question about a command, a setting or an exit status, and for setting gadfly up. It reviews nothing, and its description sends a review to the review skills. It is the eighth skill, so every harness lists it, and it is part of the method. Its guide is 30 KB at stage 5. The commands of stages 6 to 8 add to it, and a guide that nears the limit below leaves each command's flags to that command's help.
*   **Decided.** Every skill's name starts with `gadfly-`. Four did already. The three that came from the fork carry it from the pull request that added them: the fork's `pr-queue`, `pr-feedback` and `pr-description` are `gadfly-pr-queue`, `gadfly-pr-feedback` and `gadfly-pr-description` here. Pi and Codex keep every skill in one list, so a name such as `pr-queue` can meet another package's skill of the same name, and nothing marks it as gadfly's. Only Claude Code puts the plugin's name before a skill's. The other choice was to drop the prefix from the four, which would change the names that the bench, loupe's source tag, the batch skill's default command and the pull-request hook hold. Three texts keep the old word, because none of them is the skill's name: the line `pr-queue:` that the queue prints on a failure, which is the script's; the queue script itself and `PR_QUEUE_BIN`, until stage 5 deletes them; and the marker `<!-- pr-feedback:answers -->`, which finds a comment that an earlier run posted. No release held the three under another name, so the names break no setup.
*   **Decided.** A skill has one source, its guide: `skill-guides/<name>.md`. The layout is Orca's, by the author's choice. The guide's frontmatter is what a harness reads about the skill: the `description` that makes it load, and where the skill has them an `argument-hint` and the `allowed-tools` of its own commands. It also holds a one-line `summary`, which only `gadfly skills list` reads. The body is the text that `SKILL.md` held. The binary embeds each guide. Go embeds a file only from the folder of a Go file or from below it, so one small Go file at the repository's root does that, and `internal/skills` reads what it holds.
*   **Decided.** No `SKILL.md` is written by hand. `scripts/skill_stubs.py` writes each one from the guide's frontmatter and from `skill-stubs/stub.md`, the one text of every stub, and it adds the version of `package.json`. With no option the script checks that the files in the tree are what it would write, and that check is a step of `mise run check`. release-please bumps the version in `package.json` and in each `SKILL.md` together, so the check passes on a release pull request. Orca has a stub text for each skill, with shared paragraphs. gadfly's stubs differ only in the values that they bind, so one text with a block for each value is enough.
*   **Proposed.** The guides' folder is part of the method, with the batch skill's guide left out as its folder is. The release gate and the package check's rules for paths, word caps and denied names read it. A guide names a file of its own skill by a path under the skill's folder, as `SKILL.md` did, and the package check resolves it there. Three checks read `SKILL.md` by name, and each reads the guide too: the package check's rules for a forked skill that waits on agents and for emoji, and the Go test that every `gadfly` command in the plugin's text exists.
*   **Proposed.** `gadfly skills list` prints each guide's name and description. `gadfly skills get <name>` prints the guide without its frontmatter. Both read the binary alone: no file, no setting and no other program. So an agent can load a guide on a machine whose settings file is broken.
*   **Proposed.** A printed guide has a first and a last line of its own: `<!-- start of the guide <name>, <N> lines -->` and `<!-- end of the guide <name>, from gadfly <version> -->`. A harness cuts a long output short, and each keeps a different part, so one line is not enough. The stub tells the agent to look for both, to heed a word from the harness that it left part out, and to read the rest before it acts. The last line names the binary that printed the guide. What each harness was seen to do with the largest guide, 43.7 KB:
    *   Claude Code 2.1.330 gives the agent the first 2 KB and the path of a file that holds the whole output. It does so for any output over about 30 KB, which is the guides of the PR skill and the batch skill, on every run. A headless trial read the file and had the whole guide after two calls.
    *   Codex 0.171.0 delivered all 357 lines, with nothing left out. It also delivered an output of exactly 45,000 bytes whole, made of the same guide's text.
    *   Pi 1.6.0 keeps the last 50 KB or 2,000 lines of a command's output, by its source, so a guide of this size arrives whole. A larger one would lose its start, and the first line is what shows that.
*   **Proposed.** No printed guide is larger than 45,000 bytes, and a test holds that. It is the size that Codex was seen to deliver whole, and it is under what Pi keeps. A guide that outgrows it is split, or the command gains a way to print a guide in parts.
*   **Proposed.** A stub holds four things and no step of the skill:
    *   the frontmatter that a harness reads: the name, the version, the description that makes the skill load, the argument hint, and `allowed-tools` with `Bash(gadfly skills get <name>)` first, so that a run with no one to approve can load the guide;
    *   the command, the two lines that a whole guide has, and the rule that the agent MUST NOT work from memory of an earlier run;
    *   what to do when `gadfly` cannot be reached, which is the next point;
    *   the values that only a file in a harness can give. Claude Code fills `${CLAUDE_PLUGIN_ROOT}`, `${CLAUDE_SKILL_DIR}` and the arguments into a `SKILL.md` as it loads it, and fills nothing into the output of a program. So the stub binds the root, the skill's folder and the arguments, and the guide names them.
*   **Decided.** Every skill needs the binary. A stub stops when `gadfly` is not on `PATH`, and prints the command that installs it. It stops with the command's error when the command fails for any other reason, which covers a binary too old to know `skills get`, one that has no guide of that name, and a harness that refuses the command. The author first kept Alternative N, under which a review ran from the plugin alone: the stubs of six skills told the agent to read a copy of the guide beside them when there was no binary. The author reversed that on 2026-11-21. With the guide in the binary, a run from the copy is a second path through every skill, on a text that can be another version than the binary's. The guides then moved out of the skills' folders, so no copy of a guide sits beside a stub, and a stub tells the agent not to work from a copy of the guide in the plugin's folders.
*   **Proposed.** A guide still names files of the plugin: the flow steps and slot files under `<root>/core/`, the runtime file, the agent contracts, and the references and scripts of its own skill's folder. Those are read from the plugin's folder, as today. So a guide from a newer binary can name a file that an older plugin does not have, and the review then stops with the error that names the file. `gadfly update` installs the binary and the plugin together, and `gadfly doctor` has the row `plugin-version` for a machine where they differ. Stage 7 puts `core/` in the binary, for flavors, and the guide and the material can then come from one place.
*   **Proposed.** A review is recorded under the plugin's version, as before: the PR skill reads it from the stub, which sits with the flow steps and slot files that the review read. When the guide's last line names another version, Coverage says so, with the line `guide: gadfly <version>`.
*   **Proposed.** The binary carries no skill's references and no part of `core/` in this stage, and it has no command that installs a skill: `gadfly update` does that. Orca's command also prints one reference of a guide by name, and a guide with all of them. gadfly's guides read their references from the skill's folder, so it has neither.
*   **Proposed.** The bench runs the path that a person runs. Its scripts build the binary of the commit under test, stamp it with a version that names the commit, and put it first on `PATH`. The dry run passes only when a tool result of the candidate's run holds the last line of that binary's guide. So a run that found no `gadfly` and stopped, or that read the guide of another `gadfly`, fails the dry run. The pilot script makes the same check. A run that fails it, in the pilot or in the dry run, is set aside, so that a later bench run does not score it.

### Versions and releases

*   **Decided.** The binary and the plugin carry one version. One tag releases both.
*   **Proposed.** The binary takes its version from the tag at build time, so no Go file holds a version to bump.
*   **Proposed.** The versions are compared where they are used. At each review, the resolve command compares the plugin's version with its own. It adds a warning to Coverage when they differ, and stops the review when the major versions differ. `gadfly doctor` reports the same.
*   **Decided.** The release that first makes a released skill need the binary is 4.0.0, and from that release every skill needs it. Stage 4 makes the queue skill call the binary, and stage 4b makes every skill load its guide from it. An overlay's top file then changes `supports` from `3` to `4`, which is the one change that an existing overlay's folder needs.
*   **Decided.** The release gate is unchanged. Go code is outside the paths that the gate reads, so a release that changes only Go code needs no new bench pass. While `main` holds a change to the method that no bench pass covers, the gate refuses every release, and a fix to the binary waits for a bench run.

### Exit statuses

All of this subsection is **Proposed**.

*   `0`: the command did what was asked, or the answer is yes.
*   `1`: a check failed, the answer is no, or the command refused. This document calls the last a refusal.
*   `2`: the arguments are wrong.
*   `3`: a fault, such as a program that is missing, a call that failed, or a flavor that breaks a rule.
*   The ported verbs of `gadfly batch` keep the statuses that the scripts have. `gadfly queue` exits 1, with one `pr-queue:` line, when it cannot print the queue, as the script did, and 2 for wrong arguments, as every command of gadfly does. `gadfly sweep --check` is new and follows this table, with the meanings that the precheck subsection gives.

### Flavors

*   **Decided.** A flavor is a team's or an organization's set of material and defaults. Flavors form a hierarchy. A flavor names its parent, and a flavor that names none sits on the default flavor.
*   **Decided.** The default flavor is the baseline that this repository holds: the plugin's skills, the shared method in `core/`, and the agent contracts. It ships with the gadfly CLI. Every other flavor sits on top of it, whether a folder or an extension supplies it.
*   **Proposed.** "Ships with" means two things. The plugin is installed in each harness with the binary, by one installer and at one version, and a review reads the plugin's files. The binary also carries a copy of the review material in `core/`. It uses that copy for three things: to tell whether an override is behind, to show the present text in `gadfly flavor check`, and to write the resolved folder ahead of time. A review reads a folder that was written that way only when its name matches the plugin's own files.
*   **Decided.** A flavor can override what its parent holds. An override is declared in its file and records the parent file that it replaced. A file that has the name of its parent's file and no such record stops the review.
*   **Decided.** When an override's parent file changes, gadfly gives a notice and changes no file.
*   **Decided.** A review of the default flavor alone asks the binary for its guide and for the flavor, and the binary writes nothing for it. The author first decided that such a review needs no binary, and reversed that with Alternative N.
*   **Decided.** The skills ask the binary for what sits on top. The skills and agent contracts that the plugin ships stay fixed.
*   **Decided.** The concept is called a flavor everywhere. The variable is `GADFLY_FLAVOR` and a flavor's top file is `gadfly-flavor.md`. The names `GADFLY_OVERLAY` and `gadfly-overlay.md` keep working.

#### What a flavor can and cannot change

*   **Decided.** A flavor can add or replace a slot file, replace a flow step in `core/references/`, and set a default, which includes the model for a lens tier. The author's answer to "what can a flavor change" was "anything", within what the mechanism below can reach.
*   **Proposed.** A flavor cannot change a `SKILL.md`, an agent contract, a hook or a manifest. A harness loads those itself. So a flavor cannot change when a skill triggers, or what tools an agent has, and the rule that a reviewer is read-only holds for every flavor.
*   **Proposed.** A flavor cannot add a skill. A team ships its own skills as its own plugin.

#### The folder

All of this is **Proposed**.

*   A flavor is a folder with the layout that `docs/overlays.md` gives for an overlay. Its top file has a `name` and a `supports` field, the major version of gadfly that it was written for.
*   The top file has one optional field, `parent`: a path to another flavor's folder, or `extension:<name>`. A relative path starts from the folder of the flavor that names it.
*   Added slot files sit in the slot folders, as now.
*   An override sits at `overrides/<the file's path in the plugin>`, such as `overrides/core/lenses/security.md`. Its frontmatter has three fields: `replaces`, the path of the file that it replaces; `replaces-sha256`, the hash of that file when the override was written; and `replaces-version`, the gadfly version of that file.
*   An override is behind when the recorded hash differs from the hash of the file that it replaces now. In a review, that file is the plugin's. At a terminal, it is the binary's copy. The two agree when the versions agree.
*   A flavor's defaults are in `defaults.json` in its folder. It can default any setting except `flavor` and `update.version`.
*   A flavor is read only from a folder that the settings or a variable names, or that a registered extension supplied, and never from the repository under review.

#### How a review reaches a flavor

All of this is **Proposed**, except where a point says otherwise.

*   A review skill's first step calls one command: `gadfly method resolve --root <the plugin's folder>`. It is the only command that a review calls after it has loaded its guide.
*   With nothing on top of the default flavor, the command prints `flavor: default` and writes nothing. The review reads the plugin's folders as it does today.
*   With a flavor on top, the command writes the `core/` tree in effect into one folder: the default's slot files and flow steps, with each override in place of the file that it replaces, and each added file in its slot folder. It prints that folder's path, the chain of flavors, the model that a flavor sets for a lens tier, and the lines that Coverage copies. The folder also holds a list of each slot's files, and a skill reads that list where it lists a folder today.
*   The folder's name is a hash of its files and of each override's record, so the same chain gives the same folder. A folder that nobody has used for `flavors.keepDays`, seven by default, is removed at the next resolve.
*   The folder is written ahead of time where that is possible: by `gadfly settings set flavor`, `gadfly extension sync`, `gadfly update` and `gadfly flavor resolve`, and by `gadfly sweep` before it launches a review. Those build it from the binary's own copy of `core/`. At a review, the command works out the name again from the plugin's files. When the two copies are the same, the folder is there already and nothing is written.
*   When the folder is missing and cannot be written, the command stops with a fault that names `gadfly flavor resolve`. Codex's sandbox refuses a write outside the working folder, so a review there depends on the folder being written ahead of time.
*   A skill binds two names at its first step. `<root>` is the plugin's folder, for the agent contracts, the runtime files and the scripts in `core/scripts/`. `<core>` is the folder that holds the review material: `<root>/core`, or the `core` folder that the command printed. Every read of a slot file or a flow step goes through `<core>`. The links between flow steps are relative, so they stay inside the folder that the review is reading.
*   The routing script stays in the plugin and is handed `<core>/lenses`.
*   A fault in a flavor exits 3 and names the file, and the review stops, as a review stops today for an overlay that fails its check.
*   **Decided.** When `gadfly` cannot be reached, no review starts: the skill's file stops and prints the install command, as for every skill. So a review's first step has one way to find its material, which is the resolve command. A resolve command that fails, or that the harness refuses, stops the review with its error. No review runs the default flavor because a flavor could not be resolved.
*   Where gadfly itself starts a review, it passes the flavor on. `gadfly sweep` and `gadfly batch launch` set the flavor's variable for the agent, and put the binary's folder first on the agent's `PATH`, as the launch passes `LOUPE_HOME` today.
*   Each review skill's `allowed-tools` names the resolve command and reads of the resolved folder, so that a run with no one to approve can make those calls. A trial confirmed each for Claude Code: without the grant, such a run was refused both commands, and was refused a read of any folder outside its working folder. A second trial showed that the grant reaches a reviewer agent that the skill starts. Pi asks for no approval: a trial run made all three calls. Codex runs a command in its sandbox without asking.
*   The resolved trees are always under `~/.local/state/gadfly/resolved/`, whatever `XDG_STATE_HOME` says, because a skill's grant has to name a fixed path.
*   Where gadfly starts the review, the launch also adds `~/.local/state/gadfly/resolved`, the folder that holds every resolved folder, to the agent's command with `--add-dir`. That opens it to the whole session and to the reviewer agents that the skill starts.
*   Every skill needs the binary for its guide, and its file stops with the install command when `gadfly` is not on `PATH`. The three review skills call the binary once more, to resolve the flavor. `gadfly-pr-queue` runs on `gadfly queue`. `gadfly-review-batch` reads the queue from it, and from stage 5 runs on `gadfly batch` and `gadfly sweep`.

#### The commands that a person calls

All of this is **Proposed**.

*   `gadfly flavor` prints the chain in effect.
*   `gadfly flavor resolve` writes the resolved folder ahead of time.
*   `gadfly flavor check` checks every record, parent and `supports` field, and names each override that is behind. For each one it shows how the default file changed between the recorded version and the binary's version. It fetches the older file from the repository at that version's tag, through `gh`. When it cannot, it says so, names both versions, and shows the override beside the present file. `gadfly doctor` runs the check.
*   `gadfly flavor keep <file>` records that the flavor's maintainer compared the file with the new parent and keeps it. It writes the new hash and version to the override's frontmatter. It is run in the flavor's source, and it refuses a folder that an extension supplied.

#### What this changes in the review method

All of this is **Proposed**.

*   No lens, checklist or recon file is edited. The flow steps and the three review skills change in one way: each `<root>/core/` becomes `<core>/`, except where it names a script.
*   Each review skill's first step gains one sentence, which binds `<core>` as `core/references/slots.md` says. That file holds the procedure.
*   Coverage copies the lines that the command printed, where it writes `overlay: none` today. The first of them starts with `flavor:`.
*   These texts are part of the method, so the release gate asks for a recorded bench pass before a release. The bench runs the default flavor, which is the path that a review takes today.
*   The bench MUST set the flavor's variable to empty, which turns off whatever sits on top, whatever the settings say. It builds the binary of the commit under test, because the candidate's skill loads its guide from it.

#### What the fork carries, and where each piece goes

All of this is **Proposed**.

| Fork piece | Where it goes |
|---|---|
| The overlay's checklists, grounding step and label table | The organization's flavor folder, which its own tool supplies as a registered extension. One line of its top file changes. |
| The hook that sets the overlay, the clone folders and `PR_QUEUE_BIN` | The settings and the flavor's defaults carry the first two. The third is not needed. The organization's managed settings keep `GADFLY_CLONE_ROOT` for `gadfly-review-pr`. |
| The hook that installs loupe | `gadfly doctor --fix`. |
| The hook that blocks writes to GitHub | The public plugin, on by default, for Claude Code. |
| The hook that asks for a review before a pull request | The organization's own managed settings, which can carry a hook. |
| The edit that makes one lens's model a choice | The `lensModels` default in the organization's flavor. |
| The edit that hides lock files from git | This repository's launch script first, as its own commit, and then the Go launch code. |
| The three skills | This repository. They are in the stack already. |
| The rewritten skill prefix | `gadfly bot update` rewrites each automation's prompt. A soul that names the fork's plugin is the owner's to edit. |

### Extensions

*   **Decided.** gadfly has an extension API. An extension is a program that is registered by running `gadfly extension add` on the machine. A person runs it, or the setup of a tool that the person ran.
*   **Decided.** In the first version an extension can do three things: supply a flavor, add checks to `gadfly doctor`, and add its own commands under `gadfly`.

The rest of this subsection is **Proposed**.

*   **Registration.** `gadfly extension add <name> -- <program> [arguments]` records the program and its arguments in `extensions.json`, beside the settings file. Only this command and `gadfly extension remove <name>` write that file. `gadfly extension list` prints it.
*   **What gadfly will run.** gadfly runs a program only when it is in that file. The file is read only from the user's configuration folder, so a repository under review cannot register anything.
*   **The calls.** gadfly starts the program with one more argument, the name of the call. The program prints one JSON object and exits 0. The plan gives each object's fields.

| Call | What the extension prints | When gadfly makes it |
|---|---|---|
| `describe` | Its name, its own version, the version of the API that it answers (`1`), which of the three things it provides, and the name and one-line summary of each command | On `add`, and before every other call |
| `flavor` | The path of a folder that holds its flavor, which it brings up to date first | On `add`, on `gadfly extension sync`, on `gadfly update`, and at the times that `extensions.syncOn` names |
| `checks` | A list of checks, each with an id, a summary, whether it passed, and an `error` and a `fix` line when it did not | On `gadfly doctor` |
| `run <command> [arguments]` | Whatever the command prints. gadfly hands input and output through unchanged and returns the command's exit status. | On `gadfly extension run <name> <command>` |

*   **What an extension's flavor is.** A folder with the layout of the Flavors subsection. It sits on top of the default flavor, as every flavor does. gadfly reads it as it reads any flavor.
*   **When the flavor is refreshed.** **Decided.** gadfly always asks on `add`, on `gadfly extension sync` and on `gadfly update`. An organization's tool can run `gadfly extension sync` whenever it updates itself, and it is the one program that knows when its flavor changed. The setting `extensions.syncOn` adds more times, and holds any of three words:
    *   `precheck`, the default. The daily precheck, `gadfly update --check`, asks first. It runs on each day of the daily schedule and starts no agent, so on a machine that has the bot the flavor is as old as the last such day.
    *   `sweep`. `gadfly sweep` asks before it plans.
    *   `review`. The resolve command asks at a review's first step, when the last answer is older than `extensions.reviewMaxAgeHours`.
*   **A failed refresh never stops anything.** gadfly keeps the folder of the last good answer. It records the failure, which `gadfly doctor` and Coverage show. A failed refresh does not change a precheck's exit status.
*   **Not during a review, by default.** A review reads the folder that the last `flavor` call returned, and Coverage names the time of that call. With `review` in the setting, a review does call the extension and waits for it, up to the call's time limit. Codex's sandbox refuses the write that a refresh needs, so on Codex that setting only adds the failure line.
*   **Where an extension's commands sit.** `gadfly extension run <name> <command>` always works. `gadfly <name> <command>` is a shortcut while no built-in command has that name. A built-in wins. `gadfly doctor` and `gadfly extension list` name each extension whose shortcut a built-in has taken.
*   **Limits.** An extension whose API version gadfly does not know is a fault. Each call but `run` has a time limit, which is a setting, and a call that runs past it counts as a failed call. `gadfly doctor` lists each extension and whether it answers.

## Alternatives Considered

Each entry gives the trade-off that decided it. "Rejected by author" marks a choice that the author made. Entries that answer one question are grouped in a table.

#### Alternative A: Name the binary `gadfly-cli`

*   **Pros**: `gadfly` already names the plugin, the marketplace and the skill prefix, and a second name would keep the binary apart from them.
*   **Cons**: Every prompt, automation, skill step and document would carry the longer name.
*   **Reason for Rejection**: Rejected by author: the binary and the plugin are released as one thing under one version, so one name fits both, and the short name is the one that people type.

#### Alternative B: Keep the fork, with a wider overlay

*   **Pros**: No new mechanism. The fork works today.
*   **Cons**: A three-way merge at each upstream release, and two packages to keep in step.
*   **Reason for Rejection**: Rejected by author: every fix reaches the fork's users late and by hand, and each new team would need a fork of its own.

#### Alternative C: Keep some or all of the scripts, and have the binary run them

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| The binary finds the plugin's scripts and starts them | No behaviour is rewritten, and the scripts' tests stay. | Node, zsh and `jq` stay requirements. Finding the scripts depends on each harness's cache layout, which is Problem 1. | Rejected by author: the binary would not have a stable address for its own code. |
| The binary embeds every script and runs it unchanged | The sweep works from the first release. | A second copy of each script on the machine. Node stays a requirement, and each start costs about 36 ms. | Rejected by author: a binary that needs Node on every machine is not one install. |
| Only the launch script stays zsh, as text inside the binary | The tested script runs byte for byte, which a trial confirmed. The steps for an untrusted pull request are not rewritten. | zsh and `jq` stay requirements of the batch skill. The binary holds two languages. | Rejected by author: one language in the binary and no zsh or `jq` on the machine. Tests on real `git` and two attended launches answer the risk of the rewrite. |
| The Go code prints the scripts' bytes, through a package that copies Node's rules: `internal/jscompat`, with Node's JSON, whitespace, lengths in UTF-16 units and order of two texts, each checked against a recording from Node | A recording checks every byte, and nobody has to judge which difference matters. | About 1,200 lines, with their tests and recordings, that copy another runtime's rules. Once the scripts are deleted, nothing checks those rules, and they are gadfly's to keep. | Rejected by author, after review: a reader parses the JSON and reads it by its keys, and Go's own encoder already gives every recorded byte of the queue. This was the design until the review of the stack. |

#### Alternative D: Leave the batch and queue commands out of this design

*   **Pros**: No code that removes a worktree or a branch is rewritten early.
*   **Cons**: Problems 1 and 2 are about the sweep, and both would stay.
*   **Reason for Rejection**: Rejected by author, who first chose this in the brainstorm and then reversed it: a binary without the sweep would leave the two problems that started the work.

#### Alternative E: urfave/cli as the command framework

*   **Pros**: Smaller, with almost no requirements of its own.
*   **Cons**: loupe's command code and the tests of its commands use cobra. A second framework would mean two ways of writing a command across two tools with the same maintainers.
*   **Reason for Rejection**: Rejected by author: with one framework, command code and its tests can be copied from loupe.

#### Alternative F: viper for the settings

*   **Pros**: It merges flags, variables and files with no new code.
*   **Cons**: It writes back the merged result of every source, and it reports no source for a value.
*   **Reason for Rejection**: Rejected by author: one `set` would copy the defaults and the variables into the user's file, and `gadfly settings` has to say where each value came from.

#### Alternative G: An environment variable that names a command to run for extra context

*   **Pros**: One variable, which Claude Code's managed settings can set for an organization.
*   **Cons**: The variable reaches only what Claude Code starts. It runs a program with no act of registration.
*   **Reason for Rejection**: Rejected by author: a program that a variable names can be set by anything that can set a variable, and a registered extension cannot.

#### Alternative H: Other ways to deliver an update

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| A person runs every update | No release reaches a machine unseen. | A team's machines each wait for a person, and the bot's steps stay old until then. | Rejected by author, who first chose this and then reversed it: the automation is off until its owner turns it on, and the `update.version` setting holds a machine at a release. |
| A list of held releases, or a wait of some days before an unattended install | A bad release could be stopped without a new release. | A second record of which release is current, which someone has to keep. Fixes arrive later. | Rejected by author: the new binary is run before the swap and the previous one is kept, and the rest of the risk is accepted (see Risks and Limits). |

#### Alternative I: Flavors that cannot replace, or that replace with no record

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| Review material that only adds | It is today's rule. No copy of a default file can go stale. | A team that needs a default lens changed has a fork as its only route. | Rejected by author: that route is the fork that this design removes. |
| An optional record of the replaced file | Less to write for a team that overrides one file. | Without the record, gadfly cannot say that the file has changed. | Rejected by author: an override with no record is a fork of one file that nobody is told about. |

#### Alternative J: Other ways to arrange flavors

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| A stack of flavors that the user's settings list | A person composes any set of flavors. | The order lives on each machine. | Rejected by author: two machines with the same flavors could review differently. A flavor that names its parent gives one order everywhere. |
| A parent found by place, with a child's folder inside its parent's | No field to write. | It works only inside one owner's folder. | Rejected by author: an organization's tool replaces its folder whole, which would remove a team's child flavor. |

#### Alternative K: Keep the word "overlay" for the whole concept

*   **Pros**: The variable, the top file and the Coverage line of every review already use it.
*   **Cons**: It names a folder that is laid over the core, and not a set with a parent and a place in a hierarchy.
*   **Reason for Rejection**: Rejected by author: one word for the concept, with the old names still accepted so that an overlay that exists keeps working.

#### Alternative L: A design for the commands only

*   **Pros**: A shorter design that can be finished and built sooner.
*   **Cons**: The settings, the way a review finds a flavor, and the launch that passes the flavor on are shared by the commands and the flavors.
*   **Reason for Rejection**: Rejected by author: a design of the commands alone would fix those three shapes before the flavor's needs were known.

#### Alternative M: Other ways for a review to reach a flavor

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| A generated copy of the plugin, installed in each harness | No skill text changes. A review needs no binary. | Every change to a flavor needs the copy installed again, and a running session keeps the old one. A flavor could remove the rule that a reviewer is read-only. | Rejected by author: a flavor must not be able to change a skill or an agent contract. |
| Patch the overridden files inside each harness's plugin cache | No skill text changes, and no second copy. | A harness that refreshes its cache undoes the patch with no message. Three harnesses have three layouts. | Rejected by author: a review could lose a flavor with no sign. |
| The binary writes the folder ahead of time, and no skill calls it | No command runs during a review. | The folder is as old as the last time something resolved it, and a review cannot tell. | Rejected by author: the skills ask the binary, so the folder is resolved at the review. |
| The variable alone names the flavor, with no `flavor` setting | With the variable empty, a review calls no command. | A flavor chosen with `gadfly settings`, or supplied by an extension, would have to be copied by hand into each harness's settings. | Rejected by author: that is the setup on each machine that G4 removes. |
| A call to the binary before every read of a slot or a flow step | Each call only reads. | A missed call reads the default file with no error, while Coverage reports the override. | Not adopted: it was the first form of this design, and a trial showed that one resolved folder removes the fault. |

#### Alternative N: Other answers when the binary cannot be reached

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| Every review skill needs the binary | One path through each skill. | A person who installs the plugin alone cannot run a review. | Adopted. The author first rejected it, because the default flavor is complete in this repository, and reversed that on 2026-11-21, when the skills' guides moved into the binary. |
| With no flavor set, a review runs from the plugin alone | A person who installs the plugin alone can run a review. | Two paths through each skill. With the guides in the binary, the second path follows a copy that can be another version. | Rejected by author on 2026-11-21. It was the first decision, and stage 4b first built it. |
| With a flavor set, run the default flavor alone | A review never stops for a missing program. | A team's flavor is skipped with no error. | Rejected by author: every user of the fork would be in this position on the day of the switch. |
| With a flavor set, the skill reads the flavor's folder itself | A plain flavor works without the binary. | The skill keeps two ways of finding material. | Rejected by author: a flavor with an override would be read wrongly by the second way. |

#### Alternative O: A precheck that skips the run on a fault

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| Skip at once | A fault costs no model turn. | A fault looks the same as an idle hour. | Rejected by author: an expired login could stop every sweep for days with no message. |
| Let the same fault through once a day, and skip the other hours | A lasting fault costs one turn a day. | A precheck that is only slow drops the sweep to once a day. The rule needs a meaning for "the same fault" and for "a day". | Not adopted: it was the first form of this design, and it takes back the author's rule from the second hour. |

#### Alternative P: Two versions, one for the binary and one for the plugin

*   **Pros**: A fix to the binary ships when it is ready, whatever the state of the bench.
*   **Cons**: Every pair of versions raises the question of whether they work together, and the plugin would have to state the oldest binary that it accepts.
*   **Reason for Rejection**: Rejected by author: with one version the question has one answer for each release, and the resolve command checks it at each review.

#### Alternative Q: Other shapes for an extension

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| An extension that answers a review's calls itself | An answer can be computed at the moment of the review. | gadfly cannot check what a program returns. A slow extension would stop every review. | Rejected by author: an override's record would depend on the extension. |
| An extension that only supplies a flavor | The smallest contract: two calls. | An organization's own checks and commands would stay outside gadfly. | Rejected by author: the organization's tool already has checks that belong in `gadfly doctor`. |

#### Alternative R: The bot's text as a copy that gadfly rewrites

*   **Pros**: A person who opens the automation in Orca sees the steps.
*   **Cons**: gadfly would have to find its own parts inside a soul file that the bot's model also rewrites, and keep a hash and a stored copy of each part.
*   **Reason for Rejection**: Rejected by author: a prompt that points at the binary leaves two short strings to keep in step, and not the steps themselves.

#### Alternative S: `gadfly doctor` with nobody watching

The brainstorm's review advised against both. The author did not rule on them, and the design follows the advice.

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| `gadfly doctor` as an Orca precheck | A broken machine would start no agent. | Any failure of a precheck is recorded as a skip. | Not adopted: the skip hides the fault that `doctor` exists to show. |
| `doctor --fix` with no terminal attached | A machine could repair itself. | loupe's installer changes plugin settings in three harnesses. | Not adopted: an install that stops halfway with nobody watching leaves a machine that nobody knows is broken. |

#### Alternative T: Other places for a skill's text

| Option | Pros | Cons | Reason for rejection |
|---|---|---|---|
| The whole text stays in `SKILL.md` | No call before a skill starts. A skill needs no binary. | The text is the plugin's version, and the commands that it names are the binary's. | Rejected by author: the author asked for Orca's model, in which the skill's file only points at the binary. |
| Only the queue skill and the batch skill are stubs | The two skills that call the binary get its guide, and the review skills do not change. | Two kinds of skill file, and a rule for which is which. | Rejected by author: the author asked for every skill. |
| The guide in the skill's folder, beside the stub, which sends the agent to it when there is no binary | A person who installs the plugin alone can run a skill. The package check and the release gate read the guide with no change. | Two paths through each stub, and a copy that can be another version than the binary. | Rejected by author: it was built first. The second path went when Alternative N was reversed, and the guides then moved to a folder of their own. |
| A `SKILL.md` that a person writes, in the form of the others | No script, and no step in the check. | Seven copies of one text, which drift apart, and a new skill starts from a copy. | Rejected by author: Orca writes its stubs with a script, and gadfly does the same. |
| The binary also prints each reference and each file of `core/` | A guide and all that it names would be one version. | The slot folders are listed as folders, a flavor adds files to them, and the routing script is run from the plugin. | Not adopted in this stage: stage 7 puts `core/` in the binary for flavors, and that is where this belongs. |
| The binary fills the values in, from flags | The guide would name no value that the stub has to bind. | The agent would pass a path and the arguments on a command line, where a quote in an argument breaks the command, and `allowed-tools` could not name the command exactly. | Not adopted. |

## Risks and Limits

Each entry names what can go wrong, and what limits it. "Accepted" means that the design does nothing more.

**The update**

*   **A release with a defect reaches every machine that turned the daily automation on, on its next scheduled day.** The new binary is run before the swap, the previous one is kept and put back when the installed one fails, and `update.version` holds a machine at a release. A defect that those runs do not show is accepted. Its fix is a new release, which waits for a bench run while `main` holds a method change that no pass covers.
*   **The checks show less than where a release came from.** The checksum shows that the download is whole. The Developer ID covers macOS only. No release has an attestation while the repository is private. The plugin is not verified, because each harness installs it from a git tag with its own command. Accepted, with the rule that a machine which has seen an attestation refuses a release without one.
*   **No rollback reaches before the first release that carries an archive.** Before that release, the earlier plugin is installed with the harness commands in `docs/install.md`.

**The skills' guides**

*   **A guide from a newer binary names a file that an older plugin does not have.** The guide is the binary's, and the flow steps, slot files and references are the plugin's. The review stops with the error that names the file. `gadfly update` installs both together, and `gadfly doctor` reports a plugin at another version. Accepted until stage 7.
*   **A harness cuts a long guide short.** Each harness limits what a command may print to the model, and each keeps a different part: Claude Code the start, Pi the end, and Codex both ends. A printed guide has a first and a last line of its own, and a stub tells the agent to read the rest when either is missing or the harness says that it left part out. In Claude Code the two largest guides are cut on every run, and the agent reads the rest from the file that the harness names, which costs one more call. A cut that keeps both ends shows only in the harness's own words, and no size that is cut that way was seen: a test keeps every guide under what Codex and Pi deliver whole. An agent that ignores the rule works from part of a guide. Accepted.
*   **An agent's shell finds another `gadfly` first.** A shell profile can put a folder in front of `PATH`. The agent then follows the guide of the binary that it will also run, which is the intent. For the bench it would be the wrong guide, so the dry run fails unless the run read the guide of the binary that the bench built.
*   **Every skill now makes one more call before it starts, and reads about 200 more words.** The call reads the binary alone and prints at once. Accepted.
*   **A copy of a guide in the plugin's folders can be read in place of the binary's guide.** The guides' folder ships with the plugin in a harness that copies the whole repository, as Claude Code does. No stub names it, and each one tells the agent not to work from such a copy. The file that a harness keeps a long output in is another matter: it holds what the binary printed, and a stub sends the agent to it. An agent that does follows the plugin's version of the text, which is what every skill did before this stage. Accepted.
*   **A machine with the plugin alone runs no skill.** A harness's marketplace installs the plugin and no binary. Each skill's file then stops and prints the command that installs gadfly. Accepted, by the author's decision on Alternative N.

**The sweep and the bot**

*   **A `gadfly` that Orca cannot find skips every run, with no message.** `gadfly bot setup` writes the binary's full path into each precheck, and `gadfly bot status` counts the skipped runs. A binary that is moved afterwards is skipped until `gadfly bot update` runs, and `docs/bot.md` says to run it after such a move. `setup` and `update` from a build that is no release say that the automations now run that build, because `gadfly update` never replaces it. Accepted.
*   **A precheck that cannot find `orca` lets every hour run.** In a trial, the `PATH` that Orca gave a precheck did not hold `orca`. `gadfly bot setup` records where the programs are, and the precheck looks there. If a program moves afterwards, each sweep hour starts an agent, as it does today, until `gadfly bot update` runs. `gadfly bot status` names the program. Accepted.
*   **A fault costs a model turn each sweep hour while it lasts.** That is what every hour costs today. Accepted.
*   **A precheck that runs out of time lets a run go ahead that may find nothing.** The parts of the precheck took about 15 seconds on a queue of 47 pull requests, against a default limit of 45. The whole command is timed in the sweep stage.
*   **The two faster ways to check can skip an hour that had work.** `sweep.checkChangedOnly` and `sweep.checkLightQuery` each trust a smaller question than the sweep asks. Both are off by default, and each falls back to the full check when its answer is not certain. A person who turns one on accepts the rest.
*   **An hour whose sweep would only report is skipped.** That is an hour where unread reviews hold the sweep back. `gadfly queue` shows the queue on request. Accepted.
*   **gadfly cannot make the bot.** Orca lets only a bot's own chat propose a new one. The owner makes the bot by hand, with the values that `gadfly bot print setup` gives, and `gadfly bot setup` adopts it.
*   **A bot whose session cannot reach the binary has no steps.** The sweep could not run there either. The bot says so in its chat.

**The launch code**

*   **The Go launch code rewrites the steps that guard an untrusted pull request.** Git hooks are turned off by one option on the command that moves the tree to the pull request's head. A trial showed what each mistake does: git refuses the option in the wrong place and moves nothing, but a launch that leaves the option out runs the hooks and reports no error. The tests run the real path on real `git` with planted hooks, and a person attends one real launch of each kind before the stage lands. What Orca itself does is first seen in those launches.
*   **The terminal's command is shell text.** One function quotes every value, and a test runs the result in three shells with hostile values.
*   **The port keeps two faults that were read in the scripts and not run.** The launch can exit after the agent has started, and a nudge that was sent can go unrecorded. See Future Improvements.

**Flavors and extensions**

*   **A flavor can replace any flow step, the verification panel's included.** Coverage names each replaced file, so a reader of the review sees it. No bench run measures a flavor. Accepted by the author.
*   **A review on Codex cannot write the resolved folder.** Its sandbox refuses a write outside the working folder. The folder is written ahead of time, and a review that finds it missing stops with the command that writes it. Two real runs in Codex confirmed the sandbox's behaviour.
*   **The trials of approvals used small models and one version of each harness.** In Claude Code, a skill's grant opened the two commands and the resolved folder to the session and to an agent that it starts. That version had no tool for listing a folder, so the resolved folder carries its own list of files.
*   **An override is kept against one release.** A machine on another release reports it as behind when that release's file differs.
*   **The binary and the plugin can differ on a machine.** A harness's marketplace can update the plugin alone, a plugin install can fail for one harness, and a session can be older than an update. The resolve command warns at each review and stops when the major versions differ.
*   **An extension is a program with the user's rights.** Registering one is an act of trust in whoever wrote it. gadfly runs only a registered program, gives each call a time limit, and makes no call during a review unless `extensions.syncOn` holds `review`. Accepted.
*   **With `review` in `extensions.syncOn`, a review waits for the extension.** A slow extension delays every review by up to the call's time limit. The setting is off by default.
*   **The extension API is designed against one extension.** Each change to a call needs a new API version.
*   **Codex takes no model for one lens tier from a flavor.** Its launcher reads its own table.

**The package**

*   **The hook that blocks writes to GitHub covers Claude Code only.** Codex and Pi have no such hook. When the hook cannot run, it says so and allows the call. It reads the command's text, so it does not see a command that is built from a variable or handed to `bash -c` or `xargs`, and it covers the `gh` command groups that the plan lists and no others.
*   **Two limits of today's scripts stay.** The queue stops when one search returns more than 100 results, and a plan stops at 1,000 open pull requests. The scripts' contracts describe both.
*   **The side-by-side dry run rewrites plan files that a real sweep reads.** Accepted for the comparison of CUJ 8.

--------------------------------------------------------------------------------

## Non-Functional Requirements

### Security and privacy

*   **No shell parses a command line that gadfly builds,** except the terminal's command, which "Calls to other programs" describes.
*   **Nothing is read from the repository under review.** The settings file, `extensions.json` and a flavor are read from the user's configuration folder, from a folder that the settings or a variable name, or from a folder that a registered extension returned.
*   **As an extension, gadfly runs only a program that `gadfly extension add` recorded.**
*   **An update MUST pass the three checks** of the `gadfly update` subsection.
*   **The signing secrets MUST exist only in the `release` environment** of the release workflow, so that a build of a branch cannot read them.
*   **No organization's name in this repository, beside the project's own.** A flavor, an extension and the settings carry what belongs to one organization. The Go code and its fixtures use the names `acme` and `octo-`, as the queue skill's fixtures do.
*   **A review posts nothing.** The plugin MUST ship the hook that stops a reviewer agent from writing to GitHub. The plan gives its rules.

### Performance

*   `gadfly sweep --check` gives up after `sweep.checkSeconds` and exits 0. It stops at the first work that it finds, and looks up pull requests several at a time. On the measured queue that puts the slowest case near 16 seconds.
*   An hour with nothing to do spends no model turn (G2).
*   A review makes two calls to `gadfly`. The first prints its guide, and reads the binary alone. The second is at the guide's first step, with or without a flavor on top. That call starts no other program, unless `extensions.syncOn` holds `review`, when it can wait for the extension. Otherwise, for a chain of three flavors it MUST return within one second. A trial resolved 57 files in about 10 ms.
*   The check for a newer release runs at most once in `update.noticeHours`, 24 by default. It runs after the command's own output, with the limit of `update.noticeSeconds`, two by default, and prints nothing when it fails.

### Rollout and rollback

*   **Each stage lands when it passes,** as the Delivery subsection says. A ported command lands only after its comparison.
*   **The first install** is one command. While the repository is private it needs `gh`: `gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh`. Skills print it when they stop for a missing binary. Once the repository is public the command takes loupe's form, with `curl` in place of `gh`, and the script stays as it is.
*   **Every machine needs the binary before it takes the plugin of 4.0.0.** Without the binary, each skill stops and prints the install command. A plugin that is updated through a harness's marketplace alone gets no binary.
*   **The two versions MUST NOT run a real sweep on one machine.**
*   **Rollback of a release.** Set `update.version` to an earlier release that carries an archive, and run `gadfly update`. It installs the binary and the plugin at that tag.

--------------------------------------------------------------------------------

### Additional Resources

*   The two concepts briefs of the brainstorm, and the reports of the review of this design's first form. They are local working files and are not committed.
*   loupe, the sibling CLI that this design copies its build and release from: the repository `secondshift-labs/loupe` at the tag `v0.26.0`. The plan states each value that it takes from there.
*   This repository's [AGENTS.md](../../AGENTS.md), [docs/overlays.md](../overlays.md), [docs/releasing.md](../releasing.md), [docs/install.md](../install.md) and [bench/README.md](../../bench/README.md).
*   The contracts of the code that becomes Go: [the batch modules](../../skills/gadfly-review-batch/scripts/lib/EGM.md), [the batch scripts](../../skills/gadfly-review-batch/scripts/EGM.md) and [the queue scripts](../../skills/gadfly-pr-queue/scripts/EGM.md).
*   Orca's own description of its commands, which `orca agent-context --json` prints, and the help of `orca automations create` and `orca bot create`.
*   GitHub's documentation on which plans offer artifact attestations to a private repository: [GitHub security features](https://docs.github.com/en/code-security/getting-started/github-security-features).

**Trials behind this design.** Seventeen throwaway trials ran before this form of the design was written. Their code is not kept. The first five ran none of the real `orca`, `gh`, `claude` or `loupe`. The others ran real programs: `claude` and Pi with no one to approve, on small models; reads of the queue and of Orca's lists; two throwaway Orca automations, which were removed, and of which one ran once and was stopped by its precheck before any agent started; a throwaway plugin with a stand-in for `gh`; and the gadfly plugin installed into Codex and Pi from a checkout and removed.

| What was tried | Result |
|---|---|
| The launch script from Go, as zsh text run with `zsh -c` | The same output as the script in 17 of 17 dry-run cases. 86 ms a run, of which four `jq` starts take about 60 ms. |
| The launch script as a Go port, dry-run path only | The same output in 28 of 29 cases. 15 ms a run. A Go function that wraps a value in single quotes passed every tested value through zsh, bash and `sh`. zsh's own quoting cannot be copied byte for byte for all non-ASCII text. |
| Node logic against a Go port, 160 cases | 158 results byte-identical. Start with the code loaded: 2.8 ms against 36.3 ms. One pass: 31 million instructions against 476 million, and 3.4 MB against 19.7 MB at peak. Two thousand passes in one process: 1.0 s against 2.6 s. |
| One resolved folder for a flavor | The routing script saw an added lens and an overriding lens, and not the replaced one. All 16 relative links in `core/references/` stay inside `core/`. A changed parent file was reported. About 10 ms for 57 files. |
| Bare start of a process | An empty Go binary 2.4 ms, `zsh -c` 4.2 ms, Node 28.6 ms. |
| `allowed-tools` in a Claude Code run with no one to approve | Without the skill's grant, both of a review's calls were denied. With it, both ran. The rule for the read of the variable had to be the exact text of the command. |
| Reads outside the working folder, in a Claude Code run with no one to approve | Refused by default, for a folder under the home folder and for a plugin's own folder that was loaded from a path. Allowed with a `Read` rule in the skill's `allowed-tools`, and with `--add-dir`. |
| The git option that turns hooks off | Before the subcommand, no hook ran. After it, git refused the command and moved nothing. Left out, the hooks ran with no error. Hooks also run when a worktree is created at the base. A `git checkout` of one file runs the `post-checkout` hook, and marking a file does not. |
| GitHub's answer for the attestations of a digest, on this repository | 404, which is its answer for none. |
| The precheck's calls on a real queue of 47 pull requests | The queue 11 to 14 s, Orca's lists 0.3 s, one pull-request lookup 0.45 s. |
| A skill's grant and an agent that the skill starts, in Claude Code | The agent's read of the granted folder succeeded. With no grant it was refused, and `--add-dir` also opened it. That run had no tool for listing a folder. |
| The hook that blocks writes to GitHub, in a reviewer agent of a throwaway plugin, with a stand-in for `gh` | Inside the agent, `gh pr comment` was denied and `gh pr view` ran. The hook's input named the agent as `<plugin>:reviewer`. In the main session the input had no such field, and the same write ran. The `verifier` and `codebase-reviewer` names and the hook's other rules were not tried. |
| An Orca automation, edited | Created turned off with `--disabled`. An edit of the prompt and the precheck left the schedule, the state and the time zone as they were, and reset the precheck's time limit to 60 seconds. |
| What Orca gives a precheck | The bot's folder as the working folder, and a command with arguments ran as written. The `PATH` held `gh`, `git` and `claude`, and did not hold `orca`. The run that the precheck stopped has the status `skipped_precheck` and the error "Precheck exited with code 1." |
| A bot offered to Orca from a terminal | Refused, from a plain terminal and from an Orca agent's terminal, with "Run this from a bot's chat." |
| Codex 0.171.0, its sandbox alone and two real runs | A command ran a program on `PATH` and read a folder outside the working folder. A run with no one to approve asks for no approval, and its sandbox is read-only unless told otherwise, so every write was refused. In the workspace mode a write to the working folder and to the temporary folder was allowed, and a write under `~/.local/state` was refused until the folder was added with `--add-dir`. `codex plugin list --json` gives each plugin's `version`. |
| Pi 1.6.0, one run with no one to approve | It ran the resolve command, read the variable and read a folder outside the working folder, with no approval asked. `pi list` prints a package's source, which holds the tag. |

The machine was busy during the timed runs, so wall times carry noise. A real launch takes seconds in `git`, the repository's setup and Orca, which no trial measured.

### Future Improvements

*   **Fix the two faults that the port keeps,** each with its own test, after the batch stage lands.
*   **Close the two gaps that are left for an untrusted pull request.** Stage 5 turns git's hooks and its file monitor off for every git call that the launch and the sweep make in a review's tree, and for the agent and every command that it starts. Two things on the machine are outside that. A mise setting that trusts a folder above the worktree (`trusted_config_paths`) still trusts the pull request's mise config, which a row of `gadfly doctor` could report. And any other program that runs git in the worktree runs outside the agent, with hooks on: a shell prompt in the terminal's folder is one, and Orca would be one if it reads the status of its worktrees with git. To close that, the worktree itself would have to carry the two settings, which git allows through a config file for one worktree once the clone turns that extension on. That changes the user's clone, so it is a decision of its own.
*   **Have the release gate read `hooks/`.** The hook runs inside every reviewer agent, and a change to it needs no bench pass today.
*   **Leave the three pull-request skills out of the release gate,** as it leaves the batch skill out. The bench never runs `gadfly-pr-queue`, `gadfly-pr-feedback` or `gadfly-pr-description`.
*   **Have `gadfly-review-pr` ask the binary for the clone folders,** so that the `cloneRoots` setting reaches it.
*   **A check for known vulnerabilities** in the Go dependencies, as loupe runs each week.
*   **A flavor that adds a skill,** and a second flavor that gadfly ships.
*   **A batch that launches Codex or Pi agents.** Orca can run both, and the launch code starts `claude` today.
*   **A bench run of a flavor,** once the bench is something that others can run.
*   **The audit for a public repository.**

--------------------------------------------------------------------------------

## Detailed Implementation Plan

The work is eight stages. Each stage is one pull request in the stack, on top of the pull request that holds this design. These rules hold for every stage:

*   The Go module is `github.com/secondshift-labs/gadfly`, on Go 1.27.4. It needs cobra 1.10.2, `golang.org/x/term` 0.48.0, `golang.org/x/sys` 0.50.0, bubbletea 2.1.1, bubbles 2.2.1, lipgloss 2.1.0, colorprofile 0.4.3 and `charmbracelet/x/ansi` 0.11.9, which are loupe's versions, and nothing else outside the standard library.
*   Each Go file that holds logic has a test file beside it, with the same name and the ending `_test.go`. `cmd/gadfly/main.go` and a program under `testdata/` have none. Each stage ends with the cases that its tests MUST hold.
*   Each new code folder gets an `EGM.md` contract in the stage that creates it. A stage that changes what a folder offers updates that folder's contract.
*   A stage that deletes or moves a file that this design links to changes the link in the same commit.
*   `mise run check` MUST pass at each commit, and each commit subject is a Conventional Commit.
*   Text differences are printed by `git diff --no-index`.
*   Each new command's output is written down in the command reference in the stage that adds the command, and a test holds one recorded example of it. The reference was `docs/cli.md` until stage 5, and is the guide of the skill `gadfly-cli` from then on, `skill-guides/gadfly-cli.md`. An entry of a later stage that names `docs/cli.md` means that guide.
*   A stage that adds or changes a row of the checks table changes the Requirements table of `docs/install.md` in the same commit, because the test of entry 13 compares the two.

### The settings keys

Each key's default is the value that the design or the script has today.

| Key | Type | Check | Variable | Default |
|---|---|---|---|---|
| `flavor` | text | a folder that exists, or `extension:<name>` | `GADFLY_FLAVOR`, then `GADFLY_OVERLAY` | none: the default flavor alone |
| `cloneRoots` | list of text | none; a relative entry is taken as the script takes it | `GADFLY_CLONE_ROOT`, separated by colons, then `REVIEW_BATCH_CLONE_ROOT` | none |
| `orgs` | list of text | each matches the login pattern of the queue script | `GITHUB_ORGS`, separated by spaces | none |
| `lensModels` | object: harness, then tier, then model | harness is `claude` or `pi`; tier is `default` or `second-opinion` | none | none: each harness's own table |
| `queue.exclude` | list of text | each is one search qualifier, `name:value`, with no dash before it, no backslash and no comma | none | `author:app/dependabot` |
| `batch.max` | whole number | at least 1 | none | 4 |
| `batch.reviewCommand` | text | not empty | `REVIEW_BATCH_REVIEW_CMD` | `/gadfly:gadfly-review-pr` |
| `batch.loupeCommands` | list of text | none | `REVIEW_BATCH_LOUPE_CMDS`, separated by commas | the two forms of the default review command |
| `batch.ticketProjects` | list of text | each is made upper-case | `REVIEW_BATCH_TICKET_PROJECTS`, separated by spaces or commas | none |
| `batch.confirmSeconds` | number, which can be a fraction | above 0 | `REVIEW_BATCH_CONFIRM_S` | 600 |
| `batch.orcaSeconds` | number, which can be a fraction | above 0 | `REVIEW_BATCH_ORCA_TIMEOUT_S` | 60 |
| `batch.closeGraceSeconds` | number, which can be a fraction | above 0 | `REVIEW_BATCH_CLOSE_GRACE_S` | 60 |
| `batch.closeDeadlineSeconds` | number, which can be a fraction | above 0 | `REVIEW_BATCH_CLOSE_DEADLINE_S` | 1800 |
| `batch.startGraceSeconds` | number, which can be a fraction | above 0 | none | 180 |
| `batch.deadlineSeconds` | number, which can be a fraction | above 0 | none | 3600 |
| `batch.cleanupIdleSeconds` | number, which can be a fraction | above 0 | none | 3600 |
| `batch.limitHoldSeconds` | number, which can be a fraction | above 0 | none | 18000 |
| `sweep.checkSeconds` | whole number | below `bot.precheckSeconds` | none | 45 |
| `sweep.checkParallel` | whole number | 1 to 16 | none | 6 |
| `sweep.checkChangedOnly` | true or false | none | none | false |
| `sweep.checkLightQuery` | true or false | none | none | false |
| `bot.name` | text | not empty | none | `Gadfly Reviewer` |
| `bot.project` | text | not empty | none | `code-reviews` |
| `bot.projectFolder` | text | a folder | none | `~/orca/projects` |
| `bot.sweepName` | text | not empty | none | `gadfly review sweep` |
| `bot.dailyName` | text | not empty | none | `gadfly daily update` |
| `bot.sweepSchedule` | text | five cron fields | none | `0 9-17 * * 1-5` |
| `bot.dailySchedule` | text | five cron fields | none | `30 8 * * 1-5` |
| `bot.precheckSeconds` | whole number | from 1 to 600, which is what Orca takes, and above `sweep.checkSeconds` and `update.checkSeconds` | none | 60 |
| `bot.precheckPath` | list of text | each is a folder | none | none: the folders that `gadfly bot setup` recorded |
| `bot.statusRuns` | whole number | at least 1 | none | 50 |
| `update.version` | text | `X.Y.Z`, with or without a leading `v` | none | none: the latest release |
| `update.notice` | true or false | none | none | true |
| `update.noticeHours` | whole number | at least 1 | none | 24 |
| `update.noticeSeconds` | whole number | at least 1 | none | 2 |
| `update.lockWaitSeconds` | whole number | 0 or more | none | 60 |
| `update.checkSeconds` | whole number | below `bot.precheckSeconds` | none | 45 |
| `update.harnesses` | list of text | each is `claude`, `codex` or `pi` | none | each one on `PATH` |
| `update.attestation` | text | `when-present` or `required` | none | `when-present` |
| `flavors.keepDays` | whole number | at least 1 | none | 7 |
| `extensions.syncOn` | list of text | each is `precheck`, `sweep` or `review` | none | `precheck` |
| `extensions.reviewMaxAgeHours` | whole number | at least 1 | none | 24 |
| `extensions.syncWarnDays` | whole number | at least 1 | none | 7 |
| `extensions.describeSeconds` | whole number | at least 1 | none | 5 |
| `extensions.checksSeconds` | whole number | at least 1 | none | 30 |
| `extensions.flavorSeconds` | whole number | at least 1 | none | 120 |

A flavor's `defaults.json` can set any key except `flavor` and `update.version`. Stage 2 creates the whole table. A value of the `lensModels` object is set one at a time, as `lensModels.<harness>.<tier>`. `set` and `unset` accept that path, though it is not a row of the table. `set` with a key and no value writes an empty list for a list key. A variable that is set and empty keeps the meaning that the script gives it. For three it is a value, and it wins over the file: the flavor's variable (the flavor is off), `REVIEW_BATCH_LOUPE_CMDS` (an empty list, so no review command counts as writing loupe runs) and `GADFLY_CLONE_ROOT` (no folder comes from the variable, and the older variable is not read). For every other variable it counts as not set, and the next source gives the value.

### The files that gadfly keeps

Each is one JSON object. Each but `settings.json` has a `version` key, which is 1. A binary ignores a key that it does not know, with a warning, so that an older binary can read a file that a newer one wrote.

| File | Where | Keys |
|---|---|---|
| `settings.json` | the configuration folder | the settings keys above |
| the batch's files | `/tmp` and the batch's state folder | the plan, `sweep-state.json`, `sweep.lock` and `close-session.log`, as the scripts keep them, with no `version` key. The state file gains four keys after the script's: the reviews that the sweep kept, what it said today, when it read its queue, and how many reviews it left for a later launch or a later sweep to start. |
| `extensions.json` | the configuration folder | `extensions`: a list of objects with `name`, `program` and `args` |
| `update.json` | the state folder | `attested` (true or false), `badTags` (a list), `checkedAt` (a time) and `latest` (a tag) |
| `bot.json` | the state folder | `bot` (a name), `automations` (an object with the ids under `sweep` and `daily`) and `tools` (an object with the folder of each of `orca`, `gh`, `git` and `loupe` that was found) |
| `extensions/<name>.json` | the state folder | `path`, `syncedAt`, `extensionVersion`, and `triedAt` and `lastError` for a refresh that failed |
| `resolved/<id>/manifest.json` | `~/.local/state/gadfly/`, always | `id`, `chain` (a list of objects with `name` and `folder`), `files` (a list with `path`, `slot`, `from` and `sha256`) and `overrides` (a list with `path`, `flavor`, `replacesSha256`, `replacesVersion` and `behind`) |

### The listed differences from the scripts

| Where | The scripts | The Go version | Why |
|---|---|---|---|
| The launch, dry-run: the terminal's command | Values quoted by zsh with backslashes | Values in single quotes, with each single quote and each backslash in double quotes of its own | One Go function, whose output sh, bash, zsh and fish read the same way. fish reads a backslash inside single quotes as an escape |
| The terminal's command of an untrusted pull request | Marks the lock files, and then starts `claude` | Starts with `env GIT_CONFIG_COUNT=2 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null GIT_CONFIG_KEY_1=core.fsmonitor GIT_CONFIG_VALUE_1=false`, and marks nothing: the launch marks the lock files itself, before the terminal starts | The agent's own git calls ran the hooks of the pull request. A lock file's name is the pull request's choice, so it reaches no shell |
| git calls inside a review's worktree or a subagent's tree | `-c core.hooksPath=/dev/null` on the five calls of entry 66a | `-c core.hooksPath=/dev/null -c core.fsmonitor=false` on every call, and `--literal-pathspecs` on the restore of lock files | `status` and `ls-files` run the program that `core.fsmonitor` names, and a file's name can be a pathspec |
| The launch: a broken answer from Orca | A parse error from `jq` can reach stderr | No such line | The answer is parsed in Go |
| The first line of each `preflight` | Holds `node <version>` | Holds `gadfly <version>` in that place | No Node |
| The queue's `preflight` line | Ends "(from the GITHUB_ORGS env var)" | Ends with the source that supplied the value: "(from the GITHUB_ORGS env var)", "(from the settings file)" or "(from the flavor <name>)" | The value has three sources |
| Help | `pr-queue` prints its header comment. `review-batch` has no help. | cobra prints help for `--help` | The framework prints it |
| The queue's command line | `reviews`, `mine` and `all` print JSON, and `report [reviews, mine or all]` prints markdown. No verb prints the help. A wrong word is one `pr-queue:` line with status 1. | `gadfly queue [requested, mine or all] [--format markdown or json]`. No word means `all`, and no flag means markdown. A wrong word or flag is a usage error with status 2. | The section and the form are two choices. The command line is gadfly's own, and what it prints is the script's |
| The queue's JSON | Written by `JSON.stringify` | Written by Go's own encoder, with the same keys in the same order. `<`, `>` and `&` are written as they are, and the line separators U+2028 and U+2029 as escapes | Go's own rule. A reader parses the JSON, and both forms parse to the same text |
| The width of a line in the queue's report | At most 80 UTF-16 units, so that a character outside the first plane, such as an emoji, counts as two | At most 80 characters | Go's own rule. The report is read as markdown, where neither count is a width on a screen |
| Whitespace at the ends of a title in the queue, and after the prefix of a Conventional Commit | JavaScript's set, which holds the byte-order mark and not U+0085 | Go's set at the ends, which holds U+0085 and not the byte-order mark. After the prefix, the ASCII whitespace | Go's own rule |
| The order of the queue's pull requests where two tie | The keys are ordered by `sort -u`, in the machine's locale | By bytes, on every machine | A locale's order cannot be reproduced |
| What the queue leaves out | The pull requests of Dependabot, fixed in both searches | The setting `queue.exclude`: a list of search qualifiers, each negated in both searches, with `author:app/dependabot` as its built-in value. `--exclude` adds one for a run. | A standing rule belongs in the settings. A machine that sets nothing sends the script's searches |
| A pull request with no commit, among the reviews | Ordered as if its head were the first day of 2000 in the machine's zone, which is what `Date.parse(0)` gives | The same day in UTC | The result must not depend on the machine's zone |
| The sweep report: times | The machine's locale decides the form | `2006-01-02 15:04` in local time, with the zone's name | Locale output cannot be reproduced |
| A prompt line cut inside an emoji | Half a character is printed | The cut falls before the emoji | A Go string holds whole characters |
| The order of pull requests whose names hold non-ASCII text | Node's locale order | Order by code point | The port follows Node's order for ASCII text only |
| Messages that quote the runtime's own error text | Node's wording | Go's wording | The text comes from the runtime |
| The four messages that name `$GITHUB_ORGS` | Say to export the variable | No list at all: says to run `gadfly settings set orgs`, or to export the variable. A variable that yields no login: the script's text. A login that is not valid: the settings' own message, which names the setting and where its value came from. A search with more than a hundred results: says to narrow the `orgs` setting or the variable, and no longer says to add pagination | The setting exists, and a value has more than one source |
| A `gh` call that fails in the queue | Differs by call, and was read in the script and never run | `gadfly queue` stops with status 1 and one `pr-queue:` line that holds `gh`'s message | The script's behaviour there is an accident of bash, and cannot be written down as a rule |
| The message when the sweep's queue fails | `gadfly queue failed: <its line>`, since stage 4b. Before that it named `PR_QUEUE_BIN` and `pr-queue` | `review-batch: the queue failed: <its line>` | The queue is inside the binary |
| Two cases of the `env` tests | Test `prQueueBin` | Dropped | The function is gone |
| The launch script's own command line | `launch-tab` takes flags | None. `gadfly batch launch` calls the launch code directly | The launch code is no separate program |
| A launch that fails | `review-batch: launch-tab failed for <ref> — Command failed: <the script's path and arguments>` | `review-batch: launch failed for <ref> — <the launch code's message>` | There is no child program to name |
| An error that the script did not catch | Node's trace, for a plan file that is missing or is no JSON in `launch` and `wait`, a state file that holds `null`, and a file that cannot be written | One `review-batch:` line, with status 1 | A trace names no cause that a person can act on |
| A list of Orca's worktrees that cannot be read | Read member by member, so another shape was no worktrees at all | Stops `plan` and `sweep` | With no rows, a launch lands on a live review, and the retirement removes the worktree of a review that is at work |
| A state file whose `nudges` or `held` is no object | The sweep went on, and for a list it never recorded a nudge | Stops the sweep | A nudge that is never recorded is sent every hour |
| A warning of the launch | `launch-tab: warning: ...` | `review-batch: warning: ...` | There is no launch script to name |
| A call to Orca that fails in the launch | `orca X Y refused: <message>`, or `orca X Y failed: <the whole answer>` | `orca X Y failed: <Orca's message>` | One reader of Orca's answers |
| Time limits | None for `git`, `lsof`, `gh`, loupe and the launch's calls to Orca | Ten minutes for a `git` call, two for `lsof` and for a call to loupe, five for a call to `gh`, and `batch.orcaSeconds` for every call to Orca | A program that hangs would hold the sweep's lock |
| `--max` | Any positive whole number | At most 2147483647 | The number is held as an int |
| A plan in which a member has another type than `plan` writes, such as a `wave` that is a text | `launch` and `wait` read each member as they found it | Both refuse the plan with one line | The plan is read into typed fields |
| An earlier launch of a pull request | `launch` passed over a pull request that its own plan file recorded at the same head and for the same review command, for as long as the file lasted | The records of every plan file of the user count. The newest one of a pull request, at any head, holds a launch back for fifteen minutes, for as long as its terminal is open, and for as long as an agent is in the review's worktree. After that `launch` starts the review again. After a launch at the same head it says so, and writes `attempt` into the record. A second launch that fails is recorded with `failed`, and the wave goes on. The sweep plans a review twice at one head. It names a review that it holds back in a new section of its report, `Launched before, and no agent is left` | A review whose agent ended before it left a round waited for good, in silence, and held a place. A batch of other pull requests opened a second terminal on a review that was under way |
| The sweep's report with `--quiet-repeats` | No such flag | A `kept` line of the housekeeping, an agent that is held for a session limit and a review that the sweep gave up are each printed once on a day, as a failure is | Each is the same line every hour until its cause goes |
| A row of Orca's list of worktrees that `wait` cannot read as a worktree | Read member by member | Dropped by itself, and the other rows count | The rows are read into typed fields, one at a time |
| The sweep's three checks of the queue's answer | Messages that name `gadfly queue` | The same messages, with `the queue` in that place | The queue is inside the binary |
| The folders under a clone root | Searched in the order that the file system gave | Searched in the order of their names | An order that is the same on every machine |
| The worker of `close-session`, with a prompt variable that holds JSON which is neither a text nor null | Logs that a new message arrived, and leaves the tab open | Stops with one line, and leaves the tab open | Only `close-session` sets the variable, and always to a text or null |
| Lines that only the scripts' own parts can print | `node not found`, `jq not found`, a missing classifier or formatter, `jq is required to read Orca's JSON`, and the two lines that the queue's filters add after a failure | None of them | Those parts are gone |

These stay as the scripts have them. A missing or unknown verb of `gadfly batch` prints the `verbs:` line and exits 1. An unknown flag exits 1. Every flag of `review-batch` is accepted by every verb of `gadfly batch` but `close-session`, which refuses any argument, as the script does. `gadfly sweep` takes the same flags as `gadfly batch sweep`. The ported verbs do not use cobra's flag parsing. They use a port of the script's own, so that a form such as `--max=4` is refused as it is today, and the messages for a bad flag are the script's. `gadfly queue` does not keep the script's usage, as the table says: its command line is gadfly's own, and cobra parses it.

The table covers the ports of stages 4 and 5. A later stage that changes a ported command says so in its own entry. Stage 7 does: it adds values to the terminal's command, and it changes the refusal for two repositories with one label.

### Target Files to Create/Modify

#### Stage 1: the skeleton and `gadfly doctor`

1.  **`go.mod`, `go.sum`** (Create, Go module). The module path and the versions above.
2.  **`cmd/gadfly/main.go`** (Create, entry point). It calls `cli.Execute` and exits with the status that comes back. It holds no logic, so that each command is tested through `internal/cli`.
3.  **`internal/cli/root.go`** (Create, root command). `--version`, the help text, and the one place that turns an error's kind into exit status 1, 2 or 3. `version` is a package variable that the build sets from the tag. A build that does not set it prints `dev`. A second variable holds the plugin's version at build time, which is three numbers in every build. Every comparison of major versions uses that one.
4.  **`internal/cli/errors.go`** (Create, error kinds). Three kinds: a failed check or a refusal (1), a usage error (2) and a fault (3). Each carries an `error:` line and an optional `fix:` line. New commands use it. Ported verbs keep the scripts' own prefixes.
5.  **`internal/proc/proc.go`** (Create, process runner). The one package that starts a child process, always from an argument list. It has three ways to start one: capture stdout and stderr under a time limit; hand input and output through unchanged and return the status; and start detached, with its own environment and its output added to a log file. A `Runner` interface lets a test give recorded answers. `close-session`, the installers and an extension's commands need the second and third ways.
6.  **`internal/testutil/standin/standin.go`** (Create, test helper). It writes small `sh` programs into a temporary folder and puts that folder first on `PATH`. Each stand-in answers by its arguments from a table that the test gives, which can hold a different answer for each call in turn. It records how it was called, and can run a command of its own, such as a real `git worktree add`. Each test chooses which programs it stands in for. `git` is never one of them.
7.  **`internal/ghcli/ghcli.go`** (Create, `gh` wrapper). In this stage: `AuthStatus` (the login and the token's scopes), `Viewer` and `ReleaseDownload`. A function returns a fault when `gh` cannot be started, or fails in a way that the caller did not ask about. "Not logged in" is an answer of `AuthStatus`, and not a fault. Each later stage names the functions that it adds.
8.  **`internal/orca/orca.go`, `internal/orca/schema.go`** (Create, Orca wrapper). The package holds every call to Orca. In this stage: `Status` and `AgentContext`. `schema.go` is a table of each Orca command and flag that the package uses. `Compare` returns the entries that Orca's own schema no longer has. That schema is one object whose `commands` list gives each command's name and its `flags`. It lists no output fields, so a field that is missing from an answer is found when the answer is parsed, as a fault that names the field.
9.  **`internal/loupe/loupe.go`** (Create, loupe wrapper). `Version`, the constant `MinVersion` (`0.26.0`), and `Managed`, which reports that another tool installed loupe. Its rule is copied from loupe's `internal/cli/selfupdate.go`, lines 244 to 255 at `v0.26.0`: the resolved path lies under mise's installs folder, by either of the two folder names that mise uses.
10. **`internal/doctor/checks.go`** (Create, the checks table). One row per check: an id, a summary, who needs it, the probe, and the `error:` and `fix:` text. `--for` takes a skill's name or `bot`. Another name is a usage error. The rows of this stage:

    | Id | What it probes | Who needs it | The fix that it prints |
    |---|---|---|---|
    | `git` | `git --version` runs | every skill but `gadfly-pr-queue` | install git |
    | `python3` | `python3 --version` runs | `gadfly-review-local` and `gadfly-review-pr`, for the routing script; `gadfly-review-repo` on Codex, where it can start `review-agent.py` | install Python 3 |
    | `jq` | `jq --version` runs | the three review skills; the batch skill until stage 5; the queue skill until stage 4 | install `jq` |
    | `bash` | `bash --version` runs | the batch skill, whose terminal runs a repository's setup with it; the queue skill until stage 4 | install bash |
    | `gh` | `gh --version` runs | `gadfly-review-pr`, the batch and queue skills, `gadfly-pr-feedback`, `gadfly-pr-description` | install the GitHub CLI |
    | `gh-login` | `gh auth status` shows a login with the `repo` and `read:org` scopes | the same | `gh auth login`, or `gh auth refresh -s repo,read:org` |
    | `loupe` | `loupe --version --json` gives 0.26.0 or later, or `dev` | `gadfly-review-pr`, the batch skill | `gadfly doctor --fix`, or `loupe update` for an old one |
    | `node` | `node --version` runs | the batch skill until stage 5; the queue skill until stage 4 | install Node |
    | `zsh` | `zsh --version` runs | the batch skill until stage 5 | install zsh |
    | `lsof` | `lsof -v` runs | the batch skill | install `lsof` |
    | `mise` | reported as present or absent, and never a gap | the batch skill, which marks an untrusted pull request's mise config where mise exists | none |
    | `claude` | `claude --version` runs | the batch skill, which starts `claude` in each terminal | install Claude Code |
    | `orca` | `orca` is on `PATH` | the batch skill, `bot` | install Orca and put its CLI on `PATH` |
    | `orca-runtime` | `orca status --json` reports the runtime as reachable | the same | `orca open` |
    | `orca-schema` | `Compare` returns nothing | the same | update gadfly; the line names each entry that is gone |
    | `plugin-version` | the gadfly plugin in each harness on `PATH` is at the binary's version: Claude Code from the `version` of the entry whose `id` is `gadfly@gadfly` in `claude plugin list --json`, Codex from the `version` of `gadfly@gadfly` in `codex plugin list --json`, and Pi from the tag in the source that `pi list` prints. Skipped for a build that is not a release. | every skill | the harness's own command from `docs/install.md`; from stage 3, `gadfly update --plugins` |

    A build is a release when its version is three numbers and nothing else. The `build` task stamps what `git describe` prints, which starts with `v`, so a build from a clone is never taken for one.
11. **`internal/doctor/doctor.go`** (Create). It runs the rows, keeps those that `--for <skill>` selects, and prints one line per row: the word `ok`, `gap`, `skip` or `note`, the id and the summary. The `mise` row prints `note`. A gap is followed by its two lines. It exits 0 with no gap and 1 with a gap. A program that is missing is a gap, and a row that depends on a row with a gap prints `skip`. It exits 3 only when a program that is present fails in a way that the row does not expect.
12. **`internal/doctor/fix.go`** (Create). `--fix` installs loupe and nothing else. It needs a terminal on input and output. It refuses a loupe that `Managed` reports, and prints that tool's own command. It downloads `install.sh` and `checksums.txt` from loupe's latest release with `gh release download`, checks the first against the second, and starts `sh` with that file as its argument, with input and output handed through. loupe's installer also sets up loupe's own plugin in each harness, as it does for any install. Then `doctor` runs the checks again.
13. **`internal/doctor/docs_test.go`** (Create, test). The Requirements section of `docs/install.md` becomes a table whose first column holds each row's id in a code span. The test reads that column and fails when the two sets of ids differ. This test keeps the table and the guide as one list.
14. **`internal/cli/doctor.go`** (Create, command). `gadfly doctor [--fix] [--for <skill>]`.
15. **`internal/cli/plugin_test.go`** (Create, test). It reads each `skills/*/SKILL.md`, each file in `core/references/` and each `harnesses/*/runtime.md`. For each code span or code line that starts with `gadfly `, the longest run of words that names a command in the tree MUST be at least `gadfly` and one command, and each `--flag` after it MUST exist on that command. The binary and the plugin carry one version, so a skill MUST NOT name a command that the binary lacks.
16. **`.golangci.yml`** (Create, lint config). The linters `errcheck`, `govet`, `staticcheck`, `unused`, `ineffassign` and `misspell` (US), and the formatters `gofmt` and `goimports`, which is loupe's set.
17. **`mise.toml`** (Modify). Tools: Go 1.27.4 and golangci-lint 2. An `[env]` entry puts `dist/` first on `PATH` inside the repository, so that `gadfly` is the build of this worktree. A `build` task writes `dist/gadfly` with two values: the version from `git describe --tags` (the tags here are lightweight, and plain `git describe` skips those), and the version in `package.json`, which is the plugin's. The `check` task gains `go vet ./...`, `golangci-lint run` and `go test ./...` after its present steps.
18. **`.gitignore`** (Modify). Add `dist/`.
19. **`.github/workflows/ci.yml`** (Create, workflow). On each pull request and each push to `main`, on `ubuntu-latest`: check out, install zsh, `jq` and `lsof` with `apt-get` (the tests need all three), set up mise, and run `mise run check`. Each action is pinned by commit, as the release workflow's is. Today the check runs only on an author's machine.
20. **`docs/cli.md`** (Create, user guide). The reference for the commands: each command, its flags and its exit statuses. It starts with `doctor`, and each later stage adds its commands.
21. **`docs/install.md`** (Modify). The Requirements section is rewritten from the checks table, with loupe at 0.26.0. It says how to build the binary from a clone, with `mise run build`.
22. **`skills/gadfly-review-pr/SKILL.md`, `skills/gadfly-review-batch/SKILL.md`, `skills/gadfly-review-batch/scripts/review-batch`, `skills/gadfly-review-batch/scripts/EGM.md`** (Modify). Every statement of loupe's minimum becomes 0.26.0 in one commit: lines 138 to 140 and 357 of the PR skill, line 30 of the batch skill, the script's constant with the comment above it (lines 86 to 90), line 68 of the scripts' contract, and any test that names either old number, 0.6.0 or 0.12.0. Entry 21 makes the same change in `docs/install.md`. The reference and the port then agree, and no difference is listed. The PR skill's lines are a method change, which the bench run before the first release covers.
23. **`AGENTS.md`** (Modify). The Layout section names `cmd/`, `internal/` and `docs/cli.md`, and counts seven skills. The Rules section gains two rules: Go code starts a program only through `internal/proc`, and a fixture names no real organization. The Workflow section says that a branch MAY be a pull request for review, with the landing rule unchanged. The Extending section says that "extension" there means added material, and that in the CLI it means a registered program.
24. **`EGM.md`** (Modify, root contract). It names `cmd/gadfly` and `internal` as places that hold code, and the new steps of the check.
25. **`cmd/gadfly/EGM.md`, `internal/EGM.md`, `internal/cli/EGM.md`, `internal/proc/EGM.md`, `internal/testutil/standin/EGM.md`, `internal/ghcli/EGM.md`, `internal/orca/EGM.md`, `internal/loupe/EGM.md`, `internal/doctor/EGM.md`** (Create, contracts). One contract for each new code folder.
26. **`scripts/EGM.md`, `skills/gadfly-review-batch/EGM.md`, `skills/gadfly-review-batch/scripts/EGM.md`, `skills/gadfly-review-batch/scripts/lib/EGM.md`** (Modify). Each states the steps of the check task, or how many there are, and those change in this stage. The three contracts under `skills/gadfly-pr-queue/` state the same. They are left as they are until stages 4 and 5 rewrite or remove them, because the release gate reads that folder.

**Cases.** Each error kind gives its status and its lines. A child that runs past its limit is stopped. Hostile arguments reach a child whole. A detached child outlives the call. `doctor` exits 1 for a missing program, prints `skip` for the rows that depend on it, and exits 3 for a present program that fails unexpectedly. `--for` keeps only one skill's rows. `--fix` refuses with no terminal and refuses a managed loupe.

#### Stage 2: `gadfly settings`

27. **`internal/settings/paths.go`** (Create). The configuration folder and the state folder.
28. **`internal/settings/keys.go`** (Create, the keys table). The table above, in code: each key's path, type, check, variable and default. It is the one definition of the settings.
29. **`internal/settings/file.go`** (Create). It reads and writes `settings.json`, one JSON object in which a dotted key is a nested object. A key that the table lacks is ignored with a warning when the file is read, so that an older binary can read a newer file, and is refused by `set`. A write goes to a temporary file that is then renamed, so a reader never sees half a file.
30. **`internal/settings/resolve.go`** (Create). `Resolve(key)` returns the value and where it came from: `variable`, `file`, `flavor <name>` or `built-in`, in the order that the Technical Plan gives. A variable that is set and empty follows the rule under the keys table. The flavor's defaults come through a function that stage 7 supplies, and until then no flavor has defaults. A value that fails its check when it is read, from a variable, the file or a flavor, is a fault that names the key and where the value came from. Inside a ported verb it is printed with the script's prefix and the status is 1, as for any failure there. A seconds variable keeps the script's own message.
31. **`internal/cli/settings.go`** (Create, command). `gadfly settings` prints one line per key: the key, its value and its source. `--format json` prints one object in which each key's path maps to an object with `value` and `source`, and with `variable` for a value that a variable gave. `init` creates the file from the values of the variables that are set, so a machine that was set up through variables behaves as before, and it refuses a file that exists unless `--force` is given. `set <key> <value>...` replaces the key's whole value, and a list key takes one argument for each item. `unset <key>` removes it, and exits 0 when it was not set. With no variable set, `init` writes an empty object.
    *   `edit` opens the editor of **`internal/settingsui/settingsui.go`** (Create). It shows a menu of groups, then the keys of one group, each with its value and its source, and one sentence on what the selected key is for, which the keys table holds. A search finds a key in any group. A key that takes named values is picked from a list of them. It changes one key at a time through the same functions as `set` and `unset`, and it refuses with no terminal.
    *   **`internal/style/style.go`** (Create) is the one place that decides appearance: loupe's Catppuccin palette, a role for each use, and no escape sequence at all without a terminal or under `NO_COLOR`. **`internal/cli/style.go`** (Create) colors the lines of `doctor`, of `settings` and of an error, after the command wrote them.
32. **`internal/doctor/checks.go`** (Modify). One new row, `settings`: the file can be read and every key is known; every command needs it; the fix names the key to remove. The row for a setting arrives with the stage that first reads the setting: `orgs` in stage 4 and `clone-roots` in stage 5. Until its reader lands, a key is stored and has no effect.
33. **`docs/install.md`, `docs/cli.md`** (Modify). The Settings section describes the file, the keys, the variables and the order. Its table of variables keeps the `PR_QUEUE_BIN` row until stage 4b.
34. **`internal/settings/EGM.md`, `internal/settingsui/EGM.md`, `internal/style/EGM.md`** (Create), **`internal/EGM.md`, `internal/cli/EGM.md`, `internal/doctor/EGM.md`** (Modify).

**Cases.** Each source wins in its order. An empty variable follows the rule under the keys table: a value for three variables, and not set for the rest. `GADFLY_FLAVOR` wins over `GADFLY_OVERLAY`. `set` refuses a key that is not in the table, and a read ignores one with a warning. A value that fails its check is refused, which includes `sweep.checkSeconds` not below `bot.precheckSeconds`. `init` refuses a file that exists. `set` on a list replaces the list. A write that is interrupted leaves the old file whole. The editor changes a key, keeps an edit open on a value that fails its check, finds a key by a search, and opens on a file that holds a value that fails its check. A command's text is the same with and without color, and color is off without a terminal.

#### Stage 3: `gadfly update` and the release

35. **`internal/update/release.go`** (Create), **`internal/ghcli/ghcli.go`** (Modify). The stage adds `Release`, `Attested` and `AttestationVerify` to `ghcli`. `Release` finds the latest release with `gh release view`, or the one with the tag that `update.version` names. It downloads the archive and `checksums.txt` with `gh release download`. The comparison of a file with `checksums.txt` moves from `internal/doctor/fix.go` to `ghcli`, as `VerifyChecksum` and `Checksum`, so that `doctor --fix` and `update` share one copy.
36. **`internal/update/verify.go`, `internal/update/state.go`** (Create). `state.go` reads and writes `update.json`. The checksum. On macOS, the new binary MUST meet the code requirement of the running binary's Developer ID team, which `codesign --verify --strict -R` checks: Apple's root, the Developer ID certificates, and the team in the leaf certificate. The team is read from what `codesign -dv` shows for the running binary, and counts only when the running binary meets that team's requirement itself. What `codesign -dv` shows for the new binary is never read, because an ad-hoc signature can carry any text, a team's name among it. A trial with the real `codesign` showed that a binary signed ad hoc with a forged team line passes a comparison of the shown teams, and fails the requirement. For the attestation, it asks GitHub whether the archive's digest has one, with `gh api repos/secondshift-labs/gadfly/attestations/sha256:<digest>`. GitHub answers 404 when the digest has none, which a trial showed for this repository. Any other failure of that call counts as none too, with a line that says the question could not be asked. When it has, `gh attestation verify` MUST pass on every machine, and `update.json` records the lowest version that passed. When it has none, the release is refused if the machine has recorded a pass before, or if `update.attestation` is `required`. Otherwise it is installed, and the output says that it has no attestation. A release that `update.version` names is not refused for having none when it is older than the recorded version, so that a pin can go back past the first attestation, and it is not refused because of `required`. A pinned release from the recorded version on is refused like any other. The refusal on a machine that has recorded a pass tells the user to leave the release alone and to report it, and names no setting. On such a machine, a question that GitHub did not answer is refused as that.
37. **`internal/update/install.go`, `internal/lock/lock.go`** (Create). `lock.go` is the sweep's lock, as `review-batch` takes it at lines 761 to 818: the file is created exclusively, it holds the process id and the start time, a holder that is no longer alive can be taken over through the takeover folder, and a process releases only its own lock. It adds a wait, which tries again until a limit. The batch code of stage 5 uses the same package, so `update` and either version of the sweep keep each other out. **`internal/settings/paths.go`** (Modify) gains `BatchStateDir`, the folder of that lock, and **`internal/settings/resolve.go`** (Modify) gains one reader for each kind of value (`Text`, `Int`, `Bool` and `List`), which `update` is the first to need. `install.go` holds the refusals of the Technical Plan. A binary counts as another tool's when its resolved path lies under mise's installs folder or in Homebrew's Cellar, and the refusal prints that tool's own upgrade command. Then, in order: take the sweep's lock, waiting up to `update.lockWaitSeconds`; run the binary at the path with `--version`, and stop with nothing installed when it no longer prints this process's version, or when the release is now recorded as bad; download beside the target; make the three checks of entry 36; run the new binary with `--version`, which MUST print the tag's version, and with `update --check`, which MUST exit 0 or 1; copy the present binary to `gadfly.previous` in the same folder; rename the new one into place; run the installed binary with `--version`; and start it with the hidden flag `--finish`. When the installed binary fails, the previous one is renamed back and `update.json` records the tag as bad.
38. **`internal/update/plugins.go`, `internal/harness/harness.go`** (Create). `harness.go` holds what gadfly knows about each harness's plugin commands: how to read the installed version, and how to install the plugin at a tag. `doctor` and `update` both use it, so the `plugin-version` check and the install read the version through one function. `plugins.go` picks the harnesses and prints one line for each. It installs the plugin at the binary's tag into each harness that `update.harnesses` allows, with the forms of `docs/install.md`: `secondshift-labs/gadfly#vX.Y.Z` for Claude Code's marketplace, `--ref vX.Y.Z` for Codex's, and for Pi `npm:pi-subagents` when it is absent and then `git:github.com/secondshift-labs/gadfly@vX.Y.Z`. It acts on a harness only when the plugin's version there differs from the binary's, and it reads that version as the `plugin-version` check does. Then it removes the marketplace named `gadfly`, or Pi's old source, and adds it again at the binary's tag. Each tool's own help gives the form of a pinned source: Claude Code takes `owner/repo#ref`, and Codex takes `--ref`. A trial with a checkout confirmed the commands of Codex and Pi: `codex plugin marketplace add`, `codex plugin add gadfly@gadfly`, `pi install` and `pi remove`. A marketplace that points at a local folder or at another repository is left alone and reported, and so is a harness that has the older plugin `gadfly@gadfly-bench`. `pi list` is read by its lines: a source is at the least indent, and gadfly's is matched whole in each form that `pi install` takes, over HTTPS and over SSH. `plugins.go` holds the sweep's lock while it changes a harness. It prints that running sessions must be restarted.
39. **`internal/update/notice.go`** (Create). The check for a newer release, its record in `update.json`, and the `update.notice` and `update.noticeHours` settings. It gives up after `update.noticeSeconds`.
40. **`internal/cli/update.go`** (Create, command). `gadfly update` does the steps of entry 37, and ends with one line that says what it did: the two versions, or that nothing was newer. `--check` is the daily precheck, with the time limit of `update.checkSeconds`. With nothing newer to install, `gadfly update` runs the finish steps itself. `--plugins` installs the plugin at the binary's own version and downloads no binary. The hidden `--finish` installs the plugin; stages 6 and 8 add the bot's update and the extensions' sync to it.
41. **`internal/cli/root.go`** (Modify). It prints the notice on stderr after a command's own output, and only when stderr is a terminal. A command can mark itself as one that prints no notice. `gadfly update` does so here, and `gadfly sweep --check`, `gadfly bot print` and `gadfly method` do so in their own stages.
42. **`install.sh`** (Create, installer). The first install, modeled on loupe's installer. It downloads `checksums.txt` and the archive with `curl`, and with `gh release download` when `curl` gets no file, so it needs `gh` only while the repository is private. It checks the archive, puts the binary in `~/.local/bin`, and runs `gadfly update --plugins`. It reads `GADFLY_VERSION`, `GADFLY_INSTALL_DIR` and `GADFLY_NO_PLUGINS`, and it skips the plugins when `CI` is set, as loupe's installer does. The code that installs a plugin into a harness exists once, in Go. **`internal/cli/install_script_test.go`** (Create, test) runs the script against stand-ins for `gh` and `curl`, as loupe tests its installer. No test reaches the network.
43. **`.goreleaser.yaml`** (Create, release config). loupe's file at `v0.26.0`, with gadfly's names: builds for Linux and macOS on `amd64` and `arm64`, both version values from the tag, `tar.gz` archives, a `checksums.txt` that also covers `install.sh`, signing and notarizing for macOS with the five secrets that loupe's file names (`MACOS_SIGN_P12`, `MACOS_SIGN_PASSWORD`, `MACOS_NOTARY_ISSUER_ID`, `MACOS_NOTARY_KEY_ID` and `MACOS_NOTARY_KEY`), and the upload to the draft release that release-please made. An archive is named `gadfly_<version>_<os>_<arch>.tar.gz`. The release block keeps loupe's three settings, which make goreleaser add to the draft and make no release of its own: `mode: keep-existing`, `use_existing_draft` and `replace_existing_artifacts`.
44. **`.github/workflows/release.yml`** (Modify). The release-please step gets an id, and its job gets the outputs `release_created` and `tag_name`. Two more jobs run when a release was created. The `check` job is `ci.yml`, which **`.github/workflows/ci.yml`** (Modify) lets another workflow call: it runs `mise run check` with a token that only reads and with no environment. The `goreleaser` job waits for it and runs on `ubuntu-latest`, in the `release` environment, with `contents: write`. It keeps the steps of loupe's job at `v0.26.0`, without the check: a full checkout that leaves no token in git's config, the check that exactly one draft has the tag's name, the check that none of the five signing secrets is empty, and goreleaser at the version that loupe pins, v2.19.0. It installs Go with `actions/setup-go` from `go.mod`, with no cache, and no other tool, so that no test and no tool of the tests runs on the runner that holds the signing keys. Each action is at a full commit. It has no attestation step, because GitHub does not offer attestations to this repository while it is private. That step is added when the repository becomes public.
45. **`release-please-config.json`** (Modify). `draft` and `force-tag-creation` are set to `true`, as in loupe, so that goreleaser can add the archives before the release is published.
46. **`mise.toml`** (Modify). Tools: goreleaser 2.19.0, shellcheck 0.11.0 and actionlint 1.7.12, which are loupe's versions. goreleaser is at the exact version that `release.yml` runs, and **`tests/release_tools_test.py`** (Create, test) fails when the two differ. The check gains `shellcheck install.sh`, `actionlint` and `goreleaser check`.
47. **`internal/doctor/checks.go`** (Modify). A row `sweep-lock`: the folder that holds the sweep's lock can be written, so that `update` and the sweep can each take it. A file or a dead link where the folder has to be is a gap too. The batch skill needs it, and its fix names the folder. The fix of the `plugin-version` row becomes `gadfly update --plugins`, and the row reads each harness's version through `internal/harness`.
48. **`docs/releasing.md`** (Modify). The two jobs, the draft release, the signing secrets in loupe's forms and immutable releases under One-time setup, and the two ways back from a job that failed.
49. **`docs/install.md`, `docs/cli.md`, `README.md`** (Modify). The install command, the update, the pin and the notice.
50. **`internal/update/EGM.md`, `internal/lock/EGM.md`, `internal/harness/EGM.md`** (Create), **`EGM.md`, `scripts/EGM.md`, `internal/EGM.md`, `internal/cli/EGM.md`, `internal/doctor/EGM.md`, `internal/ghcli/EGM.md`, `internal/settings/EGM.md`** (Modify). The contracts that entry 26 names change too, because the check gains three steps. The contract of the batch scripts also gains one line: the binary takes the script's lock.

**Cases.** An archive that fails its checksum is refused. `update` and `--check` obey the pin. A new binary that fails `--version` is not installed. An installed binary that fails is replaced by the previous one, and its tag is skipped afterwards. `update` stops with status 1 when the lock is held past the wait. A machine that has seen an attestation refuses a release without one, also when the pin names it and it is not older than the first that passed. A new binary whose signature only names the running one's team is refused. An update that waited for another update installs nothing a second time. The notice appears at most once in the set hours and is silent on failure. Each harness's commands have the guide's form, against stand-ins for `claude`, `codex` and `pi`. A local-folder marketplace is left alone. A harness whose plugin install fails gives status 1 and leaves the binary. `update --check` exits 0 for a settings file that cannot be read. The lock keeps `update` out while a holder is alive, and is taken over from one that is not. `install.sh` is tested against stand-ins for `gh` and `curl`: it uses `curl` alone when `curl` gets the files, and `gh` when `curl` gets none or is absent.

#### Stage 4: `gadfly queue`

51. **`internal/jscompat`** (Withdrawn). This entry was a package of the rules that make Go print what Node prints. It was taken out after review, and the queue uses Go's own encoder and Go's own text functions. "Go's own rules, and not Node's", under "How the two versions are compared", and the last row of Alternative C give the reason. The entry keeps its number, because later entries are named by theirs.
52. **`internal/queue/search.go`** (Create). The searches and the detail calls of the script, 25 pull requests to a call, made through `ghcli` with the arguments that the script sends. A call that fails stops the command with status 1 and one `pr-queue:` line, which is a listed difference. A Go caller gets the failure as an error, which the precheck of stage 5 reads.
53. **`internal/queue/classify.go`** (Create). `classify.js` in Go, with the same JSON keys, which other tools read by name. `classify_test.go` has each case of `classify.test.js` with the same expected values.
54. **`internal/queue/report.go`** (Create). `report.js` in Go. `report_test.go` has each exact-string case of `report.test.js`, because the layout is a contract of the skill.
55. **`internal/queue/queue.go`** (Create). The five verbs as functions: `Reviews`, `Mine`, `All`, `Report` (which takes `reviews`, `mine` or `all`) and `Preflight`, which checks what the script checks today (that `gh auth status` succeeds, and that the organizations are set) and prints the script's line. The organizations come from the `orgs` setting.
56. **`internal/queue/testdata/`** (Create, fixtures): the answers of a stand-in `gh` for the viewer, each search and each detail call; the files `reviews.golden.json`, `mine.golden.json`, `all.golden.json`, `report.golden`, `report_reviews.golden` and `report_mine.golden`, which are what the script printed; and `README.md`, which records the commit, the stand-ins and the fixed time. The script reads the time from `date`, so the recording uses a stand-in `date`. **`internal/queue/compare_test.go`** (Create, test) runs the Go verbs against the same stand-in `gh` with the same time and requires the same bytes.
57. **`internal/cli/queue.go`** (Create, command). `gadfly queue [requested, mine or all] [--format markdown or json] [--exclude qualifier]` and `gadfly queue preflight`. The word and the flags are checked before anything is asked of GitHub.
    *   **`internal/settings/keys.go`** (Modify) gains the key `queue.exclude`, and **`internal/settingsui/settingsui.go`** (Modify) a group for it. The author asked for rules that leave pull requests out: release pull requests, drafts and those that a bot opened. A qualifier is always negated, so the list can narrow a search and never widen it past the organizations. GitHub's search has no qualifier for every bot, so bots are named one by one until the script is gone and the detail call can ask for the author's type.
58. **`internal/ghcli/ghcli.go`** (Modify). `GraphQL`, `Search` and `LoggedIn`, which is the script's own test for a login. `Viewer` sends what the script sent: the query, with `gh`'s filter for the login.
59. **`skills/gadfly-pr-queue/scripts/`** (no change in this stage). The queue script, its two modules and their tests stay until stage 5. The Node sweep on `main` still starts the one program that `PR_QUEUE_BIN` names, and that program is this script. Stage 4b changes that: the sweep calls `gadfly queue`, and nothing starts the script. It stays as what the recording was made from. Stage 5 deletes it with the batch scripts.
60. **`skills/gadfly-pr-queue/SKILL.md`** (Modify). The four `allowed-tools` lines name `gadfly queue preflight`, `gadfly queue`, `gadfly queue requested` and `gadfly queue mine`. Each prints markdown, and none can print the JSON, which the skill MUST NOT format by hand. Each step calls `gadfly queue`. The first step stops with the install command when `gadfly` is not on `PATH`. Lines 20, 28, 31, 34, 68 and 86, which name the scripts, the variable or the old `preflight` line, are reworded. The release after stage 3 carries the queue skill with its script, so this commit is marked as a breaking change. The note on `${CLAUDE_SKILL_DIR}` goes, and so do `node` and `jq` as requirements.
61. **`skills/gadfly-pr-queue/references/maintainer-notes.md`** (Modify). Lines 7, 42, 75, 79, 103 and 116 name the Go package where they name the JavaScript files.
62. **`skills/gadfly-pr-queue/EGM.md`** (Modify). The skill calls `gadfly queue`, and its contract points at `internal/queue`. It says that the script stays for the Node sweep until stage 5.
63. **`mise.toml`** (no change in this stage). The queue's node tests stay in the check until stage 5.
64. **`internal/queue/EGM.md`** (Create), **`EGM.md`, `internal/EGM.md`, `internal/cli/EGM.md`, `internal/ghcli/EGM.md`, `internal/doctor/EGM.md`, `internal/settings/EGM.md`** (Modify). `scripts/EGM.md` names nothing that this stage changes, and stays.
65. **`docs/install.md`, `docs/cli.md`, `README.md`, `internal/doctor/checks.go`** (Modify). The queue's commands. The README's list of skills gains `gadfly-pr-queue`, `gadfly-pr-feedback` and `gadfly-pr-description`. The `node`, `jq` and `bash` rows no longer name the queue skill. A row `orgs` is added: the setting has a value; the queue skill and `bot` need it, and for the batch skill it is a `note`, because only a sweep reads the queue; the fix is `gadfly settings set orgs`. Until stage 5, the sweep starts the queue's script, which reads `GITHUB_ORGS` alone. So a list that only the settings file gives is a gap for `bot`, whose fix names the variable, and a note for the batch skill.

**Cases.** Each of the 48 cases of the queue's two test files. Keys keep the script's order. `<`, `>` and `&` are printed as they are. A list that holds nothing is `[]`. The same bytes as each recorded file. No organizations set gives the listed message. A `gh` call that fails gives status 1 and the one line.

#### Stage 4b: the skills' guides in the binary

This stage was added after the stages around it were numbered, so its entries have letters.

*   **4b-a. `skill-guides/<name>.md`** (Create, seven files). Each is the text that the skill's `SKILL.md` held, after the frontmatter that the section above describes. Six things change in the text. The three review skills and the batch skill no longer bind the root: their first paragraph says that the skill's file bound `<root>`, and goes on to the runtime file. The queue skill's prerequisites no longer ask for `gadfly`, because the guide came from it. The PR skill's first step echoed `$ARGUMENTS`, which Claude Code filled in while the text was `SKILL.md`: it now tells the agent to write the bound arguments into the command, in single quotes, because a shell knows no such variable. Its capture step read the skill's version through `${CLAUDE_SKILL_DIR}` in a command, and now asks for the skill's folder in a variable that the agent sets, as it asks for the pull request's URL. The feedback skill named its one reference through the same variable, and now names it by its path under the skill's folder. And the PR skill gains the Coverage line `guide: gadfly <version>` for a guide of another version than the plugin's.
*   **4b-b. `skills/<name>/SKILL.md`** (Modify, seven files), **`skill-stubs/stub.md`, `scripts/skill_stubs.py`, `tests/skill_stubs_test.py`** (Create), **`mise.toml`** (Modify). Each `SKILL.md` becomes a stub that the script writes, as the section "The skills' guides" describes. Its frontmatter is the guide's without the summary, with the version, and with `Bash(gadfly skills get <name>)` as the first line of `allowed-tools`. `mise run check` gains the script's check.
*   **4b-c. `guides.go`** (Create, at the repository's root). The one Go file that embeds `skill-guides/*.md`.
*   **4b-d. `internal/skills/skills.go`** (Create). `All` and `Get` read the embedded guides, and `Guide.Print` adds the lines that start and end a guide. `MaxPrinted` is the most bytes that a printed guide may have. A guide file that is not well formed is an error that names the file: a frontmatter with a key other than the five, a line that starts no key and continues none, a name that is not the file's, no summary or one on two lines, no description, an argument hint that is not in double quotes, a grant that YAML would read another way than it is written, no text, no heading, or a line that starts as one of those two lines does. `internal/skills/testdata/guides.json` lists such files for this reader and for the script.
*   **4b-e. `internal/cli/skills.go`** (Create, command), **`internal/cli/root.go`, `internal/cli/help.go`** (Modify). `gadfly skills list` and `gadfly skills get <name>`. A name that no guide has is a usage error, with a `fix:` line that names `gadfly skills list`. `gadfly skills` alone prints its help. None of the three ends with the notice of a newer release, which reads the settings and can call GitHub. The first command's help gains the group `Skills:`. A command that only holds other commands is shown in the help as those commands.
*   **4b-f. `bench/gadfly_bin.sh`** (Create), **`bench/run.sh`, `bench/pilot.sh`, `bench/skill_call.py`, `bench/launch.py`, `bench/config.py`** (Modify). The two scripts source the new file, which builds a gadfly for each arm whose plugin folder holds `skill-guides/`, from that arm's own folder: the checkout, or the export of a pinned rev. The program that `BENCH_GO` names builds it into `<state>/bin/bench-<commit>/` for a run on the host, and for Linux into `<state>/bin/bench-<commit>-linux-<arch>/` for a run in an image, and the build carries the version `bench-<commit>`. `run.sh` hands the folder to `launch.py` in `BENCH_GADFLY_BIN`. On the host `launch.py` puts it first on the review's `PATH`, and in a container it mounts the binary read-only at `/usr/local/bin/gadfly`. `config.py` allows `Bash(gadfly skills get gadfly-review-local)` for an arm that loads the plugin. `skill_call.py --guide-line <line>` counts a run only when one of its tool results holds that line, with or without the line number that Claude Code's Read tool puts before it, and the dry run and the pilot both ask each arm for the line of its own build. `pilot.sh` sets aside a run that fails either of its checks, and `run.sh` an arm's run that fails its dry run.
*   **4b-g. `tests/bench_test.py`, `tests/bench_pilot_test.py`, `tests/bench_skill_call_test.py`** (Modify). A stand-in for `go`, and the cases below.
*   **4b-h. `internal/skills/EGM.md`** (Create), **`EGM.md`, `internal/EGM.md`, `internal/cli/EGM.md`, `skills/gadfly-pr-queue/EGM.md`, `skills/gadfly-review-batch/EGM.md`, `harnesses/EGM.md`** (Modify), and `docs/bench/reference.md` for the bench.
*   **4b-i. `docs/cli.md`, `docs/install.md`, `README.md`, `AGENTS.md`, `bench/README.md`** (Modify). The command, how a skill loads its guide, and what a new skill adds: a stub and a guide.
*   **4b-j. `internal/skills/skills_test.go`, `docs/install.md`, `CONTRIBUTING.md`** (Modify). The rule that a skill's name starts with `gadfly-` is held by a test and stated in the two guides. No folder is renamed here: the three skills from the fork carry the prefix from the pull request that added them.
*   **4b-k. `scripts/check_package.py`, `tests/check_package_test.py`, `scripts/EGM.md`, `internal/cli/plugin_test.go`** (Modify). The package check reads the guides' folder for its rules on paths, caps and denied names, and resolves a guide's `references/` and `scripts/` paths under its skill's folder. The three checks that read `SKILL.md` by name read the guide too, so that a stub does not hide a skill's text from them. **`scripts/release_gate.py`, `tests/release_gate_test.py`** (Modify): the guides' folder is in the method, without the batch skill's guide. **`tests/release_please_test.py`** (Modify): after a bump as release-please makes it, the stubs are still what the script writes.
*   **4b-l. `skills/gadfly-review-batch/scripts/review-batch`, `scripts/lib/env.js`, their tests and contracts, `skill-guides/gadfly-review-batch.md`, `internal/doctor/checks.go`, `docs/install.md`** (Modify). The sweep reads the queue with `gadfly queue requested --format json`, and no longer starts the program that `PR_QUEUE_BIN` named. Every skill needs the binary now, so the sweep can count on it, and the variable was a path into the plugin's folder that moved with every version and with the rename of the queue skill. The sweep's queue now follows two settings, where the script read `GITHUB_ORGS` and left out one author: it searches the organizations of `orgs`, and leaves out what `queue.exclude` names. So the row `orgs` of `gadfly doctor` is satisfied by a value in the settings file for the batch skill and the bot too, and a person who sets `queue.exclude` sets it for the sweep. The queue script is started by nothing, and stays until stage 5 as what the recording was made from.

**Cases.** Every skill's name starts with `gadfly-`. Every skill has a guide and every guide has a skill. Each stub gives its command as a line to run and grants it first in `allowed-tools`. Each stub names the two lines of a whole guide. Each stub stops with the install command for a machine with no gadfly, stops with the command's error for any other failure, and tells the agent not to work from a copy of the guide in the plugin's folders. Each value that a guide names is bound in its stub, and no stub binds a value that its guide does not name. No guide names the plugin root as a variable, and no command in a guide holds a value that only a harness fills in. No stub holds a step, or more than 360 words. The binary's reader and the script accept and refuse the same guide files, which one list of 42 files holds for both: six well formed, and 36 that are not, among them a value that YAML would read another way than it is written. The script writes a stub from a guide, binds each value that the guide names and no other, puts the guide's command first in `allowed-tools`, leaves the summary out, and takes the title from the guide's first heading. Its check passes on what it wrote, and names a stub that was edited, one that is missing, a guide that changed and a version that differs. A skill's folder with no guide is refused. The stubs of this repository are what the script writes, before and after a release's bump. A guide's path under its skill's folder is checked, and a change to a guide is a change to the method, but for the batch skill's. `skills get` prints the file's text between a first line that gives the output's count of lines and a last line with the binary's version. No printed guide is over 45,000 bytes. The commands call no program and write no file, with a settings file that cannot be read, and as a release at a terminal, where another command does give its notice. An emoji in a guide, a guide with no final newline, and a fork in a stub whose guide waits on agents each fail the package check. A command that the binary lacks, named in a guide, fails the plugin's command test. A name that no guide has, an empty name, a real name in capitals and a path that ends in a real name are usage errors. The bench builds the checkout's binary, puts it first on `PATH` for both arms, and stops when the build fails. A run counts for `--guide-line` only when a tool result holds the line on a line of its own, or after a line number: not a prompt, not a command, not the model's words, and not the line of another binary. The dry run asks for the line of the build's binary for the candidate alone, and fails when the proof is refused. A pilot run that fails either proof is set aside, a second call reviews again, and the second pair of files does not replace the first. A candidate that fails its dry run has its run set aside, and the baseline's stays. The sweep starts `gadfly queue requested --format json` and reads its `reviews`, ignores a `PR_QUEUE_BIN` that is set, and stops with gadfly's line when the queue fails and with the install command when there is no `gadfly`.

#### Stage 5: `gadfly batch` and `gadfly sweep`

66. **`skills/gadfly-review-batch/scripts/launch-tab`, `skills/gadfly-review-batch/scripts/EGM.md`** (Modify, as its own commit before the port). The fork's edit, so that the reference holds it. Before the agent's command, and after the setup, the terminal's command marks each tracked file that matches `mise*.lock` at any depth with `git update-index --skip-worktree`, because a review rewrites those files and Orca does not remove a worktree with changes in one step. When a review worktree is reused, the script finds the files that carry that mark, clears it, and restores them with `git checkout`, before it checks for uncommitted work. It stops when the restore fails. The edit runs for a trusted and for an untrusted pull request. The marking starts nothing. The restore is a `git checkout` of files, which runs the `post-checkout` hook, so the restore runs with hooks off for every pull request, with `-c core.hooksPath=/dev/null` before the subcommand. A trial confirmed both. The same commit updates line 107 of the scripts' contract, which lists the git state that the launch script changes. The marking joins the agent's command with `&&`, as the fork has it. No node test reaches these blocks, because a dry run stops before them. The Go tests of the real path cover them.
    *   **66a. `skills/gadfly-review-batch/scripts/launch-tab`, `skills/gadfly-review-batch/scripts/review-batch`, `skills/gadfly-review-batch/scripts/EGM.md`** (Modify, as its own commit before the port, like entry 66). The port's reading of the launch script found that three of its git calls wrote the index of a review's worktree with hooks on: the terminal's marking of the lock files, the unmarking in a worktree that is reused, and the `status` that looks for uncommitted work there. A write of the index runs the `post-index-change` hook, and the tree can hold an untrusted pull request's files, so a repository whose hooks call tracked scripts ran the pull request's code with nobody watching. The sweep had the same gap in its `status` of a review's tree and of a subagent's tree, and in `git worktree remove`, which runs a `status` of its own. Each call now runs with `-c core.hooksPath=/dev/null`, for every pull request. A trial with a planted hook confirmed each. So entry 66's sentence "The marking starts nothing" holds only with that option. The Go code carries the same change, with a test that fails when any one of the five calls loses the option. The review of stage 5 found three more things of the same kind, and the Go code alone carries them, because the scripts were gone by then. `status` and `ls-files` run the program that `core.fsmonitor` names, so every git call inside such a tree gets `-c core.fsmonitor=false` too, through one helper, `inTree`. The restore of marked lock files reads each name literally. And the agent's own git calls are covered by the terminal's command, as entry 71 says. A trial with a planted hook and a planted monitor confirmed each.
67. **`internal/batch/cleanup.go`, `closer.go`, `commands.go`, `env.go`, `overlap.go`, `placement.go`, `refs.go`, `retire.go`, `settle.go`, `stall.go`, `sweep.go`, `trust.go`** (Create), with **`types.go`** for the shapes that they share. The twelve decision modules in Go, one file for each, with each function under the same name in Go's letter case. Each test file has every case of the module's `.test.js` file with the same expected values. As today, these files start no process, write no file and read no clock. `env.go` reads the clone folders through the settings, and does not carry `prQueueBin`. As built, each `batch.*` value is read once for a run, in `batch.go`. Until stage 7 it reads the label table from the folder that `GADFLY_OVERLAY` names, as the script does.
68. **`internal/batch/close_worker_test.go`, `launchtab_test.go`, `launch_test.go`, `retire_sweep_test.go`** (Create, tests). The four node tests that run a whole script, in Go, each with the stand-ins that the node test has and with real `git` in a temporary repository.
69. **`internal/batch/preflight.go`, `plan.go`, `launch.go`, `wait.go`, `sweeprun.go`, `closesession.go`** (Create). The six verbs of `review-batch` and the hidden `close-session-worker`, which `close-session` starts detached with its own environment and a log file. `preflight` checks what the script checks today and prints the script's two lines: the login from `gh api user`, an Orca whose status reports the runtime as reachable, and loupe only when the review command writes loupe runs, read from `loupe --version --json`, where `dev` passes. The sweep reads the queue through an interface that `internal/queue` fills. Its state file gains four things that the script's has not: the reviews that it kept and why, what it already said today, when it read its queue, and how many reviews it could have started and left waiting. The last two are what the precheck's `sweep.checkChangedOnly` reads. With `--quiet-repeats`, the sweep leaves out of its report each lasting line that it already printed on the same day: the unread reviews that hold it back, and a fault that lasts.
70. **`internal/batch/state.go`** (Create). The plan file at `/tmp/review-batch-plan-<id>.json`, and in `${XDG_STATE_HOME:-~/.local/state}/gadfly-review-batch/`: `sweep-state.json`, `sweep.lock` with its takeover folder, and `close-session.log`. These are the script's paths. The lock itself is `internal/lock`, from stage 3. As built, `state.go` holds the paths and the plan file, which `launch` writes back with every key in the place that it was read in, and **`sweepstate.go`** holds the state file and the lock. Four more files are the layer that every verb shares: **`batch.go`** (the environment, the failure and the settings of a run), **`calls.go`** (loupe, Orca and git, each with the script's rule for a failure), **`options.go`** (the port of the script's flag parser, and the dispatch) and **`clones.go`** (the lookup of a local clone, which `plan` and `sweep` share). `internal/lock` gains a named case on a busy lock, so that the sweep words each refusal as the script did without reading the lock's own text.
71. **`internal/batch/launchtab.go`** (Create). The launch script in Go. It does what the script does, in the same order:
    *   It is a function that `gadfly batch launch` calls, and it takes the values that the script takes as flags. A stacked pull request's number holds ASCII digits only. An empty value where one is required, or an empty stack base, counts as missing. The messages for those stay as the script has them.
    *   It parses each answer from `orca` as JSON. An answer whose `ok` is not `true` stops the launch with Orca's message, with the two exceptions that the script has: `worktree current` answering `selector_not_found` means that no worktree started the launch, and a failed `terminal show` only warns.
    *   It fetches the pull request's head, its base, and each stacked pull request's, with `git` and an argument list.
    *   For an untrusted pull request: the worktree is created at the base and then moved to the head with git hooks off. The fetch and the creation run with hooks on, as in the script; they run the base's code and not the pull request's. The option that turns hooks off comes before the subcommand: `git -C <worktree> -c core.hooksPath=/dev/null reset --hard -q <head>`. Where `mise` is on `PATH`, `mise trust --untrust -q <worktree>` runs before and after the move, and a failure stops the launch. Where it is not, the step is skipped. The agent starts with user settings only, and the setup does not run. The terminal's command starts with `env` and five `GIT_CONFIG_*` values, which turn git's hooks and its file monitor off for the agent and for every command that it starts. The launch marks the lock files itself, with hooks off, so that no file name of the pull request stands in the terminal's command.
    *   A reused worktree with uncommitted work stops the launch.
    *   The setup's text goes to a temporary file. The terminal's command keeps the script's form, so that a setup that fails prints `review-batch: setup failed (exit N)`. `settle.go` matches that line.
    *   Every value in the terminal's command goes through one function, `shQuote`. It writes a value in single quotes, with each single quote and each backslash in double quotes of its own, which sh, bash, zsh and fish read alike.
    *   It carries the lock-file edit of entry 66.
    *   It prints the JSON line for the plan.
    *   It keeps the two faults that Future Improvements names.
    *   **71a. `internal/batch/relaunch.go`** (Create). What an earlier launch of a pull request means for a new one, for the launch, the sweep and the precheck. `recordedLaunches` reads the `launched` lists of the user's own plan files. `newestLaunch` picks the newest record of a pull request, and `earlierLaunch` the newest one at the present head and for the review command: `standingOf` reads both. The newest launch holds the next one back for the longer of fifteen minutes and `batch.confirmSeconds`, also when it failed, and after that for as long as `orca terminal list` shows its terminal: `pastOf` gives the four states. The record at the present head says which launch of that head the next one is. `settleLaunches` takes out of a sweep's plan, among the reviews that launch with no pick, the ones whose agent is still on its way, which go to the skipped list, and the ones whose terminal is still open or that were launched twice, which get the report's section `Launched before, and no agent is left` and a record in the state's `kept` list with their head and no worktree. A record of a second or later launch carries `attempt`, and one that failed carries `failed` and no terminal.
72. **`internal/batch/gitx.go`** (Create). The `git` and `lsof` calls that the script makes for worktrees, through `internal/proc`.
73. **`internal/batch/precheck.go`** (Create), with **`internal/queue/search.go`** and **`internal/ghcli/ghcli.go`** (Modify) for `queue.ChangedSince` and `ghcli.SearchCount`, the one small question of `sweep.checkChangedOnly`. The answer of `gadfly sweep --check`. It asks the queue, Orca and loupe, and decides in memory whether a review would start or housekeeping is due. It decides with the sweep's own functions, run as a dry run, so that the two cannot come apart. It exits 0 when any call fails and when `sweep.checkSeconds` runs out. It takes no lock and writes no file. A review whose pull request is merged or closed counts as due, unless the sweep's state file says that the sweep kept it today for a reason that only a person can clear. It stops at the first work that it finds, and makes its pull-request lookups `sweep.checkParallel` at a time. An earlier launch of a review counts as it does in the sweep, by the rules of `relaunch.go`: a launch of minutes ago makes the review no work, a first launch that is gone makes it work, and a review that the sweep holds back for a person is work until the state file records it for the day and the head. An unread draft of another pull request does not hide such a review, and neither does `sweep.checkChangedOnly` on a later day. An unread draft of the review's own makes it no work, as the plan skips it. An agent on a session limit whose hold the state file does not record is work. With `--timing` it prints one line for each part: the queue, Orca, loupe and the lookups, and a part that was still running when the time ran out says so. The two optional ways are in the same file. With `sweep.checkChangedOnly`, it reads the time of the last sweep from the sweep's state file and runs the queue's two searches with `updated:>=<five minutes before that time>` added and a limit of one result each. Nothing from either, and no housekeeping due, is the answer "nothing to do". With `sweep.checkLightQuery`, the detail query leaves out the fields that only the report prints. The fields that decide a launch need commits, reviews and the timeline, which are most of the query, so the saving may be small. This way is built only if `--timing` shows that the detail calls take more than half of the queue's time. Each falls back to the full check on an error, on a missing field and on a missing time.
74. **`internal/batch/testdata/`** (Create, fixtures): `plan.golden.json` and `sweep_dry_run.golden`, which are what the reference printed against the stand-ins, and `README.md` with the steps. **`internal/batch/compare_test.go`** (Create, test) compares the Go verbs' output with them as the rule for recorded output says, with temporary paths and times replaced by a marker on both sides. As built, the recordings are two folders, each with the script that made it and a `README.md`: `testdata/plan` holds two plan files and the calls of each, for a batch of ten pull requests with and without loupe, and `testdata/sweep` holds four sweeps, three dry runs and one that is no dry run, each with what it printed, its calls, the plans and the state that it wrote, and what it left of the clones. `compare_plan_test.go` and `compare_sweep_test.go` are the two tests.
75. **`internal/cli/batch.go`, `internal/cli/sweep.go`** (Create, commands). `gadfly batch` with its verbs, and `gadfly sweep`, which is `gadfly batch sweep` with the same flags. Both take `--check`, and `--timing` with it. Both take `--quiet-repeats`. The help of `launch` and of `wait` shows `--wave`, and of `launch` `--prompt-dir`, with no brackets, because the verb cannot run without them.
76. **`internal/orca/call.go`** (Create), **`internal/orca/schema.go`** (Modify). The calls that the batch scripts' contract lists at the reference commit, for repositories, worktrees and terminals, and their rows in the schema table.
77. **`internal/ghcli/ghcli.go`, `internal/loupe/loupe.go`** (Modify). One function for each `gh` call that `review-batch` makes: `RepoSlug` and `DefaultBranch` (`gh repo view`), `Pull` (the REST call that the trust check reads), `PullView` (the `gh pr view` with the fields that a plan needs), `PullFiles`, `PullState` (`gh pr view --json state`), `OpenPulls` and `PullReviews`, in `internal/ghcli/pulls.go`. For loupe: `Probe`, `List` and `Show`, in `internal/loupe/runs.go`.
78. **`skills/gadfly-pr-queue/scripts/pr-queue`**, and in `skills/gadfly-pr-queue/scripts/lib/`: **`classify.js`, `classify.test.js`, `report.js`, `report.test.js`** (Delete), with **`skills/gadfly-pr-queue/scripts/EGM.md`** and **`skills/gadfly-pr-queue/scripts/lib/EGM.md`** (Delete). **`skills/gadfly-review-batch/scripts/review-batch`, `skills/gadfly-review-batch/scripts/launch-tab`** (Delete), and in `skills/gadfly-review-batch/scripts/lib/`: **`cleanup.js`, `closer.js`, `commands.js`, `env.js`, `overlap.js`, `placement.js`, `refs.js`, `retire.js`, `settle.js`, `stall.js`, `sweep.js`, `trust.js`, `cleanup.test.js`, `close-worker.test.js`, `closer.test.js`, `commands.test.js`, `env.test.js`, `launch-tab.test.js`, `launch.test.js`, `overlap.test.js`, `placement.test.js`, `refs.test.js`, `retire-sweep.test.js`, `retire.test.js`, `settle.test.js`, `stall.test.js`, `sweep.test.js`, `trust.test.js`** (Delete), with **`skills/gadfly-review-batch/scripts/EGM.md`** and **`skills/gadfly-review-batch/scripts/lib/EGM.md`** (Delete). The Go code and its tests take their place.
79. **`skill-guides/gadfly-review-batch.md`** (Modify). Each call names `gadfly batch <verb>` or `gadfly sweep`. The stub does not change: it stops with the install command already. The prerequisites point at `gadfly doctor --for gadfly-review-batch`, and `node` and `jq` go. The skill's sweep passes `--quiet-repeats` through when it is given. The guide's lines that name the scripts are reworded.
80. **`skills/gadfly-review-batch/references/plan-contract.md`** (Modify). It names `gadfly batch plan` and `gadfly batch launch` where it names the scripts. The plan's fields do not change.
81. **`skills/gadfly-review-batch/EGM.md`** (Modify). The skill folder holds no code now, and its contract points at `internal/batch`.
82. **`mise.toml`** (Modify). The check drops the node tests of the batch and the queue. Node stays, because the release-please test needs it. `package.json` is not touched here, because the release gate reads it: its `test` script, which then matches no file, is removed in stage 7. The two workflows keep zsh, `jq` and `lsof`, which the Go tests of this stage and the hook's test of stage 7 use.
83. **`internal/doctor/checks.go`** (Modify). The `node` and `zsh` rows go. The `jq` row names the three review skills, and the `bash` row names the batch skill. A row `clone-roots` is added: each folder exists; the batch skill needs it; the fix is `gadfly settings set cloneRoots`.
84. **`internal/batch/EGM.md`** (Create), **this design, `EGM.md`, `scripts/EGM.md`, `skills/gadfly-pr-queue/EGM.md`, `internal/cli/EGM.md`, `internal/doctor/EGM.md`, `internal/orca/EGM.md`, `internal/ghcli/EGM.md`, `internal/loupe/EGM.md`** (Modify). The design's links to the deleted contracts point at the new ones.
85. **`docs/install.md`, `docs/cli.md`, `docs/overlays.md`, `harnesses/codex/runtime.md`** (Modify). The batch skill needs the binary and no longer Node, zsh or `jq`. Line 12 of the Codex runtime file names a skill's packaged scripts folder, which no skill has now. The overlay guide says that `supports` is `4` from this release.
    *   **85a. `skill-guides/gadfly-cli.md`** (Create), **`skills/gadfly-cli/SKILL.md`** (Create, written by the script), **`docs/cli.md`, `docs/install.md`, `README.md`, `AGENTS.md`, `internal/cli/root.go`, `internal/cli/plugin_test.go`, `internal/doctor/checks.go`** (Modify). The skill `gadfly-cli`, as "The skills' guides" says. The guide is the text of `docs/cli.md` with the commands of this stage, and `docs/cli.md` becomes a pointer. The first command's help names `gadfly skills get gadfly-cli`. The two tests that held the recorded examples of `doctor` and `settings` against `docs/cli.md` read the guide from the binary. The test that reads the guides for commands that the binary lacks accepts the first command with a flag of its own, such as `gadfly --help`, and a flag inside the brackets of a usage line. In a fenced block it also reads a command after a prompt, inside `$(...)`, after a variable that is set for it, and over lines that end with a backslash. `gadfly doctor --for gadfly-cli` runs the two rows that every skill has.
    *   **85c. `internal/cli/completion.go`** (Create), **`internal/cli/root.go`** and the commands' files (Modify). `gadfly completion <bash|zsh|fish|powershell>` prints the script that cobra writes for a shell. It is gadfly's own command, in the Setup group, so that its help has the shape of every other, and cobra's own stays off. The script asks the binary what can follow at each press of the tab key, through cobra's hidden commands, which print no notice of a newer release. cobra answers for the commands and the flags. The rest is answered here: the fixed words of `queue` and of `completion`, the values of `--format` and of `doctor --for`, the names of the skills, the keys of the settings, and for a batch verb the folder of `--prompt-dir` and the path of a plan file. A command that takes no word offers no file.
    *   **85b. `internal/testutil/standin/standin.go`** (Modify). `Only` links each kept program to the program itself, found on the `PATH` that the test started with. Found through the folder of an earlier call in the same test, the link pointed at a link, and the seventeenth call lost `git`. **`cmd/gadfly/main.go`** (Modify) carries the time zone data, as the Cases paragraph asks.

The batch skill needs the binary from stage 4b on, as every skill does. The next release after stage 4 is 4.0.0.

**Cases.** Each of the 190 cases of the batch tests, less the four that test how the Node sweep starts `gadfly queue`. The Go sweep reads the queue through a package, and starts no program for it. The two cases of `prQueueBin` went in stage 4b, with the variable. Each recorded file, compared as the rule for recorded output says. For the launch: each dry-run case of the node test, and the cases of a bad value, a refusal from Orca, an answer that is not JSON, a missing prompt file and a folder that is not a repository. On real `git`: a trusted launch ends at the pull request's head; an untrusted launch with planted hooks, which record whether the pull request's own file is in the tree when they run, leaves no record that it was; a stand-in `mise` is called before and after the move, a missing one is skipped, and a failing one stops the launch; a reused worktree with uncommitted work stops; a failing setup prints the exact line; lock files are marked and then restored; a reused worktree of an untrusted pull request, with a marked lock file and a planted `post-checkout` hook, is restored with no hook run. The terminal's command, run by zsh, bash and `sh` with a stand-in `claude`, delivers a prompt path that holds spaces, both kinds of quote, `$(...)` and a newline. For the precheck: nothing waits gives 1; a pull request that was never reviewed gives 0; housekeeping that is due gives 0; a failed `gh` call gives 0; running out of time gives 0; no file is written; the first work that is found ends the check; `--timing` prints a line for each part; each optional way gives the full check's answer on the recorded queue, and falls back on an error, on a missing field and on a missing time; a review that was launched minutes ago is no work, one whose launch is gone is work, and one that the sweep holds back, for an open terminal, two launches or a second launch that failed, is work until the state records it for the day and the head, also with an unread draft elsewhere; an agent on a limit that no sweep has recorded gives 0 once, and 1 after the sweep; a check whose time ran out names the part that it was in. For the review's fixes: a planted `post-index-change` hook and a planted file monitor run in no git call of the launch or the sweep, and in no git call of the agent's terminal; a lock file whose name is a pathspec restores nothing else; an entry is trusted only by the member that is named exactly `trusted`; the terminal's command delivers a value with a quote and a backslash in it; one row of Orca's list that cannot be read does not hide a wave's panes; two failures whose errors end alike are both printed; a review that was kept because `lsof` failed is not recorded as kept, and neither is one whose tab the same sweep closed, while one with a process in its tree is. For the launch: a second run within fifteen minutes opens nothing, a run with the first terminal still open opens nothing and says to close it, a run with an agent in the worktree opens nothing, and a run with neither launches again and records the second attempt; a second launch that fails on a worktree with uncommitted work is recorded, and the next pull request of the wave is launched; a record in another plan file holds a launch back. For the sweep: a review that was launched twice with no agent left leaves the plan, the next one takes its place, and the section names it once a day with `--quiet-repeats`, as a kept worktree and a held agent are named. For the completion: each shell gets a script, each kind of word is offered, and no completion ends with a notice. A lock whose holder is gone is taken over. A plan for a stack of two pull requests names both in one wave order. With `--quiet-repeats`, a fault is printed once on a day and left out after that, and a new fault is printed at once. Two entries with equal keys keep their order. A reset time in a named zone gives the same instant on a machine with no zone files.

#### Stage 6: `gadfly bot`

The three trials that this stage rests on have run, and entry 92 writes what they showed into `docs/bot.md`. Orca makes no bot from a terminal, so the owner makes it. An edit of the prompt and the precheck leaves the schedule and the state alone, and resets the precheck's time limit. The `PATH` that Orca gives a precheck held `gh` and `git` and did not hold `orca`.

86. **`internal/bot/describe.md`, `steps_sweep.md`, `steps_daily.md`, `steps_setup.md`** (Create, shipped text, built into the binary). What each MUST say:
    *   `describe.md`: the bot runs gadfly's review sweep for its owner. It reviews nothing itself and posts nothing on GitHub. Its steps come from `gadfly bot print`.
    *   `steps_sweep.md`: start one Orca worker in the workspace of the project that the settings name, with `orca orchestration worker-start`, and have it run the sweep of the batch skill, so that each review's worktree nests under that project. The sweep approves its own plan, so launch without asking, and never ask about a pull request that the report leaves to the owner. Report one line for each launched pull request, and one for each that the launch tried and could not start or step that failed, with its reason. The spec names what the worker passes on: the launch's lines, each `FAILED` and `review-batch:` line, the sections of what only the owner can clear, and each `kept` line of the housekeeping. It leaves out the owner's picks, the skipped pull requests but for the ones that this machine cannot host, and each kept line whose reason passes by itself, so that the bot does not report the whole queue on each hour. With `--quiet-repeats` the sweep prints the line of a pull request that the machine cannot host once on a day. The worker runs the sweep with `--quiet-repeats`, so the sweep itself leaves out what it already said today. End with no message when another sweep holds the lock or there is nothing to say. The spec goes to Orca on stdin, with `--spec-file -` and a quoted here-document: inside an argument a shell would run its backticks as a command.
    *   `steps_daily.md`: run `gadfly update`, and report its last line, or its `fix:` line when it refuses.
    *   `steps_setup.md`: how to make the bot in Orca, with the name of `bot.name` and the text of `describe.md` to paste, and the command that writes the bot's image to a file. The binary carries that image, `internal/bot/avatar.png`, and `gadfly bot image <file>` writes it. gadfly sets no image in Orca: Orca takes one in its own app, where it makes the bot.
87. **`internal/bot/state.go`** (Create). `bot.json` in the state folder, with the keys that the table of kept files gives.
88. **`internal/bot/bot.go`** (Create). `Status`, `Setup`, `Update` and `Print`.
    *   `Setup` looks for a bot named `bot.name` in `orca bot list --json`. With none, it prints the text of `steps_setup.md` and stops with status 1. With one, it records the name and leaves the soul alone.
    *   `Setup` then finds the Orca project whose `displayName` in `orca repo list --json` is `bot.project`. With none, it creates a folder of that name under `bot.projectFolder`, makes it a git repository with one empty commit, and adds it with `orca repo add`. With two, it refuses and names both. It also refuses two bots with the name `bot.name`, and a project folder that holds files and is no git repository of its own, which is somebody's own. A folder inside another repository is made a repository of its own. A folder that Orca already tracks under another name than `bot.project` is refused, because the bot's steps look the project up by that name.
    *   `Setup` then creates the two automations, named by `bot.sweepName` and `bot.dailyName`, unless the bot already has one of that name, or one with the id that `bot.json` records for it. It passes `--bot`, `--name`, `--prompt`, `--trigger` with the schedule of the settings, `--precheck`, `--precheck-timeout` and `--disabled`. The prompt of each is the fixed sentence with the binary's full path, such as "Run `/full/path/gadfly bot print sweep` and follow what it prints." The prechecks are `/full/path/gadfly sweep --check` and `/full/path/gadfly update --check`, with `bot.precheckSeconds` as Orca's limit.
    *   `Setup` then records in `bot.json` the folder where it found each of `orca`, `gh`, `git` and `loupe` on its own `PATH`. `Setup` and `Update` replace a program's recorded folder only when they find the program.
    *   `Update` reads each automation, compares its prompt, its precheck and the precheck's time limit with what this binary would write, and edits the ones that differ. It passes `orca automations edit` the id, `--prompt`, `--precheck` and `--precheck-timeout`, and no other flag. It keeps an old prompt of several lines in a file before the edit. With no Orca, an Orca from before bots, no bot of that name or no automation, `Update` does nothing, reports no failure, and returns the reason, which `gadfly bot update` prints in place of "current". `Stale` answers the same comparison with no edit, for `update --check`.
    *   `Status` prints the bot, and for each automation its schedule, whether it is on, whether its two strings and the precheck's time limit are current, and how many of its last runs were skipped by the precheck, over the number that `bot.statusRuns` gives. It names a program whose recorded folder no longer holds it. It also names any other automation of the bot, which gadfly leaves alone.
    *   `Print` fills in the settings' values and the binary's full path. It writes nothing.
89. **`internal/orca/bot.go`** (Create), **`internal/orca/schema.go`** (Modify). The calls `bot list`, `repo list`, `repo add`, and `automations list`, `create`, `edit` and `runs`, and `orchestration worker-start`, which the printed steps name and gadfly never calls. `automations show` is not needed: the list carries each field. An edit names its automation with `--id`. The fields that the package reads: of a bot, `id`, `name` and `paused`; of a repository, `id`, `displayName` and `path`; of an automation, `id`, `name`, `bot` (an object with `botId`), `enabled`, `prompt`, `precheck` (an object with `command` and `timeoutSeconds`), `rrule` and `nextRunAt`; and of a run, `status` and `error`. A run that the precheck stopped has the status `skipped_precheck`, which a trial showed. `--trigger` takes the five cron fields of the setting, which Orca stores in `rrule`, and `--bot` takes the bot's name; a trial showed both. The steps start the worker with `orca orchestration worker-start --worktree <workspace> --agent claude --task-title <title> --spec-file -`, with the spec on stdin. Each entry of the table says whether only the bot uses it, so that `gadfly doctor` does not fail a batch for an Orca from before bots, and a call that Orca answers with `Unknown command` is told apart from a refusal.
90. **`internal/cli/bot.go`** (Create, command). `gadfly bot status`, `setup`, `update` and `print <name>`, in a group of the help of their own, "Bot": they manage an Orca bot, and a person who reviews by hand needs none of them. `print` ends with no notice of a newer release, because a bot reads its output at every run.
91. **`internal/cli/update.go`, `internal/update/install.go`, `internal/cli/batch.go`, `internal/cli/sweep.go`** (Modify). `--finish` runs the bot's update after the plugin, and so does an update with nothing newer. A bot's update that fails exits 1 and names `gadfly bot update`, also when a harness's plugin failed in the same run. `update --check` exits 0 when an automation's strings differ, but for a build that is no release: `gadfly update` refuses such a build before it reaches the bot's update, so the daily run could only report that refusal. A `--check` run of `sweep`, `batch sweep` or `update` first adds folders after the folders of its own `PATH`: those of `bot.precheckPath`, or else the ones that `bot.json` records. It sets its own `PATH` to the longer list, so each program that it starts has it too. A missing `bot.json` adds nothing.
92. **`docs/bot.md`** (Create, user guide), **`skill-guides/gadfly-cli.md`, `README.md`** (Modify). How to set up the bot and its two automations, what the trials showed, and how to hand gadfly an automation that the owner wrote: name the bot in `bot.name` and the automation in `bot.sweepName`, run `gadfly bot setup` for the project and the daily automation, and `gadfly bot update` rewrites the automation's two strings, keeps the owner's prompt in a file, and leaves its schedule and its on or off state alone. The command reference is the guide of the skill `gadfly-cli` since stage 5, so the commands are described there and `docs/cli.md` stays a pointer.
93. **`internal/bot/EGM.md`** (Create), **`internal/cli/EGM.md`, `internal/orca/EGM.md`, `internal/update/EGM.md`, `internal/doctor/EGM.md`** (Modify).
    *   **93a. `internal/doctor/doctor.go`, `internal/doctor/checks.go`, `docs/install.md`** (Modify). A run for the bot holds each row that the batch skill needs, because the bot runs that skill's sweep. The `orca-schema` row is a gap for the bot alone when Orca lacks only what the bot uses.

**Cases.** With no bot, `setup` prints the setup text and stops with status 1. With one, it creates the project and both automations. A bot with the name is adopted and its soul is not touched. Two projects with the name are refused. Both prechecks hold the binary's full path. `update` rewrites a changed prompt, passes the precheck's time limit, and passes no schedule. `status` counts the skipped runs, and names a program whose recorded folder no longer holds it. A `--check` run whose `PATH` lacks `orca` finds it in a recorded folder, and `bot.precheckPath` replaces the recorded folders. `print` gives each of the three texts, with the settings' values in place. With its state file lost, `setup` finds both automations by name and makes no third.

#### Stage 7: flavors

94. **`embed.go`** (Create, at the repository's root, package `gadfly`). It builds the review material into the binary: `core/checklists`, `core/lenses`, `core/recon` and `core/references`. The flavor code reads it for the three uses that the Technical Plan names, and never as a review's source.
95. **`internal/flavor/frontmatter.go`** (Create). It reads the plain `key: value` lines at the top of a markdown file, with a value bare or in quotes. The flavor code needs six keys (`name`, `supports`, `parent`, `replaces`, `replaces-sha256`, `replaces-version`) and never reads `when` or `applies-to`, which a skill judges. It can rewrite the last two record lines and changes nothing else in a file.
96. **`internal/flavor/chain.go`** (Create). It builds the chain from the chosen flavor through each `parent` to the default flavor. The top file is `gadfly-flavor.md`, or `gadfly-overlay.md` when the first is absent. These are faults: a loop, a parent that is missing, a top file that is missing, and a `supports` value that differs from the major version. In a review that version is the plugin's, from `<root>/package.json`. At a terminal it is the binary's. Until stage 8, a `flavor` or a `parent` of `extension:<name>` is a fault that says so.
97. **`internal/flavor/override.go`** (Create). It reads each file under `overrides/`. `replaces` is the file's path from the plugin's root, and it MUST equal the file's own path under `overrides/`. The path MUST lie in one of the four folders of entry 94. The file that it names MUST exist in the chain below. Where a parent flavor also overrides that file, the child's `replaces-sha256` is the hash of the parent's override, which is the file that it replaces. `replaces` is still the file's path in the plugin. Each breach is a fault. So is a file in a slot folder that has the name of a file below it and no record. An override whose recorded hash differs is behind, which is a notice and not a fault.
98. **`internal/flavor/resolve.go`** (Create). It writes the tree in effect as copies into `~/.local/state/gadfly/resolved/<id>/core/`, with a `manifest.json` that names where each file came from and each override's record, and lists the files of each slot. The same code runs in two ways. At a review it reads the plugin's files at `--root`. Ahead of time it reads the binary's own copy of entry 94. Both give the same id when the two copies hold the same files. When the tree for an id exists, only its time is set, and a refused write of the time is ignored. When it is missing and the write is refused, the command stops with a fault whose `fix:` line is `gadfly flavor resolve`. It builds the tree from the four folders of entry 94 at `--root`, with each flavor applied from the bottom of the chain up, and with a flavor's `grounding` and `after-review` folders added. The id is the first 12 hex digits of a SHA-256 over one line for each file (its path and its hash, in path order) and one for each override's record. A tree that exists is used as it is. A new one is written under a temporary name and renamed, so that two resolves at once leave one whole tree. A resolve sets the modification time of the tree that it uses, and removes each tree that was not used for `flavors.keepDays`, where the folder can be written.
99. **`internal/flavor/defaults.go`** (Create). It reads each flavor's `defaults.json` and gives `internal/settings/resolve.go` the function that it left open. `flavor` or `update.version` in the file is a fault.
100. **`internal/flavor/coverage.go`** (Create). The lines that Coverage copies:
    *   `flavor: default`, or the chain, such as `flavor: acme on default`
    *   one line for each override: its path, the flavor that holds it, and `current` or `behind since <version>`
    *   `gadfly: <version>`, and the line `warning: the plugin is at <version> and gadfly is at <version>` when the two differ
101. **`internal/flavor/check.go`, `internal/flavor/keep.go`** (Create). `check` judges an override of a default file against the binary's copy. For one that is behind, it fetches the file at the recorded version's tag with `ghcli.FileAtTag`, which this stage adds, and prints the difference from the binary's copy. When the fetch fails, it says so, names both versions, and prints the override against the binary's copy. `keep <file>` takes the override's path, rewrites its two record lines to the hash and the version of the file that it replaces now. An override of a parent flavor's override is judged against that parent's file, by its hash alone. A flavor carries no version, so `replaces-version` is empty there and no older text can be fetched. `check` exits 0 when every override is current, 1 when one is behind, and 3 for a fault.
102. **`internal/cli/method.go`** (Create, command). `gadfly method resolve --root <plugin folder> [--harness <name>]`. It prints lines of `key: value`:

    ```text
    flavor: acme on default
    core: /home/user/.local/state/gadfly/resolved/3f2a9c81b04e/core
    model.second-opinion: <the model that a flavor sets>
    coverage: flavor: acme on default
    coverage: override: core/lenses/security.md by acme (current)
    coverage: gadfly: 4.1.0
    ```

    With the default flavor alone, `core:` is `<root>/core` and nothing is written. A `model.<tier>` line appears only for a tier that the settings or a flavor set for that harness. The command exits 3 for a fault in a flavor, and 1 when the major versions of the plugin and the binary differ.
103. **`internal/cli/flavor.go`** (Create, command). `gadfly flavor`, `gadfly flavor check`, `gadfly flavor keep <file>` and `gadfly flavor resolve`, which writes the tree ahead of time.
104. **`internal/settings/resolve.go`, `internal/cli/settings.go`, `internal/cli/update.go`, `internal/batch/env.go`, `internal/batch/launch.go`, `internal/batch/launchtab.go`, `internal/batch/sweeprun.go`, `internal/doctor/checks.go`** (Modify). The flavor's defaults enter the order of sources, after the user's file. The label table is read from `batch/abbrev.json` of the first flavor that has one, from the chosen flavor toward the default, and the messages for a bad table already name the file that was read. The refusal that `launch` prints when two repositories get one label names `$GADFLY_OVERLAY/batch/abbrev.json` today (line 1330 of `review-batch`). It names `batch/abbrev.json` in the chosen flavor's folder, or says to set a flavor when none is set, and the Go test that was ported from `launch.test.js` changes with it. The launch adds the flavor's variable and the binary's folder on `PATH` to the terminal's command, and `--add-dir ~/.local/state/gadfly/resolved` to the agent's, and the launch test that counts the command's values changes with it. It adds them only when a flavor is in effect. When the session that starts the launch has the flavor turned off, the launch passes the empty variable on. `doctor` gains a row, `flavor`, that runs the flavor check. The three review skills need it, and its fix is the line that `gadfly flavor check` prints. `gadfly settings set flavor`, `gadfly update` and `gadfly sweep` write the resolved tree ahead of time.
105. **`core/references/slots.md`** (Modify). Step 1 becomes "Bind the flavor", and a skill does it at its first step. It runs `gadfly method resolve --root <root> --harness <harness>` and binds `<core>` to the folder that the `core:` line names. A resolve command that fails stops the review with its error. The skill's file has already stopped a run with no `gadfly`, so the step has no second way to find the material. Step 2 takes a slot's files from the list in the resolved folder's `manifest.json` when a flavor is on top, and lists `<root>/core/<slot>/` as today with the default flavor alone. The rule that an overlay file with a core file's name stops the review moves into the binary. Step 4 copies each `coverage:` line.
106. **`core/references/*.md`, `skills/gadfly-review-pr/references/finding-fields.md`, `reviewer-watchdog.md`, `summary.md`** (Modify). Each `<root>/core/` becomes `<core>/`, except where it names `core/scripts/`. A search of the repository for `<root>/core/` finds every place. The three reference files of the PR skill hold six of them. `core/references/routing.md` passes `--lenses <core>/lenses` in each call of the routing script, which would otherwise read the variable itself. `core/references/selection.md` says "a flavor's grounding".
107. **The stub and the guide of `gadfly-review-local`, `gadfly-review-pr` and `gadfly-review-repo`** (Modify). Every point is a change to the guide, and the script writes the stub from it.
    *   Each guide's `allowed-tools` gains two lines, which the script writes into the stub after the command that loads the guide: `Bash(gadfly method resolve *)` and `Read(~/.local/state/gadfly/resolved/**)`.
    *   Each first step gains one sentence that binds `<core>` as `<root>/core/references/slots.md` says. That one path keeps `<root>`, because it is read before `<core>` is bound.
    *   Each `<root>/core/` becomes `<core>/`, except where it names a script.
    *   The line of the PR skill's guide that gives the routing script's flags gains `--lenses <core>/lenses`.
    *   The Coverage step of each copies the `coverage:` lines where it writes `overlay: none`.
    *   "With no overlay set" becomes "with the default flavor alone", and "the overlay's" becomes "a flavor's".
    *   The caps of the local and PR skills rise by the words added, at most 30 each.
108. **`skill-guides/gadfly-review-batch.md`** (Modify). It says "flavor" where it says "overlay" for the label table.
109. **`harnesses/claude/runtime.md`, `harnesses/codex/runtime.md`, `harnesses/pi/runtime.md`** (Modify). The Claude Code and Pi files say that a `model.<tier>` line from the resolve command wins over the table. The Codex file says that a flavor's tier model has no effect there, and that a review with a flavor needs the resolved folder to exist already, because the sandbox refuses the write. The Claude Code file's sentence on reading the variable goes, because the resolve command reads it. Its lines 39 and 45 name `<core>/`, and line 45 says that with a flavor on top a slot's files come from the manifest.
110. **`hooks/hooks.json`, `hooks/deny-github-writes.sh`** (Create, plugin hook), **`hooks/EGM.md`** (Create). A `PreToolUse` hook on the Bash tool, in bash, which needs `jq`.
    *   It acts only when the `agent_type` field of its input names this plugin's `reviewer`, `verifier` or `codebase-reviewer`. It reads the plugin's name from the manifest. Anywhere else it allows the call. A trial showed the field inside a plugin's agent, as `<plugin>:reviewer`, and that the main session's input has no such field.
    *   It first folds away a path, or a `which` lookup, in front of `gh`, `git` and `loupe`.
    *   A command counts where its name stands at the start of the line, or after a space, `;`, `&`, `|` or `(`, so a compound command is covered.
    *   It denies these verbs of `gh pr`: `review`, `comment`, `merge`, `edit`, `close`, `ready`, `reopen`, `create`, `checkout`, `update-branch`, `lock` and `unlock`.
    *   It denies these verbs of other `gh` groups. `issue`: `comment`, `create`, `close`, `edit`, `delete`, `reopen`, `lock`, `unlock`, `pin`, `unpin`, `transfer`, `develop`. `release`: `create`, `delete`, `edit`, `upload`, `delete-asset`. `workflow`: `run`, `enable`, `disable`. `run`: `rerun`, `cancel`, `delete`. `repo`: `create`, `delete`, `edit`, `rename`, `archive`, `unarchive`, `fork`, `sync`. `label`: `create`, `edit`, `delete`, `clone`. `secret` and `variable`: `set`, `delete`. `gist`: `create`, `edit`, `delete`.
    *   It denies `gh api` with a method of POST, PUT, PATCH or DELETE; `gh api graphql` with the word `mutation` or with `--input`; and any other `gh api` with a body field (`-f`, `-F`, `--field`, `--raw-field` or `--input`) and no explicit GET.
    *   It denies `git push`, with any global options before it, and `loupe publish` and `loupe review`.
    *   When it cannot run, because `jq` is missing or its input or the manifest cannot be read, it prints a notice on stderr and allows the call.
    *   The `bash` row of the checks table gains the three review skills on Claude Code as a `note`, because a missing program there turns the hook off and stops no review.
111. **`tests/deny_github_writes_test.py`** (Create, test). One input for each rule that denies, one for a read that is allowed, one for the main session, and one for each way of failing to run.
112. **`scripts/check_package.py`, `tests/check_package_test.py`, `mise.toml`, `package.json`** (Modify). A ninth rule: each of the three review skills MUST name `gadfly method resolve` in `allowed-tools`. The rule against the listed strings also reads `hooks/` and every `testdata` folder under `internal/`, so that a recorded file cannot hold a home path or a real organization. The package check reads `<core>/` as `<root>/core/`, in the rule that checks paths and in the rule against naming a slot file, so that neither stops seeing these references. The check gains `shellcheck hooks/deny-github-writes.sh`. `package.json` loses its `test` script, which matches no file since stage 5.
113. **`bench/run.sh`, `bench/pilot.sh`** (Modify). Each exports `GADFLY_FLAVOR` and `GADFLY_OVERLAY` as empty where it unsets the second today, because an unset variable would let a settings file choose a flavor. Each adds a rule that allows `gadfly method resolve`. The dry-run check of `run.sh` looks for `flavor:` where it looks for `overlay:`.
114. **`tests/bench_test.py`, `bench/README.md`** (Modify). The fixture line becomes `flavor: default`, and line 55 of the guide names the `flavor:` line. Its line 57 names the new allow rule.
115. **`docs/flavors.md`** (Create), **`docs/overlays.md`** (Delete). The guide to flavors: the folder, `parent`, overrides and their records, `defaults.json`, and the commands. It takes the place of the overlay guide and keeps what that guide says of a folder that only adds.
116. **`README.md`, `docs/how-it-works.md`, `docs/install.md`, `docs/cli.md`, `AGENTS.md`** (Modify). Prose that says "overlay" says "flavor", with a link to `docs/flavors.md`. `AGENTS.md` sends setting-specific text and a grounding step to a flavor.
117. **`internal/flavor/EGM.md`** (Create), **this design, `EGM.md`, `bench/EGM.md`, `scripts/EGM.md`, `core/EGM.md`, `harnesses/EGM.md`, `internal/cli/EGM.md`, `internal/settings/EGM.md`, `internal/batch/EGM.md`, `internal/doctor/EGM.md`, `internal/update/EGM.md`** (Modify).

**Cases.** The Go reader of frontmatter gives the same value as the package check's reader, for every key and every file that both read. The default flavor alone prints `flavor: default` and writes nothing. An added lens is in the tree. An override is in the tree and the file that it replaces is not. The routing script, given `<core>/lenses`, picks the overriding lens. A changed parent file gives `behind` in the manifest and in Coverage, and a new id. Each fault of entries 96 and 97 exits 3 and names the file. A child overrides a parent's override. Two resolves at once leave one whole tree. An old tree is removed. `defaults.json` with `update.version` is a fault. A variable that is set and empty gives the default flavor. `gadfly-overlay.md` is accepted where `gadfly-flavor.md` is absent. `check` says so when `gh` cannot fetch. Different major versions of the plugin and the binary exit 1. The launch's command holds the flavor's variable, the `PATH` and `--add-dir`. A tree that `gadfly flavor resolve` wrote from the binary's copy has the id that a review works out from the same files in the plugin. A review that finds no tree and cannot write one exits 3 and names `gadfly flavor resolve`.

#### Stage 8: extensions

118. **`internal/extension/registry.go`** (Create). `extensions.json` beside the settings file: a list of entries, each with a name, a program and its arguments. A name is a lower-case letter followed by up to 31 lower-case letters, digits or hyphens. Only `Add` and `Remove` write the file. `Add` refuses a name that a built-in command has.
119. **`internal/extension/types.go`** (Create). The answer of each call:
    *   `describe`: `name` (text), `version` (text), `api` (the number 1), `provides` (a list of `flavor`, `checks` and `commands`), and `commands` (a list of objects with `name` and `summary`)
    *   `flavor`: `path` (the absolute path of a folder)
    *   `checks`: `checks` (a list of objects with `id`, `summary`, `ok` as true or false, `error` and `fix`)
120. **`internal/extension/call.go`** (Create). It starts the program with the call's name as one more argument. For `describe`, `flavor` and `checks` it reads one JSON object, under the call's time limit from the settings. For `run` it hands input and output through and returns the status, with no limit. It makes `describe` before every other call. An `api` other than 1 is a fault. For the first three, an answer that is not JSON, an exit status other than 0, or a call past its limit is a failed call. When `describe` fails, `add` records nothing and exits 3. On `add`, gadfly makes `describe` and then `flavor`, when the extension provides one. When `flavor` fails there, the extension is recorded with no folder, and a `flavor` setting that names it is a fault until a sync succeeds. When `flavor` fails on a later sync, the folder of the last good call is kept, and the output says so. `remove` also deletes the record of the last sync. A `flavor` setting that names an extension which is not registered is a fault.
121. **`internal/extension/sync.go`** (Create). It makes the `flavor` call and records the folder, the time and the extension's version in `extensions/<name>.json` in the state folder. A review reads that record. A sync then writes the resolved tree ahead of time. A sync that fails keeps the folder of the last good answer and records `triedAt` and `lastError`. `Due(when)` says whether `extensions.syncOn` holds one of `precheck`, `sweep` or `review`, and for `review` whether the last answer is older than `extensions.reviewMaxAgeHours`.
122. **`internal/extension/testdata/fakeext/main.go`** (Create, test program). An extension that the tests build and register. It answers each call, and can be told to hang, to fail, or to answer with another API version.
123. **`internal/cli/extension.go`** (Create, command). `gadfly extension add <name> -- <program> [arguments]`, `remove <name>`, `list`, `sync` and `run <name> <command> [arguments]`.
124. **`internal/cli/root.go`** (Modify). Each registered extension's name becomes a shortcut command, unless a built-in has the name. When `extensions.json` cannot be read, root prints a warning, adds no shortcut and goes on, so that one bad file does not stop every command.
125. **`internal/flavor/chain.go`, `internal/flavor/coverage.go`, `internal/flavor/keep.go`** (Modify). The value `extension:<name>` resolves to the folder that the extension last returned. Coverage gains a line with the extension's name and the time of its last sync. `gadfly flavor keep` refuses a flavor that an extension supplied. 
126. **`internal/doctor/doctor.go`, `internal/cli/update.go`, `internal/batch/sweeprun.go`, `internal/cli/method.go`** (Modify). `doctor` lists each extension, whether it answers, its checks beside gadfly's own, a sync that is older than `extensions.syncWarnDays`, a refresh that failed, and a shortcut that a built-in has taken. `--finish` runs the sync. Each of the three other places asks `Due` and runs the sync when it says so: `update --check` before it decides, with what is left of `update.checkSeconds` as the sync's limit; a sync that runs out counts as failed, and the exit status is what it would be without it; `gadfly sweep` before it plans; and `gadfly method resolve` before it resolves.
127. **`docs/extensions.md`** (Create, the API's contract), **`docs/cli.md`, `README.md`** (Modify). Version 1 of the API: each call, each answer's fields, the time limits, and what gadfly refuses.
128. **`internal/extension/EGM.md`** (Create), **`EGM.md`, `internal/cli/EGM.md`, `internal/flavor/EGM.md`, `internal/batch/EGM.md`, `internal/doctor/EGM.md`, `internal/update/EGM.md`** (Modify).

**Cases.** `add` records the extension and prints what it describes. `add` refuses a built-in's name. An unknown API version exits 3. A call that hangs counts as failed after its limit. The chain uses the folder that `flavor` returned. `doctor` shows the extension's checks. `run` returns the command's status. A shortcut that a built-in has taken is reported. Coverage names the time of the last sync. `gadfly flavor keep` refuses an extension's flavor. With the default setting, `update --check` runs the sync and a review does not. A sync that fails in `update --check` leaves its exit status as it was. With `review` in the setting, a review whose record is older than the limit runs the sync, and one whose sync fails goes on with the last folder and a line in Coverage.

#### Files that a reader would expect to change, and do not

*   `core/scripts/route.py` and `core/scripts/routing.json`: the routing script is part of the method and is not ported. It is handed its lens folder.
*   Every file in `core/lenses/`, `core/checklists/` and `core/recon/`, and the three agent contracts in `agents/`.
*   `scripts/release.sh`: the release command is unchanged. The release gate gains the guides' folder as part of the method.
*   The three runtime files in `harnesses/`: a guide names the same values as `SKILL.md` did, and each runtime file already says what they mean in its harness.
*   `bench/pass_rule.py`, `bench/cases.txt` and the judge: a Non-Goal.
*   `harnesses/codex/permissions.json`, `harnesses/codex/models.toml` and `harnesses/codex/review-agent.py`: Codex asks for no approval, so it needs no rule for `gadfly`, and it takes no tier model from a flavor.
*   `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json` and `.release-please-manifest.json`: release-please bumps their versions, and nothing else in them changes. The two marketplace files hold no version and do not change. Claude Code finds `hooks/hooks.json` by its place in the plugin.
*   `lefthook.yml`: it runs `mise run check`, which gains the Go steps.

### Verification Plan

*   **Compilation/Build**: `mise run build` writes `dist/gadfly`. `goreleaser release --snapshot --clean` builds the four targets without a release.
*   **Unit Tests**: `go test ./...` and `python3 -m unittest discover -s tests -p '*_test.py'`, both inside `mise run check`. Each stage's cases above MUST be among them.
*   **Static Analysis & Linting**: `go vet ./...`, `golangci-lint run`, `shellcheck`, `actionlint` and `python3 scripts/check_package.py`, all inside `mise run check`.
*   **Test Coverage Requirement**: no percentage. No case is lost: each of the 48 cases of the queue's tests and each of the 190 cases of the batch's tests, less the four that test how the Node sweep starts `gadfly queue`, has a Go test with the same input and the same expected value. The pull request that removes a script lists each old test name beside its Go test.
*   **E2E/Integration**: each item says what is observed, and whether it gates a landing.
    *   **The recorded output of the reference.** `internal/queue/compare_test.go` and `internal/batch/compare_test.go` pass. Gates stages 4 and 5.
    *   **CUJ 8, on real data.** The two dry-run reports match section by section. Gates stage 5.
    *   **Two attended launches.** A person sees a trusted pull request's agent start at the pull request's head, and an untrusted one start with no setup, and with no hook run after its tree held the pull request's files. Needs the engineer's go. Gates stage 5.
    *   **The precheck's time.** `gadfly sweep --check --timing` runs through one working day on the owner's real queue. The slowest run MUST be under 30 seconds, which is two thirds of the default of `sweep.checkSeconds`. If it is not, the default changes before the stage lands. Gates stage 5.
    *   **CUJ 13, in each harness.** In Claude Code, Pi and Codex, a person asks for the queue and for a local review, and sees the agent run `gadfly skills get` before anything else and follow what it printed. For `gadfly-review-pr`, whose guide is the largest, the agent has read the line that ends the guide before it acts. Gates the release that carries stage 4b. Run so far, all headless:
        *   Claude Code 2.1.330, the queue skill: the first call was `gadfly skills get`, the second `gadfly queue`, and the run printed the queue.
        *   Claude Code, `pr-description` with an argument: the first call was `gadfly skills get`, and the run used the argument.
        *   Claude Code, the same with no `gadfly` on `PATH`, while the stubs still sent the agent to the copy beside them: the command failed, the agent read the copy, and said so. The stubs stop now, and CUJ 10 below has that trial.
        *   Claude Code, the largest guide: the output was cut to 2 KB with the path of a file, and the agent read the file and gave the guide's last line.
        *   Claude Code, the PR skill with a number as its argument, in a folder that is no clone: the agent loaded the guide, read the rest from the file that the harness kept, echoed the argument that the stub bound, and stopped at the guide's check of the repository. Run again with the stubs as the script writes them now, with the same result.
        *   Codex 0.171.0, the largest guide: all 357 lines arrived. An output of 45,000 bytes of the same text arrived whole too.
        *   Not yet run: a review skill from start to end, any skill in Pi, and any skill in Codex.
    *   **The bench's dry run.** `bench/run.sh --dry-run` passes, which shows that the candidate read the guide of the binary that the bench built. It spends quota, so it needs the engineer's go. Not yet run. Gates the bench run that the release needs.
    *   **CUJ 10 and CUJ 11.** On a machine with the plugin and no `gadfly` on `PATH`, a skill stops and prints the install command, with and without `GADFLY_FLAVOR` set, and reads no file of the plugin's `core/`. Gates stage 4b. Run once, headless in Claude Code 2.1.330, for `gadfly-pr-description` with no flavor set: the agent ran `gadfly skills get`, which failed, and then stopped and printed the install command. It made no other call.
    *   **CUJ 6, CUJ 7 and CUJ 12.** A review with a test flavor that overrides one lens has `override:` and that lens's file in its Coverage. After the default's lens changes, `gadfly flavor check` exits 1 and names the override. A review that the sweep launched has the same `flavor:` line. Gates stage 7.
    *   **The bench, twice.** One run of `mise run bench` on the commit of stage 3 gates the first release that carries an archive. One run on the commit of stage 7, with the default flavor, gates the next release. Each prints PASS and runs only on the engineer's go. Each also needs the two manual checks that `bench/README.md` asks for, one real pull-request review and one real repository review, because the bench runs neither skill and both stages change them. A line goes into `bench/passes.txt` only after all three.
    *   **CUJ 9.** With the test extension registered, `gadfly doctor` prints its check, and `gadfly extension run` returns its command's status. Gates stage 8.
    *   **CUJ 1.** On a machine with no loupe, `gadfly doctor` exits 1 with the two lines, and `gadfly doctor --fix` ends with exit 0. Observed once by hand. Gates stage 1.
    *   **CUJ 4.** `gadfly bot status` reports both automations as current after `setup`. With the hourly automation on, Orca records one idle hour as `skipped_precheck`. Observed once by hand. Gates stage 6.
    *   **CUJ 5.** After the release that follows stage 7, the bot's chat names both releases. Observed once, and gates nothing, because `gadfly update` installs only a release.
    *   **G2.** Over the first week with the hourly automation on, `gadfly bot status` counts the hours that the precheck skipped. Observed, and gates nothing.

--------------------------------------------------------------------------------

*Drafted with EGM*

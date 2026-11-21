# The `gadfly` command

`gadfly` is the command-line program of the gadfly review skills. [Install](install.md#the-gadfly-binary) says how to get it.

## Exit statuses

Every command exits with one of these:

| Status | Meaning |
|---|---|
| `0` | The command did what was asked, or the answer is yes. |
| `1` | A check failed, the answer is no, or the command refused. |
| `2` | The arguments are wrong. |
| `3` | A fault, such as a call to another program that failed. |

A command that fails prints an `error:` line on stderr. When there is a command that mends it, a `fix:` line follows.

## `gadfly --version`

Prints `gadfly` and the version. A release prints three numbers, such as `gadfly 3.4.0`. A build from a clone prints what `git describe` gave, such as `gadfly v3.3.0-12-gabc1234`. A build that set no version prints `gadfly dev`.

## `gadfly doctor`

```
gadfly doctor [--fix] [--for <name>]
```

`doctor` checks what the machine is missing for gadfly. The Requirements table in [Install](install.md#requirements) lists each check and which skills need it.

It prints one line for each check: a word, the check's id, and what the check looked for. Some lines end with a detail in brackets, such as a version.

| Word | Meaning |
|---|---|
| `ok` | The machine has it. |
| `gap` | The machine lacks it. An `error:` line and a `fix:` line follow. |
| `skip` | The check did not run, because the check that it depends on has a gap, or because it does not apply to this build. |
| `note` | The check reports a fact and can never be a gap. |

An example, from a machine with no loupe:

```
$ gadfly doctor --for gadfly-review-pr
ok    git             git runs
ok    python3         python3 runs
ok    jq              jq runs
ok    gh              the GitHub CLI runs
ok    gh-login        gh is logged in with the repo and read:org scopes (octo)
gap   loupe           loupe is 0.26.0 or later
error: loupe is not on PATH
fix: gadfly doctor --fix
skip  plugin-version  the gadfly plugin in each harness is at this binary's version (this build is not a release)
```

| Flag | Effect |
|---|---|
| `--for <name>` | Run only the checks that one skill needs. `<name>` is a skill's name, such as `gadfly-review-local`, or `bot` for the Orca bot that runs the sweep. Any other name is a usage error. |
| `--fix` | Install loupe when it is missing, then run the checks. It fixes nothing else. |

`--fix` downloads the installer of loupe's latest release with `gh`, compares it with the release's checksums, and runs it. The installer also sets up loupe's own plugin in each harness. `--fix` refuses in three cases, and prints the command to run instead:

- No terminal is attached to its input and output. Somebody must watch an install.
- A loupe is on `PATH` and is older than 0.26.0. Update that one with `loupe update`.
- That loupe was installed by mise. Update it with mise.

`doctor` exits:

- `0` when no check has a gap.
- `1` when a check has a gap, or `--fix` refused.
- `2` for wrong arguments.
- `3` when a program that is present fails in a way that its check does not expect. `doctor` stops at that check and names it.

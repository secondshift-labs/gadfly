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

## Color

A command colors its lines when its output is a terminal that has color. The text is the same with and without color, so a pipe, a script and an agent get plain text. Set `NO_COLOR` to turn color off on a terminal too.

The colors are loupe's: the Catppuccin palette, in its dark half unless `COLORFGBG` says that the background is light.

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
ok    settings        the settings can be read and every key is known (no file)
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

## `gadfly settings`

```
gadfly settings [--json]
gadfly settings init [--force]
gadfly settings set <key> [value...]
gadfly settings unset <key>
gadfly settings edit
```

The Settings section of [Install](install.md#settings) lists each key, its type, its variable and its default, and says where the file is.

No skill reads the settings file yet: the skills still read the variables. A key takes effect in the release whose command first reads it, so keep each variable that you use today.

`gadfly settings` prints one line for each key: the key, its value and its source. The source is `variable`, `file` or `built-in`. A key with no value prints `-`. The first lines, on a machine that sets `GADFLY_CLONE_ROOT` and whose file holds two keys:

```
$ gadfly settings
flavor                        -                                                 built-in
cloneRoots                    ["/home/octo/code"]                               variable
orgs                          ["acme"]                                          file
lensModels                    -                                                 built-in
batch.max                     2                                                 file
```

| Command or flag | Effect |
|---|---|
| `--json` | Print one JSON object. Each key's path maps to an object with `value` and `source`. A key with no value has `null`. A value from a variable also has `variable`, the variable's name. |
| `init` | Create the file from the value of each settings variable that is set. With no variable set, it writes an empty object. It refuses a file that exists. |
| `init --force` | Replace a file that exists. Every key that was set by hand goes. |
| `set <key> <value>` | Replace the key's whole value, and create the file when it is missing. A list key takes one argument for each item, and no argument gives an empty list. |
| `set lensModels.<harness>.<tier> <model>` | Set one model of the `lensModels` object. |
| `unset <key>` | Remove the key from the file. It also removes a key that this `gadfly` does not know. It refuses the name of a group, such as `bot`, and a removal that would leave `sweep.checkSeconds` or `update.checkSeconds` not below `bot.precheckSeconds`. |
| `edit` | Open an interactive editor that fills the terminal. |

`set` prints the key and the value that it wrote. When a variable is set and gives the key its value, `set` also prints a `warning:` line, because the variable wins over the file for as long as it stays set.

A file can hold a key that this `gadfly` does not know, such as one that a newer `gadfly` wrote. `gadfly settings` ignores it and prints a `warning:` line on stderr, and `gadfly doctor` reports it. `set` leaves such a key in the file, and `unset` removes it.

### The editor

`gadfly settings edit` fills the terminal. It opens on a menu of eight groups, such as Batch and Update, with how many keys each has and how many are set. A group shows its keys with each value and its source. Under the list is what the selected line is for, what it takes, its default and its variable. Each change is written to the file at once.

| Key | Effect |
|---|---|
| `↑` `↓`, or `k` `j` | Move. `PgUp`, `PgDn`, `Home` and `End` move further. |
| `Enter` on a group | Open the group. |
| `Enter` on a key | Change the key. A key that is true or false flips. A key that takes named values shows them to pick from, and a list of named values is marked with `Space`. Any other key opens an input, where a list takes its items with commas between them. |
| `Enter`, while a value is typed or picked | Save the value. A value that fails its check is not saved, and the reason is shown. |
| `Esc`, while a value is typed or picked | Leave the value as it was. |
| `x` | Remove the selected key from the file. |
| `/` | Search every key, by its name and by what it is for. `Enter` changes the key that was found. `Esc` clears the text, and then leaves the search. |
| `Esc` | Go back to the menu of groups, or quit from it. |
| `q` | Quit. `Ctrl+C` quits from anywhere. |

The editor opens when a value in the file fails its check, so that the value can be mended there. Each model of `lensModels` has a line of its own, in the group Lens models. When that object holds a member that is not valid, one more line stands for the whole object, and `x` removes it.

A sentence that is wider than the terminal is wrapped. With color off, a `▏` marks where the next letter goes.

It needs a terminal on its input and output. A script or an agent uses `set` and `unset`, and the plain `gadfly settings` never waits for a key.

### Exit statuses

The commands exit:

- `0` when the command did what was asked. `unset` exits 0 when the key was not set.
- `1` when `set` refused a key that is not a setting or a value that fails its check, `unset` refused a group's name or a removal that breaks the order of two keys, `init` refused a file that exists, or `edit` has no terminal.
- `2` for wrong arguments, such as two values for a key that takes one.
- `3` when the file cannot be read, or a value from a variable or the file fails its check. The error names the key and where the value came from.

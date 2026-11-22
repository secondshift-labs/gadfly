# The `gadfly` command

`gadfly` is the command-line program of the gadfly review skills. [Install](install.md#the-gadfly-binary) says how to get it.

## Help

`gadfly --help` lists every command. `gadfly <command> --help` prints that command's usage, its options, and a few notes. The pages are short on purpose, and this guide describes each command at length.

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
gadfly settings [--format text|json]
gadfly settings init [--force]
gadfly settings set <key> [value...]
gadfly settings unset <key>
gadfly settings edit
```

The Settings section of [Install](install.md#settings) lists each key, its type, its variable and its default, and says where the file is.

A key takes effect in the release whose command first reads it. `gadfly update` reads the keys under `update`, and `gadfly queue` reads `orgs` and `queue.exclude`. The batch skill's sweep reads its queue from `gadfly queue`, so it follows those two keys too. For the rest, the other skills still read the variables, so keep each variable that you use for them.

`gadfly settings` prints one line for each key: the key, its value and its source. The source is `variable`, `file` or `built-in`. A key with no value prints `-`. The first lines, on a machine that sets `GADFLY_CLONE_ROOT` and whose file holds two keys:

```
$ gadfly settings
flavor                        -                                                 built-in
cloneRoots                    ["/home/octo/code"]                               variable
orgs                          ["acme"]                                          file
lensModels                    -                                                 built-in
queue.exclude                 ["author:app/dependabot"]                         built-in
batch.max                     2                                                 file
```

| Command or flag | Effect |
|---|---|
| `--format json` | Print one JSON object. Each key's path maps to an object with `value` and `source`. A key with no value has `null`. A value from a variable also has `variable`, the variable's name. |
| `init` | Create the file from the value of each settings variable that is set. With no variable set, it writes an empty object. It refuses a file that exists. |
| `init --force` | Replace a file that exists. Every key that was set by hand goes. |
| `set <key> <value>` | Replace the key's whole value, and create the file when it is missing. A list key takes one argument for each item, and no argument gives an empty list. |
| `set lensModels.<harness>.<tier> <model>` | Set one model of the `lensModels` object. |
| `unset <key>` | Remove the key from the file. It also removes a key that this `gadfly` does not know. It refuses the name of a group, such as `bot`, and a removal that would leave `sweep.checkSeconds` or `update.checkSeconds` not below `bot.precheckSeconds`. |
| `edit` | Open an interactive editor that fills the terminal. |

`set` prints the key and the value that it wrote. When a variable is set and gives the key its value, `set` also prints a `warning:` line, because the variable wins over the file for as long as it stays set.

A file can hold a key that this `gadfly` does not know, such as one that a newer `gadfly` wrote. `gadfly settings` ignores it and prints a `warning:` line on stderr, and `gadfly doctor` reports it. `set` leaves such a key in the file, and `unset` removes it.

### The editor

`gadfly settings edit` fills the terminal. It opens on a menu of nine groups, such as Batch and Update, with how many keys each has and how many are set. A group shows its keys with each value and its source. Under the list is what the selected line is for, what it takes, its default and its variable. Each change is written to the file at once.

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

## `gadfly update`

```
gadfly update [--check | --plugins]
```

`update` installs the latest release of gadfly over the one that runs, and then the plugin at the same release in each harness. The setting `update.version` holds a machine at one release. With nothing newer, it only brings the plugin in each harness to the binary's version.

It takes these steps, and stops at the first that fails:

1. It takes the sweep's lock, and waits for a running sweep or another update for as long as `update.lockWaitSeconds` gives, 60 seconds by default. After a wait it looks again: when another update has replaced the binary meanwhile, it installs nothing and says so.
2. It downloads the release's archive and `checksums.txt` beside the binary, with `gh`.
3. It makes three checks. The archive matches `checksums.txt`. On macOS, the new binary carries a valid signature of the Developer ID team that signed the running one, which `codesign --verify` checks. When GitHub lists an attestation for the archive, `gh attestation verify` passes.
4. It runs the new binary twice, with `--version` and with `update --check`.
5. It keeps the present binary as `gadfly.previous` in the same folder, and puts the new one in its place.
6. It runs the binary where it now is. When that fails, it puts the previous binary back, and skips that release from then on.
7. It starts the new binary, which installs the plugin in each harness.

A release has no attestation while the repository is private. Once a machine has installed a release that had one, it installs only a release that has one, and no setting turns that off: a release with none, after releases that had one, is what a release that somebody tampered with looks like. `update.version` can still name a release from before the first one that passed on that machine, so that a machine can go back. `update.attestation` set to `required` asks for an attestation from the start, and a release that `update.version` names is installed all the same. When GitHub cannot be asked, a machine that needs an attestation refuses and says that the question failed.

A running binary that no Developer ID signed asks nothing of the new binary's signer, and `update` says so. Every release for macOS is signed, so this is a binary that was signed again by hand.

For the plugin, `update` acts on each harness on `PATH`, or on the ones that `update.harnesses` names. It holds the sweep's lock while it does, because it removes a harness's marketplace before it adds it again. In Claude Code it changes the marketplace in your own settings only: a project's settings that declare the marketplace stay as they are. It leaves alone a plugin that somebody set up by hand: one from a local folder, from another repository, or from the older marketplace `gadfly-bench`. Restart running sessions to load a plugin that it installed.

| Flag | Effect |
|---|---|
| `--plugins` | Install the plugin at the binary's own version in each harness, and download no binary. |
| `--check` | The precheck of the daily automation. Exit 0 when a release is there to install, and also on any error, so that a fault never skips a run. Exit 1 when there is nothing to do. It gives up after `update.checkSeconds`, 45 seconds by default. |

`update` refuses three things, and prints the command to run instead: a build from a clone, a binary that mise or Homebrew installed, and a folder that it cannot write.

`update` exits:

- `0` when it installed a release, or had nothing newer to install.
- `1` when it refused, when a sweep or another update held the lock past the wait, or when the plugin was not installed in a harness. The binary stays in that last case.
- `2` for wrong arguments.
- `3` for a fault, such as a download that failed, or a new binary that failed where it was installed.

### The notice

At most once in `update.noticeHours`, 24 by default, a command looks for a newer release and says so in one line on stderr, after its own output. It does so only when stderr is a terminal, and never after `gadfly update`. It is silent on any failure, and gives up after `update.noticeSeconds`. `update.notice` set to `false` turns it off, and a machine with `update.version` set gets none.

## `gadfly queue`

```
gadfly queue [requested|mine|all] [--format markdown|json] [--exclude <qualifier>]...
gadfly queue preflight
```

`queue` answers two questions about pull requests, from GitHub and fixed rules. It reads no diff and judges no change.

| Word | What it prints |
|---|---|
| `requested` | The pull requests that wait on your review, and whether anything changed since you last looked at each one. It holds every pull request that asks for your review, and also each one that you reviewed or commented on without being asked. |
| `mine` | Your own open pull requests, and what each one needs from you: it is ready to merge, a reviewer is silent, changes are requested, the checks fail, or it has conflicts. |
| `all` | Both. No word means the same. |

It prints markdown, to show as it is. A line that starts with `NOTE-PENDING` marks an entry whose diff is worth a read: the `gadfly-pr-queue` skill replaces each one with a line about what changed. `--format json` prints the same queue for another program. Its first section has the key `reviews`.

The organizations come from the setting `orgs`, or from `GITHUB_ORGS`. The list is the boundary of the search, and it has no default. With no list, `queue` stops and says how to set one, and never searches all of GitHub. It is never worked out from your memberships either.

```
gadfly settings set orgs my-org my-other-org
```

### Leaving pull requests out

The setting `queue.exclude` is a list of GitHub search qualifiers. The queue leaves out every pull request that matches one of them, in both sections. Write each as `name:value`, with no dash before it. Its built-in value leaves out Dependabot's pull requests.

| To leave out | Add |
|---|---|
| a bot's pull requests | `author:app/renovate`, `author:app/github-actions`, one for each bot. GitHub's search has no qualifier for every bot. |
| either of two labels | `label:bug` and `label:wip`, as two items. An item holds no comma. |
| release-please's release pull requests | `label:"autorelease: pending"` |
| drafts among your own | `is:draft`. `requested` never holds a draft. |
| one repository | `repo:my-org/noisy` |

```
gadfly settings set queue.exclude author:app/dependabot author:app/renovate 'label:"autorelease: pending"'
```

`set` replaces the whole list, so name Dependabot again to keep leaving it out. `--exclude <qualifier>` adds one for a single run, and can be given more than once.

An item is one qualifier: a name, a colon, and a value that is one word or a text in double quotes. It holds no backslash, no comma and no dash before it. Each item is negated, and no item can hold a second qualifier, so the list can only narrow the search. Should one ever reach further, the queue still drops every pull request from outside your organizations before it prints.

`queue preflight` checks what the queue needs and prints one line: who `gh` is logged in as, which `gadfly` this is, and the organizations, with where that list came from.

```
$ gadfly queue preflight
ok: gh authed as octo, gadfly 3.4.0, orgs: my-org my-other-org (from the settings file)
```

A run of `all` makes six calls to GitHub: one for your login, three searches, and one for the details of each section, or more for a section with more than 25 pull requests. A search reads at most 100 results, and `queue` stops when a search has more.

`queue` needs `gh`, logged in with the `read:org` and `repo` scopes. It exits:

- `0` when it printed the queue.
- `1` when it could not: no organizations, no `gh` or no login, or a call to GitHub that failed. It then prints one line on stderr that starts with `pr-queue:`, and nothing on stdout.
- `2` for wrong arguments.

It is the Go version of the script that the `gadfly-pr-queue` skill called before, with the same rules and the same keys in its JSON.

## `gadfly skills`

```
gadfly skills list
gadfly skills get <name>
```

Each gadfly skill has two files. `skills/<name>/SKILL.md` is a stub, which is what a harness loads. `skill-guides/<name>.md` is the skill's text, and the binary carries it. The stub tells the agent to run `gadfly skills get <name>` and to follow what that prints. So the guide that an agent follows is the guide of the `gadfly` that it runs, and the commands that the guide names are the commands of that binary.

`skills list` prints one line for each guide: its name, and what the skill does.

```
$ gadfly skills list
gadfly-pr-description  Write or refresh the description of a pull request
gadfly-pr-feedback     Work through the review feedback on your own pull request
gadfly-pr-queue        Show the pull requests that wait on your review, and your own that need you
gadfly-review-batch    Launch a review of each pull request as its own agent in Orca
gadfly-review-local    Review the changes in the working tree or on the branch
gadfly-review-pr       Review a pull request, and prepare the findings as a loupe draft
gadfly-review-repo     Review a whole codebase, one folder at a time
```

`skills get <name>` prints one guide as Markdown. The first and the last line of the output are not part of the guide. The first says how many lines the output has, and the last names the binary that printed it:

```
<!-- start of the guide gadfly-pr-queue, 75 lines -->

# PR queue
...

<!-- end of the guide gadfly-pr-queue, from gadfly 3.4.0 -->
```

A harness cuts a long output short, and each harness keeps a different part of it. So a stub tells the agent to look for both lines, and to read the rest when one is missing or the harness says that it left part out. Claude Code keeps an output over about 30 KB in a file and shows its start, which happens for the guides of `gadfly-review-pr` and `gadfly-review-batch`: the agent reads the rest from that file. No guide is larger than 45,000 bytes, which Codex and Pi deliver whole.

Both commands read the binary alone. They read no file and no setting, and they start no other program, so they work on a machine where everything else is broken. They end with no notice of a newer release, which is what would read the settings and ask GitHub.

A guide still names files of the plugin: the flow steps and checklists under `core/`, and the references of its own skill. Those are read from the plugin's folder. Keep the plugin and the binary at one version, which `gadfly update` does. `gadfly doctor` reports a plugin at another version.

Every skill needs the binary. When `gadfly` is not on `PATH`, a stub tells the agent to stop and to print the command that installs it. When the command fails for any other reason, the agent stops and prints the command's error. A stub tells the agent not to work from a copy of the guide in the plugin's folders, because the guide is what the binary prints.

`skills` exits `0` when it printed, and `2` for wrong arguments, which includes a name that no guide has.

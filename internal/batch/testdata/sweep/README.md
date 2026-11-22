# The recorded comparison of `sweep`

This folder holds what the batch skill's script printed for four sweeps of one machine, the calls that it made for each, and the files that it wrote. `internal/batch/compare_sweep_test.go` requires the same bytes, the same calls in the same order and the same files from `gadfly batch sweep`, against the same stand-ins and at the same time.

## What was recorded

- **The script:** `skills/gadfly-review-batch/scripts/review-batch` with the modules under its `lib/` folder, as they are at commit `1e09b69`, the last commit that changed them before the recording.
- **The tools:** Node v26.10.0 and git 2.50.1.
- **The time:** 2026-08-28T12:00:00Z. The script reads the time with `Date.now()` and `new Date()`, so the recording loads the stand-in [clock.js](./clock.js) before the script, with `node --require`. The Go test hands the same time to the code. Every time in the answers and on the worktrees is fixed against that time.
- **The environment:** nothing but what [record.sh](./record.sh) lists. `XDG_STATE_HOME` and `HOME` name folders of the recording. `GADFLY_CLONE_ROOT` names the folder that holds the clone of `acme/sprocket`. `TZ` is `UTC`. The working folder is the recording's home folder, which is no clone.
- **Four sweeps**, in this order:

| Golden files | The queue | The command |
|---|---|---|
| `sweep_dry_run.*`, and the two plans | [answers/gadfly/queue.json](./answers/gadfly/queue.json): eight pull requests, of which two launch | `sweep --dry-run --max 2` |
| `sweep_dry_run_unread.*` | [answers/gadfly/unread.json](./answers/gadfly/unread.json): a finished review that nobody has read holds the sweep back | `sweep --dry-run` |
| `sweep_dry_run_empty.*` | [answers/gadfly/empty.json](./answers/gadfly/empty.json): no pull request waits | `sweep --dry-run` |
| `sweep.*` | `queue.json` again | `sweep --max 2`, which is no dry run |

The last sweep nudges, closes and removes. It does so to the stand-in's tabs and to the clones that the recording built in a temporary folder, and to nothing else.

## The files

| File | What it holds |
|---|---|
| [bin/orca](./bin/orca), [bin/gh](./bin/gh), [bin/loupe](./bin/loupe), [bin/gadfly](./bin/gadfly) | The stand-ins. Each answers from `answers/`, and reaches no Orca, no GitHub and no loupe. [bin/lib.sh](./bin/lib.sh) holds what they share. When `SWEEP_CALLS` names a file, each call of the first three is added to it. The stand-in `gadfly` prints the queue for the script, and the Go test hands the same file to the Go sweep, which starts no program for the queue. |
| `answers/orca/repo-list.json`, `worktree-ps.json`, `worktree-list-r5.json` | Orca's repositories, its worktrees with their agents, and the worktrees of `acme/gadget`. `@ROOT@` stands for the folder that `SWEEP_ROOT` names, which holds the clones and the worktrees. |
| `answers/orca/terminals-wt-<n>.json`, `screen-term-<n>.json` | The terminals of a worktree where they are not the one terminal of its one agent, and the last lines of an agent's screen. |
| `answers/gh/state-<repo>-<n>.txt` and `.err` | The state of a pull request, which the housekeeping asks for. An `.err` file is what `gh` prints when it fails. |
| `answers/gh/open-*`, `view-*`, `pull-*`, `files-*`, `answers/loupe/version.json`, `show-*` | What a plan asks for: the open pull requests of a repository, one pull request, and one loupe round. |
| `answers/loupe/list.json` | loupe's runs, which the housekeeping and a plan both read. |
| [plans/review-batch-plan-5eed5eed5eed.json](./plans/review-batch-plan-5eed5eed5eed.json) | The plan that holds the launches of earlier runs, which the stall check reads. |
| [state/sweep-state.json](./state/sweep-state.json) | The state that the last sweep left, as the script writes one. |
| `<name>.golden`, `<name>.stderr.golden`, `<name>.calls.golden` | What a sweep printed, the lines that it printed on stderr, and the calls that the stand-ins received, in their order: the program, and each argument on a line with its number. |
| `sweep_full_plan.golden.json`, `sweep_auto_plan.golden.json` | The two plan files that the sweep of `queue.json` wrote: the plan of every pull request that it can host, and the plan of the two that launch with no pick, which names every repository of the queue as a neighbor. The sweep that is no dry run wrote the same two files, which the recording checks. |
| `sweep.state.golden.json` | The state file that the sweep that is no dry run wrote. |
| `sweep.left.golden` | What that sweep left of the clones: the worktrees and the refs of `acme/widget`, and the worktrees of `acme/gadget`. |

Three markers stand for what differs from one run to the next. `<root>` is the recording's folder. `<plans>` is `/tmp`, where the script keeps its plans. `<time>` is a time in the report, which the script prints in the form of the machine's locale and the Go code as `2006-01-02 15:04` with the zone's name. The test replaces its own folders and its own form of a time by the same markers.

The script reads every plan file in `/tmp`, and so also the ones of the person who records. It asks Orca about no agent of those, because the stand-in lists none of their worktrees. It can warn about one of them on stderr, so a `.stderr.golden` file holds only the lines that name `acme/widget`.

Every name in the answers is made up: the organization, the repositories, the logins and the titles. Keep it so. Do not refresh the answers from a real queue.

## What the answers cover

Orca tracks the clones of `acme/widget` and `acme/gadget`, two clones of `acme/duo`, a clone with no origin, a repository whose folder is gone, and one with no folder. The review worktrees are all of `acme/widget`, in `ws/review-wi-<n>`. Each was last touched two hours before the recording's time, and each agent came to rest then, unless the table says otherwise.

| Pull request | GitHub | loupe | The worktree and its agent | The tab | The review |
|---|---|---|---|---|---|
| 7 | merged | published | at rest | closed | worktree, branch and ref removed |
| 8 | merged | one round not published | at rest | kept | kept |
| 9 | closed | none | a ref with no worktree | | ref removed |
| 10 | open | none | a ref with no worktree | | ref kept |
| 11 | open | published, under another spelling of the repository | at rest, a finished turn on its screen | closed | |
| 12 | open | published | working | kept | |
| 13 | closed | published | a commit of the reviewer's own on its branch | closed | worktree and ref removed, branch kept |
| 14 | merged | published | no branch, and a commit of the reviewer's own | closed | kept |
| 15 | merged | published | uncommitted work | closed | kept |
| 16 | merged | published | touched half an hour ago | closed | kept |
| 17 | open | published | at rest for half an hour | kept | |
| 18 | `gh` fails | published | at rest | closed | failed |
| 19 | open | published | interrupted | kept | |
| 20 | open | published | stopped on an API error | kept: nudged | |
| 21 | merged | published | on a session limit that resets at 15:00 UTC | closed | removed |
| 22 | closed | published | at rest since 06:00 on a limit with no time, so its hold ended at 11:00 | kept: nudged | kept: nudged |
| 23 | open | none | at rest, and its terminal has exited | kept | |
| 24 | merged | published | Orca lists no row for it | | removed through git |
| 25 | closed | not published | a ref with no worktree | | ref kept |
| 27 | merged | published | locked by git | closed | kept |
| 28 | open | published | waiting on its user | kept | |
| 29 | open | published | Orca refuses the list of its terminals | failed | |
| 30 | open | published | Orca lists no terminal for it | passed over | |
| 31 | open | published | two agents in two panes of one tab | both panes closed, the tab is not | |
| 32 | open | published | Orca lists no agent | | |

Beside them are a worktree that is no review, a row of Orca whose folder is gone, and five leftover trees of subagents: three of `acme/widget`, which are kept for a review agent at work, for uncommitted work and for a commit that no ref holds, and two of `acme/gadget`, which are removed, one through git and one through Orca, which tracks it.

The plan of the earlier launches names pull requests 20, 21 and 22, which stalled; 22 a second time, with an older launch under another spelling; 11, 12, 19 and 23, which are sent nothing; one with a review command that is no bare slash command, which the stall check warns about; and one that lacks its pane. The state of the last sweep holds two pull requests that have left the queue, and a nudge of a terminal that no plan names any more.

The queue of `queue.json`: two pull requests that launch with no pick, one that a team was asked about, one over the limit of two, one with a live agent, one of a repository with no clone, one of a clone that Orca does not track, and one of the repository that Orca tracks twice.

## Recording again

`sh internal/batch/testdata/sweep/record.sh` rewrites the golden files. It builds the clones and the worktrees in a temporary folder with real `git`. It puts the plan of the earlier launches in `/tmp`, where the script reads it, and removes it and the three plans that the script writes there when it ends.

A sweep shares its lock and its state file with the sweep of the person who records. The recording gives the script a state folder and a home folder of its own, and it checks that the four stand-ins are the first `orca`, `gh`, `loupe` and `gadfly` on the script's `PATH` before it starts the script. Do not take those checks out.

It needs the script, which is gone from the repository. Commit `6cb3d8e` is the last that holds it. To record again, bring it back from there, run the recording, and remove it again:

```
git checkout 6cb3d8e -- skills/gadfly-review-batch/scripts
sh internal/batch/testdata/sweep/record.sh
git rm -r -q -f skills/gadfly-review-batch/scripts
```

These files are the only record of what the script printed. A golden file is never edited by hand.

`compare_sweep_test.go` builds the same clones and worktrees as `record.sh`, and passes the same arguments. A change to one is a change to both.

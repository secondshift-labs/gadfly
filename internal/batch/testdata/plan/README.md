# The recorded comparison of `plan`

This folder holds the two plan files that the batch skill's script wrote for a fixed batch, and the calls that it made for each. `internal/batch/compare_plan_test.go` requires the same bytes and the same calls from `gadfly batch plan`, against the same stand-ins. The script has no test of `plan`, so these files are the only record of what it wrote.

## What was recorded

- **The script:** `skills/gadfly-review-batch/scripts/review-batch` with the modules under its `lib/` folder, as they are at commit `327b4ac`, the last commit that changed them before the recording.
- **The tools:** Node v26.10.0 and git 2.50.1.
- **The environment:** nothing but what [record.sh](./record.sh) lists. `GADFLY_OVERLAY` names [overlay](./overlay), whose table gives `widget` the label `wdg`. `REVIEW_BATCH_TICKET_PROJECTS` is `ghi, jkl`.
- **The first plan** (`plan.golden.json`, `calls.golden`): the built-in review command, which writes loupe runs. It was run from the clone of `acme/widget`, with twelve references in every form that a reference has, two of them a second spelling of a pull request that is already there, and with `--max 3 --neighbors 'gadget, acme/gizmo-api'`.
- **The second plan** (`plan-no-loupe.golden.json`, `calls-no-loupe.golden`): the same ten pull requests with `--review-cmd /code-review`, which writes no loupe runs, and `--neighbors acme/gadget`. It was run from a folder that is no clone, so a bare `widget#101` is completed from Orca's repositories. Before it ran, the plan at the path was replaced by [launched-before.json](./launched-before.json), so the second plan carries those launches over.

## The files

| File | What it holds |
|---|---|
| [bin/gh](./bin/gh), [bin/orca](./bin/orca), [bin/loupe](./bin/loupe) | The stand-ins. Each answers from `answers/`, and reaches no GitHub, no Orca and no loupe. [bin/lib.sh](./bin/lib.sh) holds what they share. When `PLAN_CALLS` names a file, each call is added to it. |
| `answers/gh/open-<repo>.json` | The open pull requests of a repository, as `gh pr list` prints them: on one line, with the keys in the order of their names. |
| `answers/gh/view-<repo>-<n>.json`, `pull-<repo>-<n>.json`, `files-<repo>-<n>.txt`, `reviews-<repo>-<n>.txt` | One pull request: what `gh pr view` prints, the REST pull that the trust check reads, the changed files, and the reviews, one JSON object to a line. A pull request with no file of reviews has none. |
| `answers/orca/repo-list.json`, `answers/orca/worktree-ps.json` | Orca's repositories and worktrees. `@ROOT@` stands for the folder that `PLAN_ROOT` names, which holds the clones and the worktrees. |
| `answers/loupe/version.json`, `list.json`, `show-<ref>.json` | loupe's version, its runs, and one run for each round that a plan asks for. |
| [overlay/batch/abbrev.json](./overlay/batch/abbrev.json) | The table of labels. |
| [launched-before.json](./launched-before.json) | A plan that holds two launches, one of them with members that no launch writes: keys that are whole numbers, numbers in several forms, and an escape. |
| `plan.golden.json`, `plan-no-loupe.golden.json` | The two plan files. `<root>` stands for the recording's folder, and `<plans>` for `/tmp`, where the script writes a plan. |
| `calls.golden`, `calls-no-loupe.golden` | The calls that the stand-ins received for each plan, in their order: the program, and each argument on a line with its number. |

Every name in the answers is made up: the organization, the repositories, the logins, the titles and the ticket keys. Keep it so. Do not refresh the answers from a real repository.

## What the answers cover

The batch is nine pull requests of `acme/widget` and one of `acme/gizmo-api`. `acme/gadget` is read for neighbors only. Orca tracks the two clones, a repository with no folder, and one whose folder is gone.

- **Launched:** the two pull requests of a stack, `#101` and `#102`, which share a file and are of one ticket family, with a third above them that is not in the batch. `#103` is from a fork, and its title holds a quote, a backslash, `<`, `&` and an emoji. `#104` and `#105` share a ticket key and two files, and the author of `#105` is outside the repository. `#112` has a round at an older head that is owed an answer. `acme/gizmo-api#7` shares a project with the stack across repositories.
- **Skipped with loupe:** `#106` has a live agent in a worktree under an older label, beside a worktree under the present label with no terminal. `#107` has a draft that is finished. `#108` is published at its head.
- **Skipped without loupe:** `#106` again. `#107` has the viewer's review at its head on GitHub, among reviews that do not count. The review worktree of `#108` is at the pull request's head.
- **Not a skip:** a round at the head that has no summary, a published round at an older head, a round of another spelling of the repository, a review worktree at another commit, and a worktree of the same name in another repository.
- **Open pull requests:** a release pull request whose head is the default branch, a draft, an author whose account is gone, an author that is null, and titles that name `UTF-8` and a project that no branch uses.
- **The trust check:** a member, an owner, a collaborator, a fork, a head whose repository was deleted, an outside author, a head whose name differs in case only, and an answer with no text.

## Recording again

`sh internal/batch/testdata/plan/record.sh` rewrites the four golden files. It builds two clones and two review worktrees in a temporary folder with real `git`, and it removes the plan that the script writes under `/tmp`. The commit of the review worktree of `#108` has to be `b5c531dbb4e10bd90346123605b0a773f23c09e3`, which `answers/gh/view-acme-widget-108.json` and `answers/loupe/show-acme-widget-108-2.json` hold as the head. The recording and the test both make that commit, with a fixed author and date, and both stop when it comes out otherwise.

It needs the script, which is gone from the repository. Commit `6cb3d8e` is the last that holds it. To record again, bring it back from there, run the recording, and remove it again:

```
git checkout 6cb3d8e -- skills/gadfly-review-batch/scripts
sh internal/batch/testdata/plan/record.sh
git rm -r -q -f skills/gadfly-review-batch/scripts
```

These files are the only record of what the script wrote. A golden file is never edited by hand.

`compare_plan_test.go` passes the same arguments as `record.sh`. A change to one is a change to both.

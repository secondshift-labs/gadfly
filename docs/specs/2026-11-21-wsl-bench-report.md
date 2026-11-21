# WSL bench report: 2026-11-21 overnight

The WSL session's report on `docs/specs/2026-11-21-wsl-overnight-brief.md`. It MUST be deleted before `benchmark` merges, with the brief.

## At a glance

- **Subject:** tasks 0 to 5 of the WSL overnight brief: preflight, samples, stage B steps 0 to 4, this report, seed rows, and the note to simplify-f6.
- **Result:** samples pushed. `secondshift-labs/gadfly-bench` holds a scrubbed import on `wip/initial`: 1558 files, with the store included (29 MB). The scrub leaves every seed F1 unchanged. Stage A landed at `232ac95`. Its offline checks passed, and the three seed rows are on gadfly `wip/bench-seed-rows`.
- **Main finding:** the harness has no upstream CRB files. It is a work-era bench full of work-setting text, and the deny list misses some of it. So the import holds only what the release gate imports, and 35 of the 57 tracked harness files are dropped.
- **Open:** the baseline subject is not imported, because a scrub would rewrite the baseline's method. The launcher run store (204 MB) is not imported. Stage A's config-fix check needs a dry run, which waits for your go.
- **Asks of you:** read the keep and scrub list below before `wip/initial` merges. Decide on the baseline subject. Fix the folder that `run.sh` copies the baseline agents from, because baseline runs currently get empty agent files.

## Preflight

| Item | Result |
|---|---|
| `git fetch origin`, plan on `origin/benchmark` | OK. `origin/benchmark` at `60891d7` holds `docs/specs/2026-11-21-automated-bench-plan.md`. |
| `uname -m` | `x86_64` |
| `docker info` | Fails: the Docker daemon is not running. The client is installed. Nothing tonight needed it. Stage D on this machine will. |
| `gh auth status` | Logged in. `admin` of `secondshift-labs`, state `active`, so repo creation is allowed. |
| `codex` | Installed, `codex-cli 0.167.1`. Reviews ran on `gpt-6.2-astra`, the newest Astra in `~/.codex/models_cache.json`. |

## Stage B step 0: harness against upstream CRB

The harness is the git repository at `~/.local/share/gadfly-bench/`, with 57 tracked files. The CRB clone is a separate checkout inside its ignored workspace, at `bench/evals/.workspace/crb`.

- **CRB commit:** the clone sits detached and clean at `2b092b670f7d6cae6d429babaaee18948b4bdacb` (2026-08-16, "Merge pull request #51"). Upstream `main` is now at `23a35d0d64f7de5a68e5679da08414e0edacea9b`. The clone does not hold that commit, and I did not fetch it, because the brief forbids changes to the harness folder.
- **Counts over the 57 tracked harness files**, by content hash against every blob at `2b092b6`:

| Class | Files |
|---|---|
| Upstream unchanged | 0 |
| Upstream changed | 0 |
| Local only | 57 |

Three local files share a basename with a CRB file (`.gitignore`, `README.md` twice), but their content is unrelated. The harness does not copy CRB code. `crb_judge.py` reads CRB's judge prompt from the clone at run time, and `crb.py` reads the golden comments from it. The CRB clone itself holds 115 files, all upstream unchanged.

## Stage B step 1: deny-strings check

The scan ran over every file that the import could carry: the 57 tracked harness files, the baseline subject, the baseline agents and the store. It found 1411 hits before the scrub. 323 of them are the work tool's name, 73 are the work organization, and the rest are home paths, design-system MCP names, ticket keys and home skill names.

The deny list misses some work material. I found these by reading the hits' context:

- ticket keys with three project prefixes that the list lacks
- a coworker's first name, in a skill description
- a verbatim copy of a work organization's internal review prompt
- a Mac username, in macOS home paths (only the home-path pattern catches it)
- the work tool's name inside an identifier such as `<NAME>_LEDGER`, because `_` is a word character and the pattern uses `\b`

I added two of those prefixes and the surname to the scrub rules, and rewrote the third by hand. The brief does not cover changes to `scripts/deny-strings.txt`, so I left it unchanged. Adding those prefixes there is worth a look.

### Tracked harness files

**Keep, unchanged (17):** `bench/evals/harness/` `ablate.py`, `baseline.py`, `compare.py`, `crb.py`, `crb_judge.py`, `crb_score.py`, `findings.py`, `prvariant.py`, `run_variance.py`, `variance.py`, `verify_runs.py`, `test_crb_judge_cli.py`, `test_tuesday.py`, `findings.schema.json`, and `bench/evals/corpus/` `crb.json`, `crb-pilot.json`, `crb-large.json`.

**Scrub (5):** `bench/evals/harness/` `corpus.py`, `promptarms.py`, `tuesday.py`, `variants.py`, and `tuesday-engine.mjs`, which `tuesday.py` runs. The hits are in docstrings, comments, a default path, case IDs in notes, and two environment variable names. These five stay because the gate's import graph needs them: `run_variance.py` and `crb_judge.py` import 15 local modules between them.

**Drop (35):** everything that the gate does not import or run. The paths all pass the deny check.

- Docs: `bench/README-tuesday.md`, `bench/evals/BENCHMARKING.md`, `bench/evals/CLAUDE.md`, `bench/evals/EXPERIMENTS.md`, `bench/evals/README.md`, `bench/evals/harness/mine-cases.md`. They are narrative docs of the work-era bench, and the README names a work benchmark repo.
- Old baselines and corpora: the four files in `bench/evals/baselines/`, and `bench/evals/corpus/` `bugsinpy-wide.json`, `bugsinpy.json`, `crb-withdrawal15.json`, `manifest.json`.
- Unused modules: `bench/evals/harness/` `adjudicate.py`, `bugsinpy.py`, `crb_audit.py`, `crb_leaderboard.py`, `grade.py`, `internal_golden.py` (an adapter for a work benchmark repo), `outdated.py`, `pad_cases.py`, `rank.py`, `test_crb_audit.py`, `test_tuesday_gadfly.py`, `tuesday_controls.py`, `tuesday_gadfly.py`, `window.py`, `withdrawal_split.py`.
- Subjects: `bench/evals/subjects.json` (`run.sh` builds its own from gadfly's `bench/subjects.json`), `bench/evals/subjects/gha-review/` (2 files, the copy of the internal prompt), and `bench/evals/subjects/tyrannical-pr-review/` (2 files, a coworker's skill with a work PR in its evals).
- `.gitignore`, replaced by a new one.

### Other inputs

- **Baseline agents (3):** taken from `~/.dotagents` at `68c6c35`. `verifier.md` and `codebase-reviewer.md` are kept unchanged. `reviewer.md` is scrubbed: one home skill name in one sentence.
- **Baseline subject:** dropped. It is the 30-file `subjects/gadfly-review-local` from the workspace, and 14 of its files hit. Two of them are wholly about the work setting: a design-system MCP reference, and a Kotlin checklist tuned to a work repo. A scrub would change the text that the baseline arm runs, so its stored runs would no longer match it. This is your call.
- **Store:** the hits are in review prose. The baseline skill writes "not a <work org> repo" into its Coverage, and the run records hold home paths. Scrubbed. The remaining hits, at most 6 per file, are lowercase `users` folders in public cal.com code paths, a false positive of the case-insensitive home-path pattern. Keep.
- **Store, dropped:** the 7 `crb-pilot*` labels and 3 `audit-*` files (runs and audits of the work tool), the 12 `tuesday-*` labels (the work tool's experiment), `variance/failed-runs-20261028` (stale transcripts, partly the work tool's), and `variance/smoke-pr.json` and `variance/smoke3.json` (the work tool's smoke runs).
- **Not considered:** the untracked bench-root files (shell drivers, logs, `bin/`, `skills/`, `results/`, `review_costs.py`, `prune_transcripts.py`, `.stage-68c6c35/`). Git ignores them, so they are not part of the harness tree. Several of them have the work tool's name in the filename.

### How the scrub works

The scrub is uniform text substitution over every kept file: home paths become `/home/user`, the work organization becomes `workorg`, the work tool becomes `worktool`, the design-system MCP becomes `dsmcp`, a work repo name becomes `work-platform`, ticket keys become `work-<n>`, and the surname becomes `user`. Two references in `variants.py` were rewritten by hand. The surname rule broke the public loupe install line in `prvariant.py`, which names the GitHub owner, so that file keeps its original text. It passes the deny check.

The scrub does not change any score. All 811 JSON files still parse. `pass_rule.py` printed byte-identical output on the original and the scrubbed store for the three seed labels.

## Stage B step 2: pin or whole tree

The step 0 counts make the rule's first branch empty: no harness file is upstream. So `gadfly-bench` holds the scrubbed local tree, cut to the gate's files. CRB is not vendored, because the harness only reads it from a clone. `crb-source.json` records the CRB commit and the path where the harness expects the clone. The 16 cases' manifests and golden comments come from CRB, so the repo carries CRB's MIT `LICENSE`.

## Stage B step 3: the private repo

- Created `secondshift-labs/gadfly-bench`, private, and pushed `wip/initial` at `f4e3f8d`. GitHub made `wip/initial` the default branch, because it is the only branch.
- Its first commit was built from a `git archive` of a staging commit of the scrubbed copy, so it has no history.
- Layout: `bench/evals/harness/` and `bench/evals/corpus/` at their source paths, `baseline-agents/`, `store/`, `crb-source.json`, `LICENSE`, and a `README.md` that lists what is missing.

## Stage B step 4: store size

| Part | Size | Pushed |
|---|---|---|
| Run records of every arm, without sandboxes (`variance/`, 1663 files) | 6.2 MB | the `gadfly-*` arms, yes |
| Judge labels (`crb-run/`, 207 files) | 26.7 MB | the 19 `gadfly-*` labels, yes |
| Kept store after drops | 29 MB | yes, under `store/` |
| Launcher run store (`~/.local/state/gadfly-bench/runs`, 2526 files) | 204 MB | no, over 100 MB |
| Sandbox checkouts inside `variance/` | about 8 GB per arm | no, not run data |
| Case checkouts (`bench/evals/corpus/checkouts`, 16 cases) | 3.3 GB | no. `crb.py` rebuilds them from pinned public repos. |

The cost join needs the launcher run store. Stage D or a later `bench:fetch` has to bring it, by Git LFS, a release asset, or a cut-down copy of the run records alone, without the events.

## Found on the way

- **The baseline arm gets empty agents.** `run.sh` copies the baseline's three agents with `git show 68c6c35:...` from the dotfiles repository's old folder, which no longer exists. The same commit is in `~/.dotagents`. Each run truncates the files before `git show` fails, so `~/.local/state/gadfly-bench/baseline/agents/` holds three 0-byte files dated 2026-11-20 19:00. Any baseline arm since then ran on empty agents, and the warning goes only to stderr. I did not check which runs used the baseline arm since then. I did not touch the config folder. The fix in gadfly is to point the copy at the new repo, or at `gadfly-bench`'s `baseline-agents/`, and to fail on an empty file.
- **The Docker daemon is down** on this machine. Stage D's WSL dry run needs it.

## Pushes and reviews

| What | Where | Commit | Review |
|---|---|---|---|
| Samples | gadfly `wip/bench-wsl-samples` | `2ed5fb2` | Codex `gpt-6.2-astra`, read-only, gadfly-review-local: no findings |
| First import | gadfly-bench `wip/initial` | `f4e3f8d` | Codex `gpt-6.2-astra`, read-only, gadfly-review-local, in three rounds. `4d0da7d`: commit author kept (call 11), and the missing `tuesday-engine.mjs` fixed. `59bc1f2`: the work tool's name in two environment variable names in that file, fixed. `f4e3f8d`: no findings. |
| This report | gadfly `wip/bench-wsl` | `b3447ee` | Codex `gpt-6.2-astra`, read-only, gadfly-review-local. First version: three findings, fixed. Re-review: no findings. |
| This report's task 4 update | gadfly `wip/bench-wsl` | this commit | Codex `gpt-6.2-astra`, read-only, gadfly-review-local. Two wording findings, fixed, then re-reviewed. |
| Seed rows | gadfly `wip/bench-seed-rows` | `03a2a2a` | Codex `gpt-6.2-astra`, read-only, gadfly-review-local |

## Task 4: seed rows

Stage A landed at `232ac95`. Every offline check passed, and the three rows are on gadfly `wip/bench-seed-rows`, based on that commit. The config-fix check is still open, because it needs a dry run.

- **Checkout:** a detached clone of `232ac95`, at `/tmp/claude-1000/stageA-232ac95`, because `$TMPDIR` is unset here. I removed it after the checks.
- **`mise run check`** on `232ac95`: exit 0, with 412 Python tests OK and 187 Node tests passing.
- **Baseline:** stage A moved the baseline pointer to `gadfly-candidate-d53295ef1d4d`. As the stage A README says, I scored the seed labels with `--baseline-id gadfly-baseline-68c6c35`, the baseline they were judged against.

| Label | Candidate F1, expected / actual | Baseline F1, expected / actual |
|---|---|---|
| `gadfly-bench-20261117-215501` (2d6ab2a) | 0.3609 / 0.3609 | 0.3430 / 0.3430 |
| `gadfly-rejudge-20261119-1832ddf` | 0.3621 / 0.3621 | 0.3427 / 0.3427 |
| `gadfly-rejudge-20261119-d53295e` | 0.3368 / 0.3368 | 0.3369 / 0.3369 |

- **2d6ab2a candidate:** precision 0.2275 (0.227), recall 0.6132 (0.613), and 13.6 findings per run. All three match.
- **Cost join:** all 48 runs of the 2d6ab2a candidate have a cost: $359.953203 in total, $119.98 per run of 16 cases. I rebuilt the join on my own, from each launcher record's `cwd` and `usage.summarize`, and got the same total. There are 49 records for 48 sandboxes. The extra one is the earlier gate's record for `cal-com-10600` run 1 (`20261117T194810-bf0acc09`), and the join leaves it out. The other two labels' arms predate the run store, so their cost is null with the reason `predates-run-store`.
- **Recorded** with `bench/results.py record` in date order: `gadfly-bench-20261117-215501`, then `gadfly-rejudge-20261119-1832ddf`, then `gadfly-rejudge-20261119-d53295e`. `results.py check` exits 0.
- **Commit field:** the 2d6ab2a row carries `--gadfly-commit 2d6ab2a4ae6034895d664d32974b73e8ef3323c5`, the commit in its candidate ID. The two rejudge rows keep `null` with `not-given`, because the commit that ran each rejudge is not on record.
- **Not done:** the design says the 2d6ab2a row's notes name `88bcb77`. `results.py` has no notes field, and the brief says to record with `results.py`, so I did not edit the row by hand. The config-fix check costs a dry run, so it waits for your go.

## Task 5: simplify-f6

Sent after the samples push. ListAgents showed `simplify-f6` as idle. The message said that the automated-bench plan is approved, that stage A is being built tonight, and that its seed rows land on `wip/bench-seed-rows`.

## Calls the brief did not cover

1. **Base branch.** `wip/bench-wsl-samples` and `wip/bench-wsl` start from `origin/benchmark`, which holds the plan and the brief.
2. **Sample case and label.** `cal-com-10600` run 1 of the 2d6ab2a candidate, from the gate label `gadfly-bench-20261117-215501`. The judge sample is that label's whole `evaluations.json` (513 KB).
3. **Sample scrub.** The home folder in sample paths is rewritten to `/home/user`, because the personal-name pattern matches it. The samples keep the claude.ai connector list from the init event, because it shows the real shape and names no work setting.
4. **The harness tree.** It means the 57 tracked files. The untracked bench-root scripts and logs are left out.
5. **Drop rather than scrub** wherever a file is outside the gate's import graph. The deny list demonstrably misses work material, so the less prose the import carries, the less a missed name can leak.
6. **Baseline subject: drop.** A scrub would change the baseline's method.
7. **Baseline agents from `~/.dotagents`.** The old folder that `run.sh` names is gone. Same commit, same repository under a new name.
8. **Store contents.** "Stored runs and judge results" means the run records and the judge labels. The launcher run store is measured separately and not pushed.
9. **The surname.** It is scrubbed although the deny list lacks it, except in the public loupe install line.
10. **Deny list unchanged.** Changing `scripts/deny-strings.txt` is outside the brief, so the new patterns are only a suggestion here.
11. **Commit author.** The review flagged that the commits carry the engineer's git name and email. I kept them. Every gadfly commit carries the same identity, and both repositories are private to the engineer's organization.

# A repeatable gadfly bench

*   **Author:** Erik Saulnier
*   **Status:** Draft
*   **Date:** 2026-11-20

## At a glance

- **Subject:** each bench run leaves one row in a committed ledger. Each arm gets a config folder whose settings are written whole on every run. A baseline can be built for named cases, and cost appears beside a quality-only verdict.
- **Pick:** `bench/subjects.json` names the baseline. A new `bench/config.py` writes each arm's settings and gives the judge its own folder. `pass_rule.py --json-out` writes a row into the label, and `bench/results.py record` appends it to `bench/results.jsonl` and regenerates `bench/RESULTS.md`.
- **Size:** stages 0 and 1 are code and tests only, with no quota, in about one working day. Stage 2 is one bench run after the 2026-11-24 reset, about 10% of weekly quota for the small cases and 26% more for the large ones.
- **Open:** stages 3 and 4 (planted simplicity cases, the plain-Claude arm) are outlined but not planned file by file. They need the harness question in Open Questions answered first.
- **Asks of you:** approve this draft so implementation can start.

## Overview

The bench decides whether a gadfly change is safe to release. It works, but each run takes hand work. Someone exports labels, re-judges old runs, and keeps the results in chat or in a local `REPORT.md`. This design makes each run leave one durable row in the repo. It also makes the baseline easy to rebuild, because each arm's configuration is rebuilt on every run.

Stages 0 to 2 are in scope here. Stages 3 and 4 add planted simplicity cases and a plain-Claude arm. They reuse the same registry and ledger, and they get their own file plan once their open questions are answered.

## The Problem

Four defects make the bench hard to repeat today.

1. **No record.** Scores live in harness labels and chat. Precision, recall and findings per run for the three seed versions exist only in a local, excluded `REPORT.md`.
2. **Config folders drift.** `run.sh` merges the candidate's settings into the old file (`bench/run.sh:237`). So `permissions.additionalDirectories` and the `route.py` allow rule collect every checkout that ever ran. On 2026-11-20, a review of `feat/simplicity-review` read its method from another worktree because of this. The judge also runs in the baseline's folder (`bench/run.sh:629`), so a plugin installed for the baseline would reach the judge.
3. **The baseline is fixed in code.** `gadfly-baseline-68c6c35` is written in about 20 places. That baseline has no cost data and no Claude Code version, and nothing can recover them.
4. **Cost is never known.** `pass_rule.py` reads `cost_usd` from `run-N.json`, which is always null. The launcher's run store holds the cost, but nothing joins it to a run.

## Goals

*   `bench/subjects.json` is the only place that names the baseline. Changing the baseline is a one-line edit.
*   Each arm's `settings.json` is written whole on every run, so a second run from another checkout leaves exactly one entry in `additionalDirectories`.
*   The judge runs in its own folder, which holds a login and no plugin.
*   `pass_rule.py` reports precision, recall, findings per run, Claude Code versions and cost per arm, in text and as a JSON row. The verdict stays on quality alone, and the versions are reported, not enforced.
*   `bench/results.jsonl` holds the three seed rows, computed from the stored labels. Their F1 values match the seed table exactly.
*   One command records a judged label as a ledger row, and `mise run check` fails when `bench/RESULTS.md` is out of date.
*   `BENCH_ARMS=baseline` builds or extends the baseline on given cases, from a pinned gadfly commit.

## Non-Goals

*   Any change under `core/`, `skills/`, `agents/` or `harnesses/`, including the simplicity lens.
*   The judge transport and model.
*   `bench/passes.txt`, the release gate and releases. `passes.txt` stays the release attestation, and no release code reads the ledger.
*   An automatic cost limit. Erik decides each cost trade from the ledger.
*   A policy for when a new Claude Code version forces a fresh baseline. The ledger records versions, so the policy can come later.
*   Stages 3 and 4 as files in this plan.
*   The judge's own cost. Judge calls run from one shared empty folder, so nothing ties them to a label. A row records it as unknown.

## Open Questions

*   **Planted diffs in the harness (stage 3):** does the harness need a change to load a planted diff into its corpus? Gadfly MUST NOT copy harness material to do it. Answering this needs a read of the harness's corpus loader only.
*   **Simplicity verdict (stage 3):** is the simplicity suite judged by plant recall alone, or by plant recall plus "no worse" on the CRB comments?
*   **Candidate ID by tree hash:** should the candidate ID key on a hash of the method's files instead of `HEAD`? It would survive a rebase, but it changes every future ID. This design keeps `HEAD`.

## Decisions Made

*   **2026-11-20, scope:** this draft plans stages 0 to 2 in full, so implementation can start. Stages 3 and 4 follow in their own draft.
*   **2026-11-20, five departures from `concepts_brief.md`, accepted by Erik:**
    1. One config folder per role (`baseline`, `candidate`, `judge`), each with its own login, instead of one per arm with a linked credentials file.
    2. Claude Code versions are recorded per arm and not enforced. This replaces the within-case refusal, which Erik cut as over-engineering.
    3. The cost join matches launcher records by sandbox path and finish time, with no harness change.
    4. `BENCH_ARMS=baseline` instead of a `run.sh baseline` subcommand. It does not judge. It prints the comparison commands, so no `BENCH_COMPARE` variable is needed.
    5. Judge cost and the answer-key hash are recorded as null with a reason.
*   **2026-11-20, file names:** the new files are `bench/results.py`, `bench/results.jsonl` and `bench/RESULTS.md`. `ledger.py` is a denied string in `scripts/deny-strings.txt`, because it names a home script.
*   **2026-11-20, kept small on Erik's instruction:** no `registry.py` module, no `role` field, no version enforcement, no `BENCH_COMPARE`, no grouping by comparison key, no `git patch-id` commit mapping, and no cases-file hash. Each one can be added when a stage needs it.

## Critical User Journeys (CUJs)

### CUJ 1: Run a gate and record it

*   **Given**: a committed gadfly checkout, the three config folders (`baseline`, `candidate`, `judge`) logged in, and `bench/subjects.json` naming the baseline.
*   **When**: the maintainer runs `BENCH_ARMS=candidate bench/run.sh --judge`, then `bench/results.py record <label>` on `main`.
*   **Then**: the run prints PASS, FAIL, RERUN or INCOMPLETE, with cost beside it. The label holds `results-row.json`. The record step appends one row to `bench/results.jsonl` and regenerates `bench/RESULTS.md`, and `mise run check` passes.

### CUJ 2: Build or extend a baseline on named cases

*   **Given**: a baseline entry in `subjects.json` with `kind: plugin-at-rev` and a `rev`.
*   **When**: the maintainer runs `BENCH_ARMS=baseline BENCH_CASES=<file> bench/run.sh`.
*   **Then**: `run.sh` exports that rev with `git archive`, runs only the baseline's missing runs on those cases, and sends its dry run to a scratch subject ID. To compare the new baseline with another arm, the maintainer runs the export, judge and score commands that `run.sh` prints, with `--baseline-id` and `--candidate-id` set.

### CUJ 3: A reader checks the history

*   **Given**: `bench/RESULTS.md` on `main`.
*   **When**: the maintainer, or someone deciding whether to adopt gadfly, opens it.
*   **Then**: one table, newest row first, with the judge series, cases file, baseline ID, prompt and model as columns. The headline column is ΔF1 against the baseline in the same label, beside the baseline SD. Cost appears in its own column, as a list-price estimate that is not part of the verdict.

## Technical Plan (Architecture)

```mermaid
flowchart LR
    REG["subjects.json<br/>kinds, baseline pointer"] --> CFG["config.py<br/>writes each arm's settings whole,<br/>and the judge's"]
    CFG --> RUN["run_variance.py<br/>through launch.py"]
    RUN --> EXP["export.py<br/>baseline + candidate"]
    EXP --> JUD["crb_judge.py<br/>in the judge folder"]
    JUD --> PR["pass_rule.py<br/>verdict + cost + versions"]
    STORE["launcher run store"] --> PR
    PR --> ROW["label/results-row.json"]
    ROW --> LED["results.py record<br/>appends results.jsonl,<br/>renders RESULTS.md"]
```

**Registry.** `subjects.json` gains a top-level `baseline` pointer, and per entry an install `kind` (`skill-folder`, `plugin-at-rev`, `plugin-from-checkout`), an optional `rev`, and the dry-run skill name and overlay check that `verify_dry_run` takes today. `run.sh`, `export.py` and `pass_rule.py` read the pointer directly, a few lines each. Stage 0 keeps the pointer on `gadfly-baseline-68c6c35`, so every score stays the same. Stage 1 moves it to the stored `gadfly-candidate-d53295ef1d4d` runs.

**Config folders.** There is one folder per role (`baseline`, `candidate`, `judge`) under `${STATE_ROOT}`, and each needs a login once. `config.py build` writes `settings.json` whole on every run, from the entry's kind. It removes `agents/` unless the kind is `skill-folder`, and it removes the stale `gadfly-bench` marketplace entry that `run.sh:239` removes today. It never deletes the login or the plugin install record, because the plugin MUST be installed interactively once. The judge's settings name no plugin and no directories. `run.sh` and `pilot.sh` both call it, so the second copy of the merge in `pilot.sh:78-90` goes away.

**Pinned revs.** For `plugin-at-rev`, `config.py` runs `git archive <rev>` into `${STATE_ROOT}/rev-src/<sha12>` once and reuses it. The settings point the marketplace, `additionalDirectories` and the `route.py` allow rule at that folder. This is the same block the candidate gets today, with another path. Then `verify_dry_run` checks for `gadfly:gadfly-review-local` under that root.

**Cost join.** The harness does not store the launcher's run ID, and changing that would mean editing the harness. Instead, `usage.py index` reads the launcher records. Each record's `cwd` ends in `variance/<subject>/<case>/delegated/sandbox-<n>`. For each `(subject, case, n)`, `pass_rule.py` takes the newest record with exit code 0 that finished at or before the time `run-N.json` was written. That rule leaves out aborted attempts and retries, and it keeps the dry run only when the dry run *is* run 1. The 2d6ab2a runs have 49 launcher records for 48 runs. The join MUST pick one per run, and a test checks which record it leaves out.

**Scores.** Precision, recall and findings per run are totals over all runs of an arm: tp/(tp+fp), tp/(tp+fn), and (tp+fp)/runs. These totals reproduce `REPORT.md`'s 3.4.0 figures (0.227, 0.613, 13.6), and per-run averages do not. Cost per arm is the total, the mean per run, and the SD of per-run totals, where each run index is summed over the cases. A run with no record counts as `cost-unknown`, and an arm with any unknown run prints `cost-unknown` for its deltas, never 0. The figures are list-price estimates from Claude Code (`total_cost_usd`), not a bill.

**Versions.** `pass_rule.py` collects `claude_code_version` per run through the same join, prints the set per arm, and records it in the row. It enforces nothing, because the re-run policy is deferred. Runs from before the run store opened count as `unknown`.

**Ledger.** `pass_rule.py --json-out PATH` writes a row with `schema: 1`: `label`, `date`, `judge` (model, transport), `cases_file`, the two arms (subject ID, model, prompt, versions, per-run F1, mean, SD, precision, recall, findings per run, cost), `verdict`, `threshold`, lost findings, ΔF1, Δcost, and per-case `tp`/`fp`/`fn`/`cost` for each run. A missing value is `null` with a reason, such as `predates-run-store`. `run.sh` writes the row into the label and prints the record command. `results.py record <label-dir>` refuses a duplicate label and any case ID missing from `bench/cases.txt`, appends the row, and regenerates `RESULTS.md`. It never rewrites a past row.

**Baseline builds.** `BENCH_ARMS=baseline BENCH_BASELINE_ID=<id>` runs only that subject, which MUST be in `subjects.json`. Its dry run goes to `<id>-dryrun`, so it never rewrites a stored run. `--skip-complete` then runs only the missing cells, which is how a baseline is extended. `run.sh` does not judge a baseline build. It prints the export, judge and `pass_rule.py` commands, with `--baseline-id` and `--candidate-id` for the two subjects being compared.

**Stage 2.** After the reset, a new entry `gadfly-baseline-d53295ef1d4d-<YYYYMMDD>` (`plugin-at-rev`, `rev d53295ef1d4d`) is built on the 10 small cases, then scored against `gadfly-candidate-d53295ef1d4d` with the printed commands. That row measures drift between the 2026-11-06 runs and the current Claude Code version, under one judge. Erik then decides whether to run the 6 large cases and move the pointer.

## Alternatives Considered

| Option | Trade-off | Verdict |
|---|---|---|
| Ledger as one Markdown table | Easy to read, but hard to parse, and no per-case counts | Rejected |
| Ledger as a flat CSV with no view | One file, but loses per-case counts | Rejected |
| JSONL plus a generated view | Keeps the counts, needs a generator and a sync check | Picked |
| `bench/baseline.txt` (simplify's plan) | Simple, but a second source beside `subjects.json` | Rejected |
| `run.sh` appends the ledger row itself | One step, but dirties the tree it checks | Rejected |
| Wipe each config folder per run | Fully clean, but loses the login and the plugin record | Rejected |
| Store the launcher run ID in `run-N.json` | Exact join, but needs a harness change | Rejected for now |
| F1 per dollar as the cost figure | One number, but ranks a cheap weak run first | Rejected |

### Ledger format

Rejected by author: a Markdown table or a CSV cannot hold the per-case, per-run counts that let a later re-analysis run without the harness. The harness labels hold work material and can be pruned, so the counts have to live in the ledger.

### `bench/baseline.txt`

Rejected by author: arms became general entries in `subjects.json`, so a separate file would name the baseline twice.

### `run.sh` appends the row

Rejected by author: `run.sh` refuses a dirty tree (`bench/run.sh:265`) and keys the candidate on `HEAD` (`bench/run.sh:176`). A row written or committed mid-run would block or restart the run.

### Wipe each config folder

Rejected by author: the plugin MUST be installed interactively once per folder, and a login is per folder. Writing `settings.json` whole fixes the observed pile-up and keeps both.

### Store the launcher run ID

Rejected by author for now: `run-N.json` is written by the harness, which this track does not change. The timestamp join gives the same answer on the stored runs, and a test checks it on all 48 runs of 2d6ab2a.

### F1 per dollar

Rejected by author: a ratio rewards a cheap run with low F1. Two signed deltas beside the baseline SD show the trade without ranking it.

## Non-Functional Requirements

*   **Privacy:** the ledger and `RESULTS.md` MUST NOT hold work material. `scripts/check_package.py` runs the deny-strings check over both files, and `results.py` accepts only case IDs listed in `bench/cases.txt`.
*   **Quota:** stages 0 and 1 spend none. Their tests run offline against fixtures, and the seed rows come from stored labels.
*   **Rollback:** each stage is its own commit. Stage 0 changes no score, which the seed-row test proves. Moving the pointer back is a one-line revert.

### Future Improvements

*   **Container isolation:** landed in #28. Each review runs in a container that holds only gadfly and a pinned Claude Code version, and `bench/config.py` writes each arm's `settings.json` whole. Four parts of the container spec in #15 are still open:
    *   An egress firewall. Reviews use Docker's default network, and only the helper call runs with `--network none` (`bench/launch.py`).
    *   The bench data commit in each ledger row. The row records `gadfly_commit` and `image_id`. The data commit follows from `bench/source.json` only when `BENCH_DIR` is not overridden.
    *   Pinned apt packages. `bench/image/Dockerfile` installs git and jq unpinned.
    *   A fully unattended run. A gate still needs the three config folders logged in by hand first.
*   **Stage 3:** about five planted simplicity cases in gadfly, as deltas on public CRB cases, each in its own suite. Plant recall is reported as its own column, and Erik reviews each key before its baseline runs.
*   **Stage 4:** a plain-Claude comparison arm with a negative dry-run check, judged in its own labels. It starts with a one-case smoke run.
*   **Judge cost:** a per-label working folder for the judge would let its cost join the row. That needs a harness change.

## Detailed Implementation Plan

### Target Files to Create/Modify

#### 1. `bench/subjects.json` (Modify)

*   **Type / Scope**: Bench registry.
*   **Proposed Changes**: Add `"baseline": "gadfly-baseline-68c6c35"`. Add `kind` and `dry_run` (`skill`, `overlay_check`) to both entries. The baseline entry gets `kind: skill-folder`, `dry_run.skill: gadfly-review-local` and `overlay_check: 0`. The candidate gets `kind: plugin-from-checkout`, `dry_run.skill: gadfly:gadfly-review-local` and `overlay_check: 1`. Stage 1 adds a `gadfly-candidate-d53295ef1d4d` entry (`kind: plugin-at-rev`, `rev: d53295ef1d4d`, the candidate's prompt) and moves the pointer to it.

#### 2. `bench/config.py` (Create)

*   **Type / Scope**: Python CLI, stdlib only.
*   **Proposed Changes**: `config.py build --dir D --kind K [--plugin-root P] [--agents-from F]`. It refuses the user's `~/.claude`, and refuses a folder with no login (no `.credentials.json`), naming the `/login` step. It writes `settings.json` whole: for plugin kinds, the marketplace at `P`, `enabledPlugins`, `permissions.additionalDirectories: [P]` and the `route.py` allow rule. For `skill-folder` and `judge`, it writes no plugin and no directories. It removes `agents/` unless it is copying agents for `skill-folder`, and it removes the stale `gadfly-bench` marketplace entry. `config.py export-rev --rev R --gadfly-dir G --out-root O` runs `git archive` into `O/<sha12>` once, and prints the path.

#### 3. `bench/run.sh` (Modify)

*   **Type / Scope**: Bash driver.
*   **Proposed Changes**:
    *   Read the baseline ID and each entry's kind, rev and dry-run fields from `subjects.json` with one `python3 -c` helper. This replaces the literals at `:373`, `:483`, `:558` and `:588`. An unknown ID or a `plugin-at-rev` entry without a `rev` exits 2 with the field named.
    *   Add `JUDGE_CONFIG_DIR` (default `${STATE_ROOT}/judge`), and use it in `JUDGE_ENV` (`:629`). Add it to the `~/.claude` guard (`:202`) and to `resume_command` (`:429`).
    *   Replace the settings merge (`:228-260`) and the agent copy (`:214-226`) with `config.py build` calls for each arm used and for the judge.
    *   Accept `BENCH_ARMS=baseline` with `BENCH_BASELINE_ID` (default: the pointer). It needs `BENCH_MODEL` unset and refuses `BENCH_RERUN` and `--judge`. It runs only that subject, sends its dry run to `<id>-dryrun`, and prints the export, judge and score commands.
    *   Pass `--runs-dir "${GADFLY_BENCH_RUNS}"`, `--baseline-id` and `--json-out "${LABEL_DIR}/results-row.json"` to `pass_rule.py`, and print `bench/results.py record <label-dir>` after it.
    *   Fix the dry-run hint at `:536-539` to name the plugin install for the folder that failed.

#### 4. `bench/pilot.sh` (Modify)

*   **Type / Scope**: Bash driver.
*   **Proposed Changes**: Replace its settings merge (`:78-90`) with `config.py build`.

#### 5. `bench/export.py` (Modify)

*   **Type / Scope**: Python, bench.
*   **Proposed Changes**: Take `--baseline-id`, defaulting to the pointer in `subjects.json`. That replaces `SUBJECTS` at `:20`. Export exactly the baseline and the candidate.

#### 6. `bench/usage.py` (Modify)

*   **Type / Scope**: Python, telemetry.
*   **Proposed Changes**: Add `index(runs_dir) -> dict[(subject, case, n), list[(finished_ms, exit_code, events_path)]]`, parsed from each launcher record's `cwd`. Add `pick(entries, before_ms)`, which returns the newest exit-0 entry at or before `before_ms`, or `None`. The CLI stays the same.

#### 7. `bench/pass_rule.py` (Modify)

*   **Type / Scope**: Python, bench.
*   **Proposed Changes**:
    *   Take `--baseline-id` (default: the pointer in `subjects.json`), `--runs-dir` and `--json-out`. This replaces `SUBJECTS` (`:33`) and the literal at `:252`.
    *   Remove `load_run_records`, `arm_cost` and `format_cost`. Join each scored `(subject, case, run)` to `usage.pick` with the mtime of `run-N.json`, and summarize it with `usage.summarize`.
    *   Print, per arm: precision, recall and findings per run (totals), Claude Code versions, the cost total, the mean per run and its SD. Then print ΔF1 with the baseline SD, and Δcost with both arms' SDs or `cost-unknown`. Tokens by model go in the row only.
    *   Write the schema-1 row to `--json-out` for every verdict, including INCOMPLETE. Cost and versions never change the verdict or the exit code.

#### 8. `bench/results.py` (Create)

*   **Type / Scope**: Python CLI, stdlib only.
*   **Proposed Changes**: `record <label-dir | row.json>` checks the row's required fields, refuses a duplicate label and unknown case IDs, appends one line to `bench/results.jsonl`, and rewrites `bench/RESULTS.md`. `check` exits 1 when `RESULTS.md` differs from what `record` would write. The view opens with three fixed sentences for outside readers: what CRB is, what F1 means here, and that scores from different judges are not comparable. Then it shows one table, newest row first.

#### 9. `bench/results.jsonl` (Create)

*   **Type / Scope**: Data, append-only.
*   **Proposed Changes**: Three seed rows, made by running `pass_rule.py --json-out` on the three stored labels and recording them in date order: `gadfly-bench-20261117-215501`, then the two `gadfly-rejudge-20261119-*` labels. The 2d6ab2a row's notes name `88bcb77`, its commit on `main`.

#### 10. `bench/RESULTS.md` (Create)

*   **Type / Scope**: Generated view.
*   **Proposed Changes**: The output of `results.py render`. It is never edited by hand.

#### 11. `bench/README.md` (Modify)

*   **Type / Scope**: Bench docs.
*   **Proposed Changes**: Document the baseline pointer, the judge folder and its one-time login, `BENCH_ARMS=baseline` and `BENCH_BASELINE_ID`, the scratch dry-run ID, the cost and version lines, and "Recording a run" (`results.py record` on `main`, separate from "Recording a pass"). Replace "writes `settings.json` before each run" with "writes it whole".

#### 12. `AGENTS.md` (Modify)

*   **Type / Scope**: Maintainer docs.
*   **Proposed Changes**: Under Layout, add `bench/results.jsonl` and `bench/RESULTS.md`. Under Releases and the bench, add the rule that a past ledger row MUST NOT change, and that the view is generated.

#### 13. `scripts/check_package.py` (Modify)

*   **Type / Scope**: Package check.
*   **Proposed Changes**: Run the deny-strings check over `bench/results.jsonl` and `bench/RESULTS.md`, and run `results.py check`.

#### 14. `tests/bench_test.py`, `tests/bench_pilot_test.py` (Modify)

*   **Type / Scope**: Unit tests.
*   **Proposed Changes**: Read the baseline ID from `subjects.json` instead of the 11 literals. Add cases for `BENCH_ARMS=baseline` validation, the `-dryrun` subject, the refusal of `--judge` with `BENCH_ARMS=baseline`, the judge folder in `JUDGE_ENV`, and the new `pass_rule.py` arguments.

#### 15. `tests/bench_config_test.py`, `tests/bench_results_test.py` (Create), `tests/bench_usage_test.py` (Modify)

*   **Type / Scope**: Unit tests, offline, each in its own temporary folder.
*   **Proposed Changes**:
    *   Config: two builds from different checkouts leave one `additionalDirectories` entry, the judge build names no plugin, `agents/` is removed, and a folder with no login is refused.
    *   Ledger: record, duplicate refusal, unknown case refusal, render and check, and nulls with reasons.
    *   Usage: `index` and `pick` with a killed run, a retry and a dry run.
    *   Pass rule: `cost-unknown` never changes the verdict, and versions are reported per arm.

### Verification Plan

*   **Unit tests**: `mise run check` passes after each stage's commit.
*   **No score change (Stage 0)**: `pass_rule.py` on the three stored labels prints the same six F1 values as the seed table. The 2d6ab2a candidate prints precision 0.227, recall 0.613 and 13.6 findings per run.
*   **Cost join**: the 2d6ab2a candidate arm gets a cost for all 48 runs, and the total equals the sum of `usage.py`'s `api_equiv_cost_usd` over the 48 picked records. The extra record is left out.
*   **Config fix**: a dry run from this worktree after one from another checkout shows one `additionalDirectories` entry. This dry run costs about 1% of quota, so it waits for Erik's go.
*   **Stage 2**: after the reset, and with Erik's go, a `BENCH_ARMS=baseline` run on the 10 small cases records a `baseline-build` row with known cost and versions for the new arm.

--------------------------------------------------------------------------------

*Drafted with EGM*

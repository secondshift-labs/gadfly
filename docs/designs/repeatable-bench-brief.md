# A repeatable gadfly bench

* **Author:** Erik Saulnier
* **Date:** 2026-11-20

> This brief is the EGM brainstorm record. Where it differs from `repeatable-bench.md`, the plan wins. Its "Decisions Made" section lists each departure.

## At a glance

- **Subject:** make the release bench repeatable. A results ledger in the repo, a comparable baseline that can be built for named cases, a clean config per arm, cost beside a quality-only verdict, and planted simplicity cases.
- **Pick:** keep the concept, with five changes. `bench/subjects.json` becomes the one registry and `bench/baseline.txt` is dropped. Every arm and the judge get their own config folder, written whole each run. The ledger row is appended by a separate step on `main`, not by `run.sh`. Planted cases form their own case suite with their own metric. The plain-Claude arm moves to the last stage.
- **Size and cost:** Stage 0 and Stage 1 are offline code and tests, at no quota. A fresh 16-case `d53295e` baseline costs about 36% of weekly quota (10% for the small cases, then 26% for the large ones). Five planted cases cost about 5% per arm.
- **Open:** the re-run policy for a new Claude Code version, the verdict rule for the simplicity suite, and whether the harness needs a change to load planted cases.
- **Decided 2026-11-20:** Erik approved the staging order in the last section. It uses the stored `d53295e` runs as an interim baseline at no quota cost, and it runs the fresh `d53295e` arm only after the 2026-11-24 reset.

## Overview

The bench decides whether a gadfly change is safe to release. Today its results live in scattered labels and a local `REPORT.md`, and its baseline is a 1.42.0 arm with no cost data and no Claude Code version. This track makes each bench run leave one durable, comparable record in the repo. It also lets the maintainer build a baseline for new cases, so new method features such as the simplicity lens can be measured on cases that can show a gain.

The readers are the maintainer, and later a person deciding whether to adopt gadfly. The verdict stays PASS or FAIL on quality alone. Cost sits beside it as information for the maintainer's own call.

## Analysis

### Reviewer status

| Lens | Status | Blocker | Major | Nit | Unrated |
|---|---|---|---|---|---|
| `egm-design` | completed | 1 | 7 | 0 | 0 |
| `egm-codebase-details` | completed | 1 | 6 | 1 | 0 |
| `egm-zoom-out` | completed | 0 | 7 | 1 | 0 |
| `egm-comprehension` | completed | 1 | 6 | 1 | 0 |
| `egm-implementation-readiness` | completed | 1 | 6 | 0 | 1 |
| `egm-structural` | completed | 1 | 6 | 1 | 0 |
| `egm-inventive-catalyst` | completed | 1 | 5 | 2 | 0 |

The seven lenses raised 56 findings. They reduce to the 15 consolidated findings below, grouped by severity. File references are to the repository under design.

### The gate flow this brief proposes

```mermaid
flowchart LR
    R["subjects.json registry<br/>roles and config recipes"] --> B["Build each arm's config folder<br/>and the judge's folder, from scratch"]
    B --> A["Run the arms<br/>(skip complete runs)"]
    A --> E["export.py<br/>gate exports baseline and candidate only"]
    E --> J["Judge in its own folder"]
    J --> P["pass_rule.py --json<br/>verdict on quality, cost beside it"]
    P --> L["row.json written into the label"]
    L --> M["results.py record, on main<br/>appends to bench/results.jsonl"]
    M --> V["Generated bench/RESULTS.md<br/>checked by mise run check"]
```

The diagram shows the order of steps. It does not show that `row.json` stays in the label until the maintainer records it, which is what keeps the run's own checkout clean.

### Blockers

**B1. The ledger lives in the repo it measures.** (design)
`run.sh` refuses a dirty tree (`bench/run.sh:265`) and builds the candidate ID from `HEAD` (`bench/run.sh:176`). A row written during a run dirties the tree. A row committed during a resume or a `BENCH_RERUN` changes `HEAD`, so the candidate gets a new ID and every run starts again. Rows committed on feature branches also conflict, and FAIL rows vanish with an abandoned branch. Recommendation: `run.sh` writes `row.json` into the label only. A separate idempotent step on `main`, such as `bench/results.py record <label>`, appends it, keyed by label.

**B2. The judge, the baseline and any new arm share config folders, and "rebuild from scratch" covers only the candidate.** (implementation-readiness, inventive-catalyst, design, structural, codebase-details)
The judge runs in `BASELINE_CONFIG_DIR` (`bench/run.sh:629`), which also holds the copied 68c6c35 reviewer agents (`bench/run.sh:214-226`). A `d53295e` plugin arm installed there would load into the judge. The candidate's settings merge into the old file (`bench/run.sh:237`), and both `additionalDirectories` and the `route.py` allow rule pile up (`bench/run.sh:251-257`). `bench/pilot.sh:78-90` holds a second copy of the same merge.
Recommendation:
- Give the judge its own folder that holds a login and nothing else.
- Give each subject entry its own folder, built by one shared builder from a template for its install kind.
- Write `settings.json` whole on every run, and keep only the credentials. Share the login through a link to one credentials file.
- Change the dry-run hint at `bench/run.sh:536-539`, which tells the user to install the plugin interactively into a folder that the next run would wipe.
- Test that a second run from another checkout leaves exactly one entry in `additionalDirectories`.

**B3. The baseline ID is hard-coded in about 20 places, and the inherited `bench/baseline.txt` would add a second source.** (codebase-details, structural, zoom-out, inventive-catalyst, implementation-readiness, design)
`gadfly-baseline-68c6c35` appears at `bench/export.py:20`, `bench/pass_rule.py:33` and `:252`, `bench/run.sh:373`, `:483`, `:558` and `:588`, `bench/subjects.json:4`, and 11 times in `tests/bench_test.py`. A `baseline.txt` beside `subjects.json` means two files name the baseline. Recommendation: make `subjects.json` the only registry, with a top-level `baseline` pointer and, per entry, a `role`, an install `kind` (`skill-folder`, `plugin-at-rev`, `plugin-from-checkout`, `none`), a `rev`, and its dry-run check. Land it first as a no-op that still points at 68c6c35. Then re-score the three seed labels and confirm that all six F1 values are unchanged.

### Major

**M1. A "fresh" baseline silently reuses old runs or mixes Claude Code versions.** (codebase-details, implementation-readiness, design, inventive-catalyst)
`--skip-complete` keys on the subject ID only (`bench/run.sh:360`). A fresh arm under an ID that matches stored runs skips them all, so cost and version stay unknown. Extending a baseline days later can mix versions in one arm, because no ID names the version. The dry run has no `--skip-complete` and rewrites run 1 of the first case (`bench/run.sh:490`). Recommendation: give each baseline build a distinct ID, record `claude_code_version` per run, have `pass_rule.py` refuse a mixed-version arm, and send a baseline's dry run to a scratch subject ID.

**M2. Rows invite comparisons the bench cannot support.** (comprehension rated this a Blocker, design)
The same 68c6c35 baseline scored 0.3427, 0.3369 and 0.3430 in the three seed labels. So absolute F1 means something only inside one label, and an absolute-F1 column reads as a trend line. Recommendation: the view groups rows by a printed comparison key (judge series, case-suite hash, baseline ID, prompt, model). Its headline is ΔF1 against the in-label baseline. Absolute F1 is secondary.

**M3. Planted cases would break the regression series if they join `bench/cases.txt`.** (structural, zoom-out, implementation-readiness, design, codebase-details, comprehension)
Adding them would turn the 16-case gate into 21 cases, change the mean F1 and raise the quota cost. `BENCH_CASES` must also be a subset of `cases.txt` (`bench/run.sh:110-115`), and a case added there before its baseline exists makes every gate INCOMPLETE (`bench/pass_rule.py:110-125`). Recommendation: name case suites (`crb16`, `simplicity`) in separate files. Each ledger row records the suite name and a hash of its contents. A baseline build accepts cases that are not yet scored.

**M4. One planted comment barely moves F1.** (design, inventive-catalyst, comprehension)
One planted comment among a CRB case's existing comments moves per-case F1 by less than the run-to-run SD of 0.006 to 0.021. Each variant also repeats its source PR's defects, so a suite that holds both counts those defects twice. Recommendation: report "plant recall" (for example 9 of 15 runs) as its own column. Compute CRB F1 on CRB comments only.

**M5. A planted key has no home, and a missing key fails silently.** (zoom-out, implementation-readiness, inventive-catalyst, codebase-details, design)
Keys come only from the CRB golden comments (`bench/export.py:72-87`), and a missing key becomes `[]` (`bench/export.py:110`). That scores every finding as a false positive with no error. A planted case is a public CRB PR plus one helper copy written by the maintainer, so it is not work material. Recommendation: store each planted case in gadfly as a delta, for example `bench/planted/<crb-id>-simp-N.json` (source case, patch, one comment). `export.py` merges it into the CRB key. A missing key becomes a hard error. The diff still has to reach the harness corpus at run time, which the seed does not settle (see open questions).

**M6. The cost join is wrong today.** (codebase-details, design)
`usage.py` picks events by subject and case from the run's working folder (`bench/usage.py:130-137`), with no run number. Dry runs, retries, aborted attempts and runs 4 to 6 add events files to the same pair, so they get counted. `pass_rule.py` reads `cost_usd` from `run-N.json`, which is always null, because the launcher's envelope (`bench/launch.py:337-361`) returns no cost. Recommendation: store the launcher's run ID in `run-N.json` and join events on it. Leave out dry runs and failed attempts. Reuse `usage.py`'s `by_model` and `claude_code_version`, and test the join offline against the 49 stored 2d6ab2a runs.

**M7. The cost figure will be read as a verdict or a bill.** (comprehension, inventive-catalyst, design)
A cell such as "+0.02 F1 / +$1.20" beside PASS reads as part of the decision. The README already says that the figure is quota, not a bill (`bench/README.md:113`). The 6 large cases drive about 26 of 36 points of quota while F1 weights every case equally. Recommendation:
- Put cost in its own column, headed as a list-price estimate that is not part of the verdict.
- Show ΔF1 and Δcost as two signed numbers, each with the baseline's SD, never as a ratio.
- Print `cost-unknown`, never 0 or blank, when either arm lacks data.
- Show cost per case, and record the judge's cost separately.

**M8. The plain-Claude arm fits none of the arm machinery and multiplies judge cost.** (codebase-details, implementation-readiness, design, zoom-out)
`verify_dry_run` requires a skill call under the plugin root (`bench/run.sh:519-521`), so a no-skill arm always fails it. A review without gadfly's output format may parse to zero findings and leave the arm INCOMPLETE (`bench/export.py:124-136`). Every gate re-judges every subject it exports (`bench/export.py:196`), so a third and fourth arm would roughly triple judge quota per gate. Recommendation: a gate exports only its baseline and candidate. Comparison arms are judged in their own labels. The plain-Claude arm needs a negative dry-run check and a one-case smoke run (about 1% of quota) before a full arm.

**M9. The ledger needs a schema rule for unknown and added fields, and it must hold enough to re-analyze without the harness.** (structural, design, inventive-catalyst, implementation-readiness)
Old rows lack cost and Claude Code version, and future fields will be missing from old rows too. The harness labels are the only source of per-case scores, and they hold work material and can be pruned. Recommendation:
- Use append-only JSONL with a `schema` integer per row. Never rewrite a past row.
- Write a missing value as null plus a reason, such as `predates-run-store`.
- Store tp, fp, fn, plant hit and cost per arm, case and run, plus the scored subject IDs and hashes of the case suite, the keys and the judge slug.
- Allow only case IDs that appear in a committed case list, and extend the deny-strings check to the ledger.

zoom-out disagrees on the third point (see Alternatives Weighed).

**M10. The scores must be computed, not copied from `REPORT.md`.** (implementation-readiness, codebase-details)
`pass_rule.py` prints only F1, SD and cost. Precision, recall and findings per run for the seed rows came from `REPORT.md`, which is a local excluded file. `pass_rule.py` already holds tp, fp and fn per run (`bench/pass_rule.py:128-137`). Recommendation: add `pass_rule.py --json`, and build the row from it. Backfill the three seed rows by running it on the stored labels at no quota cost, and assert that it matches the seed table.

**M11. The ledger would duplicate `bench/passes.txt` and the candidate-to-main mapping.** (structural, comprehension, design)
`bench/passes.txt:6` already maps `88bcb77` to run `2d6ab2a4ae60` in free text. The candidate ID packs commit, model and prompt into one string. Recommendation: keep `passes.txt` as the release attestation, and never let the release gate or `pass_rule.py` read the ledger. Store subject ID, run commit, a nullable main commit, model and prompt as separate fields. Add a one-way test that every `passes.txt` line has a matching PASS row.

**M12. "Baseline", "spread" and "lost findings" each mean more than one thing.** (comprehension)
"Baseline" names the 68c6c35 arm, the gate's reference arm, the judge's config folder, a column, and an SD. "Spread" is a new word for the README's "baseline SD" (`bench/README.md:119`), and cost has no SD definition at all. "Lost findings" is counted both before and after a rerun (`bench/pass_rule.py:271-274`), and its rule assumes exactly three baseline runs per case (`bench/pass_rule.py:11`, `:158`). Recommendation: give each subject a role name, rename the judge's folder, use "baseline SD" with a stated population, and define lost findings by unit, timing and reference. Reject a baseline extension that leaves any case with fewer than three runs.

**M13. The operator flows are not learnable from today's README.** (comprehension, codebase-details)
`BENCH_ARMS` accepts only `both` or `candidate`. Building a baseline for named cases inverts the current case rules. Recommendation: add an ordered "Add a case" section to `bench/README.md` (write and review the key, name the case, run the baseline arm on that case only, add it to its suite, gate). Prefer a subcommand such as `run.sh baseline --cases FILE` to a ninth environment variable. Point today's "no baseline runs" error at that section.

### Nits

- **N1.** Add one line to `AGENTS.md`: `bench/` and the ledger are outside the method, recording a row needs no bench run, a past row MUST NOT change, and the view is generated. (structural)
- **N2.** Add a lock file to enforce "one bench run at a time". (design)
- **N3.** Delete the 68c6c35 agents copy (`bench/run.sh:217-226`, which carries a `TODO(verify)`) once that arm never runs fresh again. (zoom-out)
- **N4.** Map a candidate ID to its commit on `main` with `git patch-id` instead of a hand-written note. (inventive-catalyst)

### Contradictions and resolutions

The inventive-catalyst lens named five trade-offs that the concept accepts. The table gives the resolution this brief carries forward.

| Trade-off | Resolution carried forward |
|---|---|
| Comparability against quota | Treat a baseline as (subject, case, run) cells tagged with their version. Spend quota only on missing or stale cells. |
| Repeatable config against a stateful folder | Write each folder's settings whole from a template. Keep only the credentials. |
| Planted cases must discriminate but be cheap to key | Build the plant mechanically from a helper at the base commit, so the key follows from how the case was made. Later, calibrate difficulty with the plain-Claude arm. |
| A key must exist, but gadfly must not hold work material | Store only the planted delta on a public CRB case in gadfly. Hash each key into the row. |
| Cost beside a quality-only verdict | Two signed deltas with SDs in their own column. A quadrant label ("better and cheaper", "trade-off") is optional. |

**Ideal Final Result:** one command builds every arm's config fresh from `subjects.json`, reuses every stored run whose version, judge and key hash still match, and spends quota only on missing or stale runs. It then leaves one row from which the verdict, the cost comparison and any later re-analysis can be regenerated without the harness.

### Merits

- Keeping the verdict on quality alone keeps the gate's contract and `passes.txt` stable while cost data is sparse. A run with unknown cost can never block a gate.
- Most parts exist. `export.py` already re-judges the baseline in each label, `pass_rule.py` already treats unknown cost as unknown (`bench/pass_rule.py:71`), and `usage.py` already extracts list-price cost, tokens by model and Claude Code version.
- Building a baseline for named cases is the same mechanism as a version-drift re-run, so one feature serves two goals.
- Planted variants reuse the `-pad` derivation pattern and need no new key format.

## Goals vs. Non-Goals

* **In-Scope Goals:**
  * `bench/subjects.json` as the one registry of subjects, with roles, install kinds, revs and dry-run checks.
  * A config folder per subject and a separate judge folder, each written whole on every run, from one shared builder used by `run.sh` and `pilot.sh`.
  * `pass_rule.py --json` with F1, precision, recall, findings per run, lost findings, and cost per arm and case with the baseline SD.
  * A cost join by launcher run ID, with `cost-unknown` where data is missing.
  * `bench/results.jsonl`, appended by `bench/results.py record <label>` on `main`, with a generated `bench/RESULTS.md` that `mise run check` keeps in sync.
  * The three seed rows, computed from the stored labels.
  * A baseline build for named cases, with per-run Claude Code version and a refusal of mixed-version arms.
  * A fresh `d53295e` baseline arm.
  * Named case suites, a planted-case format in gadfly, about five planted simplicity cases, and a plant-recall metric.
  * A plain-Claude comparison arm, last.
* **Out-of-Scope Non-Goals:**
  * Any change under `core/`, `skills/`, `agents/` or `harnesses/`, including the simplicity lens.
  * The judge transport and model.
  * `bench/passes.txt`, the release gate and releases.
  * Other review tools as arms.
  * An automatic cost limit. Erik decides each cost trade from the ledger.
  * A policy for when a Claude Code version forces a fresh baseline. Erik deferred it.
  * Real merged PRs as cases. They come later, as a check on planted cases.

## Alternatives Weighed

| Question | Option | Trade-off | Verdict |
|---|---|---|---|
| Ledger format | One Markdown table | Easy to read, but hard to parse and cannot hold per-case counts | Rejected in ideation |
| Ledger format | One flat CSV, no generated view | One file, renders on GitHub, but forces flat rows and drops per-case counts | Rejected in ideation (zoom-out's pick) |
| Ledger format | JSONL plus a generated Markdown view | Holds per-case counts, needs a generator and a sync check | Pick |
| Baseline ID source | `bench/baseline.txt` (inherited plan) | Simple, but a second source beside `subjects.json` | Rejected in ideation |
| Baseline ID source | `subjects.json` registry with a `baseline` pointer | One source, needs a schema test | Pick |
| Baseline | Keep 68c6c35 | No cost data and no version, ever | Rejected in ideation |
| Baseline | Current `main` | Moves with every release, so rows lose a stable reference | Rejected in ideation |
| Baseline | Stored `d53295e` runs only | No quota, but no cost and no version | Interim pick |
| Baseline | Fresh `d53295e` arm | About 36% of quota, gives cost and version | Pick, after the reset |
| Cost figure | F1 per dollar | Rewards a cheap run with low F1 | Rejected in ideation |
| Cost figure | ΔF1 and Δcost with baseline SDs | Two numbers to read, no false ranking | Pick |
| Drift policy | A small sentinel run in every gate | Catches gross drift only, adds about 2% per gate | Deferred with the re-run policy |

### Ledger format

The flat CSV is the leanest file. It loses the per-case and per-run counts that let a later re-analysis run without the harness, whose labels hold work material and can be pruned. The JSONL file keeps them, and the generated view gives the human reader a table.

### Baseline ID source

The inherited `bench/baseline.txt` was planned before arms became general subject entries. With roles in `subjects.json`, a separate file would name the baseline twice.

### Baseline choice

Current `main` moves with each release, so no two rows share a reference. The stored `d53295e` runs cost nothing and unblock simplify-f6 now, but they carry no cost and no version. The fresh arm fixes both, and its first 10 small cases double as the optional drift measurement.

### Cost figure

A plain ratio ranks a cheap, weak run above a costly, strong one. Two signed deltas, each beside the baseline SD, show the trade without ranking it.

### Drift sentinel

A sentinel of one run on two or three small cases in every gate would flag a stale baseline early, at about 2% of quota per gate. With n=2 it catches only gross drift. It belongs with the re-run policy that Erik deferred.

## Key Decisions & Staging for Next Steps

Erik approved this staging order on 2026-11-20.

### Staging

```mermaid
flowchart TD
    S0["Stage 0, no quota<br/>config builder, judge folder, registry as no-op,<br/>pass_rule --json, cost join, ledger and view, seed rows"]
    S1["Stage 1, no quota<br/>baseline pointer to stored d53295e runs<br/>unblocks simplify-f6"]
    S2["Stage 2, about 10% then 26%<br/>fresh d53295e arm, small cases first,<br/>after the 2026-11-24 reset"]
    S3["Stage 3, about 5% per arm<br/>simplicity suite, five planted cases,<br/>Erik reviews each key first"]
    S4["Stage 4, about 1% then 5%<br/>plain-Claude smoke, then arm on the simplicity suite"]
    S0 --> S1 --> S2 --> S3 --> S4
```

1. **Stage 0 (no quota).** Build the shared config builder and the judge folder. Move the registry into `subjects.json`, still pointing at 68c6c35, and confirm that the six seed F1 values do not change. Add `pass_rule.py --json`, the run-ID cost join, the ledger, the record step, the generated view and its check. Compute the three seed rows.
2. **Stage 1 (no quota).** Point the baseline at the stored `gadfly-candidate-d53295ef1d4d` runs, with cost unknown. This meets simplify-f6's first and third needs. Its second need (cost per arm and case) works only for arms with cost data until Stage 2.
3. **Stage 2 (about 36%).** Run a fresh `d53295e` baseline under a new ID on the 10 small cases first, judged in the same label as the stored `d53295e` runs. That gives the drift measurement. Run the 6 large cases next if Erik wants cost data for the team-review path.
4. **Stage 3 (about 5% per arm).** Write about five planted cases in gadfly, have Erik review each key, and build baselines on the `simplicity` suite.
5. **Stage 4 (about 6%).** Run a one-case plain-Claude smoke, then the arm on the `simplicity` suite.

### Decisions carried forward

- `bench/subjects.json` is the only registry. `bench/baseline.txt` is dropped from the inherited plan.
- Each subject and the judge get their own config folder, written whole on every run.
- `run.sh` writes the row into the label. `bench/results.py record` appends it on `main`.
- The ledger is append-only JSONL with a schema version and per-case counts. `bench/RESULTS.md` is generated and checked.
- The PASS/FAIL verdict reads CRB F1 on the `crb16` suite only. Cost is two signed deltas with baseline SDs, in its own column.
- Planted cases live in gadfly as deltas on public CRB cases, in their own suite, with plant recall as a separate metric.
- A gate exports only its baseline and candidate. Comparison arms are judged in their own labels.
- `passes.txt` stays the release attestation and never reads the ledger.

### Open questions

1. Does the harness need a change to load a planted diff into its corpus? The concept does not say, and gadfly MUST NOT copy harness material to do it.
2. What verdict, if any, does the `simplicity` suite produce? Plant recall alone, or plant recall plus "no worse" on the CRB comments?
3. Should the candidate ID key on a hash of the method's tree instead of `HEAD`? That would make a rebase or a row-only commit keep the same ID, but it changes every future ID.
4. When does a new Claude Code version force a fresh baseline? Erik deferred this. The per-run version and the mixed-version refusal make it measurable.

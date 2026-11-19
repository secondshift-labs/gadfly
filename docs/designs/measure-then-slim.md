# Measure, then slim the gadfly method

Author: Erik Saulnier · Status: Approved · Date: 2026-11-18

## At a glance

*   **Subject:** add cost to the release gate, re-baseline it on `d53295e`, then cut and reorganize the method text and code that duplicate a rule, record a single incident, sit outside the folder their readers need, or compute values nothing reads.
*   **Pick:** Phase 0 merges the bench branch and the defect fixes. Phase 1 adds cost columns and a single baseline ID, and builds the `d53295e` baseline arm. Phase 2 slims in three gated batches.
*   **Size:** one baseline arm (about 16% of weekly quota plus judge calls), three candidate gates of the same size, and one team run of unknown quota. On top of that come about 19 file groups of edits and a separate small change for the batch skill and the hooks.
*   **Open:** nothing that blocks the plan. Two facts are confirmed during M2, and neither changes the plan.
*   **Asks of you:** approval of this revision.

## Overview

gadfly's method is the set of files under `skills/`, `core/`, `agents/` and `harnesses/`, plus the plugin manifests, minus `skills/gadfly-review-batch/`. `AGENTS.md` ("Layout") defines it, and a change to it needs a bench pass before release. A whole-codebase review on 2026-11-18 found that the method has accreted duplicated rules, single-incident rules, misplaced files and report-only code. The context-cost experiment on `chore/bench-subscription-judge` (`docs/context-cost-experiment.md` after Phase 0) found that the expensive parts of a review are the number of agents and their models, not the prose.

**How a review runs today.** A skill's orchestrator lists three slot folders, which `core/references/slots.md` describes: `recon` (facts gathered before review), `lenses` (reviewer roles for a team review) and `checklists` (stack criteria). It reads each file's frontmatter, keeps the files whose `when` or `applies-to` matches the change, and passes their content to reviewer agents. An overlay (`README.md`, "Overlays") is a private folder of extra slot files that gadfly loads at review time when `GADFLY_OVERLAY` names it.

**How the gate works today.** `bench/run.sh` runs `gadfly-review-local` on 16 stored cases, three runs each, and a judge matches each output against golden comments. A *lost finding* is a golden comment that every baseline run matched and the candidate missed. `bench/pass_rule.py` passes a candidate with no lost findings whose mean F1 stays within one baseline standard deviation, and the two manual checks in `bench/README.md` compare one real PR review and one real repo review between versions.

This design has two parts. Measuring comes first for two reasons. The gate's only baseline, `gadfly-baseline-68c6c35` (gadfly 1.42.0), ran before the launcher change in `e7cbf8b`, so a gap against it mixes method change with harness change. It also likely has no launcher usage events, so the gate could print no baseline cost.

## The Problem

**Accreted rules cost attention and upkeep.** The method holds 118 notes that mention a measurement, in 34 files, and about 5 of them trace to aggregate runs. The rest record one incident as a permanent rule. Rules repeat with nothing to keep the copies equal: the watchdog ladder appears three times and the prose caps four times, and several contradictions between method files came from copies that drifted.

**Large files load often.** `agents/reviewer.md` (4,383 words) loads once per reviewer. The PR `SKILL.md` (6,496 words) loads on every PR review. Every run reads every recon file in full to check its frontmatter.

**Token cost is not the main harm.** The experiment's analysis of 50 stored runs put reference prose at 1–5% of input tokens, mostly cache reads billed at a tenth of the input price, and a selective-loading candidate saved nothing measurable. The expected benefit of slimming is fewer contradictory instructions in context and one place per rule. It is not the token bill.

**The gate cannot see cost or the PR path.** `bench/pass_rule.py` ignores cost, so a change that doubles tokens and adds nothing still passes. The bench runs only the local skill, so the PR skill, the PR-only recon axes and the verification panel never load in a gate run.

## Goals

*   **G1 — Cost in the gate (M1).** The gate prints API-equivalent cost and total tokens per arm and per case from launcher usage events. A missing usage record prints `cost-unknown` and never changes the verdict or the exit code. The engineer gives a reason only when an arm's total cost rises past the baseline arm's own run-to-run spread.
*   **G2 — An honest baseline (M2).** The gate scores against `d53295e`, the last recorded pass, run on the current harness and judge, and every bench tool reads its ID from one file.
*   **G3 — One home per rule (S2).** Each duplicated rule keeps one home and other files link to it. The exception is the prose caps, which the agent contracts mirror because a spawned agent does not read references. `check_package.py` keeps those mirrors equal.
*   **G4 — No incident stories in method files (S1).** A rule keeps a clause of evidence only when that clause cites an aggregate run. The stories move to `docs/evidence.md`, and `check_package.py` refuses new ones.
*   **G5 — Files where their readers need them (S3).** Claude-only mechanics move to `harnesses/claude/`, and references with one reader move to that skill's `references/`, as `AGENTS.md` ("Layout") requires.
*   **G6 — Smaller per-run load (S4, S6).** The recon and lens listing reads frontmatter only. `agents/reviewer.md` and the PR `SKILL.md` shrink, and per-file word budgets replace the region word caps.
*   **G7 — No lost findings where the gate can see (all batches).** Every batch passes the gate on the local skill. A change on a PR-only path ships only if it moves or relinks text. A change in behavior there waits for a PR fixture.

## Non-Goals

*   **The verified defect fixes.** They ship on their own branch, which MUST merge first (Phase 0).
*   **Measuring agent count or model tier.** The solo-against-team pilot (formerly M3) and the area-ownership comparison (formerly Track 2 of the experiment doc) move to a separate experiment note. No change to team size, tiers or the panel ships here.
*   **The verification panel and PR-only behavior.** The bench cannot run a PR review. The panel, the verifier rules, and the PR-only recon edits wait for a PR fixture (Future Improvements).
*   **A caching layer.** The experiment measured the provider cache at about 97% of input tokens and cross-agent sharing at about 3% of cost, gross.
*   **Slimming the bench tooling.** The quota watcher and the rerun path stay. This design adds to them only what M1 and M2 need.
*   **The batch skill and the hooks.** These were S8 and S9. They ship as a separate small change after the defect merge (Appendix).

## Critical User Journeys (CUJs)

### CUJ 1: Release a slimming batch

*   **Given**: A branch holds one batch, rebased on `main`, and its commits passed the pre-commit hook.
*   **When**: The engineer runs the gate on the small cases and then the large ones (`BENCH_ARMS=candidate`, `BENCH_QUOTA_STOP=0.85`), plus the RERUN step if `pass_rule.py` asks for it, and then the three manual checks.
*   **Then**: `pass_rule.py` prints PASS with 0 lost findings and the cost per arm and case. The `bench/passes.txt` line carries the cost note.

### CUJ 2: A local review after slimming

*   **Given**: All three batches have shipped.
*   **When**: A user runs `gadfly-review-local` on any change.
*   **Then**: The orchestrator reads full bodies only for the recon and lens files it keeps. Each rule it reads has one home, apart from the checked prose-cap mirrors. On the bench cases it loses no finding that every baseline run found.

## Technical Plan (Architecture)

```mermaid
flowchart TD
  subgraph P0["Phase 0: preconditions (MUST)"]
    PC1["bench branch gate run exits"] --> PC2["bench branch merges"] --> PC3["defect-fix branch merges"]
  end
  subgraph P1["Phase 1: measure"]
    M1["M1 cost columns + one baseline ID"] --> M2["M2 d53295e baseline arm"]
  end
  subgraph P2["Phase 2: slim, one gate per batch"]
    BA["Batch A: S1 evidence, S2 one home, S3 relocations"] --> BB["Batch B: S4 listing, S5 recon, S6 trims, budgets, route.py"] --> BC["Batch C: S7 checklists and lenses, plus a team run"]
  end
  SX["Separate change: batch skill and hooks"]
  P0 --> P1 --> P2
  PC3 -.->|any time after| SX
```

### Phase 0 — Preconditions

The bench branch's running gate (label `gadfly-bench-20261117-215501`) MUST exit before any bench run here. `chore/bench-subscription-judge` MUST merge to `main`, because it carries `bench/usage.py`, `bench/pilot.sh`, the unknown-cost fix and the subscription judge. The defect-fix branch MUST merge next, because it edits the toolchain-pin trigger, the panel cap and the skill checklist lines that Phase 2 rewrites. Line anchors below refer to `d236d34`, and each edit also quotes a phrase to re-find its target after those merges.

### Phase 1 — Measure

**M1 — Cost columns and one baseline ID.** A new file, `bench/baseline.txt`, holds the baseline subject ID, and `run.sh`, `export.py` and `pass_rule.py` read it instead of the literal `gadfly-baseline-68c6c35`. `pass_rule.py` gains `--runs-dir` and `--baseline-id`, and maps each scored run to one usage events file. It then prints cost per arm and case, an arm total, and the baseline arm's run-to-run spread. A judge already re-judges the baseline's stored runs in each gate's label (`bench/README.md`, "Judge"), so both arms always share a judge.

**M2 — The `d53295e` baseline.** A new arm mode, `BENCH_ARMS=baseline`, runs only the baseline. It installs `d53295e` as a plugin, the same way the candidate arm installs the checkout, but from a stable export in its own config folder. The judge keeps its plugin-free folder. M2 runs once in two quota steps, sets `bench/baseline.txt` to `gadfly-baseline-d53295ef1d4d`, and records two confirmations in `docs/evidence.md`: whether the 1.42.0 runs had usage events, and whether the default prompt escalated to a team on the five team cases.

**Judge noise.** The first Phase 2 gate re-judges the `d53295e` runs. Its per-run F1 against M2's judging of the same runs gives the judge-only spread at no extra quota, and the engineer records it in `docs/evidence.md`.

### Phase 2 — Slim

Each batch is one branch and one gate. A FAIL on lost findings names cases, and the engineer reruns only those cases at each commit of the batch. A FAIL on F1 names no case, so the engineer splits the batch in half and gates each half. A batch whose method files change on `main` after its gate is re-gated before merge.

**Batch A — Move text and remove stories. No rule changes.**

*   **S1 — Evidence log and guard.** Incident stories move to `docs/evidence.md`, and the seven single-sighting footguns move to `docs/footgun-candidates.md`. A deny pattern and an `AGENTS.md` rule stop new stories in method files. The deny scan covers both new files.
*   **S2 — One home per rule.** The watchdog ladder splits into a harness-neutral core reference and Claude mechanics in the Claude runtime. The prose caps get `<!-- prose-caps -->` mirror markers that `check_package.py` compares. `compression.md` and `selection.md` merge into `finalize.md`, and the Pi and Codex runtimes drop rules that a skill already states.
*   **S3 — Relocations.** `agent-recovery.md` moves to `harnesses/claude/`, and `ticket-context.md` and `review-pane.md` move to the PR skill. Text that serves a caller outside gadfly moves to `overlay-extracts/`, a local folder that git ignores. The engineer copies it into their overlay.

**Batch B — Load less per run.**

*   **S4 — Frontmatter-only listing.** For `recon` and `lenses`, the orchestrator reads each file through its closing `---`, then reads full bodies only for kept files. Checklists stay as they are, because the 2026-11-12 pilot reverted that change for them.
*   **S5 — Recon edits on the local path.** Four axes move their real trigger into `when`, `build-output-diff` and `toolchain-pin` merge into `build-tooling`, and `prompt-contradictions` folds into the skill checklist. The slot goes from 18 axes to 16. The three PR-only recon edits wait for the PR fixture.
*   **S6 — Trims, budgets and `route.py`.** Answer mode and the send-back wait move out of the PR `SKILL.md` into a reference that loads where they start. `agents/reviewer.md` loses its untracked-file scan, a repeated test paragraph and orchestrator-facing sentences. Per-file word budgets replace the region word caps, and `route.py` shrinks to the meaningful-line count.

**Batch C — Trim review criteria.**

*   **S7 — Checklists and lenses.** Style and textbook items go, duplicate pairs within a file merge, single incidents go, and setting-specific text moves to `overlay-extracts/`. Lens bodies drop text that repeats `agents/reviewer.md`. The gate adds one `BENCH_PROMPT=team` run, compared against the `d53295e` arm on the cases where M2 confirmed it escalated.

## Alternatives Considered

| Alternative | Trade-off | Verdict |
| --- | --- | --- |
| A. Slim first, measure later | Cuts start today, but gate against a baseline from an older harness with no cost data | Rejected: harness drift and no baseline cost |
| B. Selective loading of instructions | Targets orchestrator reads, but the pilot measured no saving | Measured and reverted (`e787f5e`) |
| C. Caching layer or shared facts | Removes repeated reads, but the upper bound is about 3% of cost | Rejected: bound too small |
| D. Measure the panel now | Measures three agents per review, but needs a PR fixture first | Deferred: no fixture |
| E. Keep the solo-against-team pilot in this design | Answers the agent-count question, but no slimming batch depends on it, and it carried a large share of the review findings | Moved to an experiment note |
| F. Cost as an automatic pass condition | Needs no discipline, but fails on run-to-run noise | Rejected: noise |
| G. A 1.42.0 F1 floor on every gate | Guards against a slide, but the fixed baseline cannot slide here, and the floor re-imports harness drift | Rejected: no ratchet to guard |
| H. Keep `route.py`'s report-only code for a future router | Avoids a rebuild, but the signals have no ground truth and git keeps the code | Rejected: speculative |
| I. One gate per slimming commit | Names the failing commit, but costs several weeks of quota | Rejected: quota |

### Alternative A: Slim first, measure later

The prose cuts could start today with no new bench code. But the only baseline ran on the pre-`e7cbf8b` harness and likely has no usage events. So a batch gated now would mix harness drift into its F1 and print no baseline cost.

### Alternative B: Selective loading of instructions

The 2026-11-12 pilot measured no saving, because the largest possible effect sat below the run-to-run cost spread. The candidate also conflicted with skills that still pass checklist content, and `e787f5e` reverted it. S4 keeps the change only for recon and lenses, where only the orchestrator reads the bodies.

### Alternative C: A caching layer or shared facts between agents

The provider cache already serves about 97% of input tokens, and sharing facts across agents is bounded near 3% of cost, gross. Putting shared facts into every brief would also charge agents that did not need them.

### Alternative D: Measure the panel now

A local panel arm would mostly repeat the earlier local result and may not transfer to PR reviews. A PR fixture needs a `gh` replay that covers `pr view`, `statusCheckRollup`, comments and the loupe hand-off. It is listed under Future Improvements.

### Alternative E: Keep the solo-against-team pilot in this design

The pilot needed new scoring code and a solo prompt, plus fixes for one-run noise, recall-only scoring and model mixing between arms. No slimming batch depends on its result. An experiment note can run it later, using the 15 stored team runs of `9df3b6e` as the team arm.

### Alternative F: Cost as an automatic pass condition

With 1–3 runs per case and cost varying by up to 20% between runs of one case, a margin tight enough to catch a rise would also fail on noise and force quota-spending reruns. An arm-level band with a written reason keeps a human on the call.

### Alternative G: A 1.42.0 F1 floor on every gate

Every batch gates against the fixed `d53295e` baseline, so quality cannot ratchet down within this design. The floor would also re-import the harness drift that Alternative A avoids, and add a second noisy fail path to each gate.

### Alternative H: Keep `route.py`'s report-only code for a future router

The golden sets do not say which lenses a case needed, so the risk signals have no ground truth. A future team-or-solo router would be designed from the experiment note's data, and git keeps the old code.

### Alternative I: One gate per slimming commit

A full gate costs about 16% of weekly quota plus judge calls. Phase 2 has well over ten commits, so per-commit gates would take several weeks of quota.

## Risks & Mitigations

| Risk | Likelihood and impact | Mitigation | Residual |
| --- | --- | --- | --- |
| S1 strips the evidence behind a counterintuitive rule, and a later maintainer deletes the rule | Medium, and a lost finding class | Each moved story stays in `docs/evidence.md` under the file it came from, and the rule links it | A maintainer who never opens the link |
| Quota runs out mid-gate | Medium, and a stalled batch | `BENCH_QUOTA_STOP=0.85` and the two-step case split. The judge step, which the watch does not cover, starts only below 0.85 | A judge step that crosses the line |
| A batch fails twice | Low, and weeks of quota spent bisecting | After a second FAIL, stop and re-plan the batch instead of bisecting further | None |
| A pass is voided because the method changed on `main` before merge | Medium, and a release the gate refuses | Re-gate a batch whose method files changed on `main` after its gate | None |

## Non-Functional Requirements

*   **Security**: setting-specific text leaves `core/` for `overlay-extracts/`, which git ignores. `docs/evidence.md` and `docs/footgun-candidates.md` join the deny scan, because stories are the text most likely to name a setting. No bench case material enters the repo.
*   **Quota**: `bench/README.md` puts the small cases at about 4% of weekly quota per arm and each large case at about 2%, so a full arm costs about 16%. M2 spends one arm and three gates spend three more, each plus judge calls. RERUN fires on about 18% of gates and adds three runs on the failing cases, and Batch C's team run has no measured quota.

## Future Improvements

*   **A local PR fixture.** A `gh` shim that records real PR reviews and replays them would let the gate run `gadfly-review-pr` and the panel. The deferred items then follow: the three PR-only recon edits, the verifier-rule move, and a panel measurement.
*   **The agent-count experiment note.** It covers solo against team on the five team cases, then area ownership if a team clearly wins.
*   **One shared review tree for Claude reviewers.** Pi and Codex pin one detached tree at head. First check whether a subagent's working folder survives between Bash calls.

## Open Questions

None block the plan. M2 confirms two facts, and `docs/evidence.md` records them: whether the 1.42.0 runs carried usage events, and whether the default prompt escalated on the five team cases.

## Decisions Made

*   **Q1, panel (2026-11-18):** deferred until a PR fixture exists.
*   **Q2, cost (2026-11-18, revised after review):** cost is reported, and the engineer explains an arm-level rise past the baseline arm's spread as a manual check. Context per agent is not reported (review A9).
*   **Q3, team arms:** superseded by D2.
*   **Q4, baseline (2026-11-18, revised by D1):** re-baseline on `d53295e`. The "two judges" premise was false, because each gate re-judges the baseline in its own label.
*   **Q5, `route.py` (reversed by D3):** cut to the meaningful-line count in Batch B.
*   **Q6, judge route:** `mise run bench -- --judge` scores through `claude -p` on the subscription, with no API key. Its scores form a new series.
*   **D1–D4 (2026-11-18, goldfish review):** drop the 1.42.0 floor. Move the agent-count pilot to an experiment note. Cut `route.py` unconditionally. Ship the batch-skill and hook changes separately, keeping the subagent-tree sweep.

--------------------------------------------------------------------------------

## Detailed Implementation Plan

Line anchors refer to `d236d34` (method) and to `2d6ab2a` (bench, on `chore/bench-subscription-judge`). Each batch ends with `mise run check` and the `cleanup-comments` skill run over the batch diff. That skill audits code comments and is installed in Claude Code.

### Target Files to Create/Modify

#### Phase 1

##### 1. `bench/baseline.txt` (Create)

*   **Type / Scope**: Bench config.
*   **Proposed Changes**: Holds one line, the baseline subject ID. It starts as `gadfly-baseline-68c6c35`, and M2 changes it to `gadfly-baseline-d53295ef1d4d`.

##### 2. `bench/run.sh` (Modify)

*   **Type / Scope**: Bash driver.
*   **Proposed Changes**:
    *   Read the baseline ID from `bench/baseline.txt` at the four literal sites (`:373`, `:483`, `:558`, `:588`).
    *   Extend the `BENCH_ARMS` check (`:68-71`) to `both|candidate|baseline`. `baseline` runs the dry run, the runs, the export and the judge for the baseline subject only, and skips `pass_rule.py`.
    *   With `BENCH_ARMS=baseline` and `BENCH_BASELINE_REV=<rev>`, resolve the rev to a 12-character sha. Export it with `git archive` to `${STATE_ROOT}/baseline-src/<sha12>`, kept between runs. Use a config folder `${STATE_ROOT}/baseline-plugin` with the same settings block the candidate gets (marketplace path, `permissions.additionalDirectories`, the `route.py` allow rule), and use subject ID `gadfly-baseline-<sha12>`.
    *   Call `verify_dry_run` with `gadfly:gadfly-review-local`, overlay check `1` and `--plugin-root` set to the export.
    *   Skip the 1.42.0 agent copy (`:217-226`) unless the baseline ID is `gadfly-baseline-68c6c35`.
    *   Pass `--runs-dir "${GADFLY_BENCH_RUNS}"` and `--baseline-id` in `SCORE_ARGS` (`:617-645`).

##### 3. `bench/subjects.json` (Modify)

*   **Type / Scope**: Bench config.
*   **Proposed Changes**: Add a template entry with `id` `gadfly-baseline-plugin`, `install` `__GADFLY_DIR__/bench/empty-subject`, and the candidate's slash-command prompt. `run.sh` writes the concrete ID into the temp subjects file it already builds.

##### 4. `bench/export.py` and `bench/pass_rule.py` (Modify)

*   **Type / Scope**: Python, bench.
*   **Proposed Changes**:
    *   Both take `--baseline-id`, which defaults to the contents of `bench/baseline.txt`. That replaces `export.py:20` and `pass_rule.py:33,252`.
    *   `pass_rule.py` drops `load_run_records`, `arm_cost` and `format_cost`, and takes `--runs-dir`. For each scored `(subject, case, run)`, it picks the newest usage events file whose working folder ends in `sandbox-<run>` and whose run record finished.
    *   It prints, per arm, each case's median cost and total tokens, the arm total, and the baseline arm's spread, computed as max minus min of its per-run totals. It then prints `cost rise outside baseline spread: yes/no`.
    *   A run with no usage file counts as `cost-unknown`, and it never changes the verdict or the exit code.

##### 5. `bench/usage.py` (Modify)

*   **Type / Scope**: Python, telemetry.
*   **Proposed Changes**: Add `index(runs_dir) -> dict[(subject, case, run), Path]`. It is built once per call from `select`'s inputs, by the newest-finished rule. Add `subagent_type` to each thread in `summarize`, read from the parent `Agent` tool_use block whose `id` equals the thread key, so M2 can count reviewer threads. The CLI stays as it is.

##### 6. `bench/README.md` and `bench/passes.txt` (Modify)

*   **Type / Scope**: Bench docs and gate record.
*   **Proposed Changes**:
    *   Document `bench/baseline.txt`, `BENCH_ARMS=baseline` and `BENCH_BASELINE_REV`.
    *   Add the cost check as the third manual check, with the note format `cost cand vs base: <+/-N>% (outside spread: <yes/no>; reason: <text or n/a>)`.
    *   Remove the `routing.json` sentence at README `:72` (item 17).

##### 7. `docs/evidence.md` (Create)

*   **Type / Scope**: Docs, outside the method.
*   **Proposed Changes**: Sections: "Baseline (M2)", with the two confirmations and the judge-noise reading after the first gate, then one section per method file for the stories that S1 moves.

##### 8. `tests/bench_test.py`, `tests/bench_usage_test.py` (Modify)

*   **Type / Scope**: Unit tests.
*   **Proposed Changes**:
    *   Replace the baseline literals (`:35, 50, 168, 194, 203, 208, 214, 227, 245, 271, 307`) with reads of `bench/baseline.txt`.
    *   Replace the cost tests (`:455-504`) with cases for: the cost columns, `cost-unknown` never changing the verdict, the spread flag, and the newest-finished mapping with a killed run and a resumed run.
    *   Add `BENCH_ARMS=baseline` validation and argument tests, and a `subagent_type` thread test.

#### Phase 2, Batch A

##### 9. `docs/evidence.md`, `docs/footgun-candidates.md` (Modify, Create)

*   **Type / Scope**: Docs.
*   **Proposed Changes**: Receive the stories from item 10. The candidates file receives the seven single sightings from `core/references/footguns.md`: lines 24 ("A flag that stops gating display…"), 25 ("One invariant split across a deploy boundary"), 26 ("Allowlist breakdown vs open-set total"), 27 ("Ordering premise silently dropped…"), 28 ("A success signal read as carrying a property…"), 29 ("Resource identity keyed on a mutable…name") and 31 ("A validator that checks the container…"). Each entry records its sighting count. The `AGENTS.md` rule from item 15 promotes an entry back at its second sighting.

##### 10. Method files with measurement stories (Modify)

*   **Type / Scope**: Method prose.
*   **Proposed Changes**: Run `grep -ril measured skills core agents harnesses --exclude-dir=gadfly-review-batch`. At `d236d34` it finds 118 hits in 34 files. A hit stays in the method only when it cites an aggregate run of five or more runs. Every other hit moves to `docs/evidence.md`, and the rule it supported stays with a link to that section.

##### 11. `core/references/footguns.md` (Modify)

*   **Type / Scope**: Shared reference.
*   **Proposed Changes**: Remove the seven entries from item 9, and the maintainer contract at `:5-12` (it starts "One bullet per footgun"), which moves to `AGENTS.md` without its `cap: 1800` sentence.

##### 12. `core/references/reviewer-watchdog.md` (Create), `skills/gadfly-review-pr/references/reviewer-watchdog.md` (Delete), `harnesses/claude/runtime.md` (Modify)

*   **Type / Scope**: Shared reference and Claude runtime.
*   **Proposed Changes**:
    *   The core file states the ladder with no step numbers and no tool names: the 15-minute bound, one liveness check, one nudge, recovery from disk, and no respawn.
    *   A new "Reviewer watchdog" section in the Claude runtime maps those steps to `SendMessage`, Monitor and `TaskStop`, and keeps the PR solo fallback's step references.
    *   Replace the links at PR `SKILL.md:25` ("The solo fallback in…") and `:211` ("**Watchdog.**…"), and at `core/references/parallel-review.md:21-22`, with one link each.

##### 13. `core/references/finalize.md` (Create), `compression.md` and `selection.md` (Delete)

*   **Type / Scope**: Shared reference.
*   **Proposed Changes**: State the order once (compression, then selection), with a "PR only" section holding `selection.md:39,61` and `compression.md:14`. Update the links in the local and PR `SKILL.md` files and `finding-fields.md`. `judgment-resolution.md:5` keeps its first sentence and links `finalize.md` for the order.

##### 14. Prose-cap mirrors: `core/references/review-prose.md`, `agents/reviewer.md`, `agents/codebase-reviewer.md`, `skills/gadfly-review-pr/references/finding-fields.md`, `skills/gadfly-review-pr/references/summary.md`, `scripts/check_package.py`, `tests/check_package_test.py` (Modify)

*   **Type / Scope**: Prose caps.
*   **Proposed Changes**:
    *   Wrap the cap bullets in `<!-- prose-caps -->` … `<!-- /prose-caps -->` in `review-prose.md` and in both agent contracts.
    *   `check_package.py` extracts the integers between the markers and fails when a mirror's integers differ from `review-prose.md`'s. A test changes one integer and expects a failure.
    *   `finding-fields.md` keeps its per-field sentence caps and drops the restated word caps. `summary.md:13` links `review-prose.md`.

##### 15. `AGENTS.md`, `README.md`, local/PR/repo `SKILL.md`, `scripts/deny-strings.txt`, `scripts/check_package.py` (Modify)

*   **Type / Scope**: Docs, skills, checks.
*   **Proposed Changes**:
    *   `AGENTS.md` gains: the footguns contract; a Rules line saying that a measurement story goes to `docs/evidence.md` and that a footgun candidate is promoted at its second sighting; the `context: fork` rationale; and layout entries for the two new docs.
    *   `README.md:86-94` links `core/references/slots.md` instead of copying the slot frontmatter.
    *   The three `SKILL.md` files drop their `context: fork` paragraph, which `check_package.py:950-957` enforces.
    *   `deny-strings.txt` gains `\bMeasured:` for method files.
    *   `check_package.py` adds `docs/evidence.md` and `docs/footgun-candidates.md` to the wide scan beside `WIDE_SCAN_DIRS` (`:641`), with the `Measured:` pattern exempt there.

##### 16. Relocations (Create, Delete, Modify)

*   **Type / Scope**: References.
*   **Proposed Changes**:
    *   Move `core/references/agent-recovery.md` to `harnesses/claude/agent-recovery.md`. Remove its `cap: 900` marker, because `CAP_ROOTS` (`:62`) excludes `harnesses/`. Replace "`bfs` (this machine's `find`)" with "`find`".
    *   Change the links at `core/references/parallel-review.md` and `core/references/verification-panel-fallbacks.md:15` to "recover per your runtime file", and name the new path in the Claude runtime.
    *   Move `core/references/ticket-context.md` and `core/references/review-pane.md` to `skills/gadfly-review-pr/references/`, and update the PR `SKILL.md` links.
    *   Move the ticket-builder path from `ticket-context.md` and the `loop` paragraph from `verification-panel.md:13` to `overlay-extracts/caller-contracts.md`.

##### 17. `harnesses/pi/runtime.md`, `harnesses/codex/runtime.md`, `core/references/agent-recovery.md` successor text, local and PR `SKILL.md` (Modify)

*   **Type / Scope**: Runtimes (S2).
*   **Proposed Changes**:
    *   Move "A failed prerequisite produces an explicit incomplete review…" (pi `:21`, codex `:14`) and "absent integrations… reported as unavailable" (pi `:21`) into the "Prerequisites" section of the local and PR `SKILL.md` files.
    *   Move "keep loupe capture… no-publication boundary" (pi `:60`, codex `:52`) into PR `SKILL.md` Step 10.9.
    *   Each runtime keeps its mapping table, spawn rules, model rules, and the harness-specific sentences at pi `:54, :58` and codex `:34, :50`.

#### Phase 2, Batch B

##### 18. `core/references/slots.md`, `harnesses/claude/runtime.md`, `harnesses/pi/runtime.md`, `harnesses/codex/runtime.md`, `scripts/check_package.py` (Modify)

*   **Type / Scope**: Slot procedure.
*   **Proposed Changes**:
    *   `slots.md` step 3, for `recon` and `lenses`, reads each file only through its closing `---`, then reads kept files in full.
    *   The Claude runtime says "Read with `limit: 12`". Pi and Codex say "read the first 12 lines".
    *   `check_package.py` fails a recon or lens file whose frontmatter does not close by line 12. The longest today is `core/lenses/tests.md` at 11.
    *   Replace `slots.md:24`'s second sentence with "An axis earns its place by deciding findings the diff alone could not". Delete `slots.md:28`'s second sentence.

##### 19. `core/recon/` (Modify, Create, Delete)

*   **Type / Scope**: Recon slot.
*   **Proposed Changes**:
    *   `deleted-paths.md`: set `when: the diff deletes a file`.
    *   `revert-provenance.md`: set `when: a commit in scope has a message starting with Revert`.
    *   `writer-contracts-vs-base.md`: set `when: the diff modifies or replaces a function that writes persisted or shared state`.
    *   `mechanical-ripple-inputs.md`: set `when: the diff adds call sites to existing multi-parameter methods or adds public methods to a class doubled in tests`, and cut its PHPUnit clause.
    *   `search-blind-spots.md` and `out-of-repo-contracts.md` stay `when: always`. The latter's severity sentence ("A frequency or severity claim crossing that boundary…") moves to `agents/reviewer.md`, and its symlink paragraph (`:10`) moves to `search-blind-spots.md`.
    *   Create `build-tooling.md` from `build-output-diff.md` and `toolchain-pin.md`, with `when: the diff changes build, bundler or lint tooling`. Base and head builds run only for bundler or service-worker output. Delete both source files.
    *   Fold `prompt-contradictions.md`'s scope-fence check into `core/checklists/skill.md:82`, and delete it.
    *   `rendered-artifact.md`: set `when: the diff changes a static rendered file (an HTML page, an SVG, an image)`, and move its shadow-root caveat to `core/checklists/web-components.md`.

##### 20. `skills/gadfly-review-pr/references/answer-mode.md` (Create), `skills/gadfly-review-pr/SKILL.md`, `skills/gadfly-review-pr/references/open-round.md` (Modify)

*   **Type / Scope**: PR skill (a pure move, under the manual check).
*   **Proposed Changes**:
    *   Move "## Answer mode" (`:332-345`) and the wait loop (`:317-330`) into the new file.
    *   PR `SKILL.md` reads it at four places: Step 10.9 when the run waits (`:328`), Step 3.5's open-round routing (`:118`), the `same-head` capture refusal (`:146`), and a user saying they sent findings back.
    *   Update the anchor links at `:323`, `:325` and `:328`, and at `open-round.md:30,32` ("SKILL.md's Answer mode").
    *   Shorten `:209`, `:163` and `:290-292` to one rule each, and delete `:39`, `:124` and `:197`'s notes.

##### 21. `agents/reviewer.md` (Modify)

*   **Type / Scope**: Reviewer contract.
*   **Proposed Changes**:
    *   Delete `:103-105` ("### 3. Check untracked files" and its paragraph).
    *   Replace `:187-189` with "Green tests from the same change are not independent evidence (see footguns)".
    *   From `:193-203`, keep `:193`'s definition, the 3–4 target, and the rule that a settleable item is a finding, and delete `:203` ("The target governs what you raise…").
    *   At `:154`, delete "and per *merged* review, not per reviewer".
    *   Drop `requires-mcp: github` (`:8`), and add the severity sentence from item 19.
    *   `:30`, `:32`, `:163` and `:165` stay, because they address the reviewer.

##### 22. Region word caps to per-file budgets: `scripts/check_package.py`, `tests/check_package_test.py`, files with cap markers (Modify)

*   **Type / Scope**: Package check.
*   **Proposed Changes**:
    *   Replace `check_cap` (`:759`) with `check_budget`. A table maps each of these files to a word budget: the four `SKILL.md` files, `agents/reviewer.md`, `agents/codebase-reviewer.md` and `agents/verifier.md`.
    *   Words are counted as `cap_regions` counts them, outside frontmatter and fenced code.
    *   Each budget is the file's count after Batch B plus 10%, rounded up to the next 100.
    *   Remove the markers from the local and PR `SKILL.md` files and from `core/references/{footguns,judgment-resolution,parallel-review,verification-panel}.md`, and delete `verification-panel.md:94` ("**Step 3 is capped at 600 words**…").
    *   Replace the cap tests with budget tests: one over budget fails, one under budget passes, and a file missing from the table fails.

##### 23. `route.py` cut: `core/scripts/route.py`, `core/scripts/routing.json`, `core/references/routing.md`, `core/references/slots.md`, `core/lenses/security.md`, `core/lenses/tests.md`, `scripts/check_package.py`, `bench/export.py`, `bench/README.md` (Modify); `tests/route_control_test.py`, `tests/fixtures/routing/changes.json` (Delete); `tests/route_test.py`, `tests/bench_test.py`, `tests/check_package_test.py` (Modify)

*   **Type / Scope**: Routing code.
*   **Proposed Changes**:
    *   `route.py` prints one line, `routing: <N> meaningful lines`, or `routing: failed (<reason>)`. The Claude runtime (`:37`) reads N.
    *   `routing.json` keeps only the meaningful-line keys.
    *   `routing.md` keeps `:3`'s first sentence, its meaningful-line step and the model rule, and drops steps 3–4 and "Open questions".
    *   `slots.md`, the two lens files and `check_package.py` drop `path-patterns`, `risk-signals` and `min-depth`, together with `check_lens_routing` and `risk_signal_names`.
    *   `export.py` drops `collect_routing` and `ROUTING_LINE` (`:156-175`), and `bench/README.md:72` drops its sentence.
    *   `route_test.py` keeps only the line-count tests, and `bench_test.py` drops `TestCollectRouting` (`:251-276`).

#### Phase 2, Batch C

##### 24. `core/checklists/` (Modify)

*   **Type / Scope**: Stack checklists.
*   **Proposed Changes**:
    *   Cut `go.md:55-62,64-73` (keep `:63`), `typescript.md:76-97`, `node.md:89-115`, `php.md:82-90`, `kotlin.md:107-111`, and the "follow the codebase" lines at `kotlin.md:21,73,77,81,92-94`.
    *   Merge these pairs, keeping the first wording:
        *   `node.md` 26/33, 31/85, 53/72
        *   `vue.md` 40/138, 42/136, 32/141, 47/75, 50/72
        *   `web-components.md` 29/53, 33/85, 30/52, 40/71
        *   `go.md` 23/51, 33/82, 45/113, 109/110, 44/46
        *   `php.md` 28/132, 46/59/98, 52/99, 94/120, 68/71, 53/107
        *   `kotlin.md` 55/96
    *   Cut `vue.md:156` and `php.md:114-116`.
    *   In `skill.md`, cut the 32 provenance tags, `:13` and `:101`.
    *   Move `vue.md:85-92`, `web-components.md:91-97`, `kotlin.md:30,46,51,60`, `terraform.md:54-55` and `github-actions.md:13` to `overlay-extracts/checklists.md`.
    *   Fix "licence" at `api-dx.md:8` and "favour" at `skill.md:85`.

##### 25. `core/lenses/` and `tests/route_test.py` (Modify)

*   **Type / Scope**: Lens slot.
*   **Proposed Changes**: Each lens body drops sentences that restate `agents/reviewer.md:51-72`. `tests.md` sets `when: the diff changes behavior`. `route_test.py` updates any lens-name assertion that the edit changes.

### Verification Plan

*   **Per commit**: the pre-commit hook. After the separate change lands, the hook runs `mise run check:fast`, plus `check:slow` when its paths change.
*   **Before push**: the full `mise run check`, and a read-only review on a model other than the author's. Use Codex `gpt-6-astra`, or a different Claude model when Codex is unavailable.
*   **M2**: `BENCH_ARMS=baseline BENCH_BASELINE_REV=d53295e BENCH_QUOTA_STOP=0.85 BENCH_CASES=<small cases> mise run bench -- --judge`, then the same command with the large cases. Then set `bench/baseline.txt`, and record the two confirmations.
*   **Each batch gate**: `BENCH_ARMS=candidate BENCH_QUOTA_STOP=0.85 BENCH_CASES=<small cases> mise run bench -- --judge`, then the same command with the large cases, plus the RERUN step on exit 3. `pass_rule.py` MUST print PASS with 0 lost findings. The three manual checks follow, and their result goes into the `passes.txt` line.
*   **Batch C**: the gate, plus one `BENCH_PROMPT=team` run on the cases where M2 confirmed escalation, compared by `pass_rule.py` with `--cases` limited to them.

## Appendix — Separate change: batch skill and hooks

This ships after the defect merge, with no bench gate. `mise run check` and the batch Node tests gate it.

*   **Batch skill.**
    *   In `skills/gadfly-review-batch/SKILL.md`, move the narration at `:51-57` (except `:55`) and `:133-145` into `skills/gadfly-review-batch/references/plan-contract.md`.
    *   Delete the `runtime.md` read at `:11`, and put the stop for Pi and Codex first.
    *   Delete `:32` and its `REVIEW_BATCH_CLONE_ROOT` fallback in `scripts/lib/env.js:7,11` and `env.test.js:15-25`. Use a `fix(batch):` subject so the change shows in the changelog.
    *   Remove the `asking:` scrape (`promptAsk`, `paneAsk`) from `review-batch` `wait` and `lib/settle.js`, with their tests, and edit `:33` and `:161` so they no longer promise it.
    *   `cleanupSubagentTrees`, the stopped-pane loupe check, and `renderCleanup` stay.
*   **Package check.** Remove only the home-skill pattern list (`check_package.py:917-924`) and its loop (`:972-980`), and their tests. The deny scan already refuses those names. The description, `context: fork`, emoji and newline checks stay.
*   **Hooks.**
    *   `mise.toml` gains `check:fast`: `check_package.py`, `unittest` over `-p 'check_*_test.py'`, `-p 'codex_*_test.py'` and `-p 'release_*_test.py'`, and the batch Node tests. It also gains `check:slow`: `unittest` over `-p 'bench_*_test.py'` and `-p 'route*_test.py'`. `check` runs both.
    *   `lefthook.yml` runs `check:fast` on every commit, and runs `check:slow` when staged files match `bench/**`, `core/scripts/**`, `core/lenses/**` or `tests/{bench_,route}*`. Both commands keep `env -u GIT_DIR -u GIT_INDEX_FILE -u GIT_PREFIX -u GIT_WORK_TREE`.
    *   `AGENTS.md:10`, the Rules line at `:27` and Workflow step 2 change to: "the hook runs the fast checks on every commit and the slow ones when their paths change. The full `mise run check` MUST pass before a push."

*Drafted with EGM*

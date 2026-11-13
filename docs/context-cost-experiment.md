# Context-cost experiment, 2026-11-12

Question: can selective loading of gadfly's instructions make a review cheaper without making it worse?

**Result: no saving was measured, and no quality change was seen.** The candidate worked as designed, but the content that it defers is too small and appears too rarely to show up in an 8-run pilot. A larger bench would not change that conclusion much, because the upper bound is small (see "Where the tokens go").

## Setup

- Starting revision: `af9a9a1`. Baseline: `15b0079`, which adds only bench tooling. Candidate: `d2ed856`, which changes one method file, `core/references/stack-and-checklists.md`.
- Both arms ran `gadfly-review-local` through `bench/pilot.sh`, on the Claude Code subscription, with Claude Code 2.1.323, orchestrator `claude-opus-5-5`, gadfly 3.3.0, no overlay, the same candidate config folder, the same prompt, and the same permissions. The reviewer model came from gadfly's own routing: Sonnet 5.5 on the small case and Opus 5.5 on the large case, in both arms.
- Cases: `cal-com-11059` (small, 9 golden issues) and `sentry-93824-pad` (large, about 10M input tokens per run, 5 golden issues). Two runs per arm per case, 8 runs in total. The order alternated: base, cand, cand, base on the small case, then cand, base, base, cand on the large case. All 8 runs exited 0.
- Cache: the runs went one after another within 85 minutes, so later runs could reuse server-side prompt-cache prefixes from earlier runs. Each run's cache writes are recorded, and the totals differ by less than the run-to-run spread. No arm ran with a cold cache by design.

## Telemetry

The launcher already stored everything that was needed. `bench/usage.py` reads it. Totals come from the result event's `modelUsage`, which covers the orchestrator and every child agent. The per-thread split that the script rebuilds from assistant events covers 95–98% of those totals. The cause of the gap is not known, so the split is a cross-check and is never added to the totals. Cost figures are Claude Code's API-equivalent estimate at list price. They are not a bill and not quota. Weekly subscription use went from 0.69 to 0.70 across the pilot, but that reading covers the whole account at a resolution of 0.01.

`bench/pass_rule.py` reads `cost_usd` from `run-N.json`. That field is null for every launcher run, and `pass_rule.py` adds a null as 0.0, so its cost lines print `$0.00` for runs whose cost is unknown. This experiment did not fix that.

## Where the tokens go

These numbers come from 50 stored runs of `9df3b6e`, the last revision that the bench ran, so no quota was spent on them:

- The orchestrator (Opus) is a median 49% of API-equivalent cost on the small cases. Its first call already holds about 30k tokens before gadfly loads any reference file.
- In the orchestrator, gadfly reference reads are a median 17% of its cache writes: about 11k of 67k tokens on small cases and 15k of 88k on large cases.
- Reference content that later calls carry forward is about 3–5% of input tokens on small runs and about 1% on large runs. Most of it is cache reads, which cost a tenth of the input price.
- Most input tokens come from the reviewer reading the diff and the source.

The one reference load that looked deferrable was checklist and `footguns.md` bodies. The orchestrator read them in many runs (20 of 29 small runs read a checklist), and then the reviewer read them again. The candidate changes the orchestrator to read only the frontmatter and pass the paths.

## Pilot results

| Case | Arm | API-equiv $ | Input + cache tokens (M) | Output (k) | Orchestrator cache writes (k) | Seconds | Golden found |
|---|---|---|---|---|---|---|---|
| cal-com-11059 | base | 1.93, 1.75 | 3.45, 2.87 | 64.6, 48.8 | 59.8, 73.7 | 477, 360 | 7, 8 of 9 |
| cal-com-11059 | cand | 2.12, 1.78 | 3.70, 3.17 | 65.4, 61.7 | 80.5, 50.1 | 488, 449 | 8 (+1 partial), 7 of 9 |
| sentry-93824-pad | base | 5.39, 6.46 | 10.36, 14.31 | 83.8, 88.8 | 79.7, 93.0 | 816, 880 | 4, 5 of 5 |
| sentry-93824-pad | cand | 5.54, 5.06 | 11.89, 10.32 | 71.2, 70.4 | 83.4, 80.0 | 711, 704 | 5, 4 of 5 |

- **Mechanism:** confirmed. No candidate orchestrator read a checklist body. One candidate run read frontmatter with `limit: 8`. In every candidate run, the reviewer read the checklists and `footguns.md` itself.
- **Exposure:** only 1 of the 4 baseline runs read the bodies in the orchestrator (sentry run 2, 3 files, about 9k tokens). In the other 3 runs, the candidate had nothing to remove.
- **Savings:** none can be claimed. Within one arm, cost varied by up to 20% between runs on the same case. That variation is several times the largest possible effect, about 9k Opus cache-write tokens in some runs.
- **Quality:** unchanged within what this method can see. Golden matches were identical by arm on both cases. Candidate runs reported fewer findings on the large case (10 and 10, against 14 and 11), and with two runs that difference is noise.

## Limits

- Two runs per arm per case is a pilot. It can confirm a mechanism. It cannot measure an effect smaller than the run-to-run spread.
- The quality check is a blind manual match. A Sonnet sub-agent matched shuffled, unlabeled outputs to the golden comments, in one pass. It is not the bench's judge, which bills per token and was not run. Two pairs of golden comments describe one defect each (`cal-com-11059` G4/G5, `sentry-93824-pad` G2/G4).
- Team reviews (`BENCH_PROMPT=team`) were not run. The PR and repo skills share the changed file and were not run.

## Reproduce

```bash
git checkout 15b0079 && bench/pilot.sh cal-com-11059 1
git checkout d2ed856 && bench/pilot.sh cal-com-11059 1
python3 bench/usage.py --runs-dir ~/.local/state/gadfly-bench/runs --subject gadfly-candidate-<sha12> --case cal-com-11059
```

`bench/pilot.sh` points the candidate config folder's marketplace at the checkout, as `bench/run.sh` does. Raw artifacts are in `~/.local/state/gadfly-bench/experiments/context-cost-20261112/`: per-run usage, the run order, the golden comments, the blinding maps, the match results, and the candidate settings before and during the pilot.

## What would move cost

Selective loading of instructions is not where the cost goes. The measured levers are the orchestrator's model tier and base prompt (half the cost on small runs), and the reviewer's code context. Each of those trades against quality and would need its own bench run.

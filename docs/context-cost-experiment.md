# Context-cost experiment, 2026-11-12

Question: can selective loading of gadfly's instructions make a review cheaper without making it worse?

**Result: no saving was measured, and no quality change was seen.** The candidate worked as designed, but the content that it defers is too small and appears too rarely to show up in an 8-run pilot. A larger bench would not change that conclusion much, because the upper bound is small (see "Where the tokens go").

**The candidate was reverted.** `e787f5e` reverts `d2ed856`, so `core/references/stack-and-checklists.md` is back to its starting text. The bench tools and the cost-reporting fix stay.

## Setup

- Starting revision: `af9a9a1`. Baseline: `15b0079`, which adds only bench tooling. Candidate: `d2ed856`, which changes one method file, `core/references/stack-and-checklists.md`.
- Both arms ran `gadfly-review-local` through `bench/pilot.sh`, on the Claude Code subscription, with Claude Code 2.1.323, orchestrator `claude-opus-5-5`, gadfly 3.3.0, no overlay, the same candidate config folder, the same prompt, and the same permissions. The reviewer model came from gadfly's own routing: Sonnet 5.5 on the small case and Opus 5.5 on the large case, in both arms.
- Cases: `cal-com-11059` (small, 9 golden issues) and `sentry-93824-pad` (large, about 10M input tokens per run, 5 golden issues). Two runs per arm per case, 8 runs in total. The order alternated: base, cand, cand, base on the small case, then cand, base, base, cand on the large case. All 8 runs exited 0.
- Cache: the runs went one after another within 85 minutes, so later runs could reuse server-side prompt-cache prefixes from earlier runs. Each run's cache writes are recorded, and the totals differ by less than the run-to-run spread. No arm ran with a cold cache by design.

## Telemetry

The launcher already stored everything that was needed. `bench/usage.py` reads it. Totals come from the result event's `modelUsage`, which covers the orchestrator and every child agent. The per-thread split that the script rebuilds from assistant events covers 95–98% of those totals. The cause of the gap is not known, so the split is a cross-check and is never added to the totals. Cost figures are Claude Code's API-equivalent estimate at list price. They are not a bill and not quota. Weekly subscription use went from 0.69 to 0.70 across the pilot, but that reading covers the whole account at a resolution of 0.01.

`bench/pass_rule.py` reads `cost_usd` from `run-N.json`, and that field is null for every launcher run. It used to add a null as 0.0 and print `$0.00`. It now prints `unknown` or `incomplete` with the count of runs that reported a cost.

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
- The candidate is incomplete. The local and PR skills still tell the orchestrator to give the reviewer the loaded checklist content, and the repo skill and the Codex runtime ask for the same. The candidate changed only the shared reference. In the pilot, the candidate orchestrators followed the reference and passed paths. The baseline's mixed behavior, sometimes content and sometimes paths, likely comes from this same conflict.

## Reproduce

```bash
git checkout 15b0079 && bench/pilot.sh cal-com-11059 1
git checkout d2ed856 && bench/pilot.sh cal-com-11059 1
python3 bench/usage.py --runs-dir ~/.local/state/gadfly-bench/runs --subject gadfly-candidate-<sha12> --case cal-com-11059
```

`bench/pilot.sh` points the candidate config folder's marketplace at the checkout, as `bench/run.sh` does. Raw artifacts are in `~/.local/state/gadfly-bench/experiments/context-cost-20261112/`: per-run usage, the run order, the golden comments, the blinding maps, the match results, and the candidate settings before and during the pilot.

## What would move cost

Selective loading of instructions is not where the cost goes. The measured levers are the orchestrator's model tier and base prompt (half the cost on small runs), and the reviewer's code context. Each of those trades against quality and would need its own bench run.

## Phase 2: caching opportunities in large reviews, 2026-11-13

Question: how much work in a large review could caching or reuse remove?

**Result: little.** The provider prompt cache already serves about 97% of input tokens. Facts that several agents fetch in one review are a median 3% of the API-equivalent cost. Evidence reuse between rounds has an upper bound near 7%, and no current path would measure it. No caching work is recommended.

### Scope and data

- Data: the 15 stored runs of `9df3b6e` in which `gadfly-review-local` escalated to a team of 3 to 5 reviewer agents. The cases were `grafana-79265-pad`, `sentry-77754-pad`, `cal-com-10600-pad`, `keycloak-33832-pad`, and `sentry-greptile-5`, with three runs each. The runs used the bench's default prompt on the Claude Code subscription, with an Opus 5.5 orchestrator. Every run also used Fable 5.2, which gadfly's routing assigns to second-opinion lenses. Their API-equivalent cost was a median $20.20 per run ($329 for all 15). Weekly quota for these runs was not recorded.
- No new review ran in this phase. The stored runs cover team reviews of the local skill. The bench fixture cannot run a PR review or a PR follow-up round, so the verification panel and between-round reuse were not observed. The two allowed executions would have repeated a cold local review, which the stored runs already cover three times per case.
- Weights: shares are of an input-token-equivalent total, with input at 1, cache read at 0.1, cache write at 1.25, and output at 5. The orchestrator writes its cache at 2, so its share is understated. A dollar figure is that share times the run's `total_cost_usd`, so it is an estimate.

### Telemetry gaps

- Streamed assistant events carry only a placeholder output count. In one team run the threads sum to 1.5k output tokens, while `modelUsage` reports 239k. So output is known per run and per model, but not per agent. `bench/usage.py` now reports a thread's output as null.
- Input-side counts per agent cover 95–98% of `modelUsage`. Tool results were complete in all 15 runs.
- Token counts for tool results are characters divided by 4.

### The three opportunities

| Opportunity | What was measured | Median share of run cost | Range |
|---|---|---|---|
| Provider prompt-cache reuse | Cache reads are 96.7% of input tokens. About 1 of 4 reviewers per run starts before a sibling has written the shared 14k-token prefix, so it writes the prefix again. | 0.3% (about $0.06) | 0–0.7% |
| Shared repository facts in one review | Identical reads and commands that a second agent repeated: a median of 29k tokens written per run, plus their carry on later calls. 13 of a median 92 files were read by two or more agents. | 3.1% (about $0.62) | 0.5–5.0% |
| Reused evidence between rounds | Between two runs on identical code, 76% of read tokens were for files that both runs read, and 13% of command-output tokens were repeated. All reads are 9.3% of run cost. | at most about 7% | not measured in a real follow-up round |

- Within a review, nobody rereads the same file in one agent (0 copies). The duplication is across agents only.
- The 3.1% is gross. Sharing those facts means putting them into every brief, so each agent that did not need one would then pay for it. The net saving is smaller.
- The between-round bound assumes that a reviewer could skip reading code it already read. A reviewer still needs the code in context to judge a change, so the real saving would be well below the bound.

### Where a team review's cost goes

- Each reviewer agent is a median 24% of the run's input side. The orchestrator is 5%.
- Cache reads are 70% of the weighted input side. That is the per-call carry of each agent's growing context. Output is 27% of the weighted total.
- Command output is 19% of the weighted cost, and file reads are 9%. `git diff` is 48% of the command-output tokens, `git show` 17%, and `git grep` 15%.
- Each added reviewer brings its own growing context, so the team size and the per-agent context drive the cost, not repeated fetching. No stored case has both a solo and a team run, so the cost ratio between the two was not measured.

### Recommendation

Do not build a caching layer. The provider cache is near saturation, and cross-agent sharing is capped near 5%. The larger levers are the number of reviewer agents a large diff gets and how much context each agent carries. Each of those trades against coverage, so it needs a bench run with the judge, and that needs your approval for the metered judge.

### Reproduce

The scripts, inputs and outputs are in `~/.local/state/gadfly-bench/experiments/context-cost-20261112/phase2/`. Run `python3 aggregate.py` in that folder to print every number above. `overlap.py` analyzes one launcher event file per argument.

## Next week (November 16–20, 2026): deferred plans

Nothing below is scheduled or automated. Each track starts only on Erik's go, and nothing runs before then. The saved plan `sure-let-s-make-a-happy-popcorn.md` is background only. Its judge step uses the Anthropic API with a per-token key, which the project rules forbid for Claude. That step MUST be revised before any gate or judged run.

### Track 1: finish bench hardening, then rerun the release gate

1. Confirm what remains. On 2026-11-13 the repository showed four of the plan's tasks as done in code. The harness is versioned in its own git repository at `~/.local/share/gadfly-bench`. type40 is gone except for the deny pattern and its tests. `run.sh` has `BENCH_QUOTA_STOP` and `BENCH_CASES`. The false-fail rate is measured at about 18%, with the one-rerun rule in place. A live quota stop has not been verified.
2. Choose a judge route that does not bill Claude per token, and update `run.sh` and `bench/README.md` to match. This is Erik's decision.
3. Rerun the gate after the weekly reset. The last stored reading put the reset at 2026-11-17 18:00 EST. Run the 10 small cases first (about 4% of weekly quota per arm), then the 6 large ones (about 2% per arm each), with `BENCH_QUOTA_STOP` set.

The last recorded pass is `d53295e` (2026-11-06). The gate on `9df3b6e` failed the lost-findings check.

### Track 2: area ownership against overlapping lenses on large team reviews

- **Question:** does giving each reviewer a disjoint area of the diff cost less than giving every lens the whole diff, without missing more defects or reporting more false ones?
- **Arms:** the current overlapping lenses, and area ownership in which each reviewer applies every lens to its own area. Both arms keep the merge and an integration pass that looks across areas. Model choice stays as gadfly's routing sets it today. `parallel-review.md` already splits by area for very large diffs, so area ownership as the only mode is a method change. If it turns out to be a substantial feature, Erik picks Spec Kit or EGM first.
- **Cases:** the five stored team cases (`grafana-79265-pad`, `sentry-77754-pad`, `cal-com-10600-pad`, `keycloak-33832-pad`, `sentry-greptile-5`). Before any run, label which golden comments cross areas, so that cross-area misses are scored on their own.
- **Measures:** `modelUsage` totals per run, kept separate from the weekly-quota delta. Golden issues missed, unmatched findings, and cross-area misses. Scoring uses the Track 1 judge route, or the bounded blind match from phase 1 if that route is not ready.
- **Budget:** one run per arm per case is 10 team reviews. Stored team runs took 14–28 minutes and $16–33 API-equivalent each, so 10 runs are about 2.3–4.7 hours in sequence. Quota per run is not measured. Anything beyond that pilot needs Erik's approval.
- **Order:** Track 2 waits for Track 1's judge decision, because a scored comparison needs it.

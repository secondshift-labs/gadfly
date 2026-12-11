# gadfly-mini: a cheap PR bot that posts only what a maintainer would

Status: rough draft for review. Date: 2026-11-06.

## Why

gadfly is built for recall. It finds as many real bugs as any tool on the Martian Code Review Bench (recall 0.67 on the 11 cases we share with its stored results), but it posts about 11 comments per review. The benchmark's answer key lists only the 3 to 5 issues human reviewers flagged, so gadfly scores F1 0.43 and ranks 19th of 22.

A code check of a blind sample showed that most of gadfly's unmatched comments are real bugs: estimated real precision 0.86, close to Qodo (0.91) and Augment (0.89). gadfly is not noisy. It is thorough, and a PR bot that posts 11 comments is too much for most PRs.

gadfly-mini is a second, smaller product for one job: a PR bot that leaves the few comments a maintainer would leave, at about a third of the cost.

## Evidence so far

All numbers come from the bench runs of 2026-11-06. `TODAY.md` in the import worktree has the run labels.

| Measurement | Result |
|---|---|
| gadfly 3.1.0, all findings, 11 shared cases (pooled) | F1 0.413, precision 0.31, recall 0.63 |
| Same reviews, top 4 by severity label | F1 about 0.33 (16-case mean) |
| Same reviews, top 4 re-ranked by "would a maintainer comment" (Codex, text only) | **F1 0.449, precision 0.53, recall 0.39** |
| Leaderboard reference, same cases | Qodo 0.63, Augment 0.61, Claude Code 0.51, CodeRabbit 0.50, Gemini 0.44 |
| Cost per small review, list price | Opus orchestrator and Opus reviewer $2.91. Sonnet for both $0.94. |
| Sonnet reviewer quality on diffs under 700 lines | within noise of Opus (+0.012 against +0.017 F1 over the baseline) |

Two conclusions follow. Ranking by maintainer salience beats ranking by severity for a short list. And re-ranking alone stops near 0.45, because the top 4 of a recall-first review cover only 39% of the known bugs, against the leaders' 55%. To go further, the reviewer has to look for maintainer-salient bugs from the start. On this bench, a constraint stated in the reviewer prompt has beaten a filter applied afterwards before: the no-nitpick rule raised precision 22% at no recall cost.

## Goals

- Post at most 5 inline comments per PR, each one a bug or problem a maintainer of the repository would flag.
- Cost about a third of `gadfly-review-pr` per review.
- Reach pooled F1 of at least 0.50 on the 11 shared bench cases (Claude Code's level), with estimated real precision of at least 0.85.

## Non-goals

- Replacing `gadfly-review-pr` or `gadfly-review-local`. A full review stays one command away.
- Lenses, teams, the verification panel, recon axes, the second look, or overlays in the first version.
- Local review. Bench runs need a local mode (see open questions), but the product is a PR bot.

## Anti-goals

- Tuning to the benchmark's answer key. Changes MUST be justified by what a maintainer would want on a real PR, and the real-precision check runs alongside every bench score.
- Hiding a blocking defect to keep the count low. A finding the reviewer rates blocking is always posted, even past the cap.
- Silent truncation. Findings past the cap are listed in the review summary, one line each.

## Design

A new skill, working name `gadfly-review-mini`, beside the existing ones.

1. **Context, kept small.** Read the PR title, body, and diff, the repository's `CLAUDE.md` or `AGENTS.md`, and the files the diff touches. Run routing for the line count only. No recon slot, no checklists beyond the stack's core checklist.
2. **One reviewer, on Sonnet.** Spawn `@agent-gadfly:reviewer` with `model: sonnet` and a mini brief. The brief asks for the 3 to 5 comments a maintainer of this repository would leave. It names what a maintainer comments on: a bug visible from the diff and nearby code, a wrong condition or key, a missing null or error check, a race on shared state, an interface change that an implementation misses, a misleading name or message, a clear performance problem. It names what a maintainer rarely comments on: multi-hop consequences, speculative breakage, missing tests, defensive hardening. It keeps the reviewer contract's rules on evidence, confidence, and `Breaks when:`.
3. **Rank and cap.** The orchestrator ranks the findings by how likely a maintainer would comment, keeps the top 5 as inline comments, and moves the rest to the summary. Blocking findings are never moved.
4. **Publish through loupe**, as `gadfly-review-pr` does: a draft review the user publishes.
5. **Summary.** One short paragraph: what was reviewed, the posted findings by count, the moved findings one line each, and the command for a full gadfly review.

## Measurement plan

1. Add a way for the bench to drive the mini skill on the bench's local cases (open question 1).
2. One Sonnet arm on the 16 cases. Score it with `pass_rule.py` against the original baseline, and with pooled F1 on the 11 shared cases against the leaderboard.
3. Run the blind real-precision check on 30 unmatched mini findings, with controls.
4. Record list cost per review from the runs' `modelUsage`.

Ship when pooled F1 is at least 0.50, real precision is at least 0.85, and cost is at most a third of `gadfly-review-pr`.

## Open questions

1. **Bench path.** The bench drives only `gadfly-review-local` on local branches. Should the mini skill accept a local branch for testing, or should the bench gain a `BENCH_SKILL` variable and a PR-shaped sandbox?
2. **Orchestrator model.** The orchestrator runs on whatever model the user's session uses. Can a skill pin its own model, or does mini depend on a Sonnet session for the full saving?
3. **Name.** `gadfly-review-mini`, `gadfly-pr-bot`, or a mode of `gadfly-review-pr` (`--mini`)? A mode shares more code. A separate skill keeps each skill's cap small.
4. **Cap size.** 5 is a guess from the top-4 and top-5 results. The bench arm can compare 3, 4, and 5 by re-ranking one set of runs offline.
5. **Ranking step.** Should the orchestrator re-rank, or does the mini brief make the reviewer's own order good enough? Measure both from the same arm.

## Risks

- **The bench is small.** 11 shared cases, 3 runs each. A gap under about 0.03 F1 is not readable.
- **The salience rank came from text alone, by a non-Claude model.** A Sonnet orchestrator may rank differently.
- **Missed deep bugs.** Mini will miss bugs that need tracing across files. The summary's pointer to a full review is the mitigation.

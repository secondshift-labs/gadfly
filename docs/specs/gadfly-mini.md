# gadfly-mini: a cheap PR bot that posts only what a maintainer would

Status: rough draft for discussion. Nothing here is built.

## Why

gadfly finds as many known bugs as any tool on the Martian Code Review Bench, but it ranks 19th of 22 on F1, because it posts about 11 comments per review against an answer key of 3 to 5. Its precision on that key is 0.31. A blind code check by a second model found that about 80% of the unmatched comments are real bugs, so gadfly is accurate but loud. A PR bot has a different job from a full review: it posts a few comments that a maintainer would also leave, and it costs little per run.

Measured so far (2026-11-06, `TODAY.md` in the import worktree has the runs):

| Variant | F1, 11 shared cases | Precision | Recall | List $ per small review |
|---|---|---|---|---|
| gadfly 3.1.0, all comments | 0.41 | 0.31 | 0.63 | $1.76 |
| 3.1.0, top 4 by maintainer salience (Codex re-rank, offline) | 0.45 | 0.53 | 0.39 | n/a |
| Sonnet orchestrator and Sonnet reviewer, approval-free | n/a | n/a | n/a | $1.07 |
| Leaders: Qodo, Augment | 0.63, 0.61 | 0.73, 0.64 | 0.55, 0.59 | n/a |
| Mid-pack: Claude Code, CodeRabbit | 0.51, 0.50 | 0.58, 0.40 | 0.45, 0.66 | n/a |

Re-ranking existing output reaches about 0.45. The rest of the gap is recall of the bugs maintainers flag (0.39 against 0.55), which a re-rank cannot add. So gadfly-mini MUST look for those bugs from the start, not trim a full review.

## Goals

- Post at most 5 comments per PR, each one a comment a maintainer of that repository would leave.
- Reach F1 of 0.50 or more on the 11 shared bench cases, with real precision (by the blind code check) of 0.85 or more.
- Cost at most a third of a gadfly 3.1.0 review of the same PR.

## Non-goals

- Replacing `gadfly-review-pr` or `gadfly-review-local`. Those keep full coverage for a person who wants everything.
- Lenses, team reviews, recon axes beyond a short fixed set, the verification panel, or the second look.

## Anti-goals

- A bot that posts a comment a maintainer would dismiss. One wrong or pedantic comment costs more trust than a missed nit.
- Winning the benchmark by fitting its answer key rather than by posting what maintainers want. The real-precision check guards this.

## Shape

1. **Context.** The diff, the PR title and body, and the repo's `CLAUDE.md`. Routing runs for its line count and risk signals only.
2. **Reviewer.** One `@agent-gadfly:reviewer` on Sonnet, with a mini brief: find the 3 to 5 problems a maintainer of this repository would comment on in a normal review. The brief names the shapes that maintainers flag (a bug visible from the diff and nearby code, a wrong condition or key, a missing null or error check, a race on shared state, an interface change that an implementation misses, a misleading name or message, a clear performance problem). It also names what they rarely flag (multi-hop consequences, speculative future breakage, missing tests, defensive hardening). It states the existing reportable rules up front: no notes or nitpicks, test gaps in Coverage, and a path or an arming change for every finding.
3. **Rank.** The orchestrator ranks the reviewer's findings by maintainer salience and keeps the top 5. The offline test showed salience beats severity labels for a short list (precision 0.53 against 0.39 at 4 comments).
4. **Post.** Each kept finding becomes one inline comment. Everything else goes in one collapsed summary comment, so nothing found is lost.

## Measurement

- A bench arm for the mini skill. The bench drives `gadfly-review-local` today, so it needs a way to name the skill in the candidate prompt (a `BENCH_SKILL` variable, next to `BENCH_PROMPT`).
- Score the posted comments only, not the collapsed summary.
- Run the blind real-precision check on the unmatched posted comments, with matched controls, as in `TODAY.md`.
- Compare with 3.1.0 on the same 11 shared cases, pooled the leaderboard's way.

## Open questions

1. A new skill (`gadfly-review-mini`) or a mode of `gadfly-review-pr`? A mode reuses the PR fetch, head reconcile, and loupe publishing. A skill keeps the full PR skill's cap and steps untouched.
2. Does the bot post directly, or does a person publish a loupe draft? Direct posting is what "bot" implies. The PR skill today never posts without a person.
3. Does a single Sonnet verifier pass on the 5 kept findings pay for itself? It would cut wrong comments, but it adds a model call per finding.
4. Which recon, if any, earns its cost at this size? Approval-free git commands are a given.
5. Is 5 the right cap? The offline curve peaked at 4 (0.449), with 3 and 5 at 0.435.

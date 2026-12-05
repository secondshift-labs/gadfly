# Routed lens dispatch, 2026-12-03

Question: when routing selects a lens beyond Correctness, does running that lens as its own reviewer make a review better?

**Result: no, not as built. The gate failed on F1, and no case lost a finding.** The candidate raised recall from 0.572 to 0.630, but it added 107 false positives, so mean F1 fell from 0.3406 to 0.3129. That drop of 0.0277 is past the one-SD threshold of 0.0176.

**The gate does not isolate dispatch.** The candidate is 186 commits past the baseline, and 64 method files changed between them. The extra false positives concentrate in runs where a team formed, and the lens breakdown below ties most of them to lens reviewers. That points at dispatch, but the other changes are not ruled out. A clean test runs one commit twice, once with dispatch on and once with it off.

**The false positives are mostly true, low-value findings, not wrong ones.** In a hand-read sample, 17 of 20 judged false positives were real code facts that the golden set lacks. In the Tests and Accessibility lens samples, about one false positive in three was worth raising, and about two in three were valid but not worth a comment. What separated the two was relevance to the change's main purpose. Neither the lens triggers nor an output cap captured that.

**The candidate stays unmerged.** On its branch (PR #39), the only place the `routing.dispatchOn` setting exists, the default became `[pr]`, so local reviews behave as in the baseline: one reviewer, unless the user asks for a team or the huge-diff threshold starts one. The PR path, where the blind panel filters findings, is not measured.

## Setup

- Gate label `gadfly-bench-20261203-092616`. It is not recorded in `bench/results.jsonl`.
- Baseline `gadfly-baseline-88bcb7762b23`, the v3.4.0 pass commit. Routing only reported, so a review ran one reviewer unless the huge-diff threshold started a team. Candidate `gadfly-candidate-a9154badada7`, the head of the routed-dispatch branch (PR #39) at the time, unmerged, with dispatch on for local reviews. When routing selected a non-required lens, a team of lens reviewers ran.
- All 16 cases, 3 runs per case per arm, `gadfly-review-local`, an Opus 5.5 orchestrator, and the Opus 4.5 judge. Reviewer models follow each commit's `harnesses/claude/runtime.md`: Sonnet for a single reviewer under 700 meaningful lines, and in the candidate also for each routed lens under 700 lines. Larger changes keep the frontmatter and tier models. The candidate's build set `GOFLAGS=-buildvcs=false`, because a `.git` folder above the bench state folder broke Go's VCS stamping in the rev export.
- Quota: the baseline build took weekly use to 0.47. The candidate pilot used about 0.09 and the full gate about 0.33 more, ending at 0.89.

## Gate result

| | Baseline | Candidate |
|---|---|---|
| Mean F1 | 0.3406 | 0.3129 |
| Recall | 0.572 | 0.630 |
| Precision | 0.209 | 0.194 |
| TP / FP / FN, 48 runs | 139 / 527 / 104 | 153 / 634 / 90 |
| Cases with a lost finding | n/a | 0 |

82 of the 107 extra false positives sit in four cases: `sentry-93824-pad` (+34), `cal-com-10600` (+18), `cal-com-14740` (+16) and `keycloak-36880` (+14).

## Why F1 fell

All counts in this section come from the stored runs and the judge's per-finding verdicts. No model was called.

- **Dispatch almost always fired.** Routing formed a team in 15 of 16 cases (45 of 48 candidate runs). Path patterns did most of it: the Tests lens on any test file, and the Accessibility lens on any UI file extension.
- **Lens attribution.** Findings carry no lens tag, so attribution came from the lens sub-agents' transcripts, matched by title text. It is a heuristic, and 31 of 618 team false positives stayed unknown.

| Raised only by | TP | FP | Precision |
|---|---|---|---|
| Correctness | 56 | 212 | 21% |
| Tests | 9 | 143 | 6% |
| Security | 6 | 45 | 12% |
| Accessibility | 5 | 100 | 5% |

The table shows findings that one lens raised alone: 76 of the candidate's 153 TPs and 500 of its 618 team FPs. Findings that two or more lenses raised were more precise, for example Correctness with Security at 34 TP / 24 FP and Correctness with Tests at 19 / 27. 87 FPs had two or more lenses, and 31 had none that could be matched.

- **The recall gain is small.** The candidate hit 13 goldens more often (+18 hits) and 4 less often (-4 hits). None of the 4 is a lost finding by the pass rule, which counts a golden that all three baseline runs found and no candidate run found. Most gained hits carry a Correctness credit. Security alone found 4 hits, all in the keycloak crypto cases. A net of +14 over 3 runs per case is within run-to-run noise.
- **The label mix did not change.** Labels are `issue` and `suggestion` only. Suggestions are 29% of the candidate's team false positives and 28% of the baseline's.

## Is the judge too strict?

A seeded sample of 20 false positives, 10 per arm, was read next to the diff and the golden comments: 17 were valid code facts outside the golden set, 2 were wrong, and 1 was unclear. Golden sets hold 3 to 9 comments per case, so low absolute precision is expected for both arms. That does not explain the gap between them. "Valid" means only that the code fact holds. Several of the 17 are not worth a reviewer's time.

## Do the Tests and Accessibility lenses find anything?

20 false positives from each lens were classed by hand: (I) important, with a named harm to a user or maintainer; (V) valid but low value; (W) wrong; (D) duplicate.

| Lens | I | V | W | D | TP findings it raised alone |
|---|---|---|---|---|---|
| Tests | 7 | 13 | 0 | 0 | 5 findings (9 golden hits over 3 runs), all important |
| Accessibility | 5 | 13 | 2 | 0 | 4 findings (5 golden hits), all correctness points rather than accessibility |

The TP column of the precision table above counts judged golden hits, so its 9 and 5 are the same findings counted per hit.

- Examples of (I): new authorization code with no tests where the PR's bugs sit, and an added `tabIndex={-1}` that stops keyboard users from revealing a password.
- Narrower path triggers would probably not help. By one reader's judgment of each diff, the change gave the lens something to review in 36 of 36 Tests runs (behavior that tests cover changed) and 24 of 27 Accessibility runs (interactive UI changed). A trigger tied to the change's purpose is a different matter (see below).
- A per-lens cap would not help either. The (I) findings sit at ranks 1 to 5, so a cap of 2 loses some of them.
- What separated (I) from (V) was relevance to the PR's own change. In padded cases, most (V) findings were about unrelated files.
- n = 20 per lens gives wide intervals: about 15–59% important for Tests and 9–49% for Accessibility.

## Output limits, simulated

Each policy was applied to the stored findings after the fact, and both arms were re-scored with the judge's existing verdicts. The judge pairs each golden with one finding, so a kept finding keeps its verdict. Every policy that drops findings gives a floor on recall and F1, because a real re-judge could let a dropped TP's lookalike take the match.

Recall lost is relative to the same arm as reported. Top-N ranks `issue (blocking)` first, then other `issue`, then `suggestion`, then the review's own order.

| Policy | Baseline F1 | Candidate F1 | Recall lost, baseline / candidate |
|---|---|---|---|
| As reported | 0.3406 | 0.3129 | 0 / 0 |
| `issue` only | 0.3614 | 0.3145 | 12% / 18% |
| Top 8 per review | 0.3688 | 0.3447 | 15% / 27% |
| Top 5 per review | 0.3621 | 0.3177 | 34% / 48% |
| Blocking only | 0.1728 | 0.1551 | 73% / 78% |
| Candidate without Tests-only and Accessibility-only findings | n/a | 0.3674 | n/a / 9% |

Caps raise F1 only by trading away recall. Dropping the two lenses restores precision, but it also drops their important findings, which the golden set cannot credit. So neither is a fix. Gaps such as 0.3688 against 0.3674 are inside run-to-run noise.

## Limits

- The candidate bundles dispatch with 186 other commits since the baseline, so the gate measures the whole bundle (see Result).
- Lens attribution is a heuristic over sub-agent transcripts.
- Hand classifications were made by one reader, from the diff, with nothing run.
- Samples are small, and the intervals above are wide.
- The bench measures local reviews only, so the PR path, with its verification panel, is untested.
- A cap given to a reviewer would change what it reports, which a post-hoc cut cannot model.
- The analysis scripts were throwaway and are not kept. The stored runs and judge output under the gate label are the source of record.

## What this points to

- **Prioritization.** The method reports nearly every true thing it sees. A step that judges each finding against the change's purpose, and separates "raise this" from "also noticed", targets the observed noise without dropping lenses.
- **Lens value.** The Tests and Accessibility lenses need an evaluation that can credit their findings, such as a labelled set of PRs with known test and accessibility gaps. CRB golden sets come from human reviews and rarely hold such comments.
- **The PR path.** Whether dispatch helps once the panel filters findings needs a bench mode that runs `gadfly-review-pr`. The panel tests whether a claim is true, not whether it is worth raising, so it is not expected to remove the valid low-value findings that make up most of the noise here.
- **A plain-review arm.** The same 16 cases reviewed by the model with a minimal prompt and no gadfly would show how much the method adds at all. No such arm is on record.

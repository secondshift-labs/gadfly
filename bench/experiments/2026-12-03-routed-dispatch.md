# Routed lens dispatch, 2026-12-03

Question: when routing selects a lens beyond Correctness, does running that lens as its own reviewer make a review better?

**Result: no, not as built. The gate failed on F1, and no case lost a finding under the gate's rule.** The candidate raised recall from 0.572 to 0.630, but it added 107 false positives, so mean F1 fell from 0.3406 to 0.3129. That drop of 0.0277 is past the one-SD threshold of 0.0176.

**One case decides the failure, and in it the candidate broke its own model rule.** In `sentry-93824-pad` (1,553 meaningful lines), all nine lens reviewers ran on Sonnet, though the candidate's runtime rule keeps tier models at 700 lines or more. The baseline's three reviewers ran Opus. That case added 34 of the 107 false positives. Without it, mean F1 is 0.3142 against 0.3275 over 45 runs per arm, a drop of 0.0134 inside that subset's one-SD threshold of 0.0151, so the gate would pass on F1. The other 15 cases still add 73 false positives.

**The gate does not isolate dispatch.** The candidate is 186 commits past the baseline, and 36 method files changed between them. The extra false positives concentrate in runs where a team formed, and the lens breakdown below ties most of them to lens reviewers. That points at dispatch. A later gate, `gadfly-bench-20261205-154327`, ran `50bae9e`: those changes as they landed on `main` in v4.0.3, without the risk verdict or dispatch. Against the same baseline it passed, with mean F1 0.3448 against 0.3460 (ΔF1 -0.0012). That suggests the bundle is neutral and points the drop at the risk-verdict and dispatch commits, of which the risk verdict is report-only. It does not prove it: `50bae9e` and the candidate also differ in other CLI and harness commits. Only a same-commit test, with dispatch on and off, isolates dispatch.

**The false positives are mostly true findings, not wrong ones.** In a hand-read sample, 17 of 20 judged false positives were real code facts that the golden set lacks. Only the Tests and Accessibility samples were also judged for value. In those, about one false positive in three was worth raising, and about two in three were valid but not worth a comment. What separated the two was relevance to the change's main purpose. Neither the lens triggers nor an output cap captured that.

**The candidate stays unmerged.** On its branch (PR #39), the only place the `routing.dispatchOn` setting exists, the default became `[pr]`, so local reviews behave as in the baseline: one reviewer, unless the user asks for a team, or the huge-diff threshold or a change across unrelated areas starts one. The PR path, where the blind panel filters findings, is not measured.

## Setup

- Gate label `gadfly-bench-20261203-092616`. It is not recorded in `bench/results.jsonl`.
- Baseline `gadfly-baseline-88bcb7762b23`, the v3.4.0 pass commit. Routing only reported, so a review ran one reviewer unless the huge-diff threshold or a change across unrelated areas started a team. The candidate kept both triggers. Candidate `gadfly-candidate-a9154badada7`, the head of the routed-dispatch branch (PR #39) at the time, unmerged, with dispatch on for local reviews. When routing selected a non-required lens, a team of lens reviewers ran.
- All 16 cases, 3 runs per case per arm, `gadfly-review-local`, an Opus 5.5 orchestrator, and the Opus 4.5 judge. Reviewer models follow each commit's `harnesses/claude/runtime.md`: Sonnet for a single reviewer under 700 meaningful lines, and in the candidate also for each routed lens under 700 lines. Larger changes keep the frontmatter and tier models, except that the candidate's lens calls in `sentry-93824-pad` requested Sonnet against that rule. No other case had a model mismatch between the arms. The candidate's build set `GOFLAGS=-buildvcs=false`, because a `.git` folder above the bench state folder broke Go's VCS stamping in the rev export.
- Quota: the baseline build took weekly use to 0.47. The candidate pilot used about 0.09 and the full gate about 0.33 more, ending at 0.89.

## Gate result

| | Baseline | Candidate |
|---|---|---|
| Mean F1 | 0.3406 | 0.3129 |
| Recall | 0.572 | 0.630 |
| Precision | 0.209 | 0.194 |
| TP / FP / FN, 48 runs | 139 / 527 / 104 | 153 / 634 / 90 |
| Cases with a lost finding | n/a | 0 |

82 of the 107 extra false positives sit in four cases: `sentry-93824-pad` (+34, the model-mismatch case), `cal-com-10600` (+18), `cal-com-14740` (+16) and `keycloak-36880` (+14).

## Why F1 fell

All counts in this section come from the stored runs and the judge's per-finding verdicts. No model was called.

- **Dispatch almost always fired.** Routing formed a team in 15 of 16 cases (45 of 48 candidate runs). Path patterns did most of it: the Tests lens on any test file, and the Accessibility lens on any UI file extension. 15 of those 45 runs had a team in the baseline too, through the huge-diff threshold. The 30 runs that changed from one reviewer to a team added 112 false positives. The runs with a team in both arms had 4 fewer, and the 3 runs with one reviewer in both had 1 fewer.
- **Lens attribution.** Findings carry no lens tag, so attribution came from the lens sub-agents' transcripts, matched by title text. It is a heuristic, and 31 of 618 team false positives stayed unknown.

| Raised only by | TP | FP | Precision |
|---|---|---|---|
| Correctness | 56 | 212 | 21% |
| Tests | 9 | 143 | 6% |
| Security | 6 | 45 | 12% |
| Accessibility | 5 | 100 | 5% |

The table shows findings that one lens raised alone: 76 of the candidate's 153 TPs and 500 of its 618 team FPs. Findings that two or more lenses raised were more precise, for example Correctness with Security at 34 TP / 24 FP and Correctness with Tests at 19 / 27. 87 FPs had two or more lenses, and 31 had none that could be matched.

- **The recall gain is small.** The candidate hit 13 goldens more often (+18 hits) and 4 less often (-4 hits). None of the 4 is a lost finding by the pass rule, which counts a golden that all three baseline runs found and no candidate run found. Most gained hits carry a Correctness credit. Security alone found 4 hits, all in the keycloak crypto cases. Per run, the candidate found 50, 51 and 52 of the 81 goldens, against the baseline's 48, 47 and 44. The gain is consistent but small, and three runs per arm are too few to call it settled.
- **The label mix did not change.** Labels are `issue` and `suggestion` only. Suggestions are 29% of the candidate's team false positives and 28% of the baseline's.

## Is the judge too strict?

A seeded sample of 20 false positives, 10 per arm, was read next to the diff and the golden comments: 17 were valid code facts outside the golden set, 2 were wrong, and 1 was unclear. Golden sets hold 3 to 9 comments per case, so low absolute precision is expected for both arms. Whether missing goldens explain the gap between them is open: with the baseline's credit fixed, 12 more candidate matches would reverse it. "Valid" means only that the code fact holds. Several of the 17 are not worth a reviewer's time.

## Do the Tests and Accessibility lenses find anything?

20 false positives from each lens were classed by hand: (I) important, with a named harm to a user or maintainer; (V) valid but low value; (W) wrong; (D) duplicate.

| Lens | I | V | W | D | TP findings it raised alone |
|---|---|---|---|---|---|
| Tests | 7 | 13 | 0 | 0 | 5 findings (9 golden hits over 3 runs), all important |
| Accessibility | 5 | 13 | 2 | 0 | 4 findings (5 golden hits), all correctness points rather than accessibility |

The TP column of the precision table above counts judged golden hits, so its 9 and 5 are the same findings counted per hit.

- Examples of (I): new authorization code with no tests where the PR's bugs sit, and an added `tabIndex={-1}` that stops keyboard users from revealing a password.
- Narrower path triggers would probably not help. By one reader's judgment of each diff, the change gave the lens something to review in 36 of 36 Tests runs (behavior that tests cover changed) and 24 of 27 Accessibility runs (interactive UI changed). A trigger tied to the change's purpose is a different matter (see below).
- A per-lens cap of 2 would lose some (I) findings, which sit at ranks 1 to 5. A cap of 5 keeps every sampled one. The simulation below tested per-review caps only, so a per-lens cap stays open.
- What separated (I) from (V) was relevance to the PR's own change. In padded cases, most (V) findings were about unrelated files.
- n = 20 per lens gives wide intervals: about 15–59% important for Tests and 9–49% for Accessibility.

## Output limits, simulated

Each policy was applied to the stored findings after the fact, and both arms were re-scored with the judge's existing verdicts. A kept finding keeps all its verdicts, including those of a finding the judge split into several. Each figure is a fixed-verdict estimate. A fresh judge run could score higher, when a dropped TP's lookalike takes the match, or lower, because the judge does not always score identical findings the same way.

Recall lost is relative to the same arm as reported. Top-N ranks `issue (blocking)` first, then other `issue`, then `suggestion`, then the review's own order.

| Policy | Baseline F1 | Candidate F1 | Recall lost, baseline / candidate |
|---|---|---|---|
| As reported | 0.3406 | 0.3129 | 0 / 0 |
| `issue` only | 0.3614 | 0.3097 | 12% / 18% |
| Top 8 per review | 0.3688 | 0.3429 | 15% / 26% |
| Top 5 per review | 0.3621 | 0.3160 | 34% / 47% |
| Blocking only | 0.1728 | 0.1471 | 73% / 79% |
| Candidate without Tests-only and Accessibility-only findings | n/a | 0.338–0.357 | n/a / 5–9% |

Caps raise F1 only by trading away recall. Dropping the two lenses restores precision, but it also drops their important findings, which the golden set cannot credit. So neither is a fix. The lens row depends on how findings are tied to lenses. Title-match thresholds from 50% to 70% give the F1 range, and the precision table's attribution, with 14 golden hits from the two lenses alone, gives the 9% end of the recall range.

## Limits

- The candidate bundles dispatch with 186 other commits since the baseline. The 50bae9e gate suggests that bundle is neutral on its own, but the two runs are separate gates on different commits, not one controlled comparison (see Result).
- The F1 failure depends on `sentry-93824-pad`, where the arms also differed in reviewer model. The pass-without-it figure drops a case after the fact, so it is a sensitivity check, not a gate result.
- Lens attribution is a heuristic over sub-agent transcripts.
- The simulation's figures can move by about 0.001 F1 with how a split finding, or a claim the judge took from a review's coverage text, is counted.
- Padded cases reuse their source case's golden comments, so the 81 goldens are 58 distinct comments. Counted by source comment, the recall change is 11 gains and 2 losses rather than 13 and 4.
- Hand classifications were made by one reader, from the diff, with nothing run.
- Samples are small, and the intervals above are wide.
- The bench measures local reviews only, so the PR path, with its verification panel, is untested.
- A cap given to a reviewer would change what it reports, which a post-hoc cut cannot model.
- The analysis scripts were throwaway and are not kept. The stored runs and judge output under the gate label are the source of record.

## What this points to

- **Prioritization.** The method reports nearly every true thing it sees. A step that judges each finding against the change's purpose, and separates "raise this" from "also noticed", targets the observed noise without dropping lenses.
- **Lens value.** The Tests and Accessibility lenses need an evaluation that can credit their findings, such as a labelled set of PRs with known test and accessibility gaps. CRB golden sets come from human reviews and rarely hold such comments.
- **The PR path.** Whether dispatch helps once the panel filters findings needs a bench mode that runs `gadfly-review-pr`. The panel tests whether a claim is true, not whether it is worth raising, so it is not expected to remove the valid low-value findings that make up most of the noise here.
- **The lens model rule.** Dispatch ran lens reviewers on Sonnet for a change over 700 lines. Fixing that, and rerunning the gate, would show whether dispatch fails without it.
- **A plain-review arm.** The same 16 cases reviewed by the model with a minimal prompt and no gadfly would show how much the method adds at all. No such arm is on record.

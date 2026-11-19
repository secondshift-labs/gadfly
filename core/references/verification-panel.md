# Blind verification panel

<!-- cap: 1000 -->

Shared by `gadfly-review-pr` and `gadfly-review-repo` — not `gadfly-review-local`, whose output a human reads directly and where the panel bought nothing measurable. An independent, adversarial, cross-model panel vetting `issue`-class findings before they are reported. It **replaces orchestrator self-verify**: the agent that produced and merged the findings MUST NOT be the one that clears them. Its job is to **cut false positives**, not to find new issues.

## When it runs

Run the panel on any review that produced **`issue`-class findings** — those asserting a real, concrete problem. In `gadfly-review-pr` these carry `issue (blocking)` and `issue (non-blocking)`; in `gadfly-review-repo`, the flat `**issue**` label plus the Critical/Security/bug-style findings. Non-assertions — `suggestion`, `nitpick`, `thought`, `note`, `question`, Architecture/Consistency observations — are not truth-claims and MUST NOT be voted; pass them through untouched (judgment ones route per Step 1).

It applies on every **outward** path, single-reviewer and parallel.

**It MUST NOT run under `loop` stance** — a fix-loop over your own branch. In a loop there is no reader: findings go to an automated fixer, and a decline by the agent holding the most context beats three verifiers voting from less. Record declines instead — they are the loop's refute-vote, and free.

## Step 1 — Classify each issue

Sort every `issue`-class finding into one of two buckets:

- **Checkable** — the claim is concrete and verifiable against the code: a logic/null/await/race bug, an injection, an N+1, a missing-update ripple, a referenced API/symbol/line, a failing-test claim.
- **Judgment** — the claim turns on architecture, design taste, intent, or business rules: coupling, layering, naming, "this should be idempotent", contract design.

**Judgment issues MUST bypass the panel** and route to **Needs human judgment** as the reviewer's opinion. They MUST NOT be dropped by a vote — opinion-vs-opinion kills subtle-but-real findings.

If a review produced no checkable issues, skip the panel.

**A finding this run already proved by execution skips it too.** Where it IS a red CI job, a reproduced command or a failing test the run observed, record that evidence and admit the finding. Voting it spends three agents re-deriving a fact in hand.

## Step 2 — Run the panel on the checkable issues

Spawn **exactly 3 `@agent-gadfly:verifier`**, batched over every checkable finding — 3 flat, whatever the count. They **SHOULD** go out in one assistant message — three `Agent` calls, no text between — as the cheapest way to get the property below. Prose has not held that shape: measured six times.

**The MUST is the property that shape protects, and unlike the shape it is checkable: no verifier's prompt carried another's verdict.** Blindness is the mechanism, and a serial spawn breaks it only if what came back fed forward. Build all three prompts from the same inputs before dispatching any, and dispatch them unchanged. Record in Coverage that this held, or that it did not.

The `verifier` agent is pinned to `model: sonnet` — a **different model than authored the finding** (the reviewers run `opus`, one lens `fable`) — and MUST NOT be overridden per call. Cross-model breaks self-preference bias, which suppresses refutals. In `gadfly-review-pr` give each `isolation: worktree` and the head checkout, with tracked files read only there or via `git show $CUR:` — one verifier read the invoking clone's pre-PR code; in `gadfly-review-repo`, read-only is fine.

Give all three the **same** inputs:

- the **diff/code context plus the full list of checkable issues in one pass**;
- the issues **stripped of** the reviewer's confidence tag and the lens that produced them.

Assign each verifier **one lens** (the `verifier` agent reads it from your prompt):

| lens | the question it answers |
|---|---|
| **A — Locate/reproduce** | Does the cited code actually say or do what the finding claims, at the cited location? "The code does not say this" is a **refute**; "the code says this, two lines from the cite" is a **confirm** carrying a corrected citation — a citation error, not a false positive. |
| **B — API/contract reality** | Are the referenced symbols, APIs, signatures, and contracts real — not hallucinated or read off a stale line? For a dependency/version claim, check the metadata of the **specific artifacts the project consumes**, not the base module — a base module often declares a lower requirement than its platform variants, so verifying against the base alone wrongly refutes a correct finding. |
| **C — Actually-a-problem** | Granting the code is as described, is it genuinely a defect, or handled, guarded or intended elsewhere in the visible code? |

Each verifier returns, per issue, a `refute | confirm` verdict with a one-line reason.

**Lens A and B reproduce the thing cited, not a neighbour.** A verifier that mutates the function a finding says *is* pinned, rather than the call site it names, gets a red suite and refutes a correct finding.

**A refutation resting on an absence MUST carry its evidence.** "This pattern appears nowhere", "nothing else calls it" — a search result reported as a fact, and a scoped search reads identically to a repo-wide one. An absence claim MUST quote the command and its output, and state the scope where the search was narrowed. Measured: a verifier reported an annotation at zero hits, then four, against fifteen repo-wide. **A refutation resting on an external source — vendor docs, upstream source, a spec — carries the same obligation:** quote the primary artifact and the path taken to it. Measured: a lens refuted a `pipefail` finding by citing a runner entry governing an explicitly declared shell, not the unspecified default; only the vendor's own table settled it.

**A claim about what a test HOLDS MUST be settled by reverting the rule, never by reading the assertion.** Both directions: a finding that an assertion cannot fail is confirmed by reverting the rule it names and watching the suite stay green; a refutation MUST show it going red. One that cannot fail reads exactly like one that can. Measured: nine in one PR.

<!-- /cap -->

## Step 3 — Vote and route

<!-- cap: 600 -->

Tally the three verdicts per checkable issue:

| Outcome | Disposition |
|---|---|
| **2–3 refute** | **Drop.** Record it in Coverage ("N findings dropped by verification panel", with the dominant refute reason). MUST NOT drop silently. |
| **2–3 confirm** | **Keep** as a finding, marked **verified** — panel corroboration is a higher-confidence signal. |
| **split, or majority "can't tell"** | **MUST NOT drop.** Downgrade from blocking if applicable, route to **Needs human judgment** with the panel's doubt noted. |

**"Marked verified" here is the panel's own corroboration, not loupe's `verified` field.** That field records a reproduction a reviewer ran, and three agents reasoning is not a run, so a consumer MUST NOT set it from a panel confirm. In gadfly-review-pr's draft that field carries only `reproduced` and is omitted otherwise.

**A 2-confirm/1-refute tally is not one outcome.** When both confirms come from the fact lenses (A locate/reproduce, B API/contract), the panel has confirmed the *facts* and Verifier C is disputing something else. What C's refute **rests on** decides which — read that from what C cites, not from how firmly, and take the first row that fits:

| C's refute rests on | Outcome | Origin |
|---|---|---|
| code in view — "it IS guarded, two lines down" | disputes the facts: an ordinary refute vote, the table above applies unchanged | — |
| the cited file or line sitting outside the diff (diff-scoped reviews only — `gadfly-review-repo` has no change to attribute against) | whose finding it is, not whether the code is wrong. It leaves `issue`-class: downgrade to `note`, name in one clause the change that did introduce it, and let the consumer's scope gate place it | `panel-scope` |
| state the review cannot read — an environment setting, a value from an upstream it cannot see, product intent, a second independent fault | reachability, which neither side can close from the code in view, so full severity would assert a certainty the panel lacks. **Drop one label tier** (`issue (blocking)` → `issue (non-blocking)` → `suggestion`), the dissent naming the condition | `panel-reachability` |
| house convention alone, or "handled elsewhere / it's intended" | **keep**, marked verified, with C's case attached as a one-line dissent on the finding | `panel-hybrid` |

**First match wins, and scope outranks the rows below it.** A refute can rest on the diff boundary *and* on convention or reachability; scope takes it, because whose finding it is comes first. Its predicate is the observable one: is the cited file in the diff at all, and is the cited line inside a changed hunk?

**No row drops the finding**, and a row MUST NOT route to Needs human judgment on C's dissent alone. Two obligations ride with the rows below the first:

- Where the row carries a dissent, it is **structural annotation, not hedging.** Every consumer's presentation, humanizing and trimming steps MUST preserve it on the presented or posted finding, the same way gadfly-review-pr protects its `Untested fix:` prefix.

**Every tier move here is the label's.** A consumer that files findings into loupe judges its `severity` field from the consequence the finding states; the panel moves the label and leaves that field alone.

<!-- /cap -->

<!-- cap: 200 -->

**Step 3's tables and rules above are capped at 600 words**, enforced by `scripts/check_package.py`. A fifth C-refute shape earns its place by displacing a weaker row or folding into one, never by being appended; a shape needing materially more than a row belongs in the consumer's own step, not here.

**Unanimous confirm carrying new evidence MAY raise the label.** The table routes downward or sideways; one upward path exists. When a 3/3 confirm comes back and a verifier has surfaced **new corroborating evidence** the reviewer never saw — a precedent, a second instance, a constraint stated elsewhere — the orchestrator MAY raise the finding's label (e.g. non-blocking/likely → blocking), but only after re-verifying that evidence itself: read what the verifier cited, at head, before acting on it.

**When the panel cannot run as specified** — the `verifier` agent type is missing, the verifiers never report back, or `sonnet` is unavailable — follow [verification-panel-fallbacks.md](verification-panel-fallbacks.md). The panel MUST NOT simply be skipped.

This replaces step 4's "verify, then route by disposition" for `issue`-class findings. The rest of the merge/route flow is unchanged, and each skill's downstream confidence routing (e.g. gadfly-review-pr's coworker-PR `unverified` gate) runs **after** the panel, on what survives.

<!-- /cap -->

# Parallel multi-role review

<!-- cap: 1200 -->

Shared by `gadfly-review-local` and `gadfly-review-pr`: run a review as a **team of role-lensed reviewers** rather than one pass, then merge their findings into one deduped, verified list. For a small diff with no request for a team, one `@agent-gadfly:reviewer` is correct — MUST NOT fan out beyond the `beside-solo` lenses.

## When to fan out

- **On request** — *"parallel agents"*, *"different roles"*, *"agent team"*, *"N agents minimum"*, *"in-depth review"*. Honor any explicit count; absent one, pick 3–5 lenses.
- **Auto-escalate** a diff past **the invoking skill's huge-diff threshold**, or spanning many unrelated areas, to 3–4 lenses — and say so. That threshold MUST NOT be restated here. **Meaningful** counts what remains *after* triage drops tests, generated files, docs and lock files, never the raw `--stat` total.
- **Split by area too** where the diff is large *and* spans distinct areas: give each its own reviewers, so no agent holds the whole thing.

## Role lenses

Each reviewer gets the **same** diff, checklists and context, plus a directive to review **primarily through one lens**, leaning on the others only for ripple effects — identical reviews are waste.

The lenses are the `lenses` slot. List it per [slots.md](slots.md): every lens with `required: true` MUST run, and the rest are picked from the candidates whose `when` matches what the diff touches, up to the requested count.

## Running the team

- Spawn the reviewers **in one batch** so they run concurrently, with each lens on the model that the runtime file maps to the lens's `model-tier`, so a `second-opinion` lens gives a second model's view. Pass **`run_in_background: false`**, but treat every fan-out as asynchronous: all nine measured unnamed spawns returned async, and a `name` is not the cause. In `gadfly-review-pr` give each `isolation: worktree`; in `gadfly-review-local`, plain `@agent-gadfly:reviewer` is fine.
- **Bound the wait, and check liveness before nudging.** A fan-out silent for roughly **15 minutes** has failed, not slowed — *unless it is still working*: [agent-recovery.md](agent-recovery.md) carries that signal (mtime and entry count still growing), and a nudge to a live lens costs it a turn, measured at 25 minutes. Only where it is not growing, nudge once by name with `SendMessage`; if that comes back empty, **recover the lens from disk** before treating it as lost. Review the diff yourself only after the transcript read comes up empty, and MUST NOT respawn the team. Name in Coverage the lenses that never reported and those recovered.
- Prepend each prompt with its lens: *"Review primarily through the Security lens; others cover correctness/performance/API, so only flag a non-security issue if clearly blocking, apart from the contract's one Simplicity suggestion."* The merge keeps the Simplicity suggestion with the highest exposure, and moves the rest into one deduped **Also qualifies** list under it.
- **Beside a single reviewer.** A lens whose frontmatter sets `beside-solo: true` also runs when the review spawns one reviewer. List the slot per [slots.md](slots.md), spawn each such lens beside that reviewer with the directive above, then run the dedupe and cap steps below. The verification panel still belongs to `gadfly-review-pr` alone.
- Default to returning findings inline.

## Merge: dedupe → corroborate → verify → route

Do this yourself after the agents return; it is the whole value of fanning out.

1. **Group** by `file:line`.
2. **Dedupe**: collapse the same issue from multiple lenses into one; corroboration is a **higher-confidence** signal — **but only where two lenses could have seen the same code.** Where lenses are split by file set, "solo" carries no information and marking it implies scrutiny that never happened. Mark corroborated-vs-solo only inside an overlapping scope, and name the overlap in Coverage.
3. **Flag contradictions**: where two reviewers disagree, surface both rather than picking one.
4. **Verify, then route by disposition** (non-negotiable; the bar is "95% sure"). Every **`issue`-class finding** goes to the **blind verification panel** — [verification-panel.md](verification-panel.md) — which **replaces orchestrator self-verify** for them; do NOT also self-verify what it cleared. **For non-`issue` labels only** (`suggestion`, `nitpick`, `thought`, `note`, `question`), no panel; keep the light self-check:
   - **confirmed + material** → keep as a finding (with severity).
   - **refuted** → drop it. (Agents hallucinate APIs and comment on stale lines; this is that bucket.)
   - **unverifiable but plausibly material** → MUST NOT drop; route to **Needs human judgment**, flagged low-confidence. The one exception is a Simplicity suggestion with an unconfirmed premise, which is dropped.
   - **turns on intent / business rules / external or prod state** → **Needs human judgment**, regardless of confidence.

5. **Bound the Needs-human-judgment block too.** A judgment item usually has no line to anchor to, so it passes the `file:line` dedupe untouched — N lenses each holding to the contract's 3–4 target hand you 3–4N. Measured: three conformant lenses produced **13 entries**. Dedupe these by *question*, not by anchor, then re-apply the contract's routing test against the ticket and ADRs a lens was never handed. What remains MUST survive [judgment-resolution.md](judgment-resolution.md): settle in-run, then ask the user, then route outward.

   The cap binds the **reviewers' own entries**, not the finished block: panel routings pass through uncapped, since step 4 forbids dropping an unverifiable-but-material finding. Trim by whether the answer would change what the change should be, and record what was trimmed in Coverage.

6. **Re-apply the per-review caps at the merge.** The contract's caps bind one reviewer, so N lenses each stopping at the limit hand you N times it. Cap the *merged* review: **max 3 nitpicks total**, scaled to diff size as a solo run would.

   **`issue (non-blocking)` is deliberately uncapped, and that cost MUST be paid by compression.** Each carries a full body wherever the review lands — measured, five lenses over 3400 lines gave 24 and a 30KB review. Capping them would delete real findings by quota. Run the merge-by-mechanism pass in the consuming skill's compression step over the merged list instead — the `file:line` dedupe above is an input to it, not a substitute, since the same mechanism at *different* sites survives that dedupe untouched. Where the consuming skill owns a posting step, that step owns compression — `gadfly-review-pr` runs it in Step 8; otherwise run it here. Trim what remains in the contract's order — the Simplicity suggestion first, then nitpicks, then other suggestions, within a label from the bottom of the exposure ranking — and never cut a blocking finding. Say in Coverage how many merged and how many were trimmed.

   **Weigh each finding against what the change IS, not only whether it is true.** A panel-confirmed finding about production hardening otherwise rides at the same weight on a throwaway prototype as on the payments path. Read the stakes from the PR description, the ticket and the code it touches. Measured on a dev-prototype PR: 14 `issue`-class findings, all 3/3 confirmed, cut to 5 on severity.

Present the merged list ordered by severity, grouped by file, **plus** two required sections: **Needs human judgment** and **Coverage** (what was and wasn't reviewed; no silent caps). The trustworthy review is the calibrated one, not the one claiming everything.

<!-- /cap -->

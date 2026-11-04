# Verification panel — fallbacks

Read this from [verification-panel.md](verification-panel.md) when the panel cannot run as specified: the agent type is missing, the verifiers never report back, or `sonnet` is unavailable.

## Missing-agent fallback

If the `verifier` agent type is not registered (the Agent tool rejects `subagent_type: gadfly:verifier`), the panel MUST NOT be skipped. Run it as three **read-only general-purpose agents** with `model: sonnet` set per call, each given one lens (A/B/C) and a refute-by-default prompt: try to refute the finding, default to refuted when uncertain. This preserves the cross-model guarantee; state in Coverage that the fallback ran.

## Unreachable-panel fallback

Different failure, same blast radius: the verifiers spawn but never report back. A panel you are still waiting on is a panel that did not run.

Bound the wait as gadfly-review-pr's Step 7 bounds the reviewer fan-out: roughly **15 minutes**, then one `SendMessage` nudge. MUST NOT poll indefinitely, and MUST NOT quietly post findings as though the panel had cleared them.

If the nudge comes back empty, **recover from disk before concluding the panel failed** — see [agent-recovery.md](agent-recovery.md). Recovered verdicts are votes like any other: tally them per Step 3, and note in Coverage that they were recovered rather than delivered.

The degraded bar below applies only as the **third** option, once a transcript read has come up genuinely empty. The anti-hallucination bar then moves onto the orchestrator, and moves *up* rather than away:

- Keep only findings traced to specific lines actually read at head. A finding inferred from the patch alone MUST NOT ship as an `issue`.
- Downgrade `blocking` to `non-blocking` unless the defect is unambiguous.
- Route anything resting on inference, intent, or external state to **Needs human judgment**.
- Coverage MUST state that the panel did not run and that no independent model checked the findings. A degraded review MUST NOT read like a full one.

## Single-model fallback

The `verifier` agent is pinned to `sonnet`. If `sonnet` is unavailable, the panel MAY run the verifiers on whatever model is available (same as the reviewer). State that it did. With same-model verifiers the refute-by-default prompt is the only self-preference mitigation, so treat a bare-majority confirm with less trust and lean toward Needs human judgment on close calls.

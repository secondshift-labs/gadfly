# The summary, the headline, and Coverage

Read this at SKILL.md Step 10, before writing `summary.json`, again at Step 10.9's hand-off, and before any later `summary` call. Loupe composes the published review — a blocking-count callout, count chips, one block per finding, footer and markers, opened by the summary only on an unattended publish — so this file governs only what the run authors: the summary text and the chat hand-off.

## The loupe summary

Written to the scratch `…-summary.json` as `{"summary": "…", "verdict": "…"}` with the file tool, then set by Step 10's `summary`. An attended publish does not post it. An unattended publish posts it as the review's opening.

- **One short assessment paragraph**: the overall read and the principal risk, without repeating any finding's diagnosis. At most one sentence of read on the PR, and that sentence is one clause. It MUST NOT open by describing what the change does — the author wrote it, and every reader has the title and the diff. It MUST NOT diagnose a finding: name the principal risk by its mechanism in a clause, and let the finding carry the argument, or the reader reads the same case twice.
- **One sentence of consequential verification limits**, taken from Coverage: tests not run, a browser path not exercised, an external dependency not verified. Only limits that change how the findings read.
- **Only when needed, one human-decision sentence** naming an unanswered product question whose answer changes the recommendation. A defect the run can diagnose is a finding, not this sentence.

**On a team review, `summary.json` also carries `"lenses"`**: the tag of each lens whose report reached the merge, recovered ones included, in the order the lenses were spawned. Apply the same tag rules as `finding-fields.md` first: each tag matches `^[a-z0-9][a-z0-9-]{0,39}$`, and the list holds at most 8, the first 8 in spawn order. Name each dropped tag in Coverage. A lens that never reported MUST NOT be listed, because Coverage names it. Omit the field on a solo review. Send it only when `loupe summary --help | grep -q '"lenses"'` matches. Otherwise leave it out, and say in Coverage that this loupe predates the field: an older loupe refuses the whole summary over one unknown key.

**The risk field.** A `summary` call clears a `risk` that it leaves out, and the human MAY set or change the risk once the draft is handed over. So every call after the round's first, in Answer mode too, whatever the risk setting or the routing outcome, MUST send the draft's current `risk` from `loupe show --run "$RUN" --json` unchanged, and MUST pass that result's `version` as `--expect-version`. A human edit can land between `show` and `summary` and leave the finding count as it was, so `--expect-findings` alone does not catch it. On a `version` refusal, run `show` again and repeat the call with its `risk` and `version`. When the draft has no `risk`, a later call leaves the field out.

The round's first call is the one made while the draft's summary is still empty and the draft has no `risk`. Empty text alone does not show it, because a human MAY set the risk beside an empty summary, and a call MUST NOT replace a `risk` that the draft holds. The first call also reads `show` first and passes its `version` as `--expect-version`. At Step 10 that read comes after the last `edit`, because each `add` and `edit` raises the version, and the payload is checked against that same read. A version from a later read would let a payload built on an older state overwrite a human's edit. When the resolve command printed `risk.verdict: off`, or routing failed, it leaves the field out. Otherwise check once, at Step 10, that `loupe summary --help | grep -q '"risk"'` succeeds. When it does, add `"risk"` beside `"summary"`: the object that Step 6's routing wrote to `…-risk.json`, read whole. Where the review raised the risk per `<core>/references/routing.md`, write the raise into that file before Step 10's `add`, so a run that stops after filing still sends it: set `tier` to the raised tier, and add one reason, `model: <the cited rubric line, if any>, <the evidence>`. It is one line of at most 200 characters, with no finding id, and it takes the last script reason's place when the list already holds 10. MUST NOT lower the tier or drop a reason for any other cause, and MUST NOT write `not-high`, which is no gadfly tier. When the tier to send is `low` or `medium`, also check that `loupe summary --help | grep -qw medium` succeeds, which shows that loupe takes those tiers. A `high` or `unknown` tier needs no second check. When the first check fails, leave the field out, because an older loupe refuses it, and add `risk: not sent, loupe too old` to Coverage. When the second fails, leave the field out too, because that loupe refuses `low` and `medium`, and add `risk: not sent, loupe predates low and medium` to Coverage.

The summary MUST NOT exceed 5 sentences and follows `<core>/references/review-prose.md`. It MUST NOT restate or count findings, list files, give the headline, name a publish action, or add a footer. Loupe renders the counts, findings and footer, and a copy here disagrees with them the moment a finding is excluded. A headline or action named here can contradict the action the human publishes with. Keep it about the change, never the process: no "this is a draft", no mention of loupe, gadfly or how the review was produced. Only `<details>`/`<summary>` HTML is accepted, and no HTML comments.

## The verdict field

`verdict` is loupe's field for the publish action this run recommends. It sets only where `loupe review` starts its publish step, and the summary text never names it.

**Step 10 sends `approve` only when all five hold:** it is not your own PR, the draft carries no blocking finding and Step 9 dropped no blocking one on an open thread, the judgment block is empty, the PR is open, and its head is still the captured one (`publish` refuses `approve` at a moved head). The last two need a PR lookup that succeeded: a failed read sends `comment`. Otherwise it sends `comment`. `publish` itself refuses `approve` while any included finding is blocking, and it cannot see a dropped one, which [round-dedupe.md](round-dedupe.md) still counts as blocking. Never send `request-changes`. On a coworker's PR the user MAY choose it.

- **Every `summary` call MUST carry `verdict`.** loupe clears the verdict on a call without one.
- **After Step 10 the verdict is only kept or lowered to `comment`, never raised.** A later session cannot see the judgment block. A stored verdict that is absent or `request-changes` counts as `comment`.
- **Only this skill's rounds are rewritten.** A later call first checks that the read's `target.source` starts with `gadfly-review-pr@`. A round another tool captured keeps its verdict: recommend `comment` in chat, and make no verdict-only call. A rerun that Answer mode requires still runs, and it resends the stored verdict unchanged, or none when the draft has none.
- **Every later call keeps what loupe stores**, by the risk field's rule above: it resends the stored `risk` from `loupe show` and passes that read's `version` as `--expect-version`. Step 10's call sends the lenses that ran, per the lenses rule above, even when a human set the risk first. Every other call resends the stored `lenses`.
- **A call that changes only the verdict** also resends `.summary` from that read, with `--expect-findings` set to its included count. Step 10.9 makes this call before the hand-off when its reconcile, an included blocking finding or a blocking drop rules out `approve`, or when the stored verdict is `request-changes`, so loupe and the chat recommend the same action. Skip the call when the stored verdict already matches: every call bumps the draft's version, and that refuses a publish confirmation the human has open.

## The headline

The chat hand-off's one-line read. It is not loupe's `verdict` field. Derived, not composed, so two runs holding the same findings produce the same headline. It goes to chat at Step 10.9 only; the published review carries loupe's blocking count, never the headline. **Take the first row that matches:**

| # | condition | headline |
| --- | --- | --- |
| 1 | one or more blocking findings in the draft, of any label, or blocking findings that Step 9 dropped on an open thread | `Changes needed` |
| 2 | Needs human judgment is non-empty | `No blockers found, Y calls are yours`, `Y` being Step 10.9's still-open count |
| 3 | otherwise | `Nothing blocking found` |

There is deliberately no "checks are red" row: this skill never reads CI state, so such a row would be a condition the reviewer must invent an answer for.

**It MUST NOT imply completeness.** "Nothing blocking found" is a claim about what was reviewed; "looks good", "LGTM" and "approved" are claims about the change, which the review cannot support. Add a parenthetical only where a gap changes how the headline reads — `Nothing blocking found (browser paths not exercised)` — naming the gap, never its consequence, in four words at most. MUST NOT attach one to `Changes needed`. Row 2's count MUST NOT be zero.

## The inline mode

Step 10.9 recommends one, chosen by the draft's blocking count. `--inline blocking`, loupe's default, opens threads only for blocking findings, so a draft with none publishes a body-only review. **Take the first row that matches:**

| # | condition | recommend |
| --- | --- | --- |
| 1 | the PR closed or merged mid-run | `--inline none` |
| 2 | one or more blocking findings in the draft | `--inline blocking` |
| 3 | otherwise | `--inline all`, and say that `blocking` would open no threads |

## Coverage

Coverage is the audit trail Steps 3–8 record into. It is chat-only; its consequential limits reach the summary above.

- **Open with a sentence, not bullets.** What ran, over how much: `Four lenses — correctness, security, CI/release, conventions — over 38 of the 41 changed files.`
- **The gaps get the bullets**, under a `Not exercised:` lead, and **every gap names its cost** — "the composite actions were never run, so every claim about them is read from source".
- **Cap it at eight lines.** Past the cap keep the gaps and the caveat the headline depends on, and let the sentence carry the rest at a coarser grain.

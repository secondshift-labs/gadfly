# Resolving the judgment block before handing it back

<!-- cap: 900 -->

Shared by `gadfly-review-pr`, `gadfly-review-local` and `gadfly-review-repo`. Read it wherever a review assembles its **Needs human judgment** block, after the panel and before compression — so what the ladder settles still flows through compression and the prose passes as an ordinary finding.

The block is the one part of a review that asks for labor rather than reporting work already done, so every entry in it MUST earn its place by surviving the ladder below. A question shipped unresolved is not neutral: it costs a reader a stop-and-think, and where it is posed wrongly it points them at the wrong fix.

## The ladder

Three tiers, in order. An entry moves to the next tier only when the one above genuinely cannot settle it.

1. **Resolve it in-run.** Ask what evidence would settle the entry, then go get it. Most entries fall to one of the five shapes below.
2. **Ask the user.** What survives tier 1 goes to the user **in chat, before anything posts** — they have context the repo does not, and answering costs them one line where it would cost the author a round trip. Ask concrete questions with the options where the option space is enumerable; the answer folds back into the review as though it had been resolved at tier 1.
3. **Hand it to the author.** Only what survives both tiers reaches the posted block. In `gadfly-review-local` there is no tier 3 — the user IS the audience, so tier 2 is terminal and anything unresolved stays in the report as an open question.

MUST NOT skip tier 2 and post a question straight to the author. The user is the cheaper party to ask and the one accountable for what the review says.

## Tier 1 — the five shapes, and what settles each

- **Repo or platform state** — branch protection and merge settings (`gh api repos/{owner}/{repo}`), CI and hook config, a lockfile, a generated manifest, the workflow that publishes the artifact. Read it rather than asking. Measured: an entry asking whether a merge-message exemption was safely bounded fell to one `gh api` call showing `allow_merge_commit` and `allow_rebase_merge` both false.
- **A claim about an external format or contract** — what a service emits, what a tool encodes, what a header means. Reach for the **producing code in the repo** before the vendor's docs: the publisher's own encoder settles it in one grep, while doc sites redirect through several hops and then answer in generalities. Measured: three fetches into a vendor doc site returned nothing, and the same question fell to reading which tool wrote the value.
- **"What happens if X"** — run X. A regex, a parser, a comparison, a template render are each cheap to exercise against the exact input in question, and the result is evidence rather than inference.
- **Intent the project has already recorded** — ADRs and READMEs, sibling code for precedent, git and PR history (`git log -S`, the force-push and CI timeline via `gh`), existing tickets. Read the record before asking for it. Measured: second passes run on request settled 3 of 4 and 2 of 4 handed-back entries from exactly these.
- **A design call that has a defensible answer** — give the recommendation and the reasoning behind it. Posing the choice as a question is correct only where the answer genuinely turns on something the reviewer cannot know.

## What survives, and where the rest goes

An entry reaches tier 3 only where settling it needs what neither the run nor the user can supply: production state, a third party's intent, or a decision that belongs to the author's team. Rewrite each survivor to name **what would settle it**, so the reader is told what evidence is wanted rather than only that something is unknown. Each survivor MUST also name the tier-1 check it tried, in ten words or fewer (`read ADR-021, silent on link actions`). An entry with no named check has not been through the ladder and MUST NOT be handed on.

**A resolved entry MUST NOT simply vanish.** Where resolving it produced a fact worth having, it becomes a `note`; where it changed a finding's severity, body or remedy, fold it in there. Dropping it silently discards the work and reads as though the question was never asked.

**Record the counts in Coverage** — how many entries the block started with, how many fell at tier 1, how many at tier 2, and how many survived to the reader. A block that resolves nothing on a review carrying several entries MUST say so, so the reader can tell the pass ran and found nothing reachable rather than not running at all.

## Why the ladder is not merely tidiness

Measured on a review that ran without it: four entries handed straight to the author, three of them answerable from the repo plus one shell command. One of those three, acted on as posed, would have made the code **worse** — it asked whether a digest-parsing regex should accept uppercase hex, where widening it without also normalizing the comparison converts a correct "no checksum published" error into a misleading "checksum mismatch", which reads to a user as tampering.

The reviewer that asks fewer, better questions is the one whose questions get answered.

<!-- /cap -->

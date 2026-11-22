---
skills: [gadfly-review-local, gadfly-review-pr]
when: always
worked-by: reviewer
---

# Writer contracts vs. base

**Diff each changed writer's contract against its base-side self — only where one exists.** List the functions the diff MODIFIES or REPLACES that write, update, transform, or dispatch state (DB writes, index updates, payload builders, mappers, processors). New code with no base-side counterpart is out of scope by construction: when the diff only ADDS writers, record "absence recon: no modified writers" as one line and move on. For each listed writer, enumerate what the BASE-side implementation wrote, compared, refreshed or triggered, enumerate the same for the new one, then name every output the old path produced that the new one does not — a field no longer written, an input accepted but never honoured, a comparison or refresh dropped, a downstream effect (enrichment, re-index, notification) no longer requested. That before/after list goes into the brief as named recon facts, with uncertain entries marked unverified rather than dropped.

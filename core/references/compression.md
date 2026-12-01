# Compression — merging by mechanism

Both diff-review skills run this after the judgment ladder and before selection: `gadfly-review-pr` at its merge step, over everything that survived the panel and **before** the prose passes, and `gadfly-review-local` before it presents findings. It is what keeps an uncapped `issue (non-blocking)` label from producing a draft that states one diagnosis a dozen times.

Blocking findings are exempt. In a PR review each owns an inline anchor, so merging two would cost one of them its thread.

It exists because "merge findings that share a cause" as advice does not execute. Runs that followed it still produced 14 `issue (non-blocking)` findings from four lenses over a 477-line diff. So fill this in, one row per distinct **mechanism**. It is working material and MUST NOT appear in the draft:

| mechanism — one clause, what is wrong rather than where | sites — every `file` Lnn | consequence — what breaks, for whom, when |
|---|---|---|

Two rows whose mechanism clauses say the same thing are one row. Two rows differing only by which file they name are one row. **Emit one finding per row**: the body states the diagnosis once and lists every site, and MUST NOT repeat the diagnosis per file. A merged finding sits at its **first site in the change's own file order** — for a PR, the file list the PR skill fetched, in the order the API returned it, and locally, the order of the files in the diff the review read — and within a file at the lowest line. So the reported location is derived rather than chosen.

**A merge MUST NOT cross the in-diff/out-of-diff boundary.** The PR skill's scope cap reads one location per finding, so a merged finding spanning a changed hunk and a file the PR never touches matches two rows of that table at once — and either resolution is wrong, demoting a real in-diff defect or shipping an out-of-diff site as a merge obligation the author cannot discharge. Group sites that share a mechanism **and** a scope tier; emit the tiers as separate findings and let each take its own cap.

**The mechanism goes in the body and the consequence in its own clause**, `impact` in a PR review, each carrying only what the reviewer had evidence for. Where the reviewer gave one half and not the other, the merged finding carries only that half: MUST NOT write the missing one, which manufactures a diagnosis the reviewer never made.

**The merged `severity` is the highest across the rows, `verified` is omitted unless every row was reproduced, and the lenses are every row's lenses, each once, in the order the lenses were spawned.** Taking the lowest severity would hide the worst site behind its mildest sibling, and one row's repro says nothing about a site it never ran.

**A finding carrying a hybrid-keep panel dissent keeps it through the merge.** The dissent is the reader's only signal that a verifier disputed the disposition, and `<core>/references/verification-panel.md` requires every consumer to preserve it.

**Nothing is dropped.** A real problem that does not block merge is still a real problem, and the eval audit's evidence is that demoting or suppressing findings loses defects the author would have fixed. Compression merges duplicates into one; it never deletes a finding, and MUST NOT be used as a quota. Deciding what the default report carries is [selection.md](selection.md), a separate and later step that withdraws rather than deletes.

**Say what it did, in one line of Coverage.** How many findings merged into how many. A pass that merges nothing on a review carrying several non-blocking issues MUST record "no shared mechanisms" there — a claim the reader can check, rather than a silence that looks identical to the pass not running.

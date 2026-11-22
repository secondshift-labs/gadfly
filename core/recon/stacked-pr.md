---
skills: [gadfly-review-pr]
when: "the PR base is not the default branch, or open PRs take this PR's head as their base"
worked-by: orchestrator
---

# A stacked PR → the whole stack, not just downward

When `baseRefName` is not the default branch, or when open PRs take this PR's head as their base (`gh pr list --base <headRefName> --state open`), enumerate the chain (`gh pr list --search` on the head/base refs) and brief three things: the parent's added-file list (`git diff --diff-filter=A --name-only <default>...<base>` after fetching both), each ancestor's merge and apply state, and whether each is additive or destructive.

Reach **sideways and up**, not only down: the children that consume what this PR creates are otherwise invisible. Measured twice. Reviewing one PR of a cert stack blind to its siblings shipped two wrong judgment items and a remedy naming ARNs that cannot exist, because the PR creating them was open and unapplied; reading the sibling diffs and reviews moved both items and corrected a factual claim. And additive-vs-destructive is what graded an identical CI race blocking in one PR and harmless in its parent. A stack base has no parent but still has children: measured, two findings on a stack base were armed only by a child PR that the old trigger never read.

**After a parent rebase, scope to the old parent tip.** Where the parent was rebased after this child was built, `<base>...head` sweeps in the stale parent commits. Review `<old-parent-tip>..head`, the parent tip this child was built on. Then check the contract against the new parent tip with `git merge-tree --write-tree <new-parent-tip> <head>`.

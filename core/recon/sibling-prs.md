---
skills: [gadfly-review-pr]
when: "the diff is a normative doc (a contract, an ADR, an API spec), or another open PR carries its own copy of this PR's files"
worked-by: orchestrator
---

# A contract, an ADR, or files another PR copies → the sibling PRs

Fire when the diff is a normative doc (a contract, an ADR, an API spec), or when another open PR carries its own copy of this PR's files. List the author's open PRs (`gh pr list --author <author> --state open`) and any others that touch the same paths.

- **A normative doc.** Check each claim against the code of the open PRs that implement it. Measured: an ADR asserted a component API that an open PR by the same author already contradicted, and a second gap surfaced only because the brief named the implementing PRs.
- **A vendored copy.** Diff the sibling's copy against this PR's head, and brief each logic delta as a candidate defect. Measured: a one-line guard in a sibling's copy pointed directly at a create-flow bug that all three lenses then confirmed.

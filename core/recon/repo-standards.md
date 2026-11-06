---
skills: [gadfly-review-local, gadfly-review-pr]
when: "the repository keeps written standards or architecture decision records, such as docs/adr, docs/decisions or docs/standards"
---

# The repository's standards and ADRs → the rules the change must meet

Read the repository's written rules from the reviewed revision.

- In `gadfly-review-pr`, the revision is the captured head. Re-derive `$CUR` in the same shell, because shell variables do not carry between calls. List a folder with `git ls-tree -r --name-only "$CUR" -- <folder>` and read each file with `git show "$CUR:<path>"`. MUST NOT list or read the working tree, which holds the clone's own checkout.
- In `gadfly-review-local`, pre-commit mode reviews the working tree, so read the working tree. Pre-push mode reviews the branch, so read at `HEAD` with the same `git ls-tree` and `git show` commands.

1. Find the folders. Check `docs/adr`, `docs/decisions`, `docs/standards`, `adr`, and any folder that the repository's agent instructions (`CLAUDE.md`, `AGENTS.md`) name for standards or decisions.
2. Read every standards file. Read an ADR only when its title or status names an area that the diff touches. A superseded ADR is not a rule.
3. Put the MUST and MUST NOT lines from those files into the brief, each with its file name. Do not paste whole files.
4. A finding that rests on one of these rules MUST name the file, such as `ADR-012` or `standards/logging.md`. Where the code and a rule disagree, that disagreement is the finding.

Record the files you read in Coverage. When none of the folders exist, record the axis as looked-for-and-absent.

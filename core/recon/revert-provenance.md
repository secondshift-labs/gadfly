---
skills: [gadfly-review-local, gadfly-review-pr]
when: always
worked-by: reviewer
---

# Revert provenance

**Revert commits get a provenance check.** For any commit in scope whose message matches `^Revert`, include `git show --stat <reverted-sha>` in the brief and diff that file list against the revert's own stat — files the revert did not carry over are where a partial revert's damage lives. The brief hands the reviewer the comparison.

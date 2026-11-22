---
skills: [gadfly-review-local, gadfly-review-pr]
when: always
worked-by: reviewer
---

# Prompt contradictions

**A diff that edits an agent prompt in place gets a contradiction grep.** For each scope, tool, or permission fence the new text sets or lifts, grep the unchanged text of the same prompt for a rule it now contradicts. Put each pair in the brief. Measured: both non-blocking findings on one run were prompt-vs-prompt contradictions that no axis asked about.

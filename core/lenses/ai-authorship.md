---
name: AI-authorship hygiene
when: the diff adds comments, log or error messages, standards or ADR text, or is largely agent-written
required: false
model-tier: default
---

**AI-authorship hygiene** — the costs an agent-written change adds that a human reader pays for. Look at comments that narrate what the code does, comment-only edits in files the change does not otherwise need, and comments that cite a rule by number with no link to it. Look at log and error messages that a person on call could not act on, and at nested calls that pass one return value straight into another where a named variable would let someone set a breakpoint. Look at a new ADR or standards edit for a choice that does not need one, a standards edit that widens a rule without stating its boundary, and a workaround that does not explain the failure it hides. Report only what a reviewer would ask the author to change. A style preference that the repository does not state is not a finding.

---
name: Simplicity
when: always
required: true
model-tier: default
beside-solo: true
---

**Simplicity** — code the change adds that it does not need, judged by the contract's Simplicity criterion. List every addition: each new function, class, parameter, option, config or setup call, dependency pin, view, wrapper and branch. Also list each existing branch the diff edits, and each new test written for existing code. For each one, work through four steps:
1. State what it does in one line, by behavior, not by its name.
2. Search for that behavior at least twice. At least one search MUST use no identifier from the diff. Look for a framework or library default, an existing helper, client or component that does the same job, and code that already does it earlier on the same path.
3. For each caller outside its own tests, read what runs before the call on that path, and ask whether that earlier code already settles the outcome.
4. Ask whether a wrapper adds anything over the call it wraps.

A comment, KDoc or commit message that justifies the code is a claim. You MAY clear a candidate on it only where a test, a code path or library source backs the claim. Otherwise the candidate stays, as a `question` where the reason may sit outside the diff. Coverage MUST list each addition with its one-line behavior, the search commands you ran, and why you kept or cleared it.

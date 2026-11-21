---
name: gadfly-pr-queue
version: 3.4.0 # x-release-please-version
description: >-
  Answer the two pull-request questions you ask every morning: which org PRs are waiting on your review (and whether anything actually changed since the last time you looked at each one), and which of your own open PRs need something from you right now. Classifies each PR from one batched GitHub GraphQL call plus deterministic rules — never-reviewed, changed-since-your-review, blocked on the author, team-only — and flags your own PRs that are ready to merge, sitting on an unresponsive reviewer, blocked, failing CI, or conflicted. Trigger on: "what's waiting on my review", "what PRs am I blocking", "my review queue", "what do I need to do on my PRs", "what's the status of my PRs", "morning PR sweep", "anything new on the PRs I reviewed", or any variant. Reports and stops — it writes nothing to GitHub, and it is the queue-level view: acting on any single PR it names, or sweeping wider than PRs, belongs to whatever skill owns that.
allowed-tools:
  - Bash(${CLAUDE_SKILL_DIR}/scripts/pr-queue preflight)
  - Bash(${CLAUDE_SKILL_DIR}/scripts/pr-queue report)
  - Bash(${CLAUDE_SKILL_DIR}/scripts/pr-queue report reviews)
  - Bash(${CLAUDE_SKILL_DIR}/scripts/pr-queue report mine)
---

# PR queue

Two questions, one data pull:

1. **Which org PRs are waiting on me?** — and, for the ones I have already reviewed, did anything land since that is worth re-reading?
2. **Which of my own PRs need something from me?** — approved and mergeable, sitting on a reviewer who never showed up, blocked, red, or conflicted.

The classification is **fully deterministic**. `scripts/pr-queue` emits facts; you read a diff only where the facts are genuinely ambiguous, which the script marks with `needs_model_pass`. On a real 23-PR queue that fired on 2 PRs. Do not widen it.

A full `all` run makes six GitHub calls: the viewer lookup, two review searches plus one for your own PRs, and one batched detail fetch per question.

## Prerequisites

- `gh` authenticated, with the `read:org` and `repo` scopes.
- `node` and `jq` on `PATH`.
- `GITHUB_ORGS` set to a space-separated list of the org logins to search. It has no default. Scope is a boundary, not a filter: an unset variable, an invalid org token, or a blank list dies rather than running unscoped across all of GitHub.

```sh
${CLAUDE_SKILL_DIR}/scripts/pr-queue preflight   # "ok: gh authed as <you>, node vX, orgs: ... (from the GITHUB_ORGS env var)"
```

`preflight` names where the scope came from, so a queue that looks wrong can be traced to the org list in one line.

## Which verb

| Ask | Verb |
|---|---|
| "what's waiting on my review" | `pr-queue report reviews` |
| "what do I need to do on my PRs" | `pr-queue report mine` |
| "morning PR sweep", "the PR rundown" | `pr-queue report` |

`report` prints the markdown block you show the user, and carries everything you need to act on it. The bare `reviews` / `mine` / `all` verbs print the same queue as JSON for other tooling; they are deliberately **not** in `allowed-tools` — hand-formatting the JSON is the failure `report` exists to prevent.

`${CLAUDE_SKILL_DIR}` is expanded by the harness, not the shell: it resolves to this skill's directory when the grant is checked. Pasting it into a terminal yourself gets `/scripts/pr-queue: no such file`.

Run one verb, once. Every verb re-runs the same searches, so a second call costs a full round trip and tells you nothing new.

```sh
${CLAUDE_SKILL_DIR}/scripts/pr-queue report
```

An entry suffixed ` · not asked, you commented` is one nobody requested you on — you reviewed or commented there on your own. It is a first-class queue entry, and the model pass below MUST NOT be skipped for it: on a live queue the two such entries were the only two worth summarizing.

## The model pass

The report decides which entries get one: a `NOTE-PENDING` line and nothing else. Read the diff of what landed since your last review and say in one line what changed relative to what you already approved.

`gh pr diff` is deliberately **not** in `allowed-tools`, so it prompts. That is intended: it reads an arbitrary repo.

You MUST NOT re-derive the marker rule yourself, and MUST NOT read a diff for an entry with no marker — an unmarked entry has nothing new worth a read, however its history looks.

## Output format

Run `pr-queue report` (or `report reviews` / `report mine`). **Print its output verbatim.**

Do not re-wrap, re-order, re-bold, re-head or otherwise re-format it, and do not wrap it in a fenced block — a fence kills the links. The layout is gated by exact-string assertions in `scripts/lib/report.test.js`; any change you make to it is a regression, and four earlier rounds of hand-formatting each shipped a new defect.

The one thing you add: every `NOTE-PENDING <owner>/<name>#<number>` line MUST be **replaced** with a single line saying what changed since your last review, read from the diff. **At most 25 words** — the one thing that changed, not an inventory of it. A note that runs to a paragraph buries the entries that needed a decision, which is the whole failure this format exists to prevent.

```sh
gh pr diff <number> --repo <owner>/<name>
```

The marker line carries the `owner/name` that command needs — the ref line above it shows the repo with the owner stripped, and `--repo` rejects that. Take both from the marker.

**No `NOTE-PENDING` line may remain in what you print.** Read a diff only for the PRs the marker names, and never for one it does not.

Add nothing else. No recap of what was just listed, no headline of your own, no closing offer.

**The skill reports and stops.** It writes nothing to GitHub, and it MUST NOT route into another skill to act on what it found.

## Maintainer notes

The JSON contract, the bucket and anchor semantics, the deferred limits, and the design rationale live in [references/maintainer-notes.md](references/maintainer-notes.md); the gotchas the scripts encode live as comments at the code they constrain. None of it changes what you print.

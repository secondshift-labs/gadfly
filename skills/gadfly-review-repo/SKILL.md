---
name: gadfly-review-repo
version: 3.3.0 # x-release-please-version
description: >-
  Review an entire codebase in directory-based chunks. Identifies the stack, loads relevant checklists, and delegates to the codebase-reviewer agent per chunk. Aggregates findings into a structured report. Trigger on: "review codebase", "review everything", "codebase review", "review this repo", "review the whole thing", or any variant. For uncommitted or branch changes use gadfly-review-local; for a PR use /gadfly:gadfly-review-pr — this skill reviews the whole codebase, not a diff.
argument-hint: "[directory path, 'depth=N', or 'focus <area>']"
---

# Codebase Review

**Bind the root first.** In Claude Code the root is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result. Then read `<root>/harnesses/<harness>/runtime.md`, where `<harness>` is `claude`, `pi`, or `codex`, for the harness you run in. A missing core or runtime file stops the review with an error that names the harness and the path. Every `<root>/…` path below resolves against this root. In Pi and Codex, every agent spawn passes the absolute path of `<root>/agents/<agent>.md` in its task.

Review an entire codebase by walking directories and reviewing each chunk with a dedicated agent. Produces an aggregated report grouped by concern category.

**Execution note — runs in the main thread.** MUST NOT set `context: fork`. This skill fans out to agents and then consumes what they return. Agents spawned inside a fork become session-level teammates rather than children, so the harness sees no live children, ends the fork on its final turn, and their reports arrive addressed to something gone — the merge and the verification panel silently never run, and the run still reports success. Measured: a three-lens run delivered its lenses to disk and did neither.

## Step 1 — Parse arguments

`$ARGUMENTS` can contain (all optional, composable):
- A directory path — scope review to that subtree
- `depth=N` — group files at directory depth N (default: 1 = top-level dirs)
- `focus <area>` — e.g., `focus security` or `focus dead-code` to narrow criteria

If no arguments, review the entire repo at depth 1.

## Step 2 — Scan repo structure

Run `git ls-files` to get all tracked files. Group them by directory at the configured depth. Filter out non-reviewable content:

- Lock files (`pnpm-lock.yaml`, `composer.lock`, `go.sum`, etc.)
- Binary/media files (images, fonts, compiled assets)
- Generated files (build output, `.min.js`, source maps)
- Vendored dependencies (`vendor/`, `node_modules/`)

Show the user the chunk breakdown:
```
Chunks to review:
  scripts/       — 7 files
  home/           — 12 files
  profiles/       — 3 files
  .github/        — 2 files
  (root)          — 8 files
  Total: 32 files in 5 chunks
```

## Step 3 — Handle large repos

A large repo (>500 source files or 12+ chunks) is already handled by the per-chunk split, so it MUST NOT pause to ask the user to pick focus areas — the chunking is the answer, and asking pushes a scoping decision onto someone with less information than the scan just produced. Instead:

1. Note the scale (chunk count, total files) and record it in the final Coverage section.
2. Review every chunk (Step 7). If the caller wants to narrow, they re-invoke with a directory path or `focus <area>` (Step 1).
3. **Cap each chunk's size, not just the count.** If a single chunk exceeds ~25 files (or is otherwise oversized), auto-descend one depth level or split it so no single `@agent-gadfly:codebase-reviewer` overflows its context and silently under-reviews. Record any chunk that was split or truncated in Coverage.

## Step 4 — Identify the stack

Per `<root>/core/references/stack-and-checklists.md` — the same stack-detection procedure shared with gadfly-review-local and gadfly-review-pr. A new stack is a new file in the `checklists` slot, not an edit here.

## Step 5 — Load relevant checklists

List the `checklists` slot per `<root>/core/references/slots.md`, and load every checklist whose `applies-to` matches.

## Step 6 — Gather context

1. Read the repo's written conventions per `<root>/core/references/repo-standards.md`. A whole-repo review has no base and no diff: read every standards file from the reviewed tree at `HEAD`, and treat each chunk's files as its changed files wherever that reference filters by changed paths.
2. Build a project structure overview (directory tree with descriptions)

## Step 7 — Review chunks

For each chunk, spawn `@agent-gadfly:codebase-reviewer` with:

- The list of files in the chunk
- Stack identification results
- Loaded checklist content (filtered to what's relevant for this chunk)
- Project conventions from CLAUDE.md
- The project structure overview (so the agent can cross-reference)
- Focus area filter (if specified in arguments)

Review chunks **sequentially** (not in parallel). Between chunks, report progress: "Reviewed scripts/ (2/5). 3 findings so far."

## Step 8 — Aggregate findings

After all chunks are reviewed:

1. **Merge cross-chunk observations** — if multiple agents flagged the same pattern, consolidate into one finding with all affected locations
2. **Deduplicate** — same finding in overlapping files
3. **Verify with the blind panel** — run the deduped `issue`-class findings (the Critical/Security/bug-style claims that assert a concrete defect) through the **blind verification panel** once over the aggregated set — see `<root>/core/references/verification-panel.md`. Running it after the merge means the panel never votes on duplicates. `codebase-reviewer` runs `opus`, so the panel's verifiers run `sonnet`. Architecture/consistency/design observations are judgment calls — the panel routes those to the Needs human judgment section rather than voting them. Record any dropped findings in the Coverage section.
4. **Present the report** grouped by category, with every finding written to `<root>/core/references/review-prose.md`:

```
## Codebase Review: <repo name>

Reviewed N files across M chunks.

### Critical findings
(issues that should be fixed — security, bugs, data loss risks)

### Architecture
(structural concerns, layering, separation)

### Dead code
(unused exports, unreachable paths, orphaned files)

### Consistency
(naming, patterns, error handling inconsistencies)

### Security
(hardcoded secrets, missing validation, injection vectors)

### DRY violations
(duplicated logic that should be extracted)

### Configuration
(missing defaults, env var issues)

### Test gaps
(untested critical paths)

### Needs human judgment
(architecture/design/intent observations the panel routed here rather than voting, plus any finding whose facts it could not confirm — never dropped. Each entry MUST first survive the ladder in `<root>/core/references/judgment-resolution.md`: resolve what the run can settle, put what survives to the user, and carry onward only what neither could answer)

### Coverage
(one sentence: chunks reviewed against chunks skipped. Then the gaps as bullets under a **Not exercised:** lead — including issue-class findings the verification panel dropped, with the dominant refute reason — each naming what its absence costs. No silent cuts. Name the overlay in use, with its `name` and `supports`, or `overlay: none`, and the slot files the run loaded.)

### Summary
One paragraph: overall health, top priorities, what's done well.
```

Omit empty categories (but always keep Needs human judgment and Coverage). Lead with the most impactful findings.

## Prerequisites

- `git`.
- The `codebase-reviewer` and `verifier` agents, which ship beside this skill. The reviewer runs on Opus and the verifier on Sonnet. `<root>/core/references/verification-panel-fallbacks.md` covers a missing verifier or Sonnet.

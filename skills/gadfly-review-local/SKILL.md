---
name: gadfly-review-local
version: 3.3.0 # x-release-please-version
description: >-
  Review local uncommitted or unpushed code changes — auto-detects mode (pre-commit or pre-push), identifies the stack, loads relevant checklists, and delegates to a read-only reviewer agent — or, on request, a team of role-lensed reviewers running in parallel. Trigger on: "review my changes", "review local", "check my code", "look over my branch", "review with parallel agents", "in-depth review with multiple agents / different roles", or any variant. For pull requests use /gadfly:gadfly-review-pr and for a whole repository use gadfly-review-repo; this skill targets the working tree and branch, not a PR. It reports and stops.
argument-hint: "[file path, 'staged', 'branch', or 'branch against <base>']"
---

<!-- cap: 1575 -->

# Code Review

**Bind the root first.** In Claude Code the root is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result. Then read `<root>/harnesses/<harness>/runtime.md`, where `<harness>` is `claude`, `pi`, or `codex`, for the harness you run in. A missing core or runtime file stops the review with an error that names the harness and the path. Every `<root>/…` path below resolves against this root. In Pi and Codex, every agent spawn passes the absolute path of `<root>/agents/<agent>.md` in its task.

Review local code changes against project conventions, git state, and the intent behind them. Two modes, auto-detected.

**Runs in the main thread — MUST NOT set `context: fork`.** Agents spawned inside a fork become session-level teammates rather than children, so the harness ends the fork on its final turn and their reports arrive addressed to something gone: the merge silently never runs and the run still reports success. Measured: a three-lens run delivered its lenses to disk and never merged them.

## Step 1 — Detect mode

From `$ARGUMENTS` and git state:

- **Pre-commit** — dirty tree with no mode arg, or `$ARGUMENTS` is `staged` or a file path. Input: `git diff` + `git diff --cached` (scope to the file if given).
- **Pre-push** — clean tree on a non-default branch, or `$ARGUMENTS` starts with `branch`. Base: `branch against <name>` uses `<name>` (stacked branches); otherwise the closest merge-base of `main`/`master`/`develop`. Input: `git diff <base>...HEAD` plus `git log <base>..HEAD --oneline` for intent.

**Sanity-check the resolved base.** The pre-push resolution assumes the base is behind `HEAD`. When it is *ahead*, `merge-base` returns `HEAD` itself and the review has nothing to read. After resolving the base, read both sides — `git log --oneline <base>..HEAD`, then `git log --oneline HEAD..<base>`. An empty first list means the base is wrong: look for other local refs before reporting nothing to review. **A non-empty second list** means the local base has diverged — `merge-base` still resolves cleanly while the diff carries phantom changes, measured twice, a local `main` 3 ahead/1 behind putting a CHANGELOG deletion nobody made into the brief. Say so and offer to fetch first.

Edge cases:
- Nothing to review is decided by the **resolved inputs, not the branch name**: bail only when the resolved diff is empty *and* `git status` shows no untracked source. A non-default branch with a 0-line diff against base but untracked content present is a reviewable state (the untracked files), not a clean one.
- Clean tree on main/master → there's nothing to review; say so.
- Arg is a number or starts with `pr` → reply "use /gadfly:gadfly-review-pr <number> instead"; MUST NOT proceed.
- Huge diff (>2000 lines meaningful) → MUST NOT ask the user to pick focus areas; picking is the reviewer's job. Auto-escalate to the parallel role-lensed team, which splits the diff by area — see `<root>/core/references/parallel-review.md`; say you're escalating, and note the scale in Coverage.

**Pick the path now.** A team request or a huge diff takes the team path. Anything else takes the single-reviewer path, where you orchestrate. What you read before the spawn is paid again on every later turn, so on this path:

- MUST NOT read the diff or a changed source file until the reviewer reports. Work from `git diff --stat`, file names and commit messages.
- Read only the frontmatter of a checklist or recon file, with a line limit. Pass each kept checklist, `footguns.md` and each kept recon file as an absolute path. Keep a file whose condition the stat cannot settle.
- Pass each kept recon axis to the reviewer as a task, unless it builds, installs or writes files.
- Take routing's facts that no path shows from the report, and write the raise sentence then.
- Read each reference only at the step that names it, and `parallel-review.md` only if Step 5 escalates to the team.

## Step 2 — Identify the stack & load checklists

Per `<root>/core/references/stack-and-checklists.md`, which lists the `checklists` slot. Read every `<root>` file with the Read tool, never through Bash.

## Step 3 — Gather context

1. Read the repo's written conventions per `<root>/core/references/repo-standards.md`.
2. In branch mode, read commit messages for intent.
3. Note whether changed source files have matching test changes — as context for the reviewer, not as reassurance. Tests written in the same change as the code they cover are not independent evidence that the code works.
4. Scan `git status` for untracked files that should be committed or gitignored.
5. List the `recon` slot per `<root>/core/references/slots.md`, and work every axis it keeps into the brief, on the single path as Step 1 says. A conditional axis records its outcome in Coverage, found or not.

## Step 4 — Triage with `--stat`

`git diff --stat` to see the shape. Lock files: acknowledge, don't review the contents (flag a lock change with no package change). Generated files: skip. Large moves/renames: note, review only real modifications alongside. Meaningful source files: where the effort goes.

Route the change per `<root>/core/references/routing.md`.

## Step 5 — Delegate to reviewer agent(s)

**Grounding.** List the `grounding` slot per `<root>/core/references/slots.md`, and follow each kept file's instructions before the spawn and at the merge. With no overlay set, the core has no grounding files, and this step does nothing.

**What counts as reportable.** Every reviewer prompt MUST state that only `issue (blocking)`, `issue`, `issue (non-blocking)` and `suggestion` findings are wanted, and that `note` and `nitpick` findings MUST NOT be reported at all. This is a constraint on what the review looks for, not a filter on what it returns — measured across 50 human-reviewed pull requests, a `note` corresponds to something the reviewer wrote 8.0% of the time and a `nitpick` 11.4%, against 38.6% for a blocking issue. Stating it up front raised precision 22% at no measurable cost to recall; withholding the same findings at presentation time did not.

**Single reviewer (default).** Spawn one `@agent-gadfly:reviewer`, on the model the runtime file maps to Step 4's line count, in the foreground, and MUST NOT present anything before its report returns. Give it the base and the command that prints the diff of meaningful files, the files Step 4 skipped and why, the stack, the paths and recon tasks from Step 1, the recon you worked, project conventions, commit messages (attribution stripped) for intent, the untracked files, what the grounding files supply, and a soft target of about 30 turns. MUST NOT paste what it can read by path.

**Parallel multi-role review.** When the user asks (parallel agents, multiple roles, agent team, N agents, in-depth) or the diff is large/cross-cutting, follow `<root>/core/references/parallel-review.md` for lens selection, spawning and the merge — one carve-out: its verification-panel handoff belongs to `gadfly-review-pr`, and this skill MUST NOT run it, since a human reads this output directly. The merge applies the grounding files' merge-time instructions. If you auto-escalate because the diff is large, say so.

**Escalation pass — the demotion filter's mirror.** Before presenting, re-read every finding about to be filed below `issue`-class (suggestions, notes, nitpicks, questions, thoughts) and re-price each from its consequence, never from hedging: (1) name what the mechanism does when it fires — data written wrong, money mis-charged, auth bypassed, a crash — versus display or performance only; (2) census who reaches it (call sites, jobs, users), treating a named arming condition as reachability rather than a reason to soften; (3) a demonstrated mechanism whose consequence is data, money, auth, or a reachable crash MUST be relabeled `issue` (blocking where warranted), carrying its census and arming condition in the text; (4) findings that re-read as style, taste, or truly display-only stay where they are — this pass escalates mispriced mechanisms and MUST NOT inflate ordinary suggestions. It defers to the reviewer contract on provenance: a pre-existing defect untouched by the change keeps its `note` label with the consequence stated in its text — re-pricing applies to what the change introduces or makes reachable.

## Step 6 — Present findings

First run `<root>/core/references/compression.md`, then `<root>/core/references/selection.md`, over the whole list. Group what stays by file, ordered by severity. For a parallel review this is the merged, deduped list — mark corroborated vs. solo only where the lenses shared scope; where the diff was split by file set the distinction is unavailable rather than unfavorable (see `<root>/core/references/parallel-review.md`).

MUST include three sections above the **Next:** line:

- **Needs human judgment** — intent calls and trade-offs surviving `<root>/core/references/judgment-resolution.md`'s ladder, which settles in-run whatever the repo or a command answers. "Nothing" is valid, and common.
- **Coverage** — what was and wasn't reviewed. Open with one sentence naming the lenses and how much of the diff they covered, then the gaps as bullets under a **Not exercised:** lead, each naming what its absence costs. No silent gaps. Name the overlay in use, with its `name` and `supports`, or `overlay: none`, and the slot files the run loaded. Copy Step 4's routing line whole, in a code span, or its failure.
- **Withdrawn** — what selection withdrew, one line each: the title, then its reason. "Nothing" is valid.

Write every finding and section to `<root>/core/references/review-prose.md`.

The user decides what to fix. Last comes **Next:**, one step doable in under two minutes, never an offer.

## Step 7 — After review

List the `after-review` slot per `<root>/core/references/slots.md`, and follow each kept file, such as a retrospective or a hand-off to another skill. With no overlay set, the core has no after-review files, and this step does nothing.

<!-- /cap -->

## Prerequisites

- `git`.
- The `reviewer` agent, which ships beside this skill and runs on Opus. A team review's Correctness lens asks for Fable. Where Fable is unavailable, run that lens on Opus and say so in Coverage.
- Optional: tools that the overlay's grounding and after-review files name.

---
harness: claude
agent-adapters: none
---

# Gadfly on Claude Code

Read this in Claude Code, at the first step of every gadfly skill. The skills are written in Claude Code's terms, so this file only binds the names that vary by harness.

## Root

The root is `${CLAUDE_PLUGIN_ROOT}`. Claude Code copies the whole plugin folder into its cache, so every `<root>/…` path that a skill names is inside that folder. `${CLAUDE_SKILL_DIR}` is the folder of the invoked `SKILL.md`.

## Agents

The agents ship in `<root>/agents/` and load as Claude Code agents. Each contract file is the agent's system prompt, and its frontmatter sets its tools and model. No adapter is needed, so `agent-adapters` is `none`.

| Contract | Spawn as | Mention as |
|---|---|---|
| `<root>/agents/reviewer.md` | `subagent_type: gadfly:reviewer` | `@agent-gadfly:reviewer` |
| `<root>/agents/verifier.md` | `subagent_type: gadfly:verifier` | `@agent-gadfly:verifier` |
| `<root>/agents/codebase-reviewer.md` | `subagent_type: gadfly:codebase-reviewer` | `@agent-gadfly:codebase-reviewer` |

A spawn in Claude Code does not pass the contract path, because Claude Code delivers the contract as the system prompt.

## Models

Agent models come from each contract's frontmatter: Opus for `reviewer` and `codebase-reviewer`, and Sonnet for `verifier`.

A lens's `model-tier` maps to a model:

| `model-tier` | Model |
|---|---|
| `default` | `opus` |
| `second-opinion` | `fable` |

In `gadfly-review-local`, a single reviewer for a change under 700 meaningful lines, by Step 4's routing line, runs on Sonnet: pass `model: sonnet`. At 700 lines or more, or when routing failed, it keeps its frontmatter model. Measured under 700 lines, 24 runs each: a Sonnet reviewer scored within noise of Opus (+0.012 against +0.017 F1 over the baseline) at about a third of the cost. Local review runs no verification panel, so the verifier rule below does not apply.

`gadfly-review-local` sets `model: sonnet` in its frontmatter, so its own turn runs on Sonnet whatever the session model is. Claude Code applies the value to the rest of the current turn and restores the session model at the next prompt. Measured: a Sonnet main thread cost about 31% less per run than an Opus one, at an F1 within noise. The value MUST stay an alias, not a full model ID, so that it follows the newest Sonnet. The pin covers the team path's merge too, which nobody has measured on Sonnet. It MUST NOT lower a spawned agent's model. Each agent keeps the model that its contract or its spawn names, so every spawn MUST keep naming one as this section says. An interactive session honors the key from Claude Code 2.1.259. An older one runs the turn on the session model.

Pass the tier's model as the spawn's `model`. Where Fable is unavailable, run the lens on Opus and say so in Coverage. The verifier stays on a model other than the reviewer's, as `<root>/core/references/verification-panel.md` requires.

## Mechanics

The skills name Claude Code's own tools and options directly: `run_in_background`, `isolation: worktree`, `SendMessage`, Monitor, and `AskUserQuestion`. Use them as written. The overlay variable is read with `echo "${GADFLY_OVERLAY-}"` in the Bash tool.

List a slot folder with Glob, such as `<root>/core/lenses/*.md`, and read files with Read. You SHOULD NOT reach gadfly files with a compound shell command, such as `R=…; cat $R/…`: outside the working folder it needs approval, and a run with no one to approve denies it.

When you write your own git command against the repository under review, run it as one plain command per Bash call, from the working folder, such as `git diff base...HEAD`. MUST NOT wrap it in `cd`, a shell variable, `&&`, or `git -C <path>`. A run with no one to approve denies those forms, and then neither you nor the reviewer reads the diff. Measured: 7 of 48 headless Sonnet runs reviewed nothing for this reason, and Opus, which wrote plain commands, lost none.

A probe of a headless run with no one to approve (2026-11-06, one config) observed these forms run without asking: `git log`, `git diff` with `--stat` or a pathspec, `git show`, `git status`, `git merge-base`, `git ls-files --cached --ignored --exclude-standard`, and `git grep -n`. It observed these denied: `git rev-list`, `git ls-tree`, `git check-ignore`, `git grep -n -A8`, and `echo` of a variable. Prefer the allowed forms. For lines around a match, use the Grep tool. Another config MAY decide differently. **A denied Bash call MUST NOT end the review.** Use an allowed form or the Read, Grep, and Glob tools, and name in Coverage what stayed unread. If the overlay read is denied, the overlay is unknown, not absent: record `overlay: not resolved`, review with the core alone, and say in Coverage that overlay material may be missing. This is the one overlay failure that does not stop the review, because a run with no one to approve cannot resolve it. Measured: every one of 48 headless Opus runs hit a denial and kept going, and Sonnet runs that stopped at the first denial reviewed nothing.

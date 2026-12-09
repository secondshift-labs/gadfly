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

In `gadfly-review-local`, a single reviewer for a change under 700 meaningful lines, by Step 4's routing line, runs on Sonnet: pass `model: sonnet`. So does each lens of a team that routing alone dispatched, but only under 700 meaningful lines, in place of its tier's model, so that a routed pre-push review does not cost a Fable run at every push. A team that the user asked for, or that the huge-diff threshold started, keeps the tier models. A `model.<tier>:` line from the resolve command wins over Sonnet. At 700 lines or more, or when routing failed, a single reviewer keeps its frontmatter model and a lens keeps its tier's model. Measured under 700 lines, 24 runs each: a Sonnet reviewer scored within noise of Opus (+0.012 against +0.017 F1 over the baseline) at about a third of the cost. Local review runs no verification panel, so the verifier rule below does not apply.

Pass the tier's model as the spawn's `model`. A `model.<tier>:` line that the resolve command printed, which the settings or a flavor set, wins over the table. One exception: a line that names the verifier's model is not used, because the verifier MUST stay on another model than the reviewer's. Keep the table's model for that tier, and say so in Coverage. Where Fable is unavailable, run the lens on Opus and say so in Coverage. The verifier stays on a model other than the reviewer's, as `<core>/references/verification-panel.md` requires.

## Mechanics

The skills name Claude Code's own tools and options directly: `run_in_background`, `isolation: worktree`, `SendMessage`, Monitor, and `AskUserQuestion`. Use them as written.

List a slot folder with Glob, such as `<core>/lenses/*.md`, and read files with Read. With a flavor on top, `<core>` is a folder under `~/.local/state/gadfly/resolved`: take a slot's files from the `manifest.json` in the folder above `<core>`, as the slot procedure says, and read each with Read, which the skill's `allowed-tools` grants there. You SHOULD NOT reach gadfly files with a compound shell command, such as `R=…; cat $R/…`: outside the working folder it needs approval, and a run with no one to approve denies it.

When you write your own git command against the repository under review, run it as one plain command per Bash call, from the working folder, such as `git diff base...HEAD`. MUST NOT wrap it in `cd`, a shell variable, `&&`, or `git -C <path>`. A run with no one to approve denies those forms, and then neither you nor the reviewer reads the diff. Measured: 7 of 48 headless Sonnet runs reviewed nothing for this reason, and Opus, which wrote plain commands, lost none.

A probe of a headless run with no one to approve (2026-11-06, one config) observed these forms run without asking: `git log`, `git diff` with `--stat` or a pathspec, `git show`, `git status`, `git merge-base`, `git ls-files --cached --ignored --exclude-standard`, and `git grep -n`. It observed these denied: `git rev-list`, `git ls-tree`, `git check-ignore`, `git grep -n -A8`, and `echo` of a variable. Prefer the allowed forms. For lines around a match, use the Grep tool. Another config MAY decide differently. **A denied Bash call MUST NOT end the review.** Use an allowed form or the Read, Grep, and Glob tools, and name in Coverage what stayed unread. The one exception is the resolve command of the skill's first step, which the skill's `allowed-tools` grants: when it is denied all the same, or fails, stop the review with its error. A review MUST NOT run on the default flavor because the flavor could not be resolved. Measured, for every other call: every one of 48 headless Opus runs hit a denial and kept going, and Sonnet runs that stopped at the first denial reviewed nothing.

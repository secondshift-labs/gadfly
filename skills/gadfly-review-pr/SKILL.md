---
name: gadfly-review-pr
version: 3.4.0 # x-release-please-version
description: >-
  Review a pull request, fanning out to a team of role-lensed reviewers when the user asks or the diff warrants it, and prepare the verified findings as a local loupe draft that the user reviews and publishes from their own terminal — this skill never posts to GitHub itself. Trigger on: "review pr 123", "gadfly-review-pr 456", "check pr 789", "review the PR with multiple agents", "in-depth PR review", "answer the loupe feedback on pr 123", or any variant. For uncommitted or unpushed changes use gadfly-review-local; for a whole codebase use gadfly-review-repo — this skill targets a PR. To review several PRs at once, one agent each, use gadfly-review-batch, which drives this skill per PR. Also trigger when a spawned PR-reviewer agent finishes and its findings still need verifying and reporting — never hand reviewer findings to GitHub or loupe without this skill in context.
argument-hint: "<PR number or URL — run from inside a local clone> [--force]"
allowed-tools:
  - Bash(gadfly skills get gadfly-review-pr)
---

# PR Review

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before anything else, and then follow it:

```sh
gadfly skills get gadfly-review-pr
```

- The guide's last line starts with `<!-- end of the guide`. Without that line the output was cut short, and you MUST read the rest before you act.
- You MUST NOT work from memory of an earlier run, because the guide changes with the program.
- If `gadfly` is not on `PATH`, or does not know `skills get`, read `guide.md` beside this SKILL.md instead. It is the copy that was installed with this file, and it has no such last line. Coverage MUST say that gadfly was not found.

## The values that the guide names

Only this file can give them. Bind each one before you read the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. They are the text that followed this skill's name, between these brackets, and can be empty: [$ARGUMENTS]
- **The root.** The guide writes `<root>`. In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result.
- **The skill's folder.** It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`. A path in the guide that starts with `references/` or `scripts/` is in it. The guide also writes it as `CLAUDE_SKILL_DIR` in braces after a dollar sign.

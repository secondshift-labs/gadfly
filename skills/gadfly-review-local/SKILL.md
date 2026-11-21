---
name: gadfly-review-local
version: 3.4.0 # x-release-please-version
description: >-
  Review local uncommitted or unpushed code changes — auto-detects mode (pre-commit or pre-push), identifies the stack, loads relevant checklists, and delegates to a read-only reviewer agent — or, on request, a team of role-lensed reviewers running in parallel. Trigger on: "review my changes", "review local", "check my code", "look over my branch", "review with parallel agents", "in-depth review with multiple agents / different roles", or any variant. For pull requests use /gadfly:gadfly-review-pr and for a whole repository use gadfly-review-repo; this skill targets the working tree and branch, not a PR. It reports and stops.
argument-hint: "[file path, 'staged', 'branch', or 'branch against <base>']"
allowed-tools:
  - Bash(gadfly skills get gadfly-review-local)
---

# Code Review

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before anything else, and then follow it:

```sh
gadfly skills get gadfly-review-local
```

- The guide's last line starts with `<!-- end of the guide`. Without that line the output was cut short, and you MUST read the rest before you act.
- You MUST NOT work from memory of an earlier run, because the guide changes with the program.
- If `gadfly` is not on `PATH`, or does not know `skills get`, read `guide.md` beside this SKILL.md instead. It is the copy that was installed with this file, and it has no such last line. Coverage MUST say that gadfly was not found.

## The values that the guide names

Only this file can give them. Bind each one before you read the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. They are the text that followed this skill's name, between these brackets, and can be empty: [$ARGUMENTS]
- **The root.** The guide writes `<root>`. In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result.

---
name: gadfly-review-repo
version: 3.4.0 # x-release-please-version
description: >-
  Review an entire codebase in directory-based chunks. Identifies the stack, loads relevant checklists, and delegates to the codebase-reviewer agent per chunk. Aggregates findings into a structured report. Trigger on: "review codebase", "review everything", "codebase review", "review this repo", "review the whole thing", or any variant. For uncommitted or branch changes use gadfly-review-local; for a PR use /gadfly:gadfly-review-pr — this skill reviews the whole codebase, not a diff.
argument-hint: "[directory path, 'depth=N', or 'focus <area>']"
allowed-tools:
  - Bash(gadfly skills get gadfly-review-repo)
---

# Codebase Review

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before anything else, and then follow it:

```sh
gadfly skills get gadfly-review-repo
```

- The guide's last line starts with `<!-- end of the guide`. Without that line the output was cut short, and you MUST read the rest before you act.
- You MUST NOT work from memory of an earlier run, because the guide changes with the program.
- If `gadfly` is not on `PATH`, or does not know `skills get`, read `guide.md` beside this SKILL.md instead. It is the copy that was installed with this file, and it has no such last line. Coverage MUST say that gadfly was not found.

## The values that the guide names

Only this file can give them. Bind each one before you read the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. They are the text that followed this skill's name, between these brackets, and can be empty: [$ARGUMENTS]
- **The root.** The guide writes `<root>`. In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result.

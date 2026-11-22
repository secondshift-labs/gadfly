---
name: gadfly-review-repo
version: 3.4.0 # x-release-please-version
description: >-
  Review an entire codebase in directory-based chunks. Identifies the stack, loads relevant checklists, and delegates to the codebase-reviewer agent per chunk. Aggregates findings into a structured report. Trigger on: "review codebase", "review everything", "codebase review", "review this repo", "review the whole thing", or any variant. For uncommitted or branch changes use gadfly-review-local; for a PR use /gadfly:gadfly-review-pr — this skill reviews the whole codebase, not a diff.
argument-hint: "[directory path, 'depth=N', or 'focus <area>']"
allowed-tools:
  - Bash(gadfly skills get gadfly-review-repo)
  - Bash(gadfly method resolve *)
  - Read(~/.local/state/gadfly/resolved/**)
---

# Codebase Review

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before you do anything else for this skill, and then follow it:

```sh
gadfly skills get gadfly-review-repo
```

- The output starts with a line that starts with `<!-- start of the guide`, and ends with one that starts with `<!-- end of the guide`. If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act: from the file where the harness kept the whole output, or by printing the guide again in pieces.
- You MUST NOT work from memory of an earlier run, or from a copy of the guide in the plugin's folders. The guide is what the program prints, and it changes with the program.
- If `gadfly` is not on `PATH`, stop, and print the command that installs it: `gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh`.
- If the command fails for any other reason, stop, and print its error. A `gadfly` that does not know `skills get` is too old: say that `gadfly update` brings a version that does.

## The values that the guide names

Only this file can give them. Bind each one before you act on the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. In Claude Code they are between these brackets, and can be empty: [$ARGUMENTS]. Elsewhere they are the text that followed this skill's name.
- **The root.** The guide writes `<root>`. In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result.

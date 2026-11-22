---
name: gadfly-review-local
version: 3.4.0 # x-release-please-version
description: >-
  Review local uncommitted or unpushed code changes — auto-detects mode (pre-commit or pre-push), identifies the stack, loads relevant checklists, and delegates to a read-only reviewer agent — or, on request, a team of role-lensed reviewers running in parallel. Trigger on: "review my changes", "review local", "check my code", "look over my branch", "review with parallel agents", "in-depth review with multiple agents / different roles", or any variant. For pull requests use /gadfly:gadfly-review-pr and for a whole repository use gadfly-review-repo; this skill targets the working tree and branch, not a PR. It reports and stops.
argument-hint: "[file path, 'staged', 'branch', or 'branch against <base>']"
allowed-tools:
  - Bash(gadfly skills get gadfly-review-local)
  - Bash(gadfly method resolve *)
  - Read(~/.local/state/gadfly/resolved/**)
---

# Code Review

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before you do anything else for this skill, and then follow it:

```sh
gadfly skills get gadfly-review-local
```

- The output starts with a line that starts with `<!-- start of the guide`, and ends with one that starts with `<!-- end of the guide`. If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act: from the file where the harness kept the whole output, or by printing the guide again in pieces.
- You MUST NOT work from memory of an earlier run, or from a copy of the guide in the plugin's folders. The guide is what the program prints, and it changes with the program.
- If `gadfly` is not on `PATH`, stop, and print the command that installs it: `gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh`.
- If the command fails for any other reason, stop, and print its error. A `gadfly` that does not know `skills get` is too old: say that `gadfly update` brings a version that does.

## The values that the guide names

Only this file can give them. Bind each one before you act on the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. In Claude Code they are between these brackets, and can be empty: [$ARGUMENTS]. Elsewhere they are the text that followed this skill's name.
- **The root.** The guide writes `<root>`. In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result.

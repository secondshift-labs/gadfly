---
name: gadfly-review-pr
version: 3.4.0 # x-release-please-version
description: >-
  Review a pull request, fanning out to a team of role-lensed reviewers when the user asks or the diff warrants it, and prepare the verified findings as a local loupe draft that the user reviews and publishes from their own terminal — this skill never posts to GitHub itself. Trigger on: "review pr 123", "gadfly-review-pr 456", "check pr 789", "review the PR with multiple agents", "in-depth PR review", "answer the loupe feedback on pr 123", or any variant. For uncommitted or unpushed changes use gadfly-review-local; for a whole codebase use gadfly-review-repo — this skill targets a PR. To review several PRs at once, one agent each, use gadfly-review-batch, which drives this skill per PR. Also trigger when a spawned PR-reviewer agent finishes and its findings still need verifying and reporting — never hand reviewer findings to GitHub or loupe without this skill in context.
argument-hint: "<PR number or URL — run from inside a local clone> [--force]"
allowed-tools:
  - Bash(gadfly skills get gadfly-review-pr)
  - Bash(gadfly method resolve *)
  - Read(~/.local/state/gadfly/resolved/**)
---

# PR Review

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before you do anything else for this skill, and then follow it:

```sh
gadfly skills get gadfly-review-pr
```

- The output starts with a line that starts with `<!-- start of the guide`, and ends with one that starts with `<!-- end of the guide`. If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act: from the file where the harness kept the whole output, or by printing the guide again in pieces.
- You MUST NOT work from memory of an earlier run, or from a copy of the guide in the plugin's folders. The guide is what the program prints, and it changes with the program.
- If `gadfly` is not on `PATH`, stop, and print the command that installs it: `gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh`.
- If the command fails for any other reason, stop, and print its error. A `gadfly` that does not know `skills get` is too old: say that `gadfly update` brings a version that does.

## The values that the guide names

Only this file can give them. Bind each one before you act on the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. In Claude Code they are between these brackets, and can be empty: [$ARGUMENTS]. Elsewhere they are the text that followed this skill's name.
- **The root.** The guide writes `<root>`. In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result.
- **The skill's folder.** It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`. A path in the guide that starts with `references/` or `scripts/` is in it.

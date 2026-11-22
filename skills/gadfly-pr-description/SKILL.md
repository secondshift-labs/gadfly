---
name: gadfly-pr-description
version: 3.4.0 # x-release-please-version
description: >-
  Author or refresh a GitHub pull-request description in a house style — a short body for a reader who stops early, with steps to test it. Not an exhaustive changelog. Verifies every claim against the PR's real diff first, and scopes to what the PR actually contains (the remote head ref), not the local branch. Trigger on: "write a PR description", "update the PR body", "is the PR description up to date", "describe this PR", "refresh the description on #123", or any variant. It owns the body text only and creates no pull request, and it works on already-open PRs too.
argument-hint: "[PR number, or empty to detect from the current branch]"
allowed-tools:
  - Bash(gadfly skills get gadfly-pr-description)
---

# PR Description

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before you do anything else for this skill, and then follow it:

```sh
gadfly skills get gadfly-pr-description
```

- The output starts with a line that starts with `<!-- start of the guide`, and ends with one that starts with `<!-- end of the guide`. If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act: from the file where the harness kept the whole output, or by printing the guide again in pieces.
- You MUST NOT work from memory of an earlier run, or from the `guide.md` beside this SKILL.md, which is the source that the program was built from and can be another version. The guide is what the program prints.
- If `gadfly` is not on `PATH`, stop, and print the command that installs it: `gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh`.
- If the command fails for any other reason, stop, and print its error. A `gadfly` that does not know `skills get` is too old: say that `gadfly update` brings a version that does.

## The values that the guide names

Only this file can give them. Bind each one before you act on the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. In Claude Code they are between these brackets, and can be empty: [$ARGUMENTS]. Elsewhere they are the text that followed this skill's name.

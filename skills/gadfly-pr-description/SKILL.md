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

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before anything else, and then follow it:

```sh
gadfly skills get gadfly-pr-description
```

- The guide's last line starts with `<!-- end of the guide`. Without that line the output was cut short, and you MUST read the rest before you act.
- You MUST NOT work from memory of an earlier run, because the guide changes with the program.
- If `gadfly` is not on `PATH`, or does not know `skills get`, read `guide.md` beside this SKILL.md instead. It is the copy that was installed with this file, and it has no such last line. Say so in one line when you report.

## The values that the guide names

Only this file can give them. Bind each one before you read the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. They are the text that followed this skill's name, between these brackets, and can be empty: [$ARGUMENTS]

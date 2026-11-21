---
name: gadfly-pr-queue
version: 3.4.0 # x-release-please-version
description: >-
  Answer the two pull-request questions you ask every morning: which org PRs are waiting on your review (and whether anything actually changed since the last time you looked at each one), and which of your own open PRs need something from you right now. Classifies each PR from one batched GitHub GraphQL call plus deterministic rules — never-reviewed, changed-since-your-review, blocked on the author, team-only — and flags your own PRs that are ready to merge, sitting on an unresponsive reviewer, blocked, failing CI, or conflicted. Trigger on: "what's waiting on my review", "what PRs am I blocking", "my review queue", "what do I need to do on my PRs", "what's the status of my PRs", "morning PR sweep", "anything new on the PRs I reviewed", or any variant. Reports and stops — it writes nothing to GitHub, and it is the queue-level view: acting on any single PR it names, or sweeping wider than PRs, belongs to whatever skill owns that.
allowed-tools:
  - Bash(gadfly skills get gadfly-pr-queue)
  - Bash(gadfly queue preflight)
  - Bash(gadfly queue)
  - Bash(gadfly queue requested)
  - Bash(gadfly queue mine)
---

# PR queue

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before anything else, and then follow it:

```sh
gadfly skills get gadfly-pr-queue
```

- The guide's last line starts with `<!-- end of the guide`. Without that line the output was cut short, and you MUST read the rest before you act.
- You MUST NOT work from memory of an earlier run, because the guide changes with the program.
- If `gadfly` is not on `PATH`, stop, and print the command that installs it: `gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh`.
- If `gadfly` does not know `skills get`, stop, and say that `gadfly update` brings a version that does.

## The values that the guide names

Only this file can give them. Bind each one before you read the guide.

- **The skill's folder.** It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`. A path in the guide that starts with `references/` or `scripts/` is in it.

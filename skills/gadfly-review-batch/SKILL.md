---
name: gadfly-review-batch
version: 3.4.0 # x-release-please-version
description: >-
  Launch PR reviews as background agents — one Orca worktree and agent terminal per PR — after working out how the PRs interact, so a review of one PR in a stack stops re-reporting the PR beneath it. Works for one PR or a dozen. Trigger on: "kick off this PR", "launch a review for 802", "review it in its own agent", "review these PRs", "kick off reviews for 795 796 800", "batch review", "fan out reviews in Orca", "review my whole review queue", "sweep my review queue", "review the never-reviewed PRs" — anything asking for a review to run somewhere else rather than here in this session. To review a PR inline in this conversation instead, use gadfly-review-pr, which this skill drives once per PR. Dispatch only: it launches the agents, reports which worktree each one is in, and stops. A sweep then closes its own idle tab. It does not supervise them, relay their questions, or report their findings. Never publishes, never merges.
argument-hint: "sweep [--max N] [--dry-run] | <PR refs — numbers, owner/repo#N, or URLs> [--max N] [--neighbors repo,...] [--force] [--review-cmd <cmd>]"
allowed-tools:
  - Bash(gadfly skills get gadfly-review-batch)
---

# Batch PR Review

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before anything else, and then follow it:

```sh
gadfly skills get gadfly-review-batch
```

- The guide's last line starts with `<!-- end of the guide`. Without that line the output was cut short, and you MUST read the rest before you act.
- You MUST NOT work from memory of an earlier run, because the guide changes with the program.
- If `gadfly` is not on `PATH`, or does not know `skills get`, read `guide.md` beside this SKILL.md instead. It is the copy that was installed with this file, and it has no such last line. Say so in one line when you report the launch.

## The values that the guide names

Only this file can give them. Bind each one before you read the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. They are the text that followed this skill's name, between these brackets, and can be empty: [$ARGUMENTS]
- **The root.** The guide writes `<root>`. In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result.
- **The skill's folder.** It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`. A path in the guide that starts with `references/` or `scripts/` is in it.

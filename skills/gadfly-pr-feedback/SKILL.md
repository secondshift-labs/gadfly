---
name: gadfly-pr-feedback
version: 3.4.0 # x-release-please-version
description: >-
  Work through code-review feedback on a GitHub pull request end-to-end: fetch the outstanding feedback from all three channels — the unresolved inline threads, the review bodies, and the top-level comments a clean review posts instead of a review — triage which ones genuinely need a code fix vs. a reply-and-resolve (stale, by-design, or won't-fix), get your sign-off on that triage BEFORE changing anything, then apply the approved fixes, commit, push (with a confirm), and reply + resolve the threads. Use whenever you want to address, respond to, action, or clean up review comments on your own PR: "address the PR feedback", "handle the review comments on #123", "go through the PR comments and fix what's needed", "resolve the review threads", "respond to the bot comments on my PR". This is the inverse of /gadfly-review-pr, if installed (which critiques someone else's PR) — this acts on the critique of yours.
argument-hint: "[PR number, URL, or blank for the current branch's PR]"
allowed-tools:
  - Bash(gadfly skills get gadfly-pr-feedback)
---

# PR Feedback

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before anything else, and then follow it:

```sh
gadfly skills get gadfly-pr-feedback
```

- The guide's last line starts with `<!-- end of the guide`. Without that line the output was cut short, and you MUST read the rest before you act.
- You MUST NOT work from memory of an earlier run, because the guide changes with the program.
- If `gadfly` is not on `PATH`, or does not know `skills get`, read `guide.md` beside this SKILL.md instead. It is the copy that was installed with this file, and it has no such last line. Say so in one line when you report.

## The values that the guide names

Only this file can give them. Bind each one before you read the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. They are the text that followed this skill's name, between these brackets, and can be empty: [$ARGUMENTS]
- **The skill's folder.** It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`. The guide also writes it as `CLAUDE_SKILL_DIR` in braces after a dollar sign.

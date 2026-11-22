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

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before you do anything else for this skill, and then follow it:

```sh
gadfly skills get gadfly-pr-feedback
```

- The output starts with a line that starts with `<!-- start of the guide`, and ends with one that starts with `<!-- end of the guide`. If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act: from the file where the harness kept the whole output, or by printing the guide again in pieces.
- You MUST NOT work from memory of an earlier run, or from the `guide.md` beside this SKILL.md, which is the source that the program was built from and can be another version. The guide is what the program prints.
- If `gadfly` is not on `PATH`, stop, and print the command that installs it: `gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh`.
- If the command fails for any other reason, stop, and print its error. A `gadfly` that does not know `skills get` is too old: say that `gadfly update` brings a version that does.

## The values that the guide names

Only this file can give them. Bind each one before you act on the guide.

- **The arguments.** The guide writes `ARGUMENTS` after a dollar sign. In Claude Code they are between these brackets, and can be empty: [$ARGUMENTS]. Elsewhere they are the text that followed this skill's name.
- **The skill's folder.** It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`. A path in the guide that starts with `references/` or `scripts/` is in it.

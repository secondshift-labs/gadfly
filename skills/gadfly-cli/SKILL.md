---
name: gadfly-cli
version: 4.1.0 # x-release-please-version
description: >-
  Operate the `gadfly` command-line program itself, and look up what any of its commands does: `gadfly doctor` to check what a machine is missing, `gadfly settings` to read or change a setting, `gadfly flavor` to see and check a team's flavor and its overrides, `gadfly extension` to register a program that extends gadfly, `gadfly update`, `gadfly completion`, `gadfly queue`, `gadfly batch`, `gadfly sweep`, `gadfly skills` and `gadfly method resolve`, each with its flags, its output and its exit statuses. Trigger on: "set up gadfly", "is gadfly installed right", "what does gadfly doctor say", "why does gadfly doctor show a gap", "change the gadfly setting", "set my orgs for gadfly", "update gadfly", "how do I use the gadfly command", "what does gadfly sweep --check do", or any question about a gadfly command, flag, setting or exit status. This is the reference for the command, and it reviews nothing: to review code use gadfly-review-local, gadfly-review-pr or gadfly-review-repo, to see the review queue use gadfly-pr-queue, and to launch reviews as background agents, or to run a sweep of the review queue, use gadfly-review-batch. The Orca bot that runs the sweep moved to orca-bots, and this guide says where.
allowed-tools:
  - Bash(gadfly skills get gadfly-cli)
  - Bash(gadfly --help)
  - Bash(gadfly --version)
  - Bash(gadfly doctor)
  - Bash(gadfly settings)
  - Bash(gadfly settings --format json)
  - Bash(gadfly flavor)
  - Bash(gadfly flavor check)
  - Bash(gadfly extension list)
  - Bash(gadfly skills list)
---

# The gadfly command

This file is a stub. The guide for this skill is in the `gadfly` program, which prints the guide of its own version. You MUST load the guide before you do anything else for this skill, and then follow it:

```sh
gadfly skills get gadfly-cli
```

- The output starts with a line that starts with `<!-- start of the guide`, and ends with one that starts with `<!-- end of the guide`. If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act: from the file where the harness kept the whole output, or by printing the guide again in pieces.
- You MUST NOT work from memory of an earlier run, or from a copy of the guide in the plugin's folders. The guide is what the program prints, and it changes with the program.
- If `gadfly` is not on `PATH`, stop, and print the command that installs it: `curl -fsSL https://secondshift-labs.github.io/gadfly/install.sh | sh`.
- If the command fails for any other reason, stop, and print its error. A `gadfly` that does not know `skills get` is too old: say that `gadfly update` brings a version that does.

## The values that the guide names

Only this file can give them. Bind each one before you act on the guide.

- **The root.** The guide writes `<root>`. In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath "<folder of this SKILL.md>/../.."` and use the result.

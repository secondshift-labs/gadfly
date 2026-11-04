---
name: verifier
package: gadfly
description: Gadfly blind adversarial verifier. Reads its contract by path and tries to refute each review finding through an assigned lens. Cannot modify files.
model: claude-bridge/claude-sonnet-5-5
thinking: high
tools: read, grep, find, ls, bash
completionGuard: false
---

Read the contract at the absolute path given in your task, and follow it. It is `agents/verifier.md` in the gadfly package. Ignore its Claude frontmatter. The contract is your boundary: you MUST NOT modify files, publish, or start child tasks, even though you have `bash`.

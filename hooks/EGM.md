# The plugin's hooks

## Overview

This folder holds the hooks that the plugin gives Claude Code. There is one: [deny-github-writes.sh](./deny-github-writes.sh), which keeps gadfly's agents from writing to GitHub. [hooks.json](./hooks.json) tells Claude Code to run it before each call of the Bash tool. Pi and Codex load no hook from here.

A reviewer finds problems and reports them. The skill files the findings into loupe from the main session, and the person publishes. An agent that posts a comment, merges, pushes or publishes has left that order, so the hook refuses the commands that would do so. It is a second guard: each agent's contract already forbids them.

## Interface

- **Input.** One JSON object on stdin, as Claude Code hands a `PreToolUse` hook: `tool_input.command` is the command, and `agent_type` is `<plugin>:<agent>` inside an agent's run. The main session's input has no `agent_type`. `CLAUDE_PLUGIN_ROOT` names the plugin's folder. `[deny-github-writes.sh:agent]` `[deny-github-writes.sh:cmd]`
- **Output.** To deny, one JSON object on stdout whose `hookSpecificOutput` has `hookEventName` `PreToolUse`, `permissionDecision` `deny`, and a `permissionDecisionReason` that says what to do in place of the command. To allow, nothing. The exit status is 0 either way. `[deny-github-writes.sh:deny]`
- **`hooks.json`** registers the script for the matcher `Bash`, with a time limit of 10 seconds. `[hooks.json:PreToolUse]`

## Invariants

- **It acts only inside this plugin's `reviewer`, `verifier` and `codebase-reviewer`.** The plugin's name is read from `.claude-plugin/plugin.json` under `CLAUDE_PLUGIN_ROOT`, so a plugin under another name keeps the guard. Every other caller is allowed everything: the main session, where the person publishes, and any other agent. `[deny-github-writes.sh:plugin]` `[tests/deny_github_writes_test.py:Allowed]`
- **A path or a lookup in front of a program is folded away first:** `/opt/homebrew/bin/gh` and `$(which gh)` are read as `gh`, and so for `git` and `loupe`. `[deny-github-writes.sh:cmd]`
- **A command counts where its name stands at the start of the line, or after a space, `;`, `&`, `|` or `(`,** so a compound command is covered. `[deny-github-writes.sh:start]`
- **A flag between the words of a command is seen through.** `gh -R owner/name pr merge 7` and `gh pr --repo=owner/name merge 7` are `gh pr merge`. A flag is a word that starts with a dash, and `-R` and `--repo` take the next word. git's global options are read the same way. A word can hold a text in quotes with spaces in it. A value that follows its flag at once is read too: `-XDELETE`, `-fbody=hi`. So is a short flag behind `-i` in one word, as gh reads it: `-if body=hi`, `-iXPOST`. `[deny-github-writes.sh:flags]` `[deny-github-writes.sh:gitflags]` `[tests/deny_github_writes_test.py:DeniedInsideAnAgent]`
- **The rules of `gh api` judge one simple command at a time:** the text between two of `;`, `&`, `|` and a line's end that stand outside quotes. A text in quotes that runs over lines is one text. So a flag of another program on the same line, such as `-f` of `rm` or `-F` of `grep`, is no field of the call, a GET of one call excuses no field of another, and a GraphQL query beside a call of another endpoint is judged on its own. A part that the split cut off a call would not be judged with the call, so the split reads the command as a shell does in four more ways: a comment runs to its line's end, also where that line ends in a backslash; a backslash at the end of any other line joins the next one; the `&` and the `|` of a redirect, as in `2>&1` and `>|`, end no command; and where a quote is still open at the command's end, as after an apostrophe in a here-document, the whole command is one part. It is one part too where `awk` cannot run. A GET excuses the fields of a part that holds one call of `gh api`, and of no part that holds more, so that after such a fall back the GET of one call excuses no field of another. `[deny-github-writes.sh:parts]` `[tests/deny_github_writes_test.py:Allowed]`
- **A call is a GraphQL one when `graphql` is its first word after `api` and its flags,** and the pattern that says so takes nothing on trust, because a wrong yes would let a write of another endpoint pass: a word is read whole, with its quotes closed, a flag that takes a value takes it, and only the flags of `gh api` that are known to take none stand alone. The word in a header, a field or a filter makes no call a GraphQL one, and a call that the pattern cannot read is judged as a call of another endpoint. `[deny-github-writes.sh:graphqlcall]` `[deny-github-writes.sh:apiflags]` `[deny-github-writes.sh:word]`
- **A backslash at a line's end joins the next line,** so a command over two lines is read as one. `[deny-github-writes.sh:cmd]`
- **It denies these:**
  - of `gh pr`: `review`, `comment`, `merge`, `edit`, `close`, `ready`, `reopen`, `create`, `checkout`, `update-branch`, `lock`, `unlock` and `revert`;
  - of `gh issue`: `comment`, `create`, `close`, `edit`, `delete`, `reopen`, `lock`, `unlock`, `pin`, `unpin`, `transfer` and `develop`; of `gh release`: `create`, `delete`, `edit`, `upload` and `delete-asset`; of `gh workflow`: `run`, `enable` and `disable`; of `gh run`: `rerun`, `cancel` and `delete`; of `gh repo`: `create`, `delete`, `edit`, `rename`, `archive`, `unarchive`, `fork` and `sync`; of `gh label`: `create`, `edit`, `delete` and `clone`; of `gh secret` and `gh variable`: `set` and `delete`; of `gh gist`: `create`, `edit` and `delete`;
  - `gh api` with the method POST, PUT, PATCH or DELETE; `gh api graphql` with the word `mutation`, with `--input`, or with a query from a file (`query=@<file>`), because a mutation in a file cannot be read here; and any other `gh api` with a body field (`-f`, `-F`, `--field`, `--raw-field` or `--input`) and no explicit GET, because a body field makes `gh api` send a POST. The word `mutation` is looked for in the whole command, because a query can stand in a variable that another part of the line sets;
  - `git push`, with any global options before `push`;
  - `loupe publish` and `loupe review`.

  `[deny-github-writes.sh:deny]` `[tests/deny_github_writes_test.py:DeniedInsideAnAgent]`
- **A read is allowed:** `gh pr view`, `gh pr diff`, a plain `gh api` GET, a GraphQL query, `git fetch`, `loupe show`. `[tests/deny_github_writes_test.py:Allowed]`
- **When it cannot run, it says so on stderr and allows the call:** `jq` is missing, the input is not JSON, or the plugin's name cannot be read from the manifest. A pass with no word would look like a check that ran. So a missing `jq` or `bash` turns the guard off and stops no review, which is why `gadfly doctor` notes a missing `bash` for the review skills. `[deny-github-writes.sh:notice]` `[tests/deny_github_writes_test.py:WhenItCannotRun]`

## Side Effects

- It starts `jq`, `sed`, `grep` and `awk`, reads the plugin's manifest, and writes nothing.

## Known limits

- A command that is built at run time is not seen: `sh -c '<a write>'`, a write behind `xargs`, a program's name in a variable, and a field or a method of `gh api` in a variable. The agents' contracts forbid the writes themselves.
- It guards the three agents and not the main session, also where nobody watches that session, as in a review that `gadfly batch launch` started.

## Verification

- Run: `mise run check` from the repository root, or `python3 -m unittest tests/deny_github_writes_test.py`. The check also runs `shellcheck` on the script.
- The tests start the script as Claude Code does, with its input on stdin. Nobody has yet watched it deny a call inside a real agent's run of this plugin: a trial showed the `agent_type` field there, with the fork's copy of this script.

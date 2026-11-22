---
harness: pi
agent-adapters: harnesses/pi/agents/<agent>.md
---

# Gadfly on Pi

Read this only in Pi. Keep every review, evidence, severity, panel, reconciliation, and loupe rule in the invoking skill. This reference replaces Claude execution mechanics only. Agents come from the `pi-subagents` package, which MUST be installed.

## Paths and tools

| Claude mechanic | Pi mapping |
|---|---|
| `${CLAUDE_PLUGIN_ROOT}` | the root that the skill's first step bound: the real path of the invoked `SKILL.md`'s grandparent folder |
| `${CLAUDE_SKILL_DIR}` | the absolute folder of the invoked `SKILL.md`. The PR skill's `SKILL_VERSION` read needs it. |
| `$ARGUMENTS` | the invocation text |
| Read, Grep, Glob, Bash | Pi's `read`, `grep`, `find`, `ls`, and `bash` tools |
| `AskUserQuestion` | a plain question in chat. A headless run is unattended: apply the skill's unattended defaults. |
| `run_in_background`, Monitor during a loupe wait | bounded `loupe wait` calls. Handle each call's actual exit status. |

Optional absent integrations, such as the `humanizer` skill or an MCP server, MUST be reported as unavailable, not invented. A failed prerequisite produces an explicit incomplete review, never an empty successful draft.

## Agents

The package registers one adapter per contract, so each agent's name is `gadfly.<agent>`. Each adapter tells the child to read its contract by path.

| Skill names | Pi agent | Contract |
|---|---|---|
| `@agent-gadfly:reviewer` | `gadfly.reviewer` | `<root>/agents/reviewer.md` |
| `@agent-gadfly:verifier` | `gadfly.verifier` | `<root>/agents/verifier.md` |
| `@agent-gadfly:codebase-reviewer` | `gadfly.codebase-reviewer` | `<root>/agents/codebase-reviewer.md` |

Spawn each one in `pi-subagents` single mode with a fresh context. Write the full brief to a private temporary folder outside the reviewed repo. The task MUST give the absolute path of the brief and the absolute path of the contract, and tell the child to read both completely before it starts. The child does not inherit this conversation, so pass concrete paths, never a reference to this chat. Run parallel lenses and the three-verifier panel in `pi-subagents` parallel mode, at most three at a time.

The adapters give the children `bash`, which `git` and `gh` need. Pi has no `disallowedTools`, so the contract's read-only rule is the boundary, as it is in Codex.

## Models

Under the first release, Pi uses the Claude models that Claude Code uses, through the `claude-bridge/` provider.

| Use | Model |
|---|---|
| `gadfly.reviewer`, `gadfly.codebase-reviewer` | `claude-bridge/claude-opus-5-5`, from the adapter |
| `gadfly.verifier` | `claude-bridge/claude-sonnet-5-5`, from the adapter |
| lens tier `default` | `claude-bridge/claude-opus-5-5` |
| lens tier `second-opinion` | `claude-bridge/claude-fable-5-1` |

Pass a lens's tier model as a per-spawn model override. A `model.<tier>:` line that the resolve command printed, which the settings or a flavor set, wins over the table. One exception: a line that names the verifier's model is not used, because the verifier's model MUST differ from the reviewer's. Keep the table's model for that tier, and say so in Coverage. The verifier model is set only in `<root>/harnesses/pi/agents/verifier.md` and in the table above. It MUST differ from the reviewer's. Where a model is unavailable, say so in Coverage and name the model that ran.

In `gadfly-review-local`, the single reviewer keeps its configured model at every change size. No smaller reviewer has been measured on Pi.

## Worktrees

Pi agents have no `isolation: worktree`. For a PR review only, the parent creates one detached worktree at the captured head SHA before any spawn, verifies its `HEAD`, and passes its path as the child's working folder. Every reviewer and verifier job reuses it. The parent removes only that worktree, after the last job finishes. A local review reads the working tree: capture the diff before and after, and disclose or restart if it changed during the review. Child agents MUST NOT run a checkout or create a worktree.

## Waiting and recovery

`pi-subagents` status and wait calls replace Claude's Monitor, `SendMessage`, and task notifications. Bound each wait, and keep the skill's watchdog rules. Recovery reads the job's saved output, not Claude transcripts. After compaction, recover those outputs and check whether each job is still running before deciding it was lost. MUST NOT repeat a completed review because Claude transcripts are absent.

Keep loupe capture, all finding and summary writes, the count check, the hand-off, the send-back loop, and the no-publication boundary. Never simulate user input or publish.

# Recovering a silent agent from disk

<!-- cap: 900 -->

Applies to **any** spawned agent — reviewers, verifiers, panel members alike. A subagent routinely finishes its pass and then fails to *deliver*: an idle notification carrying no content, or nothing at all. The channel broke, not the work, so re-pinging does not help.

**A run MUST NOT record an agent as failed, or write "the agent did not report" into any artifact, until that agent's transcript has been read.**

## Where the transcripts are

**Try the name index first.** The session's `tasks/` directory holds one entry per spawned agent, often keyed by the **name you spawned it under**:

```bash
ls ~/.claude/projects/*/*/tasks/*.output /private/tmp/claude-*/*/*/tasks/*.output 2>/dev/null
```

MUST NOT reach for `$CLAUDE_SESSION_DIR` — it does not exist, so a glob built from it matches nothing while `2>/dev/null` eats the evidence, and the result reads exactly like "no agents found".

Each `.output` is a **symlink to the agent's JSONL transcript**, not a rendered report — `cat` it and the raw conversation buries your context. Resolve and extract instead: `F=$(readlink -f <path>.output)`, then use the `jq` filters below.

**Then fall back to searching the transcripts.** They live in two shapes, and one run can produce both — measured: a parallel review put some lenses in each:

```
~/.claude/projects/<slugified-cwd>/<session-uuid>.jsonl                        # top-level
~/.claude/projects/<slugified-cwd>/<session-id>/subagents/agent-a<16-hex>.jsonl # nested
```

Which shape an agent lands in is not worth predicting; sweep both.

How faithfully the opening prompt is stored varies: a directly-spawned teammate carries your text **verbatim**, a forked skill carries the skill file, an agent spawned by another may paraphrase. **Grep your literal spawn text first, then a distinctive topic term** (a PR number, a file path, a lens name). MUST NOT conclude an agent is absent because the literal text missed.

**The report is not the last block.** You nudge before recovering, so the agent's reply to the nudge becomes the final assistant text and "the last block" hands you an acknowledgement. Measured: reports of 9,356 and 9,177 characters behind trailing blocks of 1,659 and 705. Size the blocks and take the substantial one.

**A literal hit returns two files.** Your own session transcript contains the prompt too. Separate them by the first `type=="user"` entry: a teammate's opens with `<teammate-message teammate_id="team-lead">`, your own does not. Reading your own transcript back is the failure most likely to look like success.

All shapes share these:

- The slug replaces each `/` in the cwd with `-`, so a leading dot doubles the separator: `/home/alice/.config` → `-home-alice--config`.
- **The session id is frequently not yours.** Transcripts land under a different session than the one that spawned the agent, so sweep the whole project slug.
- **The slug is frequently not yours either.** A reviewer with `isolation: worktree` has the worktree as cwd, so its transcript lands under *that* slug. The `find` below is rooted above all of them; narrow with a slug fragment rather than raising its `head -20`.
- Workflow agents sit deeper, under `subagents/workflows/wf_*/`. Exclude them unless you spawned the workflow.

One sweep covers both, newest first. Cap the candidates you open:

```bash
find ~/.claude/projects -name '*.jsonl' -not -path '*/workflows/*' \
  -mmin -120 -print0 | xargs -0 ls -t | head -20
```

Use `-mmin -120`, not `-newermt '-2 hours'` — the relative form is a GNU extension, and `bfs` (this machine's `find`) rejects it.

## Identifying and extracting

For each candidate, newest first:

```bash
# Opening prompt — match on topic, not wording.
jq -r 'select(.type=="user") | (.message.content | if type=="array" then .[0].text else . end)' "$F" | head -c 300

# Its report: size every assistant text block, then take the report — NOT the last one.
jq -rs '[.[] | select(.type=="assistant") | .message.content[]? | select(.type=="text") | .text]
        | to_entries[] | "block \(.key): \(.value|length) chars"' "$F"
jq -rs '[.[] | select(.type=="assistant") | .message.content[]? | select(.type=="text") | .text]
        | max_by(length)' "$F"

# Agent type, when present.
jq -rs '[.[] | select(.attributionAgent) | .attributionAgent] | first // "absent"' "$F"
```

`attributionAgent` is missing from many transcripts, and where present holds the agent *type* rather than the name you spawned it under. Treat it as a filter that sometimes narrows the field, never as identification.

## What recovered output is worth

- **Recovered output is CANDIDATES, never findings.** Re-trace each against the code before it enters a report, including the ones that refute you. A recovered refute earns the same scrutiny as a delivered one.
- **Nothing is finished while an agent is unaccounted for.** Every spawned agent MUST end the run delivered, recovered, or confirmed empty *by having looked*. "Did not report" is a claim about the transcript, not about the notification.
- **No assistant text blocks means still working, not finished-empty.** A transcript whose last entries are tool calls is a live agent. Confirm the run is over — a final assistant turn exists, or the wait bound expired — before recording it empty.
- **An empty `TaskList` is not evidence an agent is gone.** It routinely returns "No tasks found" while named teammates are actively running — measured against two reviewers 260 and 399 tool calls deep. The transcript's mtime and entry count are the signal; a file still growing is an agent still working.
- Recovered findings join an unpublished loupe draft through `loupe add`; after publish they belong to a new round.
- Keep `TaskStop`-ing each agent once its deliverable is collected: recovery changes how you *collect*, not whether you clean up.

<!-- /cap -->

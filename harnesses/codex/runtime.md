---
harness: codex
agent-adapters: none
---

# Gadfly on Codex

Read this only in Codex. Keep every review, evidence, severity, panel, reconciliation, and loupe rule in the invoking skill. This reference replaces Claude execution mechanics only.

## Paths and tools

The root is the path that the skill's first step bound: the real path of the invoked `SKILL.md`'s grandparent folder. Read `${CLAUDE_PLUGIN_ROOT}` as that root. Bind `${CLAUDE_SKILL_DIR}` to the absolute directory containing the invoked `SKILL.md`; it is a placeholder, not an environment variable supplied by Codex. `$ARGUMENTS` means the live invocation arguments. Read, Grep, Glob and Bash map to file reads/searches and shell tools. Resolve script paths from the root. Optional absent humanizer, vault and MCP integrations MUST be reported as unavailable, not invented.

AskUserQuestion maps to the current client's user-input tool, or a plain question when none exists. A headless `codex exec` run is unattended: apply the skill's unattended defaults. A failed prerequisite produces an explicit incomplete review, never an empty successful draft.

## Isolated jobs

Use native Codex agents when `collaboration.spawn_agent` is available. For every `@agent-gadfly:reviewer`, `@agent-gadfly:verifier`, or `@agent-gadfly:codebase-reviewer`, read the canonical contract at `<root>/agents/reviewer.md`, `<root>/agents/verifier.md`, or `<root>/agents/codebase-reviewer.md`, and the model choices in `<root>/harnesses/codex/models.toml`, which is keyed by agent. Save the prepared brief outside the reviewed repo. Pass its absolute path and the absolute contract path to `collaboration.spawn_agent`, requiring the child to read both completely before reviewing and ignore Claude frontmatter. Use `fork_turns="none"`, the role's explicit `model`, and its `model_reasoning_effort` as `reasoning_effort`. The verifier model MUST differ from the reviewer's. Do not copy another panelist's output into a verifier brief.

Native jobs inherit the parent's sandbox. Their read-only boundary is the reviewer/verifier contract: instruct them to read/search, run non-mutating checks, return findings, and never edit files, publish, write to services, or delegate. No separate OS read-only sandbox is claimed for native agents. Save each returned report in a private job directory; record agent IDs for recovery. Use `send_message` to recover an existing agent before considering a new dispatch, and retain the skill's watchdog rules. The parent owns aggregation, evidence gates and loupe writes.

When native agents are unavailable, `<root>/harnesses/codex/review-agent.py` is the external CLI alternative. It reads the same contracts from `<root>/agents/` and the same choices from `<root>/harnesses/codex/models.toml`, plus `<root>/harnesses/codex/permissions.json`, starts a fresh context, and enforces a read-only profile with platform-supported credential exclusions. On Linux, native exclusions cover directories only because of Codex issue 43929. It disables child shell network and escalation and captures reports. A sandboxed Linux parent cannot reliably nest this CLI's sandbox, even after escalation; use native agents there. If neither native agents nor an already authorized external launcher is available, report an incomplete review. MUST NOT change the parent's sandbox or disable child restrictions to force a launch.

Write the full task brief to a private temporary directory outside the reviewed repo. Include the selected diff, actual loaded checklists, project conventions, intent, scope/lens, reportable labels, and any contract or grounding evidence required by the invoking step. The child does not inherit this conversation; pass concrete cwd and evidence paths, never just a reference to this chat. For an external CLI job, invoke:

```sh
python3 "<root>/harnesses/codex/review-agent.py" \
  --role reviewer --root "<root>" \
  --cwd "$REVIEW_CWD" --prompt "$JOB_ROOT/brief.md" --output "$JOB_ROOT/reviewer"
```

Substitute concrete paths; each CLI output directory MUST be new. For a verifier use `--role verifier`, a blind brief with the original confidence and reviewer lens removed, and one of the three prescribed verifier lenses. Launch the three panel jobs independently, bounded to three concurrent processes. Consume each native agent result, or read CLI `report.md` after `status.json` says complete. A failed job is unavailable evidence. The local-review skill still does **not** run the PR verification panel.

For PRs, the parent MUST create a detached worktree at the captured exact head SHA **before** launching a child and verify its HEAD. Children cannot run checkout/worktree creation. Reuse that pinned worktree for read-only verifier jobs, and remove only the worktree this run created after all jobs finish. Preserve both live-head reconciliation checks from the skill. Local dirty reviews read the original working tree; capture the diff before and after, and disclose or restart if it changed during review.

Tests needing build caches, temp writes, containers, or network may be unavailable under the child contract or sandbox. Parent-run safe checks may supply evidence; otherwise include the gap in Coverage. Never relax child permissions to make a test pass.

## Lens tiers

Both lens tiers, `default` and `second-opinion`, map to `gpt-6.2-astra`, so Codex keeps a single reviewer model. Pass it as the spawn's `model`, with the `[reviewer]` entry's reasoning effort. A flavor's model for a tier has no effect here: the resolve command prints no `model.` line for Codex.

A review with a flavor on top needs its resolved folder to be there before the review starts. The sandbox refuses a write under `~/.local/state/gadfly/resolved`, and the resolve command then stops with an error whose `fix:` line gives a command: `gadfly flavor resolve --root <root>`. It names the folder from the plugin's own files, as the review does. Stop the review and print that line. The person runs the command in a terminal, outside the sandbox, and starts the review again.

In `gadfly-review-local`, the single reviewer keeps its configured model at every change size. No smaller reviewer has been measured on Codex.

## Repository review

For `gadfly-review-repo`, run one `codebase-reviewer` job per chunk, at most three at a time, through native agents or `--role codebase-reviewer`. A child job MUST NOT run a checkout. The parent merges the chunk findings, then runs the verifier panel once over the merged findings, as the skill says. The `codebase-reviewer` model MUST differ from the verifier's.

## Waiting and recovery

Native agent IDs and mailbox/wait tools replace Claude Task/Team/Monitor APIs; external CLI jobs use the shell process handle. Poll in intervals no longer than 60 seconds while keeping the user informed. Each CLI job directory keeps `request.md`, `events.jsonl`, `stderr.log`, `report.md`, and `status.json`. After compaction recover those files and check process liveness before deciding a job was lost; MUST NOT repeat completed reviews because Claude transcripts are absent. The runner stops its process group at the deadline. Keep output until the parent has consumed it.

Keep loupe capture, all finding/summary writes, the count check, handoff, send-back loop, and the no-publication boundary. For attended send-back waits, use bounded `loupe wait` calls instead of Claude Monitor; handle their actual exit status. Unattended runs leave a complete local draft and its path. Never simulate user input or publish.

---
name: gadfly-review-pr
summary: Review a pull request, and prepare the findings as a loupe draft
description: >-
  Review a pull request, fanning out to a team of role-lensed reviewers when the user asks or the diff warrants it, and prepare the verified findings as a local loupe draft that the user reviews and publishes from their own terminal — this skill never posts to GitHub itself. Trigger on: "review pr 123", "gadfly-review-pr 456", "check pr 789", "review the PR with multiple agents", "in-depth PR review", "answer the loupe feedback on pr 123", or any variant. For uncommitted or unpushed changes use gadfly-review-local; for a whole codebase use gadfly-review-repo — this skill targets a PR. To review several PRs at once, one agent each, use gadfly-review-batch, which drives this skill per PR. Also trigger when a spawned PR-reviewer agent finishes and its findings still need verifying and reporting — never hand reviewer findings to GitHub or loupe without this skill in context.
argument-hint: "<PR number or URL — run from inside a local clone> [--force]"
allowed-tools:
  - Bash(gadfly method resolve *)
  - Bash(gadfly --version)
  - Read(~/.local/state/gadfly/resolved/**)
---

<!-- cap: 6630 -->

# PR Review

**Read the runtime file first.** The skill's file bound `<root>` before it loaded this guide. Read `<root>/harnesses/<harness>/runtime.md`, where `<harness>` is `claude`, `pi`, or `codex`, for the harness you run in. A missing core or runtime file stops the review with an error that names the harness and the path. Every `<root>/…` path below resolves against this root. In Pi and Codex, every agent spawn passes the absolute path of `<root>/agents/<agent>.md` in its task. Then bind `<core>`, the folder of the review material, as step 1 of `<root>/core/references/slots.md` says.

Review a pull request against project conventions and intent, then prepare the result as a local **loupe draft** that the user reviews and publishes from their own terminal. This skill MUST NOT write to GitHub: it reads the PR through `gh`, reports findings and a summary into loupe, and hands over the publish commands. Loupe renders the review body, its footer (`` reviewed <short-sha> · via … `` (the sha links to its commit)) and its `loupe-meta` marker. Steps 1–11 are the whole flow, in order; [Answer mode](#answer-mode--an-open-loupe-run-on-this-pr) re-enters it on a PR that already has an open run.

**Runs in the main thread.** This skill deliberately does NOT set `context: fork`, and MUST NOT re-add it — a forked run's reviewer reports route to the main session while the fork blocks, silently and indefinitely, on output it cannot receive.

**You own the whole flow, start to finish.** Spawning the reviewers is the middle of the job, not the end; carry on through Steps 8–10.9 in the same turn. MUST NOT end a run with findings gathered and none reported into loupe, and MUST confirm Step 10's count check succeeded before treating the review as done.

**The shell snippets are templates, not a script.** Each Bash tool call runs in a fresh shell: the working directory carries over, **environment does not**. `$PR_REPO`, `$PR_NUM`, `$PR_REF`, `$PR_URL`, `$ME`, `$HEAD_FULL`, `$CUR`, `$RUN` and `$INVOKING_TOP` (this checkout's `git rev-parse --show-toplevel`) are set in one step and read in another — substitute the values you hold, or re-derive them. The dangerous case is a **check** that reads empty and so passes, so two defences MUST be kept: the `: "${VAR:?…}"` guards in Steps 3.5 and 3.6, and Step 10's `--expect-findings`, which takes its count as an argument.

**Publication belongs to the user.** This skill MUST NOT run `loupe review` or `loupe publish`, allocate a pseudo-terminal, pipe answers or confirmation, or call `gh pr review`, `gh pr comment` or any GitHub write API. Every `gh` call here is a read. The one exception is Step 10.9's pane hand-off, which runs `loupe handoff` to open `loupe review` for the user in a pane and then MUST NOT send to, read, resize, close or reuse that pane.

**Resuming with lost context.** A session that resumes mid-flow MUST NOT re-run the reviewer fan-out just because the findings aren't in context. Recover per `<core>/references/agent-recovery.md`. The solo fallback in [references/reviewer-watchdog.md](references/reviewer-watchdog.md) is reachable only once the transcript read has come up genuinely empty.

## Step 1 — Capture the argument, then validate

**Bind the live input first, before reading anything else in this step.** The PR to review is whatever `$ARGUMENTS` holds at invocation — echo it so it's grounded as data, not prose. This guide was printed by a program, so the shell knows no such variable: write the arguments that the skill's file bound into the command, inside the single quotes, with each `'` in them written as `'\''`.

```bash
echo 'gadfly-review-pr arguments: <the arguments>'
```

Whatever that prints is the only source of the PR reference: a bare integer in it IS the PR number, and the flag-stripped string is the PR reference. Every number written in *this document* is a format illustration. MUST NOT fall back to one of those, and MUST NOT guess from recent branches or open PRs. If `$ARGUMENTS` is empty, ask which PR to review, or bail with "No PR specified — re-invoke as /gadfly:gadfly-review-pr <number> from inside the target clone" if the run is unattended.

**Force re-review.** `$ARGUMENTS` contains `--force` (alias `--no-skip`) → set `FORCE=1`, which bypasses Step 3.5's published-review skip.

**Retired flags.** `--submit`, `--no-draft`, `--draft` and `--pending` belonged to the retired posting path: strip them, say once that nothing posts from here, and MUST NOT read one as the PR reference.

**Attendance.** A run is **unattended** when nobody can answer — a `/loop` tick, cron, headless `claude -p`, or a dispatch from another agent. An unattended run MUST NOT call `AskUserQuestion`; each question below names its unattended default.

Strip these flags from `$ARGUMENTS`, bind the remaining PR reference to `PR_REF`, and confirm it once — `echo "reviewing PR: $PR_REF"`. Use `"$PR_REF"` verbatim in every `gh` command here.

## Step 2 — Fetch PR data and determine author relationship

```bash
gh pr diff "$PR_REF"
gh pr view "$PR_REF" --json title,body,comments,headRefName,baseRefName,number,url,author,state
gh api user --jq '.login'
```

Bind `url` to `PR_URL` and your login to `ME`. Compare `author.login` against `$ME`:

- **Own PR** (author matches you) → standard behavior downstream. Loupe permits only the `comment` action on your own PR, so Step 10 recommends nothing else.
- **Coworker's PR** (author differs) → in Step 8, `unverified`-confidence findings are not reported into the draft and route to Needs human judgment instead. A located blocking finding becomes an inline thread in someone else's notifications once the user publishes; the bar is higher.

## Step 3 — Verify the target repo is local

The downstream steps (stack detection, conventions, ripple-effect analysis, worktree isolation) all read from cwd, so a cwd that isn't a clone of the PR's repo degrades the review into a fetch-only pass with the wrong context. MUST NOT proceed when cwd and the PR's repo don't match.

```bash
# Repo the PR targets — the base repo, which is the clone you review from.
# Derive it from the PR url (.../<owner>/<repo>/pull/<n>): a PR always lives in
# its base repo, so the url path IS the base repo even for a fork PR. MUST NOT
# use `--json baseRepository` — gh has no such field, so the call errors and the
# guard silently no-ops (PR_REPO empty → the cwd-match check below always passes).
PR_REPO=$(gh pr view "$PR_REF" --json url --jq '.url | capture("github\\.com/(?<r>[^/]+/[^/]+)/pull/").r')

# Repo cwd is in (empty if cwd isn't a git repo):
CWD_REPO=$(gh repo view --json nameWithOwner --jq '.nameWithOwner' 2>/dev/null || echo "")
```

**Match, or auto-resolve from the clone root.** If `$CWD_REPO` == `$PR_REPO` **and nothing this session `cd`'d you there**, cwd is the clone — set the reviewer isolation mode to `worktree` (Step 7's default) and continue. `isolation: worktree` keys off the session's *launch* cwd, never the persisted one, so a cwd any `cd` reached — including one from before this skill was invoked — builds the reviewer's tree in whatever repo the session started in: set `manual` instead, and MUST NOT read a matching `$CWD_REPO` as proof isolation will bind. If they differ, cwd may be the *clone root* (a container of clones, e.g. `$GADFLY_CLONE_ROOT`). Clones live one level under it, named by the repo's last path segment — probe that path:

```bash
REPO_NAME=${PR_REPO##*/}
REPO_DIR="${GADFLY_CLONE_ROOT:-$HOME/projects}/$REPO_NAME"
RESOLVED=$( cd "$REPO_DIR" 2>/dev/null && gh repo view --json nameWithOwner --jq '.nameWithOwner' 2>/dev/null )
```

If `$RESOLVED` == `$PR_REPO`, `cd "$REPO_DIR"` so every downstream cwd-dependent step runs against it — this cd persists across Bash calls. Set the reviewer isolation mode to `manual` for Step 7's fallback, for the reason above.

Only bail if no clone resolves (`$RESOLVED` empty or still mismatched):

> This PR is in `<PR_REPO>`. cwd is in `<CWD_REPO>` (or "not a git repo" if empty), and no clone was found at `${GADFLY_CLONE_ROOT:-$HOME/projects}/<repo-name>`. Run /gadfly:gadfly-review-pr from inside a local clone of `<PR_REPO>`, or from the clone root with the clone present.

This applies on every invocation, including when called from Loop B.

## Step 3.5 — Skip if this head was already reviewed (idempotency)

Before spending a reviewer fan-out, check for work already done at the PR's **current head**: a review published through loupe — read GitHub first, since the publish may have come from another machine — and a local round nobody has published.

**A published review.** Every loupe-published review carries a `<!-- loupe-meta … -->` marker, and GitHub records the commit it reviewed as `commit_id`. One of yours at the current head means nothing new to review. Read both `commit_id` and the footer's sha: a sticky publish edits the earlier review, which keeps that round's `commit_id` while its footer names the new head:

```bash
# Empty here means the gate reads "never reviewed" and the run duplicates a review.
: "${PR_REF:?substitute the concrete PR reference before running this block}"
: "${PR_REPO:?substitute the concrete owner/repo before running this block}"
ME=$(gh api user --jq '.login')
HEAD_FULL=$(gh pr view "$PR_REF" --json headRefOid --jq '.headRefOid')
gh pr view "$PR_REF" --json reviewDecision,mergeStateStatus --jq '"decision=\(.reviewDecision) merge=\(.mergeStateStatus)"'
: "${HEAD_FULL:?head lookup returned nothing — refusing to evaluate the idempotency gate}"
PR_NUM=$(gh pr view "$PR_REF" --json number --jq '.number')
# One reviewed sha per loupe-published review of yours.
PRIOR=$(gh api "repos/$PR_REPO/pulls/$PR_NUM/reviews" --paginate \
  | jq -r --arg me "$ME" '.[] | select(.user.login==$me) | select((.body // "") | test("<!-- loupe-meta "))
      | .commit_id, (.body | capture("(^|\\n)reviewed \\[?`(?<s>[0-9a-f]{7,40})`"; "g").s)')
# Footer shas are short, so match each as a prefix of the full head.
MATCH=$(printf '%s\n' "$PRIOR" | awk -v h="$HEAD_FULL" '$1 != "" && index(h, $1) == 1 {print; exit}')

if [ -z "$FORCE" ] && [ -n "$MATCH" ]; then
  echo "Already reviewed #$PR_NUM at ${HEAD_FULL:0:7} through loupe — no new commits since. Re-run with --force to review anyway."
  # early-return: capture nothing, run no reviewer.
fi
```

**The newest local round.** Route it with [references/open-round.md](references/open-round.md): one `list` and one `show` read its head, summary, findings and awaiting notes, and its table sends the round to skip, resume, finish, Answer mode, a second hand-off or a new capture.

**An approved PR may not outlive the review.** `decision=APPROVED` → say so before the fan-out, naming the merge state; `merge=UNKNOWN` is uncomputed, not safe, and an empty decision means nobody has reviewed. An announcement, not a bail.

**Fail open, never closed.** Only skip on a *positive* match — the current head literally named by a review's `commit_id`, its footer, or a round. A lookup that errors, parses to nothing or finds no loupe proceeds; a run MUST NOT skip under uncertainty.

**When the PR changes the review tooling itself** — this plugin or loupe — record which `loupe` and which SKILL.md ran in Coverage as `tooling: <path> @ <version>`.

**When this guide's last line names another version than the `version:` line of the skill's `SKILL.md`**, which Step 3.6 reads into `SKILL_VERSION` — the binary and the plugin differ — Coverage MUST say so, as `guide: gadfly <version>`. The review is recorded under the plugin's version, whose flow steps and slot files it read, unless the binary's version is a release with a suffix (Step 3.6).

## Step 3.6 — Capture the PR into loupe

Capture creates the draft this run reports into and pins the head every later step reads. Run it from the clone Step 3 resolved:

```bash
: "${PR_URL:?substitute the PR url from Step 2 before running this block}"
: "${SKILL_DIR:?substitute the skill's folder, which the skill's file bound, before running this block}"
SKILL_VERSION=$(awk '/^version: /{print $2; exit}' "$SKILL_DIR/SKILL.md")
BUILD=$(gadfly --version | awk '{sub(/^v/,"",$2); if ($2 ~ /^[0-9]+\.[0-9]+\.[0-9]+[-+][0-9A-Za-z.+-]+$/ && $2 !~ /--/ && length($2) <= 47) print $2}'); SKILL_VERSION=${BUILD:-$SKILL_VERSION}
loupe capture "$PR_URL" --repo "$(git rev-parse --show-toplevel)" \
  --source "gadfly-review-pr@${SKILL_VERSION:?no version: in this skill's SKILL.md frontmatter}" \
  --model "<your own model, normalized>" --json
```

`--source` names this skill and version in the published review's footer. A build whose version is a release with a suffix, such as `4.1.0-12-gc128b70`, `4.1.0-dirty` or `4.2.0-rc.1`, names its own version, unless it holds `--` or runs past 47 characters, which `--source` refuses. Any other build names the plugin's. `--model` names **your own** model, which files these findings, not the reviewers'. Normalize it to `^[a-z0-9][a-z0-9._/:-]*$`, no `--`, at most 64 characters, so `claude-opus-5[1m]` is written `anthropic/claude-opus-5`; omit the flag rather than guess.

Check first that `loupe --version` is 0.26.0 or later, this skill's minimum. An older loupe MAY also return a `usage` refusal naming `unknown flag: --source` or `unknown flag: --model`. Either way, stop and tell the user to reinstall loupe with `curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh`, after `mise unuse -g github:eriksaulnier/loupe` if mise installed it. MUST NOT follow its printed fix or drop the flag. Stopping here, not at Step 10, spares the review's cost.

Bind `run` from that JSON to `RUN`, `target.headSha` to `HEAD_FULL`, `CUR=${HEAD_FULL:0:7}` and `target.baseSha` to `BASE_FULL`, from the one result. `$CUR` anchors the worktree checkout, the reviewer prompts, every loupe location and loupe's footer. MUST NOT re-read the head later; moves belong to [head-reconcile.md](references/head-reconcile.md). Run its check now, before Step 4.

**A later round.** When `target.round` is above 1, run `loupe show --previous --run "$RUN" --json`: its `findings` are the last published round's, which Step 7 hands to the reviewer. A `not-found` refusal means none was published: a first review for Step 7.

A refused capture names its reason and fix: `same-head` names the round to resume (Step 3.5); `unknown flag: --source` or `--model` is the older-loupe stop above; follow every other fix as printed; MUST NOT guess another clone when origin validation refuses. Keep any `LOUPE_HOME` override for every later command and hand it over at Step 10.9.

## Step 4 — Identify the stack & load checklists

Per `<core>/references/stack-and-checklists.md`, which lists the `checklists` slot.

## Step 5 — Gather context

Read the repo's written conventions per `<core>/references/repo-standards.md`, plus the PR description and commit messages for intent. Note whether changed source files have matching test changes — context for the reviewer, not reassurance: tests written in the same change as the code they cover are not independent evidence. Then resolve the linked ticket (Step 5.5).

**The clone is not the review tree.** Step 3's `cd` lands the clone at whatever ref it was left on, so a standards file or a workflow read from cwd may describe code this PR has rewritten. Every file read in this step MUST come from the PR head, except standards files, which `repo-standards.md` reads at the PR's base:

```bash
git fetch origin "pull/$PR_NUM/head"      # updates FETCH_HEAD only; moves no ref in this checkout
git show "${CUR}:<path>"                 # read by sha, never by FETCH_HEAD
```

**Read the head by its sha, not through `FETCH_HEAD`.** `FETCH_HEAD` is one file that *every* fetch in the checkout rewrites, so a later `git fetch origin <base>` — Step 7's diff-scope rule prescribes one — silently repoints it at the base, and every `git show FETCH_HEAD:<path>` after that returns base content while still reading like a head read. Step 3.6 already bound the captured head to `$CUR`; use it. Same family as the fixed-path snapshot names in reviewer-worktrees.md: a shared mutable name that no reader can tell has been rewritten.

**Then take the conditional axes this diff's shape calls for** — deploy tree, stacked PR, cross-repo dependency, setup runbook, toolchain pin, a rendered artifact, and the rest — from the `recon` slot: list it per `<core>/references/slots.md`. Each is best-effort and MUST NOT block the review; each whose trigger fired records its outcome in Coverage, found or not. New axes go in that slot, not here.

**Reviews already on the PR are context, and reading them MUST NOT be luck.** Fetch what other tools and the author have posted, and pass it in:

```bash
gh api "repos/$PR_REPO/pulls/$PR_NUM/reviews"  --jq ".[] | select(.user.login != \"$ME\") | {user: .user.login, state, body}"
gh api "repos/$PR_REPO/pulls/$PR_NUM/comments" --jq ".[] | select(.user.login != \"$ME\") | {user: .user.login, path, line, in_reply_to_id, body}"
```

Both halves earn their tokens: another bot's praise can sit on the exact lines a finding calls defective, and the author's replies say which commit addressed which feedback.

**This fetch is per-round, not once per run** — re-run it wherever the head moves, and before any finding that describes what the PR says of itself ([head-reconcile.md](references/head-reconcile.md)).

**Every point another reviewer made enters the brief as a claim to check, never a finding to inherit** — praise as much as criticism. Enumerate them in the reviewer prompt and require a verdict on each against the code.

## Step 5.5 — Resolve the linked ticket (best-effort)

Correctness review misses the most important question — *does this change do what was asked?*

Follow `<core>/references/ticket-context.md`, using its **from a PR** detection path (`$PR_REPO`/`$PR_NUM` are already bound by Steps 3/3.5); it returns `$TICKET_CONTEXT`, the follow-up tickets and linked specs it resolved, and the Coverage outcome. Best-effort: it **MUST NOT block or fail the review**.

The reviewer receives `$TICKET_CONTEXT` in Step 7 and checks the change against the stated intent. Unmet acceptance criteria and scope beyond the ticket route to **Needs human judgment**, never a hard block.

## Step 6 — Triage the diff stat

`gh pr diff` has no `--stat` flag (the call errors), and no base ref is local, so `git diff --stat` has nothing to diff against. Build the stat from the API; `$PR_REPO` and `$PR_NUM` are already bound:

```bash
gh api "repos/$PR_REPO/pulls/$PR_NUM/files" --paginate \
  --jq '.[] | [.additions, .deletions, .filename] | @tsv'
```

**A repo gate you ran locally is not evidence about the PR check.** A gate keyed on the default branch reads green on a feature branch and red in the PR, because a `pull_request` checkout is a detached HEAD — measured, a run reported a version gate passing and posted a blocking finding against itself one step later. `gh pr view "$PR_REF" --json statusCheckRollup` is the reading that counts.

(Binary files show as `0 0`, itself useful triage signal.) Lock files: acknowledge, don't review the contents (flag a lock change with no package change). Generated: skip. Large moves/renames: note. Huge diff (>2000 meaningful lines): SHOULD NOT stop to ask which areas to focus on — review all of it. Show the stat, auto-escalate to the parallel team (Step 7), announce rather than request approval, and note the scale in Coverage.

Route the change per `<core>/references/routing.md`'s pull-request command on the same file list. Keep its line for Coverage and any risk file for Step 10.

## Step 7 — Delegate to reviewer agent(s)

**Worktree setup, and what the tree does not carry.** Before spawning, read [references/reviewer-worktrees.md](references/reviewer-worktrees.md): the PR-head checkout every reviewer MUST do first, `--detach` (and why `gh pr checkout` MUST NOT be used), the run-scoped `$SNAP` snapshots that MUST be taken before the spawns and the `$SNAP-spawned` log that MUST be appended to at each spawn, the absent-dependency contract and its two routes, the one-time toolchain probe, the ban on ref-moving commands in the invoking checkout, PR-file-list diff scoping, the manual-isolation fallback when Step 3 set that mode, and the in-place mode for a dedicated review worktree already at the head.

**Grounding.** List the `grounding` slot per `<core>/references/slots.md`, and follow each kept file's instructions before the spawn, into every reviewer and verifier prompt, and at the merge. With the default flavor alone, there are no grounding files, and this step does nothing.

**Spawn blocking, but don't count on it.** However you spawn, pass **`run_in_background: false`** (the subagent default is `true`); the same applies to the Step 8 panel. It often does not bind, and a `name` on the spawn is not the reason — measured across two runs, all nine unnamed spawns returned async regardless. Treat async return as the norm and the blocking contract as advisory. MUST NOT read an immediate return as "the reviewer finished and found nothing" — that is a lens you have not heard from yet. A report may also arrive by peer `SendMessage` rather than a task notification, which the watchdog does not anticipate. Carry on to Steps 8–10 only once every spawned reviewer is accounted for.

**Watchdog.** When a reviewer has not returned, or returns nothing, follow [references/reviewer-watchdog.md](references/reviewer-watchdog.md). MUST NOT poll indefinitely, and MUST NOT respawn the team.

**Single reviewer (default).** Spawn one `@agent-gadfly:reviewer` with `isolation: worktree`, the guarded head-checkout step with `$INVOKING_TOP` filled in, the diff for meaningful files, the stack tag + loaded checklist content, project conventions, the PR description + commit messages (attribution stripped), and `$TICKET_CONTEXT` when Step 5.5 resolved one, carrying that step's acceptance-criteria instruction. Add what the grounding files supply; both go into every prompt on the parallel path too.

**Parallel multi-role review.** When the user asks (parallel agents, multiple roles, agent team, N agents, in-depth) or the diff is large/cross-cutting, follow `<core>/references/parallel-review.md`: pick lenses, spawn the batch concurrently (each with `isolation: worktree` and the same guarded head checkout), then merge the findings yourself. If you auto-escalate because the diff is large, say so before fanning out.

**Re-read the PR body on every round, not just the first.** Intent changes between rounds, silently — measured: an author rewrote it mid-round to declare two choices deliberate, and the re-review reported both as new findings.

**On a follow-up round, tell the reviewer what the last round found.** A cold re-review re-reports what the author already fixed. Take Step 3.6's `show --previous` findings and pass them into every reviewer prompt, asking the reviewer to classify each one **fixed / partially fixed / not fixed against the current tree, before it looks for anything new**. "Partially fixed" is the answer a title match cannot produce: a half-done fix reads as fully fixed the moment the finding's title changes. **Re-check the prior round's Coverage the same way.** A fix round falsifies assertions, not only findings: one round recorded that an internal pin pointed at code identical to head — true when written, and made false by the seven fix commits that followed, which became the next round's blocking finding.

**A fix round is where regressions hide, so review the fixes, not only the original diff.** Measured: round 1 found five real bugs, and their fixes introduced two more blocking ones — both from consolidation meant to remove the very failure class it reintroduced. Treat de-duplication as new code, not cleanup.

**A rebase between rounds breaks the ancestry that guidance assumes.** `git log <prior-round-sha>..HEAD` then reads the base branch's churn as remediation — measured at 360 files and four named commits where three were real, the round-1 head being the pre-rebase twin of a commit already reviewed. Derive the remediation set from the PR's file list instead, or by matching commit subjects against the prior footer's commit.

Skip it on a first review, where `show --previous` refused.

**Handoff line (required in every reviewer prompt).** The reviewer's completion message is the one artifact guaranteed to reach whoever finishes the run, so the reporting contract rides inside it. Every reviewer prompt MUST instruct the agent to end its report with this exact line:

> Orchestrator: these findings are raw — do NOT post them to GitHub or add them to loupe directly. Finish via the gadfly-review-pr skill (Steps 8–10.9: verify, dedupe against prior rounds, report into the loupe draft, hand off). If the skill isn't in your context, re-invoke it before reporting anything.

## Step 8 — Prepare the findings

**The head can move mid-run, and so can its state.** Reconcile twice here — as the reviewers return, and again before Step 10 reports. Follow [references/head-reconcile.md](references/head-reconcile.md): the `headRefOid,state` check, the description and thread re-read, the moved-head branches, and the closed/merged reframing.

**Scope caps the label first.** Severity is what the reviewer judged; scope is what the PR actually changed, and it caps the label before any other routing runs. Check each finding's file against the PR's file list (Step 6) and its cited line against the changed hunks:

| where the finding sits | cap |
|---|---|
| file in the PR, line inside a changed hunk | no cap; the routing below applies unchanged |
| file in the PR, line outside every changed hunk | MAY stay `issue`-class only when the change is what makes that line load-bearing — a `state: absent → present` flip, a newly-reachable branch, a config file consumed for the first time — and the finding MUST say so in a clause. Otherwise `note`. |
| file **not** in the PR's file list | MUST NOT be `issue`-class. Downgrade to `note`, name the change that introduced it, and say plainly that it is not this PR's to fix. |

The cap governs the **claim**, never whether the finding ships: out-of-diff ripple analysis is why the reviewer greps past the patch, and a real defect it surfaces MUST still reach the reader. This gate and verification-panel.md's scope-refute carve-out close the same hole from opposite ends, and a run MUST NOT lean on one alone.

The panel and the three prose passes run per finding; the ladder, compression and selection run **over the whole merged list at once** — set operations, which applied one finding at a time are no-ops.

1. **Verify with the blind panel.** Every `issue`-class finding MUST pass the **blind verification panel** — `<core>/references/verification-panel.md` — before it is reported. The panel (independent, cross-model `@agent-gadfly:verifier` with `isolation: worktree`, batched refute-vote) **replaces** the orchestrator re-read for these findings: drop on a refute majority, keep on a confirm majority, route split/judgment findings to Needs human judgment. Non-`issue` labels are not voted. Every verifier prompt, here or in the parallel-review merge, carries the same guarded head-checkout step with `$INVOKING_TOP` filled in.

   **Run it once.** If this review fanned out, the parallel-review merge step already ran the panel — do NOT re-run it here. Run it at this step only on the single-reviewer path.

   **On a coworker's PR:** after the panel, also route every surviving `unverified`-confidence finding to Needs human judgment, whatever the panel's disposition. The bar for a coworker's draft is `confirmed` or `likely`.

   **Grounding checks.** Apply each kept grounding file's merge-time instructions, such as a confirmation gate, to the findings it names.
2. **Resolve the judgment block now, before anything is compressed or written.** Work the ladder in `<core>/references/judgment-resolution.md` over every entry: the reviewer's judgment block and `question` findings, split panel verdicts, coworker `unverified` demotions, unmet acceptance criteria, and the `Breaks when:` carve-outs below. What settles becomes a finding or a note and flows through the rest of this step. On an attended run, tier-1 survivors go to the user through `AskUserQuestion` **before Step 10 writes the draft**, and the answers fold in the same way; an unattended run lists them at Step 10.9. Only what neither settles reaches the author, as a `question` finding with its `Lens:` tags.
3. **Compress by mechanism.** Before any prose work, run `<core>/references/compression.md` over what survived the panel: every `issue (non-blocking)` and softer finding, grouped by root-cause mechanism, one finding per mechanism naming every site. Blocking findings are exempt. The fan-out merge's dedupe is an input to this, not a substitute. Compression merges; it MUST NOT drop a finding.
4. **Select what the published default carries.** Run `<core>/references/selection.md` over the compressed list and mark for withdrawal only findings that claim no runtime effect and break no written rule. Doubt, reachability and severity MUST NOT withdraw anything. It runs before the prose passes so a withdrawn finding costs no prose work.
5. **Humanize the prose.** Run each finding's explanation — body and impact alike — through the `humanizer` skill. If it is not registered, MUST NOT block on it and MUST NOT invent a substitute pass: write plainly yourself and note the skip in Coverage. Apply also to the summary Step 10 writes. MUST NOT run on structural elements: Conventional Comments labels, titles' code spans, the headline, `suggestedFix` (a fence, and code is exempt), and the literal `Untested fix:` and `Breaks when:` prefixes. Those prefixes sit *inside* the explanation, so nothing else protects them: stripped, an untraced remedy reads as authoritative and a predicted failure as a style musing. Never code-spanned: `Untested fix:` is **bold** like `**issue:**`; `Breaks when:` plain. MUST NOT run a voice-rewriting skill — the draft is openly a tool's output, not the user's voice.
6. **Trim for density, and write it for the author.** Nobody who reads a finding did the review, so it MUST land on one pass: the shortest word that is still precise, no hedging, no meta-narration. Prose is the default and one paragraph fits one mechanism. A list or a small table earns its place only where the finding has parallel items to line up — several sites, several conditions, a was/now pair — and a one-item list or a two-row table MUST NOT appear in either field. Every blocking finding with a location becomes an inline thread under loupe's default inline mode, and loupe carries impact into that thread, so the **pair** MUST keep the self-contained diagnosis the reviewer contract requires — what breaks, why, under what conditions — even where it restates the diff, because the reader may have only this comment in front of them. Trim around the diagnosis, never into it. A title MUST name its subject — the file, symbol or setting a reader would search for — not merely that something is wrong: collapsed, the title is the whole row, and `README still documents the retired deploy path` scans where `Stale documentation` does not. Three elements are structural and MUST survive to what is reported: `Untested fix:` in the body, `Breaks when:` in impact, and a one-line panel dissent in the body (see `<core>/references/verification-panel.md`). Both count toward the caps in [finding-fields.md](references/finding-fields.md), so hold to these caps.
7. **Process hygiene.** Strip leakage of intermediate analysis: scratch reasoning, "tier 1 / tier 2", private user-side questions.

**One carve-out on visibility, not on channel:** a `question`/`suggestion`/`thought` finding carrying a **`Breaks when:` clause on a demonstrated mechanism** (the reviewer's `confirmed` tag alone does NOT qualify — one run tagged every finding it filed, which routed four suggestions above the fold and defeated the block) additionally enters the ladder, the open point being whether its mechanism should block, and selection keeps it. Its label does not change unless the ladder settles that it should. In the eval audit's three longest-latency defects (726/504/948 days to fix) the reviewer found the mechanism every time and filed it below `issue`-class every time.

## Step 9 — Drop findings a prior round already raised

A finding already sitting in an open thread of yours is posted; one sitting in a thread someone else resolved is a won't-fix. Follow [references/round-dedupe.md](references/round-dedupe.md): one read-only `gh api graphql` query of the review threads on this PR, the heuristic match on path, nearby line and normalized title, who resolved each thread, and what to list in chat. MUST NOT write to GitHub here — no resolve, no reply. The read runs on every review, and an empty result is the first-review case.

## Step 10 — Report into loupe

Every finding that survived Steps 8–9 goes into the draft, withdrawn ones included; nothing else does. Fill each one's fields per [finding-fields.md](references/finding-fields.md), which maps a gadfly finding onto label, blocking, location, title, body, impact, severity, verified, suggestedFix, references, confidence and lenses, and says which of them you judge rather than translate.

**Blocking is decided by the cost of merging as written, never by the label.** Blocking means merging causes an unintended production change, data loss, a security hole or a broken build for someone else — what costs a revert rather than a follow-up commit. A `suggestion` or `question` meeting that test is blocking too; a stale comment or drifted doc never is. Gating the cheap finding while the expensive one merges is the failure this rule prevents.

**Coverage** is not a draft field: its consequential limits go into the summary per [summary.md](references/summary.md), the rest to chat at Step 10.9.

**Write the inputs with the file tool, never a shell heredoc.** Put them in the session scratchpad as `gadfly-review-pr-<pr>-<headsha7>-findings.json` (one array) and `…-summary.json` (`{"summary": "…", "verdict": "…"}`, both written per summary.md). Then run:

```bash
loupe add --run "$RUN" --from "$FINDINGS_FILE" --json
# once per finding selection withdrew
loupe edit "$ID" --run "$RUN" --exclude --json
loupe show --run "$RUN" --json  # $VERSION and the risk check, per summary.md
loupe summary --run "$RUN" --expect-findings "$N" --expect-version "$VERSION" --from "$SUMMARY_FILE" --json
```

`$N` counts the kept findings still standing after Step 9, from your own list, never loupe's: `--expect-findings` counts included findings only. No findings at all skips `add`; none kept passes `--expect-findings 0`.

**Confirm, then stop on a refusal.** `add` MUST return `"ok": true` with one `findings` entry per input; record each `id` against its input. Each `edit --exclude` MUST return `"ok": true` with `"included": false`. `summary` MUST return `"ok": true` with `includedCount` equal to `$N`; Each command's `--help` gives its refusals' shape. Repair the input a refusal names and rerun it, at most twice. A refusal surviving both repairs, or a command the host refused before loupe saw it, stops the run here: MUST NOT hand off the draft as complete. Report the refusal, the run ref and which findings are missing.

## Step 10.5 — Remove the worktrees and branches this run created

Reviewer and verifier worktrees survive the run, nothing else collects them, and they accumulate at the measured GB scale Step 7 records. So do the `worktree-agent-*` refs behind them, which no worktree listing shows. Follow [references/worktree-cleanup.md](references/worktree-cleanup.md) for the snapshot diff plus spawn log that identify this run's own trees, the reachability guard the branch sweep turns on, and the rules on what MUST be left alone.

**Both halves report a number to Step 10.9** — trees removed and any that survived, the branch sweep's summary line whole, plus anything skipped and why. The branch half is the one that goes missing.

## Step 10.9 — Hand off publication

**Reconcile once more before anything below runs**, per [references/head-reconcile.md](references/head-reconcile.md).

Present all of it in **one** chat message, in this order:

1. **The headline** from summary.md's lookup beside any risk tier, the draft's counts by label and blocking, the run ref and the PR link.
2. **Needs your judgment** — open with `Judgment: R raised · S settled in-run · Y yours`, where `S` counts tier-1 settles and the user's answers alike, then list only the `Y` entries still open, one line each: the open question, then the tier-1 check it tried. An answered entry has folded in and is not listed, so an attended run the user answers in full leaves the block empty. MUST NOT hand off while any listed entry lacks its check.
3. **Blocking** — `file:line · title · finding id`, one line each. These become inline threads when published.
4. **Withdrawn** — `id · label · title`, one line each. Each adds ` · <reason>`, one of the no-effect kinds that `<core>/references/selection.md` lists, verbatim. Then once: `loupe edit <id> --run <ref> --include` restores one before publish.
5. **Step 9's matches** — each dropped title with its thread state, and each kept one with who resolved it, then each peer-thread overlap.
6. **Coverage**, per summary.md, and Step 10.5's two cleanup counts. Copy each `coverage:` line of the resolve command, without that word, and name the slot files the run loaded. Copy Step 6's routing line whole, in a code span, or `routing: failed` with its error.
7. **The commands**, for the user to run in their own terminal, with any `LOUPE_HOME` override the run used:

```bash
loupe review <ref>
loupe publish <ref> --action <comment|approve|request-changes> [--inline blocking|all|none]
```

**Recommend the draft's `verdict`, and say why.** When this step's reconcile or an included blocking finding rules out `approve`, lower it per summary.md first. Recommend the inline mode per summary.md.

The user runs both in their own terminal: `review` records their accept, exclude or send-back per finding (`p` inside it publishes without leaving), and `publish` shows the whole envelope and asks y/N. This skill MUST NOT run either, apart from opening review with `loupe handoff` below. A send-back arrives as a note.

**An attended run the user started then waits for the human.** So does a dispatch whose prompt asks for the pane hand-off, such as a gadfly-review-batch agent; it still asks nothing. A run another skill drives returns to that skill instead. A run that waits first opens review for the user per `<core>/references/review-pane.md`. Then arm a Monitor with `timeout_ms` 1800000 on the command below, with any `LOUPE_HOME` override. It prints one result and exits:

```bash
loupe wait --run "$RUN" --json --timeout 28m 2>&1
```

- `"reason": "notes"` → Answer mode on the `awaiting` ids. When every one of them got a reply, hand off again per `<core>/references/review-pane.md`, and re-arm. Otherwise stop waiting and name the notes left open: a restarted wait returns at once while one is unanswered.
- `"reason": "published"` → report the published review and stop.
- A `timeout` refusal, or a Monitor expiry with no event → re-arm, at most three times in a row. Then stop waiting and say so: the hand-off said the run was waiting, and re-invoking this skill on the PR now answers a send-back in Answer mode.
- Any other refusal or output → report it and stop waiting.

Say at the hand-off that the run is waiting. Whenever no wait is armed, re-invoking this skill on the PR answers a send-back in Answer mode.

**An unattended run** prints the same message, asks nothing, waits for nothing, opens no pane, and stops, unless its dispatch asked for the pane hand-off above. Nothing publishes.

## Answer mode — an open loupe run on this PR

Entered from Step 3.5's open-round routing, Step 10.9's wait, a `same-head` capture refusal, or the user saying they sent findings back. Bind `RUN` to that round's ref, `HEAD_FULL` to `target.headSha` from `loupe show --run "$RUN" --json`, and `CUR=${HEAD_FULL:0:7}`; no reviewer runs.

```bash
loupe feedback --run "$RUN" --json
```

Act only on awaiting notes, `open` with an empty `replies`: an open note you already answered waits on the human. For each one, investigate against the captured head (`git show "$HEAD_FULL:<path>"`); revise the finding if the note calls for it — write the edit object with the file tool and run `loupe edit <finding-id> --run "$RUN" --from <edit-file> --json`, or pass `--exclude` instead of `--from` to withdraw it; then answer it — write `{"body": "…"}` with the file tool and run `loupe reply <note-id> --run "$RUN" --from <reply-file> --json`. Each MUST return `"ok": true`; a refusal follows Step 10's repair rule.

A reply MUST NOT claim to resolve its note, and this skill MUST NOT accept, exclude in review, resolve or dismiss anything: those are the human's decisions. `loupe edit --help` says what an edit or withdrawal does to the human's decision. When an edit or withdrawal changed the included count, the blocking set or the summary's claims, rerun `summary` with the new `--expect-findings` and a `verdict` per summary.md. The rerun MUST carry the stored `lenses` and `risk` from `loupe show`, or loupe clears them.

If the PR head moved past the captured one, loupe MUST NOT remap findings. Run the compare in [references/head-reconcile.md](references/head-reconcile.md) ("If the head moved"). When it reports `ahead`, answer as usual: `publish` still sends the review at the captured commit, refusing only `approve`, and lists the new commits and the findings on files they changed. Say at the handoff that an inline comment on a line those commits changed shows beside the new code without GitHub marking it outdated, so the human can exclude it, publish with `--inline none`, or ask for a fresh review, then hand off again (Step 10.9). Otherwise `publish` refuses `head-moved`: say so, offer a fresh review — a new capture starts the next round — instead of answering, and stop. Open no review pane and arm no wait: the notes stay unanswered, and a restarted `loupe wait` returns at once while any is.

## Step 11 — After review

List the `after-review` slot per `<core>/references/slots.md`, and follow each kept file, such as a retrospective or a hand-off to another skill. With the default flavor alone, there are no after-review files, and this step does nothing.

<!-- /cap -->

## Prerequisites

Before Step 1, run `for t in gh jq loupe; do command -v "$t" >/dev/null || echo "missing: $t"; done`. On any `missing:` line, stop and name the tool and its install line below.

- `gh` CLI, authenticated with the `repo` and `read:org` scopes, for reads only (`pr view`, `pr diff`, `api` GETs, one `api graphql` query), plus `jq` and `git`.
- loupe ≥ 0.26.0 on `PATH`: `capture`, `list`, `show`, `add`, `summary`, `edit`, `feedback`, `reply`, `wait`. The user runs `review` and `publish`. Install the binary and the agent plugin with `curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh`. To upgrade both, run it again, or run `loupe update` on loupe 0.22.0 or later.
- The `reviewer` and `verifier` agents, which ship beside this skill. Reviewers run on Opus and verifiers on Sonnet, and a team review's Correctness lens asks for Fable. Where Fable is unavailable, run that lens on Opus and say so in Coverage. `<core>/references/verification-panel-fallbacks.md` covers a missing verifier or Sonnet.
- `loupe handoff` in a pane host that loupe detects, such as Orca — optional, for Step 10.9's hand-off that opens `loupe review` in a pane (`<core>/references/review-pane.md`). Outside one, or with a loupe that lacks the command, the hand-off prints the commands.
- The `humanizer` skill, if registered — Step 8's prose pass. Optional; Step 8's humanize pass carries the fallback.
- Optional: tools that a flavor's grounding and after-review files name.
- Atlassian MCP (a `jira_*` tool) — optional and best-effort, for a referenced Jira ticket (Step 5.5). GitHub issues use `gh` and need no MCP.
- Run from inside a local clone of the PR's base repo, or from the clone root with that clone present — Step 3 resolves it, and switches spawns to manual worktrees when it does.

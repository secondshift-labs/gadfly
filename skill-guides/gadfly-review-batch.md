---
name: gadfly-review-batch
summary: Launch a review of each pull request as its own agent in Orca
description: >-
  Launch PR reviews as background agents — one Orca worktree and agent terminal per PR — after working out how the PRs interact, so a review of one PR in a stack stops re-reporting the PR beneath it. Works for one PR or a dozen. Trigger on: "kick off this PR", "launch a review for 802", "review it in its own agent", "review these PRs", "kick off reviews for 795 796 800", "batch review", "fan out reviews in Orca", "review my whole review queue", "sweep my review queue", "review the never-reviewed PRs" — anything asking for a review to run somewhere else rather than here in this session. To review a PR inline in this conversation instead, use gadfly-review-pr, which this skill drives once per PR. Dispatch only: it launches the agents, reports which worktree each one is in, and stops. A sweep then closes its own idle tab. It does not supervise them, relay their questions, or report their findings. Never publishes, never merges.
argument-hint: "sweep [--max N] [--dry-run] [--quiet-repeats] | <PR refs — numbers, owner/repo#N, or URLs> [--max N] [--neighbors repo,...] [--force] [--review-cmd <cmd>]"
---

# Batch PR Review

**Read the runtime file first.** The skill's file bound `<root>` before it loaded this guide. Read `<root>/harnesses/<harness>/runtime.md`, where `<harness>` is `claude`, `pi`, or `codex`, for the harness you run in. A missing core or runtime file stops the run with an error that names the harness and the path. Every `<root>/…` path below resolves against this root. In Pi and Codex, stop here with "gadfly-review-batch runs in Claude Code only".

Run one review command per PR — `/gadfly:gadfly-review-pr` unless `--review-cmd` or `REVIEW_BATCH_REVIEW_CMD` names another — in parallel, in isolated worktrees, with each agent told how its PR relates to the work around it. A batch of one is a normal use — the point is not the count, it is that the review runs in its own tab and worktree instead of in the calling session.

This skill is a **driver, not an engine.** The reviewing belongs to the review command; what this owns is the part that skill cannot see — that these PRs arrived together, and that some of them are the same work split across commits, repos, or tickets. MUST NOT reimplement any of the review flow here.

**It dispatches; it does not supervise.** Once a wave is launched, the agents belong to the user, who follows them up in Orca. This skill MUST NOT relay an agent's question back to the user, MUST NOT present an agent's prompt as a choice to answer here, and MUST NOT summarize, quote or judge what any review found. An agent blocked on a question is not a problem to solve in this session — it is a terminal the user will open. Surfacing it here splits the decision across two places and costs the user the context the tab already has.

One narrow carve-out, done by `gadfly sweep` and never by this session: the sweep MAY send ONE message, the agent's own review command, to an earlier agent it finds at rest on an API error, or on a session limit whose reset has passed, and it MAY remove leftover subagent worktrees that pass its guards. Both are mechanical recovery, not supervision. The prohibition on relaying questions, reading findings, or answering for the user stands unchanged.

The one thing that IS reported is where the agents are: tab, worktree, one line each. That is the deliverable.

The one judgment call is the **related-PRs paragraph** in each agent's prompt. Everything else — the overlap graph, the placement, the collision check, the wave assignment — is read off GitHub and Orca by `gadfly batch plan`, and MUST NOT be re-derived by hand. It is deterministic so that the interesting failure (a stack whose middle PRs nobody requested) cannot be missed by inattention.

**This skill is not forked**, because Step 3 gates on the user. A forked skill runs as a subagent and cannot prompt.

## Prerequisites

- `gh` authenticated, and Orca running with its CLI on `PATH` (`orca status`). `gadfly doctor --for gadfly-review-batch` checks what this skill needs, and says how to mend each gap. Orca is required: `preflight` dies naming the fix when it is not up. Every repo in the batch MUST be an Orca repo (`orca repo add --path <clone>`), because Orca creates each review's worktree from it.
- loupe 0.26.0 or later on `PATH`, the floor gadfly-review-pr sets. Install it per gadfly-review-pr's Prerequisites. `preflight` and `plan` die without it whenever the review command writes loupe runs (the setting `batch.loupeCommands`); it is optional only for a `--review-cmd` outside that list. `wait` reads the mode from the plan and, if loupe has left `PATH` since, says so once and settles on pane state alone instead of dying mid-poll. **Loupe mode** is that combination, and `preflight` prints which mode is in force. `REVIEW_BATCH_LOUPE_CMDS` (comma-separated) replaces that list for one run, so a machine MAY opt another loupe-writing command in. In loupe mode, loupe drives the open-round checks, each agent's capture and `wait`'s confirmation, and an older or crashing binary is still refused. Outside it, a PR skips when you already approved or requested changes on GitHub at its head, or when its review worktree already sits at that head, which proves a launch, not a finished review. The prompt then carries no hand-off section, and `wait` settles on the pane state alone.
- The review command itself. The default, gadfly-review-pr, has its own Prerequisites. The queue, which feeds a review list here, is `gadfly queue`.
- A local clone of every repo in the batch. Found first in `orca repo list`, by each Orca repo's `origin`, so a clone at any depth (`<clone-root>/<group>/<repo>`) resolves. A repo Orca tracks twice is refused by `plan`, naming both clones, and skipped by `sweep` with the same reason. Then searched under each folder of the setting `cloneRoots`, which `$GADFLY_CLONE_ROOT` (colon-separated) still feeds, and `$REVIEW_BATCH_CLONE_ROOT` when that is unset, and beside, or under, the directory you are standing in. Those same roots resolve a bare `repo#123` typed from a directory that merely holds the clones, by reading the owner off that clone's `origin`; two clones of one name under different owners are refused rather than guessed.
- **Permission mode.** `launch` starts `claude "<prompt>"` with no permission flag, so each agent runs in whatever mode your settings make the default. In `default` mode it stops at the first Bash call your rules do not allow and waits in its Orca terminal until you answer there; `wait` reports that pane as `blocked` with what it is asking. This skill MUST NOT add `--dangerously-skip-permissions` to the agent's command: the agent executes PR-head code only under gadfly-review-pr's trust gate, and bypassing permissions removes the one check you still hold. For an unattended batch, allow the specific read-only commands in your settings instead.

- Every Orca call times out after 60 seconds and dies naming the call, because a hung `orca worktree ps` once wedged Orca for 17 minutes. `REVIEW_BATCH_ORCA_TIMEOUT_S` overrides the limit.

```sh
gadfly batch preflight
```

## Sweep — the whole review queue

Where `$ARGUMENTS` is `sweep`, or the ask is the whole queue rather than named PRs, run this in place of Steps 1–3:

```sh
[GITHUB_ORGS="<org> ..."] gadfly sweep [--max N] [--dry-run] [--quiet-repeats]
```

It reads the queue that `gadfly queue requested` prints, which searches the organizations of the setting `orgs` and leaves out what the setting `queue.exclude` names. It plans every PR in that queue, and prints a report. Print that report verbatim, housekeeping sections included. One sweep runs at a time: a second one refuses while the first holds `${XDG_STATE_HOME:-~/.local/state}/gadfly-review-batch/sweep.lock`, and a lock whose pid is dead is taken over with a warning. Measured: nine stale sweep sessions were once found running at the same time, slowing each other.

The sweep also does its own housekeeping and reports it in six sections, each printed only when it has something in it:

- **`Left the queue since the last sweep`** — the PRs in the previous sweep's queue that are not in this one. The sweep saves the queue it read to `sweep-state.json` beside the lock. The first sweep has nothing to compare with and prints no such section. A corrupt state file dies naming its path rather than being read as empty. Sessions diffed reports by hand for this about twenty times, once inconsistently.
- **`Nudged` / `Held for a session limit`** — before planning, the sweep reads the plan files' `launched` entries (the newest launch per PR), because only the plan records each agent's review command and head. For each agent Orca shows at rest, it reads the last screen. An agent stopped on an API error gets ONE message, its review command and PR number. An agent stopped on a session limit gets nothing, and the sweep reports it as held until the reset time the screen names, or for five hours after the stop when the screen names no time. The first sweep after that sends the one message. Each nudge is recorded in the state file, keyed by terminal and head, so it is never sent twice. An agent mid-turn, monitoring, asking, or parked on a hand-off is not touched and not reported.
- **`Cleaned up subagent worktrees`** — gadfly-review-pr's reviewer and verifier subagents leave detached `agent-<hex>` trees (`<clone>/.claude/worktrees/agent-<hex>`, or `<repo>-agent-<hex>` beside it). For each Orca repo in the queue, the sweep removes one only when it is clean, its commit is on another ref, no process has its cwd inside it, no review agent in that repo is working, and it has not changed for an hour. It never touches the main worktree, a `review-*` worktree, a branch checkout, or a locked tree. It reports a removed count, each kept tree with its reason, and each failure. A failure does not stop the sweep.
- **`Closed finished review tabs`** — for every `review-<abbrev>-<n>` worktree of every Orca repo, the sweep closes each agent's terminal when every loupe round of PR `<n>` is published and the agent has been done or idle for an hour. It keeps a tab whose agent is working, waiting on you, blocked, interrupted, or nudged in this sweep, a PR with an unpublished round or with no loupe round, and an agent that rested less than an hour, and says which. It also closes the pane that `loupe handoff` opened for a round, once that round is published, and keeps it while the round is captured, ready, returned or in any other state. It closes the whole tab only when the pane is the tab's last one. The worktree stays, so the next round of an open PR reuses it. This runs before planning, because a finished review's live tab would otherwise keep a changed PR from relaunching.
- **`Retired merged or closed reviews`** — for each `review-<abbrev>-<n>` worktree whose PR is merged or closed, the sweep removes the worktree and its folder through Orca, then deletes its branch and `refs/review-batch/pr<n>`. It keeps the worktree when the PR has an unpublished loupe round, its agent was nudged in this sweep, an agent in it is anything but done or idle or was interrupted, or the tree is locked, dirty, held by a process, or changed within the hour. It keeps the branch when its tip is neither the fetched PR head, an ancestor of it, nor on another ref outside `refs/review-batch/`, because deleting it would lose a commit. A detached worktree whose commit meets the same test is kept itself. A `refs/review-batch/pr<n>` with no worktree goes when its PR is merged or closed and has no unpublished loupe round. A failed `gh`, `orca` or `git` call keeps the item, prints a `FAILED` line, and does not stop the sweep. A `loupe list` that fails, or a loupe missing from `PATH`, keeps every review in both sections and says why, because a round might be unpublished.
- **`Launched before, and no agent is left`** — a review whose agent ended before it wrote a round is launched once more by the next sweep, with no word from you, once its terminal is gone: its `Launching` entry is the second launch, and `launch` says `launching again`. The sweep holds a review back in two cases, gives its place to the next PR, and names it in this section, once a day with `--quiet-repeats`: the terminal of its earlier launch is still open with no agent in it, which a closed tab clears, and it was launched twice at that head. Print the section. MUST NOT launch such a PR again in the sweep's session: a user who wants it names it, and that pick runs as an ordinary batch from Step 2.

`--dry-run` prints what it would nudge and remove, and sends, removes and saves nothing. It still writes plan files, which spend nothing.

`--quiet-repeats` leaves out each lasting line that a sweep already printed on the same day: the fault that stops the sweep, a warning, a `FAILED` or a `kept` line of the housekeeping, a `Skipped` line for a repository with no clone that Orca tracks, an agent that is held for a session limit, a review that the sweep gave up, and an unread review that holds the sweep back. A new line is printed at once, and so is a `kept` line whose reason changed. Pass it through when the ask carries it, as an hourly automation's does, and leave it out otherwise.

What the main report contains decides the rest:

- **`Unread reviews`** — a finished loupe draft is waiting on the user. Nothing was planned for launch. Go to Step 8.
- **An `auto plan:` line** — the `Launching` PRs are never reviewed, or were requested from you directly and gained a commit other than a base merge since your review. Nothing is running on them, and they are capped at `--max`. The sweep invocation is the approval for them, so Step 3's gate does not apply. Run Steps 4, 5, 7 and 8 against that plan path. It is always a single wave. A `--dry-run` sweep is the exception: it stops at its report and launches nothing.
- **`Your pick`** — what is left: team-only PRs, PRs blocked on their author or with nothing new, changed PRs nobody asked you to review, PRs whose only new commit merges the base, and launchable PRs past the `--max` cap. Print the report. MUST NOT prompt the user to choose among them. A user who wants one names it later, and that pick runs as an ordinary batch from Step 2, gate included. Where no auto plan is launching, go to Step 8 next.
- **`Nothing is waiting on your review.`** — the queue is empty. Go to Step 8.
- **Nothing, or housekeeping sections alone** — only with `--quiet-repeats`. An earlier sweep of the day already printed what holds this one back, and that sweep's tab still shows it. With exit status 0 it was the unread reviews. With exit status 1 and nothing on stderr it was the fault that stopped the sweep, such as an expired `gh` login. Nothing was planned for launch in either case. Print what the sweep printed, add one line that says an earlier sweep of today reported the rest, and go to Step 8. MUST NOT run the sweep again without the flag to see the lines.

## Step 1 — Read the arguments

Bind the PR references from `$ARGUMENTS`. Accepted forms: `123`, `#123` (the repo you are in), `repo#123`, `owner/repo#123`, or a full URL. Mixed repos in one batch are normal and fully supported.

Flags: `--max N` caps how many reviews run at once (default 4). In loupe mode, an agent waiting on your notes after its hand-off no longer counts toward it, though a send-back wakes it into Answer mode alongside the next wave. `--neighbors <repo,…>` widens the out-of-batch ticket edges to repos with nothing in the batch, at one `gh pr list` each. `--review-cmd <cmd>` sets the slash command each agent runs. `--force` re-reviews a head that already has a *published* loupe round, or outside loupe mode your own GitHub review or a review worktree at that head — and nothing else: a live tab and an unpublished draft still skip, because those mean two agents on one git index or work about to be lost. There is no flag that publishes: in loupe mode, every review lands as a loupe run the user publishes themselves.

## Step 2 — Get the facts

```sh
PLAN=$(gadfly batch plan <refs...> [--max N] [--force])
```

**`plan` writes the file and prints where it put it.** Do not redirect it: the path is `/tmp/review-batch-plan-<batch_id>.json`, and `batch_id` is a hash of the sorted refs, so it cannot be known before the run. Pass `$PLAN` to Steps 5 and 6. One hardcoded path meant a second batch planned while the first was still launching overwrote it, and the path had to be hand-suffixed on the fly four times in one session.

Because the id comes from the refs alone, **re-planning the same batch lands on the same file and keeps its `launched` array** — so a re-plan after trimming a skip does not re-open a tab on a PR of a wave already running. `launch` reads the `launched` arrays of every plan file of yours for that: a PR whose newest launch on record can still be at work is passed over with `already launched — skipping`. That is for fifteen minutes after that launch, for as long as that launch's terminal is open, and for as long as an agent is in its review worktree, whatever head and review command that launch had. Once the terminal is gone, `launch` starts the review again. Where the earlier launch was at the same head and for the same review command, it prints `launched before … launching again`. Where that second launch fails, `launch` prints `the launch failed — <reason>`, records it, launches the rest of the wave, and exits non-zero. `launch` and `wait` refuse a file whose own `plan_path` is not the path they were handed, naming both — that refusal is what stops wave 2 of one batch opening tabs on another batch's PRs.

The plan carries, per PR: identity and size, `headRefName`/`baseRefName`, the full `lineage` of open PRs it sits on, the `descendants` stacked on top of it, its `tickets`, its `overlaps`, and its assigned `worktree` and `wave`. Top-level `ticket_projects` lists the project keys it treated as real — check it when a `same-ticket` edge looks wrong, since a key absent from that list was read as prose and a spurious one can be excluded with `REVIEW_BATCH_TICKET_PROJECTS`. Read [references/plan-contract.md](references/plan-contract.md) for the field-by-field contract and what each overlap kind means.

Two things in it decide what happens next:

- **`skipped`** — PRs dropped before planning, each with a `skipReason`: an agent already in a live terminal of that review's Orca worktree, a finished loupe draft of this PR at its current head, or a review **already published** at that head (outside loupe mode, your GitHub review there, or the review worktree already at that head). All three mean work already exists that a second agent would fight, duplicate or simply repeat. Report them; MUST NOT launch them anyway. Measured: a PR with a published, approved round at its exact head was planned, launched, and cost a worktree, a tab and a full Opus session before the agent itself noticed. Only the already-reviewed cases are overridable, with `--force`.
- **`overlaps` is in-batch only, so a one-PR batch has none.** That is a property of the graph, not a statement that the PR stands alone. The neighbours outside the batch come from `neighbors`, `lineage` and `descendants`, all computed for every PR whatever the batch size — read those three, not `open_prs`, and MUST NOT re-derive the stack by hand. Measured: the first single-PR run produced an empty `overlaps` for a PR with three neighbours that all mattered.
- **`neighbors`** — open PRs outside the batch sharing this PR's ticket or ticket family, each with its `title` and `author`. Free: `plan` already fetches every open PR per repo for the lineage. Nobody is reviewing them, so they are context, never targets. `--neighbors <repo,…>` widens the search to repos with nothing in the batch, at one `gh pr list` per repo added — that is how a platform PR's paired backend PR surfaces. `shared-files` is deliberately absent from neighbours: it would cost a GitHub call per neighbour.
- **`lineage`** — the stack as it really is, including PRs that are not in the batch. A queue view collapses those, and an agent told the wrong parent diffs against the wrong ref and reports its ancestor's code as this PR's. Measured: a batch of four showed `#803` next to `#800` when two unrequested PRs sat between them.
- **`descendants`** — the open PRs already stacked on this one, transitively, including ones nobody requested. Nothing on the PR page shows them, and they are what makes a finding expensive: an interface this review asks to change is already consumed by every PR above it. A branching stack is flattened breadth-first, so two PRs sharing one base both appear.

## Step 3 — Show the plan and wait

Print a compact table — PR, title, author, size, base, tab, wave — then the overlap map as an indented tree per repo, marking which PRs in each stack are in the batch and which are not. Then stop and wait for approval.

The gate is not ceremony. Each agent is a full Opus session on a real diff, so a batch of seven is a serious spend, and a mis-parsed PR list spends it on the wrong PRs. Where the batch exceeds `--max`, say how many waves that means. Where it is large, say so plainly: every agent draws on the user's plan usage.

## Step 4 — Write one prompt per PR

This is the half that no program can do. For each PR in `launch`, write `<scratchpad>/review-batch/<tabLabel>.md` — the plan's own `tabLabel` with its `#` replaced by `-`, so `wa#795` is `wa-795.md`. The repo has to be in the name: keyed on the number alone, two repos' `#37` in one wave read one file and the second agent launches against the right diff with the first PR's instructions. Each file contains:

- The task line: review `<repo>#<number>` (title, author, size) and `Run: <review_cmd> <number>`, from the plan's `review_cmd`.
- Only in loupe mode (the plan's `loupe` is non-null), the hand-off rule: at the skill's loupe hand-off, take its pane hand-off — `loupe handoff` opens `loupe review` for the user in a pane beside this one — then wait for their notes and answer them as gadfly-review-pr's Step 10.9 describes. Never run `loupe publish`, and never send to, read, resize, close or reuse the review pane. The user reviews and publishes themselves.
- **The diff scope**, which is the finding that makes this skill worth running: the worktree branch contains the ancestor PRs' commits, so the honest scope is `git diff origin/<baseRefName>...HEAD`, and anything belonging to an ancestor is another agent's problem. Name the base ref explicitly — "not main" where the base is another PR's branch, because that is the mistake an agent makes on its own. This range decides where a finding *lands*, not what the agent *reads*: see the stack bullet below.
- The stack, drawn as one line bottom to top from `lineage` plus `descendants`, marking which PR is *this* agent's and naming the ones nobody requested so it knows not to review them.
- **Where `descendants` is non-empty**, the instruction to judge the PR as one body of work with the stack above it. A stack usually merges in one go, so a defect in this PR's diff that a PR above fixes is not a finding. `launch` fetches each descendant's head to `refs/review-batch/pr<n>`, and fetches the stack's bottom base, `lineage[0].base`. The agent then fetches nothing itself, because a fetch from its terminal stops on a permission prompt. The prompt MUST name the range to read, `origin/<lineage[0].base>...refs/review-batch/pr<top>`, once per top where the stack branches. The prompt MUST carry the rule as well. A finding in this PR's lines MUST NOT be dropped unless a PR above fixes it fully, at every top, and every PR from this one up to the fixer is open and not a draft. A draft in between holds the stack back, so the fix does not ship with this PR. The agent checks that with `gh pr view`, which gadfly-review-pr already runs, so the check adds no permission prompt. A partial fix, or a fix in a draft, keeps the finding, and the finding MUST name that PR. A defect in another PR's lines MAY ship only as a `note` naming the owning PR, which matches gadfly-review-pr's own rule for defects outside the diff. Measured: a stacked PR's review was told not to read the PR above it, so the findings that PR resolves landed on the one below.
- **The related PRs, one bullet each, saying why the relation matters** — not that an edge exists but what it would mean for this review. Turn each `overlaps` entry into a reason a reviewer would act on: a `stack-parent` is an API this PR consumes; a `stack-child` is code already built on what lands here, so a wrong signature costs every PR above it; `same-ticket` in another repo is the other half of one feature, and behavior that contradicts it is the finding worth having; `shared-files` is two PRs editing one file, where the merge order decides who wins; `ticket-family` is one push spread across adjacent tickets, which is where a cross-repo contract silently disagrees with itself; `cross-repo-project` is the weakest and MUST be written as a **candidate, not a claim** — same project, different repos, nothing stronger linking them, so the bullet names both PRs and asks the agent to read the titles and check whether one calls the other, saying plainly that the link is unconfirmed. Measured: wa#865 (ABC-439) and mc#37 (ABC-340) were two halves of one feature 99 ticket numbers apart, and only reading the titles caught it. The related-PRs paragraph is already the one human judgment call here, so the fix is to feed that judgment more candidates rather than to assert a relationship the graph cannot verify.
- **The neighbours, if `neighbors` is non-empty** — the same one-bullet-each treatment, but marked **not in the batch, nobody is reviewing it**: these are open PRs sharing this PR's ticket or its ticket family, and they are context for judging this PR, never something to review.
- Where it is: the worktree path and branch, do not touch other worktrees or the main clone, and `mise trust && mise install` then `mise tasks` if it needs to run anything.
- That sibling PRs are being reviewed in parallel by other agents, so it should stay in its lane.

[references/prompt-template.md](references/prompt-template.md) holds the skeleton — that section order as fill-in slots, plus the relation line to write per overlap kind. The template holds the shape; the prose above holds the judgment. Use it rather than writing each prompt from scratch: five hand-written prompts in one session drifted in structure with no skeleton to work from.

Keep each prompt to what changes that agent's behavior. A prompt that recites the whole batch buries the two lines that set its scope.

## Step 5 — Launch a wave

One command per wave:

```sh
gadfly batch launch <plan-path> \
  --wave <N> --prompt-dir <scratchpad>/review-batch [--dry-run]
```

It reads each `launch` entry in that wave, launches it from the fields the plan already carries, and records each launch in the plan's `launched` array in place — which is what `wait` reads. MUST NOT launch an agent by hand or edit that array; every field copied by hand is a place a typo puts the wrong branch in a worktree.

After the wave opens, `launch` confirms that each agent picked up its prompt. It polls Orca's pane state for up to ten minutes (`REVIEW_BATCH_CONFIRM_S`), long enough for a repo setup that installs toolchains, and prints one line per PR: `started`, `setup failed: <last line the setup printed>`, or `not confirmed after <n>s`. Any PR that did not start makes `launch` exit non-zero, after the whole wave has been checked. `--dry-run` skips the check, and `--no-confirm` turns it off. Measured: a one-wave sweep skips `wait`, so a setup that died left ot#1087 unreviewed and nothing said so.

Prompt files are `<tabLabel>.md` under `--prompt-dir` (`wa-795.md`), matching Step 4. A missing one kills the whole wave before anything opens — half a wave launched is worse than none, because the tabs that started are real spend with no undo. `--dry-run` previews every invocation and creates nothing. A PR whose launch is on record is skipped while that launch can still be at work, so re-running a wave after a mid-wave failure does not open a second tab on the PRs that did start, also when a setup runs longer than the check waits.

For each PR, `launch` fetches `pull/<n>/head` into a private ref. Where the plan lists `descendants`, the same fetch pulls each of their heads into `refs/review-batch/pr<n>` and the stack's bottom base, `lineage[0].base`, into `origin/`. It then has Orca create the review's worktree from it (`orca worktree create --base-branch`) or resets the one an earlier round left. It moves the card to **In Review**, then opens one terminal that runs the repo's Orca setup script and, only if that succeeds, the agent. A plan can still be trimmed before a launch: `launch` reads the file as it is.

Each review worktree nests under the dispatching session's own Orca worktree (`orca worktree current`), so one batch's reviews sit together even across repos, and a reused worktree is reparented there too. Run outside an Orca worktree, the parent falls back to the repo's main worktree (`--parent-worktree id:<repoId>::<repoRoot>`). A dispatcher that is itself a review worktree is not used, so reviews do not chain under each other. Any other `orca worktree current` failure stops the launch, so one PR of a wave cannot land under a different parent.

**An untrusted PR is reviewed by reading only.** The review runs unattended, so for a PR from a fork or from an author who is not an owner, member or collaborator, `launch` skips the repo setup, which would install that PR's dependencies, and starts `claude --setting-sources user`, so the PR's own `.claude` settings and hooks never load. It creates the worktree at the base branch and then resets it to the PR head with git hooks off, so no hook runs the PR's tracked scripts. It also turns git's hooks and its file monitor off for the agent and for every command that the agent starts, so the agent's own `git status` runs none either. It also marks the worktree's mise config untrusted, in case an earlier round trusted that path. Two gaps stay. A parent folder listed in mise's `trusted_config_paths` still trusts the PR's mise config, so keep review worktrees out of any such folder. And a shell prompt that runs git in the terminal's folder runs outside the agent, with hooks on. Its launch line ends `untrusted (<reason>)`, and its prompt MUST carry the untrusted line from the template. Orca still applies its symlinks to the worktree.

Orca owns the worktree, so it is a *functional* one: Orca's symlinks (`.env` files and the rest) are applied, and the setup script is read from `orca repo show` at launch rather than copied here. The path is Orca's workspace directory plus the plan's `worktreeName` (`review-wa-795`), and the branch is Orca's `<gitUsername>/<worktreeName>`. The setup runs in the agent's terminal rather than Orca's setup terminal, because Orca's gives nothing to wait on and an agent started beside it would race it.

Its output is one `repo#n: terminal (label, worktree)` line per PR, then the pickup check's lines. An Orca refusal dies naming the call and Orca's message.

It refuses rather than guesses in three cases, each of which means reviewing the wrong code otherwise: a reused worktree on a branch that is not Orca's for its name, a reused worktree with uncommitted changes (refreshing it would `reset --hard` over someone's work), and a new worktree whose head is not the PR's.

Every review is its own Orca card in the **In Review** column, titled `<tabLabel> review` — the repo's segment initials and the PR number (`wa#795 review`, `mc#37 review`). A repo whose initials collide with another's takes the label set for it in a flavor's optional `batch/abbrev.json`: the table of the first flavor that has one, from the chosen flavor toward the default. Without an entry, `launch` stops on the collision and names that file. The prefix keeps two repos' `#37` apart on one board. Do not invent a label; `launch` sets it. What reads the label as a key is the prompt filename in Step 4. A finished batch is torn down by archiving its cards in Orca.

## Step 6 — Gate the next wave

**Single-wave batches skip this step entirely.** There is nothing to sequence, so go straight to Step 7. Calling `wait` on a lone wave buys nothing and turns a dispatch into a vigil.

For a multi-wave batch, `wait` exists for exactly one purpose: holding wave N+1 back until wave N frees its slots, so `--max` keeps meaning something.

```sh
gadfly batch wait <plan-path> --wave <N>
```

Run it in the background and let its notification wake you, then launch the next wave from Step 5.

Outside loupe mode, a pane that stops after working settles as `done`, because there is no run to confirm. An agent Orca flags as interrupted settles as `interrupted`, and one whose row vanishes after working settles as `lost`. Both make `wait` exit non-zero.

**Its per-pane lines are scheduling input, not a status report.** `blocked`, `never started`, `interrupted`, `lost`, `giving up`, `stopped with no loupe run` and `stopped with loupe run … unfinished` all mean the same thing to this skill: that slot is free, release the next wave. MUST NOT read the `asking:` continuation to the user, MUST NOT open a pane's scrollback to find out what it wants, and MUST NOT turn any of it into a question. The user is watching those tabs.

The one exception is `never started`, which is this skill's own failure rather than an agent's: a launch that never produced an agent (a dead tab, an unauthenticated Claude account) means the PR was never dispatched at all. Name those PRs plainly in Step 7 so the user knows they are not running. Every other line is the user's to act on in the tab.

Because this step is skipped for a single-wave batch, so is this check. `launch`'s own pickup check covers the gap: a single-wave batch learns from it which PRs never started.

## Step 7 — Report where they are

One line per PR: the label, the terminal handle and the worktree path. Then the skipped PRs with their reasons. That is the whole report.

Name every PR that did not start: `launch`'s `setup failed` and `not confirmed` lines, its `the launch failed — <reason>` lines, the PRs `launch` refused outright (it dies non-zero naming the PR), and, where Step 6 ran `wait`, its `never started` lines. Name each `already launched — skipping (its terminal … is still open …)` line too, with what it says to do: that review starts only once its tab is closed. MUST NOT claim a PR never started without one of those lines to show for it.

MUST NOT report per-agent progress, findings, counts, verdicts or questions — not because they are uninteresting but because they are already on screen in the tab that owns them, with the context this session does not have. A batch's deliverable is a set of running agents, not a summary of what is happening inside them.

Where the plan's `loupe` is non-null, say once, not per PR, what a finished agent does: its `loupe review` opens in a pane beside the agent's in its Orca worktree and waits there for notes, re-arming up to three times at 28 minutes each before it stops, after which re-invoking the review command on that PR answers a send-back.

**The skill dispatches and stops.** It posts nothing to GitHub, publishes no review, waits on no answer, and MUST NOT route into another skill to act on what the reviews found. A sweep then goes to Step 8. A batch of named PRs stops here.

## Step 8 — Close the dispatching session

A sweep left open after its report is a tab that waits on nothing, and an hourly sweep leaves one behind every hour. Close it when nothing in it waits on the user. A batch of named PRs MUST NOT run this step: the user just answered its gate and is likely still reading.

```sh
gadfly batch close-session
```

Run it only when all of these hold:

- This is a sweep, not a `--dry-run` one. A dry run is a preview the user is reading.
- The sweep command was this session's first message. A session that held other work before it belongs to the user, and MUST NOT be closed.
- Nothing failed. `launch` exited zero, and no `setup failed`, `not confirmed` or `never started` line was printed. In a sweep, no `nudge FAILED` or `FAILED` cleanup line was printed either, and the sweep did not stop on a fault that it printed. A failure is something the user has to see, so the tab stays open with it on screen. A `--quiet-repeats` sweep that exited 1 and printed nothing is no new failure: the tab of the sweep that printed the fault stays open with it.
- Nothing is waiting on an answer. The session has asked the user nothing that is still open.

Print the Step 7 report first, then make `close-session` the last tool call of the turn. It starts a detached closer and returns at once. The closer waits for the turn to end, then for 60 seconds more (`REVIEW_BATCH_CLOSE_GRACE_S`), and closes the tab. Where other panes share the tab, it closes only its own pane. It leaves the tab open if a new message arrives, if the session starts working again, if it stops to ask something, or if the turn does not end within 30 minutes (`REVIEW_BATCH_CLOSE_DEADLINE_S`). Each outcome is logged to `${XDG_STATE_HOME:-~/.local/state}/gadfly-review-batch/close-session.log`. Outside an Orca terminal it closes nothing and says so. The transcript survives the close, so `claude --resume` still reopens the report.

# review-batch decision library

## Overview

This folder holds the decision logic of the [review-batch](../review-batch) script as twelve small CommonJS modules. Each export takes data that the script has already gathered (GitHub PR metadata, Orca worktree and terminal rows, loupe runs, `git worktree list --porcelain` text, `lsof` output, captured terminal screens) and returns a parsed value, a keep, close or abort decision, an argument list, or rendered markdown.

The modules run no child process, write no file, and read no clock. Times, environment objects and lookups arrive as arguments, so a test beside them can require a module and call it directly. `review-batch` is the only non-test consumer. [launch-tab](../launch-tab) requires none of them.

## Interface

Every symbol below is in its file's `module.exports`. "Internal" marks an export that `review-batch` does not import.

- `cleanup.js`: which leftover subagent worktrees may go.
  - `parsePorcelain(text)` returns one `{ path, head, branch, detached, locked, prunable }` record per `worktree` line of `git worktree list --porcelain`. [cleanup.js:parsePorcelain]
  - `subagentTrees(trees, repoName)` returns the records that are leftover `agent-<hex>` trees of one clone. [cleanup.js:subagentTrees]
  - `keepReason(f, { nowMs, minIdleMs, reviewWorking })` returns the reason a candidate tree stays, or `null` when every guard passed. `f` carries the caller's facts: `error`, `locked`, `dirty`, `reachable`, `inUse`, `mtimeMs`. [cleanup.js:keepReason]
  - `cwdHolder(lsofOut, dir)` returns the pid whose working directory is `dir` or below it, read from `lsof -a -d cwd -Fn` output, or `null`. [cleanup.js:cwdHolder]
- `closer.js`: when the dispatching pane may be closed.
  - `closeStep({ agent, startPrompt, settledAt, now, graceMs })` returns `{ action: 'abort', why }`, `{ action: 'wait', settledAt }` or `{ action: 'close' }` for one poll. [closer.js:closeStep]
  - `closeArgs(terminals, terminal, tabId, truncated = false)` returns `['terminal', 'close', '--terminal', terminal]`, plus `'--tab'` when that is safe. [closer.js:closeArgs]
- `commands.js`: the review command constants.
  - `DEFAULT_REVIEW_CMD` is `'/gadfly:gadfly-review-pr'`. [commands.js:DEFAULT_REVIEW_CMD]
  - `LOUPE_REVIEW_CMDS` is the list of review commands that write loupe runs: `['/gadfly:gadfly-review-pr', '/gadfly-review-pr']`, or the comma-separated value of `REVIEW_BATCH_LOUPE_CMDS` when that variable is defined. [commands.js:LOUPE_REVIEW_CMDS]
- `env.js`: configuration read from an environment object that the caller passes in.
  - `cloneRoots({ env, cwd, repoRootFrom })` returns the clone search roots in order: the colon-separated entries of `GADFLY_CLONE_ROOT` (or `REVIEW_BATCH_CLONE_ROOT` as a fallback), then the parent of the repo root and the repo root, or `cwd` when there is no repo root. [env.js:cloneRoots]
  - `queueCommand()` returns the command that prints the queue of reviews as JSON: `gadfly` with the arguments `queue requested --format json`. `INSTALL_GADFLY` is the command that installs gadfly, for the message of a sweep that finds none. [env.js:queueCommand] [env.js:INSTALL_GADFLY]
  - `abbrevOverrides(env)` returns the label table from `$GADFLY_OVERLAY/batch/abbrev.json`, keyed by lowercase repo name, or `{}` when the variable is unset or the file is absent. [env.js:abbrevOverrides]
- `overlap.js`: relations between PRs, read from GitHub metadata only.
  - `projectKeysFromBranches(branchNames, extra)` returns the `Set` of ticket project prefixes seen as `KEY-nnn` in the branch names, plus every token of `extra`, split on whitespace or commas and upper-cased. [overlap.js:projectKeysFromBranches]
  - `lineage(number, openPrs)` returns the stack below a PR as `{ number, head, base }` entries, bottom first, ending with the PR itself. [overlap.js:lineage]
  - `descendants(number, openPrs)` returns the open PRs stacked above a PR, transitively. [overlap.js:descendants]
  - `buildOverlaps(batch, openPrsByRepo, projects = null)` returns `{ keyed, overlaps }`. `keyed` is the batch with a `tickets` array on each PR. `overlaps` maps each `ref` to edges whose `kind` is `stack-parent`, `stack-child`, `same-ticket`, `ticket-family`, `shared-files` or `cross-repo-project`. [overlap.js:buildOverlaps]
  - `buildNeighbors(keyed, openPrsByRepo, projects = null, exclude = null)` maps each `ref` to cards for open PRs outside the batch, of `kind` `same-ticket` or `ticket-family`. [overlap.js:buildNeighbors]
  - `assignWaves(batch, openPrsByRepo, max)` returns a sorted copy of the batch where each PR gains `wave`, starting at 1. [overlap.js:assignWaves]
  - Internal: `ticketKeys(pr, projects = null)`, `stackEdges(openPrs)`, `ticketFamily(aKeys, bKeys, window = 4)`, `crossRepoProject(a, b)`, `sharedFiles(aFiles, bFiles)`, `stackDepth(pr, openPrsByRepo)`. [overlap.js:ticketKeys] [overlap.js:stackEdges] [overlap.js:ticketFamily] [overlap.js:crossRepoProject] [overlap.js:sharedFiles] [overlap.js:stackDepth]
- `placement.js`: names, existing worktrees, and whether a review already covers a PR at its head.
  - `tabLabelFor(repo, number, overrides = {})` returns the Orca card title `<label>#<number>`. [placement.js:tabLabelFor]
  - `worktreeNameFor(repo, number, overrides = {})` returns `review-<label>-<number>`. [placement.js:worktreeNameFor]
  - `findReviewWorktree(worktrees, repoId, number, name)` returns this PR's review worktree under any label, or `null`. [placement.js:findReviewWorktree]
  - `findLiveTab(worktree)` returns `{ pane_id, agent_status }` for a worktree with a live terminal and an agent, or `null`. [placement.js:findLiveTab]
  - `roundFacts(show)` reduces one `loupe show` answer to `{ headSha, summary, awaiting }`, or returns `null` for a missing answer. [placement.js:roundFacts]
  - `runCollision(runs, repo, number, factsByRef, headSha)` returns `{ ref }` when the newest unpublished loupe round at the PR head is finished, or `null`. It does not look at an older round at that head. [placement.js:runCollision]
  - `publishedCollision(runs, repo, number, factsByRef, headSha)` returns `{ ref }` for the newest published round when it is at the PR head, or `null`. [placement.js:publishedCollision]
  - `answerRound(runs, repo, number, factsByRef, headSha)` returns `{ ref }` for a newest round that is unpublished, at an older head, and still owed an answer, or `null`. [placement.js:answerRound]
  - `githubReviewAtHead(reviews, login, headSha)` returns `{ id, state }` for the viewer's latest deciding GitHub review on the head commit, or `null`. [placement.js:githubReviewAtHead]
  - `batchId(refs)` returns six hex digits of the SHA-1 of the sorted refs. [placement.js:batchId]
  - `planPathFor(id)` returns `/tmp/review-batch-plan-<id>.json`. It names the path and touches no file. [placement.js:planPathFor]
  - `planPathMismatch(argvPath, planPath)` returns refusal text, or `null` when both name the same file. [placement.js:planPathMismatch]
  - `launchedFor(launched, pr, reviewCmd)` returns the earlier launch record of this PR at this head and review command, or `null`. [placement.js:launchedFor]
  - `stackArgs(pr)` returns the `--stack-pr <n>` and `--stack-base <ref>` arguments for `launch-tab`, or `[]`. [placement.js:stackArgs]
  - Internal: `repoAbbrev(repo, overrides = {})`, `findWorktree(worktrees, repoId, name)`, `isFinished(facts)`. [placement.js:repoAbbrev] [placement.js:findWorktree] [placement.js:isFinished]
- `refs.js`: PR references and clone lookup.
  - `parseRef(raw, cwdRepo, resolveShorthand = null)` returns `{ repo, number }` or `{ error }` for a PR URL, `owner/repo#N`, `repo#N`, `#N` or `N`. A string that it cannot parse comes back as `{ error }`. It has no `try`, so a `raw` that is not a string, or a `resolveShorthand` that throws, does throw. [refs.js:parseRef]
  - `originSlug(url)` returns `owner/name` from a git remote URL, or `null`. [refs.js:originSlug]
  - `ownerFromClones(clones)` returns the one distinct `slug` among the clones, or `null`. [refs.js:ownerFromClones]
  - `clonesOf(clones, repo)` returns the `dir` of each clone whose slug equals `repo`. [refs.js:clonesOf]
  - `clonesNamed(clones, name)` returns the clones whose repo name is `name`, under any owner. [refs.js:clonesNamed]
- `retire.js`: what the sweep may close or remove once a review is finished.
  - `prOfReviewName(name)` returns the PR number in a `review-<label>-<n>` worktree name, or `null`. [retire.js:prOfReviewName]
  - `loupeState(runs, repo, number)` returns `'none'`, `'published'` or `'unpublished'`. [retire.js:loupeState]
  - `tabKeepReason({ agent, loupe, nowMs, minIdleMs })` returns why an agent's tab stays open, or `null` to close it. [retire.js:tabKeepReason]
  - `retireKeepReason({ prState, loupe, agents, facts, nowMs, minIdleMs })` returns why a review worktree stays, or `null` to remove it. [retire.js:retireKeepReason]
  - `branchKeepReason({ onPrRef, onOtherRef })` returns why a retired review's branch stays, or `null` to delete it. [retire.js:branchKeepReason]
- `settle.js`: what one poll of a launched pane means.
  - `orcaPane(worktrees, worktreeId, paneKey)` returns `null` or `{ pane: { agent_status } }`. [settle.js:orcaPane]
  - `paneOutcome(s, pane, got, elapsedMs, graceMs)` returns `null` while pending, `{ failed: true, line }`, `{ failed: true, blocked: true, line }`, `{ monitoring: true }` or `{ stopped: <status> }`. [settle.js:paneOutcome]
  - `promptAsk(captured, max = MAX_ASK)` returns one line of at most `max` characters (120 by default) naming what a blocked pane asks, or `null`. [settle.js:promptAsk]
  - `loupeEvidence(runs, factsByRef, ref, headSha, launchedAtMs, answerRef)` returns `{ ref, done }` for the loupe round that decides whether a stopped agent finished, or `null`. [settle.js:loupeEvidence]
  - `pickupOutcome(status, tail)` returns `{ started: true }`, `{ setupFailed: <line> }` or `null` while undecided. [settle.js:pickupOutcome]
  - Internal: `MISSES_BEFORE_GONE` is `3`. [settle.js:MISSES_BEFORE_GONE]
- `stall.js`: whether an idle agent stopped on something that a re-run fixes.
  - `classifyStall(screen)` returns `{ kind: 'limit', line, reset }`, `{ kind: 'api-error', line }` or `null`. [stall.js:classifyStall]
  - `resetInstant(reset, sinceMs, tz = reset.tz ?? undefined)` returns the epoch milliseconds of the first instant at or after `sinceMs` whose wall clock reads the reset time. An omitted `tz` is the zone that the screen named. It throws when it finds no such instant, and `Intl.DateTimeFormat` throws for a zone it does not know. [stall.js:resetInstant] [stall.js:wallAsUtc]
  - `nudgeKey(handle, headSha)` returns `<handle>@<headSha>`, the key that a nudge is recorded under. [stall.js:nudgeKey]
  - Internal: `parseReset(line)` returns `{ hour, minute, tz }` or `null`. [stall.js:parseReset]
- `sweep.js`: the sweep's queue classification and report text.
  - `queueRefs(reviews)` returns `<repo>#<number>` for each entry of the queue's `reviews` array. [sweep.js:queueRefs]
  - `classifySweep(reviews, plan, max)` returns `{ unread, auto, rest, skipped }`. [sweep.js:classifySweep]
  - `renderSweep({ unread, rest, skipped }, { reviews, launched = [], lateSkips = [], autoPlan = null, sections = [] })` returns the report as markdown. [sweep.js:renderSweep]
  - `queueSnapshot(reviews)` returns `{ ref, title }` entries for the next sweep to compare against. [sweep.js:queueSnapshot]
  - `leftQueue(previous, reviews)` returns the earlier entries that are no longer in the queue, or `null` on a first sweep. [sweep.js:leftQueue]
  - `renderLeft(left)`, `renderNudges({ nudged = [], held = [] }, dryRun = false)`, `renderCleanup({ removed = [], kept = [], failed = [] }, dryRun = false)`, `renderTabCloses(result, dryRun = false)` and `renderRetired(result, dryRun = false)` each return markdown, or `null` when there is nothing to say. Each returns one section, except `renderNudges`, which can return two: the nudges, and the agents held for a session limit. [sweep.js:renderLeft] [sweep.js:renderNudges] [sweep.js:renderCleanup] [sweep.js:renderTabCloses] [sweep.js:renderRetired]
- `trust.js`: whether a PR's code may run unattended.
  - `prTrust(pull)` returns `{ trusted, reason }` for a GitHub pull object. `reason` is `'unknown'`, `'fork'`, `'outside author (<association>)'` or `null`. [trust.js:prTrust]
  - `trustArgs(pr)` returns `[]` when `pr.trusted === true`, else `['--untrusted']`. [trust.js:trustArgs]

This folder has no subdirectories.

## Invariants

- A removal check that cannot run refuses. `keepReason` tests `f.error` first, then `locked`, `dirty`, `!reachable`, `inUse`, `reviewWorking`, and last the idle time. It returns `null` only when all of them pass. [cleanup.js:keepReason]
- A subagent tree candidate is never the first porcelain entry (the main worktree). It is detached, has no branch, is not prunable, its name does not start with `review-`, and its name matches `agent-<hex>` after an optional `<repo>-` prefix. [cleanup.js:subagentTrees]
- `cwdHolder` matches a path only when it equals `dir` or starts with `dir/`, so a sibling folder that shares a prefix does not match. [cleanup.js:cwdHolder]
- `closeStep` returns `close` only for state `done` or `idle` that has lasted `graceMs`. It aborts when the row is gone, the turn was interrupted, the prompt differs from `startPrompt`, the state is `waiting` or `blocked`, the pane works again after a rest, or the state is unknown. [closer.js:closeStep]
- `closeArgs` adds `--tab` only when `tabId` is set, the list is not truncated and shows this terminal, and no other non-orphaned terminal shares the tab. [closer.js:closeArgs]
- `REVIEW_BATCH_LOUPE_CMDS` replaces the default list and does not extend it. The list is fixed when the module loads. [commands.js:LOUPE_REVIEW_CMDS]
- `abbrevOverrides` throws for a file that is present but unreadable, not valid JSON, not a plain object, or holds a label that does not match `/^[a-z0-9]+$/`. It does not fall back, because a dropped label renames that repo's review worktrees. [env.js:abbrevOverrides]
- `queueCommand` reads no variable. `PR_QUEUE_BIN`, which once named the queue's program, is not read. [env.js:queueCommand]
- Ticket prefixes in `NEVER_A_PROJECT` (for example `UTF`, `SHA`, `HTTP`, `CVE`) never yield a ticket key. [overlap.js:ticketKeys]
- A PR is a stack parent only when it is not cross-repository and its head is not the default branch. [overlap.js:stackEdges]
- `buildOverlaps` adds a stack edge only when both PRs are in the batch, a `shared-files` edge only within one repo, and a `cross-repo-project` edge only when no other edge links the pair. `buildNeighbors` never emits `shared-files`. [overlap.js:buildOverlaps] [overlap.js:buildNeighbors]
- Wave order is stack depth ascending, then `ref`. The source states that this is a reading order and not a dependency order. [overlap.js:assignWaves]
- A repo's label MUST NOT depend on which PRs are in the batch. It is the override for the lowercase repo name, else the initials of the hyphen-separated segments, else the first three characters. [placement.js:repoAbbrev]
- `findReviewWorktree` and `prOfReviewName` accept the same name shape, `review-<label>-<number>` with a label that holds no `-` or `/`. A label that one accepts and the other rejects leaves a review that is never swept or retired. [placement.js:findReviewWorktree] [retire.js:prOfReviewName]
- A loupe round is finished only when it has a summary and no note still awaits an answer. A note awaits an answer when its status is `open` and no reply names it. [placement.js:isFinished] [placement.js:roundFacts]
- `publishedCollision` returns `null` whenever an unpublished round is at the PR head, so an unfinished draft is resumed and not skipped. [placement.js:publishedCollision]
- Only `APPROVED` and `CHANGES_REQUESTED` count as a GitHub review at the head. [placement.js:githubReviewAtHead]
- `batchId` sorts the refs before it hashes them, so a re-plan of the same batch reaches the same plan file. [placement.js:batchId]
- One batch's wave MUST NOT be launched against another batch's plan. `planPathMismatch` refuses a plan with no `plan_path` and a plan whose `plan_path` names another file. It compares the paths after it resolves each folder's real path. [placement.js:planPathMismatch]
- A launch record with no `head_sha` or no `review_cmd` still matches on that field, so an old plan never opens a second tab. [placement.js:launchedFor]
- The `#` is mandatory on the qualified reference forms. A bare `repo#N` takes its owner from `cwdRepo`, then from `resolveShorthand`, else it is an error. [refs.js:parseRef]
- Slugs are compared whole. `ownerFromClones` returns a slug only when exactly one distinct slug exists. [refs.js:clonesOf] [refs.js:ownerFromClones]
- A tab closes only when the agent is not interrupted, is `done` or `idle`, its PR has a loupe round and none is unpublished (`loupe` is `'published'`), Orca gives a finite `stateStartedAt`, and the agent has rested for `minIdleMs`. A PR with no loupe round keeps its tab. [retire.js:tabKeepReason]
- A review worktree is removed only when the PR is `MERGED` or `CLOSED`, no loupe round is unpublished, every agent in it is `done` or `idle` and not interrupted, and `keepReason` passes. `retireKeepReason` calls `keepReason` with `reachable: true` and `reviewWorking: null`, so those two guards never fire here: a tree whose commits are on no other ref is still retired, and `branchKeepReason` judges the commits. [retire.js:retireKeepReason]
- A branch is deleted only when its tip is on the PR ref or on another local ref. [retire.js:branchKeepReason]
- A pane counts as gone only after `MISSES_BEFORE_GONE` consecutive misses. Idleness counts only after the pane was seen working. `blocked` and `interrupted` fail at once. [settle.js:paneOutcome]
- `orcaPane` checks `interrupted === true` before the state, because Orca reports an interrupted turn as `done` plus that flag. [settle.js:orcaPane]
- Knowing that a pane is blocked never depends on `promptAsk`: it returns `null` when it finds no prompt, and the caller keeps its own line. [settle.js:promptAsk]
- A setup failure needs a whole line that matches `/^review-batch: setup failed \(exit \d+\)$/`. That text is what `launch-tab` prints, so the two must change together. [settle.js:pickupOutcome]
- `classifyStall` reads only the last 40 non-empty lines, bottom up, and matches a limit or an API error only at the start of a line. It stops with `null` at the first line that starts with a transcript mark and is not itself a match, so an error above the last mark is never matched. An API-error line that says `Retrying in` is not a stall. [stall.js:classifyStall] [stall.js:MARK_RE]
- The nudge key includes the head SHA, so a push makes a new key. [stall.js:nudgeKey]
- Any skipped plan entry that carries `openRun` stops all auto-launching, unless its queue entry is in bucket `clear`. An entry auto-launches only in bucket `never_reviewed`, or in bucket `changed_since_review` with assignment `direct` and `non_merge_count > 0`. At most `max` entries auto-launch, in queue order. [sweep.js:classifySweep]
- The report MUST NOT claim a launch that will not happen. `renderSweep` throws for an unread or launched ref that is not in `reviews`. [sweep.js:renderSweep]
- Trust fails closed. A pull that cannot be read is `unknown`, a head repo that differs from the base repo is `fork`, and the author association must be `OWNER`, `MEMBER` or `COLLABORATOR`. Only `pr.trusted === true` omits `--untrusted`. [trust.js:prTrust] [trust.js:trustArgs]

## Side Effects

- Reads `process.env.REVIEW_BATCH_LOUPE_CMDS` once, when the module loads. This is the only direct `process.env` read in the folder. [commands.js:LOUPE_REVIEW_CMDS]
- Reads the file `$GADFLY_OVERLAY/batch/abbrev.json` with `readFileSync`. [env.js:abbrevOverrides]
- Reads `GADFLY_CLONE_ROOT` and `REVIEW_BATCH_CLONE_ROOT` from the `env` object that the caller passes, and calls the caller's `repoRootFrom(cwd)`. [env.js:cloneRoots]
- Calls `realpathSync` on the folder of each of the two paths it compares. It reads the file system and changes nothing. [placement.js:planPathMismatch]
- Uses `Intl.DateTimeFormat`, with the zone that the screen named, or the process's local time zone when it named none. [stall.js:resetInstant]
- Mutates the caller's state object: it writes `s.misses` and `s.everWorked`. [settle.js:paneOutcome]
- Child processes, file writes and deletes, network calls, timers, process signals and output to stdout or stderr: None. The modules only build argument lists that the caller runs. [closer.js:closeArgs] [placement.js:stackArgs] [trust.js:trustArgs]

## Verification

- Run: `node --test 'skills/gadfly-review-batch/scripts/lib/*.test.js'` from the repository root. `npm test` in the root `package.json` runs it together with the queue skill's tests, and it is one of the ten steps of `mise run check`.

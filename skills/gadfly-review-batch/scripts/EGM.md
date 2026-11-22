# review-batch scripts

## Overview

This folder holds the two executables that the gadfly-review-batch skill runs. Neither has a file extension.

- [review-batch](./review-batch) is a Node.js command-line script. It gathers the facts for a batch of PR reviews from GitHub, Orca and loupe, writes them to a plan file, launches the agents of one wave, waits for them, and does the sweep's housekeeping. It exports nothing: its interface is its verbs, its flags, what it prints, and the files it writes.
- [launch-tab](./launch-tab) is a zsh script. It puts one review agent in one Orca worktree and terminal. `review-batch launch` runs it once per PR.

The split is deliberate: `plan` writes facts and launches nothing, so a plan can be read and trimmed before anything spends money. The reusable keep, close, skip and settle rules are functions in [lib](./lib/EGM.md). The code here does the reading, the writing and the child processes around them. It also holds rules of its own: the order of the `plan` skips, the sweep's host skips, the keep for an agent that the same sweep nudged, and the settle rules of `wait`. [review-batch:plan] [review-batch:sweep] [review-batch:closeFinishedTabs] [review-batch:wait]

## Interface

- **Verbs of `review-batch`.** Any other verb, or none, dies with the usage text. [review-batch:verb]
  - `preflight` checks that `gh` is authenticated, that Orca is reachable, and that loupe meets the version floor when the review command writes loupe runs. It prints two lines, `ok: ...` and `mode: ...`. [review-batch:preflight]
  - `plan <pr-refs...>` writes the plan file and prints its path. It reads `--max`, `--neighbors`, `--force` and `--review-cmd`. [review-batch:plan]
  - `sweep` takes no PR references. It reads the review queue from `gadfly queue`, nudges stalled earlier agents, closes finished review tabs, retires the reviews of merged or closed PRs, removes leftover subagent worktrees, plans the queue, and prints a markdown report. Its usage lists `--max`, `--review-cmd` and `--dry-run`. It passes its options to its `plan` calls, so `--neighbors` and `--force` reach them too. Its second `plan` call, for the set that launches by itself, adds every queued repo to the neighbors. With an empty queue it stops after the tab and retire steps, before the subagent cleanup and the planning. The subagent cleanup covers only the repos of queued PRs that it can host. [review-batch:sweep]
  - `launch <plan.json> --wave N --prompt-dir <dir>` runs `launch-tab` for each PR of the wave, records each launch in the plan file, and checks that each agent picked up its prompt. It reads `--dry-run` and `--no-confirm`. For each PR that it launches it prints a launch line, and then `confirmPickup` prints a pickup line: `started`, `setup failed: ...`, or `not confirmed after Ns`. With `--dry-run` it prints the two lines of `launch-tab --dry-run` for each PR and writes nothing to the plan. [review-batch:launch] [review-batch:confirmPickup]
  - `wait <plan.json> --wave N` polls until every launched pane of the wave settles, and prints one line per pane, with an indented `asking:` line below a blocked pane when it can read the question. It reads `--start-grace` and `--deadline`. It writes no file. [review-batch:wait]
  - `close-session` takes no arguments. It starts a detached worker that closes its own pane once the turn has ended, and the whole tab when `closeArgs` in `lib/closer.js` finds that no other pane shares it. Outside an Orca terminal it prints `not in an Orca terminal — nothing to close`. [review-batch:closeSession]
  - `close-session-worker` is internal: only `close-session` starts it, and the usage text does not list it. [review-batch:closeSessionWorker]
- **Flags of `review-batch`**, parsed for every verb before the dispatch. [review-batch:opts]
  - `--max N`: default 4 (`DEFAULT_MAX`). It must be an integer of at least 1. [review-batch:--max]
  - `--wave N`: required by `launch` and `wait`. [review-batch:--wave]
  - `--start-grace S`: default 180 seconds (`DEFAULT_START_GRACE_S`). `--deadline S`: default 3600 seconds (`DEFAULT_DEADLINE_S`). Each must be a positive number. [review-batch:--start-grace] [review-batch:--deadline]
  - `--neighbors <repo,...>`: repeatable, split on commas and whitespace. [review-batch:--neighbors]
  - `--prompt-dir <dir>`: required by `launch`. It holds one prompt file per PR, named by `promptName`. [review-batch:--prompt-dir] [review-batch:promptName]
  - `--dry-run`, `--no-confirm`, `--force`: booleans, default off. [review-batch:--dry-run] [review-batch:--no-confirm] [review-batch:--force]
  - `--review-cmd <cmd>`: default `REVIEW_BATCH_REVIEW_CMD`, else `DEFAULT_REVIEW_CMD` from `lib/commands.js`. It must not be blank. [review-batch:--review-cmd]
- **Exit status of `review-batch`.** `die` writes `review-batch: <message>` to stderr and exits 1. `launch` also exits 1 when `launch-tab` fails or an agent is not confirmed. `wait` exits 1 when a pane fails or the deadline passes. [review-batch:die] [review-batch:launch] [review-batch:wait]
- **Environment variables read by `review-batch`.**
  - `REVIEW_BATCH_REVIEW_CMD`: the default review command. [review-batch:--review-cmd]
  - `REVIEW_BATCH_CONFIRM_S` (default 600), `REVIEW_BATCH_ORCA_TIMEOUT_S` (default 60), `REVIEW_BATCH_CLOSE_GRACE_S` (default 60), `REVIEW_BATCH_CLOSE_DEADLINE_S` (default 1800): seconds. [review-batch:CONFIRM_S] [review-batch:ORCA_TIMEOUT_S] [review-batch:CLOSE_GRACE_S] [review-batch:CLOSE_DEADLINE_S]
  - `REVIEW_BATCH_TICKET_PROJECTS`: extra ticket project keys for `plan`. [review-batch:plan]
  - `XDG_STATE_HOME`: parent of the state folder. The default is `~/.local/state`. [review-batch:STATE_DIR]
  - `ORCA_TERMINAL_HANDLE`, `ORCA_PANE_KEY`, `ORCA_WORKTREE_ID` and `ORCA_TAB_ID`: the pane that `close-session` closes. The first three are required for it to act. [review-batch:closingPane]
  - `REVIEW_BATCH_CLOSE_PROMPT`: set by `close-session` for its worker. [review-batch:closeSession]
  - Through `lib/env.js` and `lib/commands.js`: `GADFLY_CLONE_ROOT`, `REVIEW_BATCH_CLONE_ROOT`, `GADFLY_OVERLAY` and `REVIEW_BATCH_LOUPE_CMDS`. `PR_QUEUE_BIN` is no longer read. [review-batch:scanForClone] [review-batch:sweep] [review-batch:plan] [review-batch:usesLoupe]
- **The plan file**, at the path that `planPathFor(batchId(refs))` names. [review-batch:plan]
  - Top-level keys: `batch_id`, `plan_path`, `viewer`, `review_cmd`, `loupe`, `ticket_projects`, `neighbor_repos`, `force`, `max_concurrent`, `waves`, `launch`, `skipped`, `open_prs`, `launched`.
  - A `launch` entry carries `ref`, `repo`, `repoRoot`, `repoId`, `number`, `url`, `title`, `author`, `trusted`, `trustReason`, `headRefName`, `baseRefName`, `headSha`, `additions`, `deletions`, `changedFiles`, `worktreeName`, `worktree`, `tabLabel`, `lineage`, `descendants`, `liveTab`, `openRun`, `publishedRun`, `answerRun`, `wave`, `tickets`, `overlaps` and `neighbors`. Outside loupe mode it also carries `githubReview` and `worktreeAtHead`. A `skipped` entry carries the fields from `ref` to `answerRun`, plus `skipReason`, and outside loupe mode `githubReview` and `worktreeAtHead` too. Neither kind carries the PR's file list, which `stripFiles` removes. [review-batch:stripFiles]
  - A `launched` record is the line that `launch-tab` printed, plus `head_sha`, `review_cmd` and `untrusted`. [review-batch:launch]
- **State files**, in the `gadfly-review-batch` folder under the state home. [review-batch:STATE_DIR]
  - `sweep-state.json` holds `queue`, `nudges`, `held` and `updated_at`. [review-batch:readSweepState] [review-batch:writeSweepState]
  - `sweep.lock` holds `{ pid, started_at }`. [review-batch:takeSweepLock]
  - `close-session.log` receives the worker's timestamped lines. [review-batch:closeSession]
- **Flags of `launch-tab`.** [launch-tab:arg]
  - Required: `--repo-root`, `--repo-id`, `--worktree-name`, `--pr`, `--base`, `--ref`, `--wave`, `--prompt-file`, `--tab-label`. `--wave` must be a whole number.
  - Optional: `--stack-pr <number>` (repeatable), `--stack-base <branch>`, `--untrusted`, `--dry-run`. Any other argument dies. [launch-tab:--stack-pr] [launch-tab:--stack-base] [launch-tab:--untrusted] [launch-tab:--dry-run]
- **Output of `launch-tab`.** On success it prints one JSON line with the keys `ref`, `wave`, `terminal_handle`, `pane_key`, `launched_at`, `worktree_id`, `worktree` and `tab_label`, and exits 0. With `--dry-run` it prints two lines that start with `would` or `untrusted PR:`, and exits 0. `die` writes `launch-tab: <message>` to stderr and exits 1. [launch-tab:die] [launch-tab:--dry-run]
- **Environment variables read by `launch-tab`.** `LOUPE_HOME` and `XDG_DATA_HOME` are passed on to the agent's command. `TMPDIR` names the folder for the setup script file. For the repo setup it sets `ORCA_ROOT_PATH`, `ORCA_WORKTREE_PATH`, `ORCA_WORKSPACE_NAME`, `CONDUCTOR_ROOT_PATH` and `GHOSTX_ROOT_PATH`, which Orca's own setup runner sets and its terminals do not carry. [launch-tab:loupe_env] [launch-tab:setup_file] [launch-tab:setup_env]
- **External programs.** These are the scripts' outbound interface.
  - `gh`: `api user`, `repo view`, `pr list`, `pr view`, `api repos/<repo>/pulls/<n>` and its `/files` and `/reviews`. Every call is a read. [review-batch:gh] [review-batch:plan] [review-batch:githubReviews] [review-batch:prStateOf]
  - `orca`, from `review-batch`: `status`, `repo list`, `worktree ps`, `worktree list`, `worktree rm`, `terminal read`, `terminal list`, `terminal send`, `terminal close`. Each call gets `--json` and a timeout. [review-batch:orcaCall]
  - `orca`, from `launch-tab`: `worktree current`, `repo show`, `worktree list`, `worktree create`, `worktree set`, `terminal list`, `terminal create`, `terminal show`, `terminal close`. [launch-tab:orca_json]
  - `loupe`: `--version`, `list`, `show --run <ref>`. [review-batch:loupeVersion] [review-batch:loupeJson]
  - The gadfly binary: `gadfly queue requested --format json`, which must print JSON with a `reviews` array. A sweep with no `gadfly` on `PATH` stops with the command that installs it, and a queue that fails stops the sweep with gadfly's own line. [review-batch:sweep] [lib/env.js:queueCommand]
  - `git`, `lsof`, `sleep`, `jq`, `mise`, `mktemp` and `date`: see Side Effects. The command that `launch-tab` gives the Orca terminal also runs `env`, a child `bash` for the repo setup, and `cat` for the prompt file. [launch-tab:cmd]
- **Subdirectory.** [lib](./lib/EGM.md) holds the twelve modules that `review-batch` requires: PR relations and waves, names and collisions, reference parsing, trust, pane settling, stall detection, cleanup and retire guards, and the sweep report.

## Invariants

- **The `gadfly` binary takes the same lock.** `gadfly update` takes `sweep.lock` in `STATE_DIR` for the install of a binary and of a plugin, through `internal/lock/lock.go`, which writes the text that `takeSweepLock` writes and takes over a dead holder through the same `.takeover` folder. The folder comes from `BatchStateDir` in `internal/settings/paths.go`. A change here to the lock's folder, its file name or its text MUST be made there too, or a sweep and an update stop keeping each other out. [review-batch:takeSweepLock] [review-batch:LOCK_PATH]
- `plan` launches nothing. Only `launch` starts agents, and only through `launch-tab`. [review-batch:plan] [review-batch:launch]
- An unknown argument that starts with `-` dies. It never becomes a PR reference. [review-batch:opts]
- A seconds value from the environment must be a finite number above zero. The four values are read when the script loads, so a bad value stops every verb. [review-batch:envSeconds]
- Every `orca` call from `review-batch` has a timeout of `ORCA_TIMEOUT_S`. A timeout dies unless the caller passes `soft`, which is for callers whose failure MUST NOT stop the sweep. [review-batch:orcaCall]
- `plan` and `sweep` read Orca through `orcaOrDie`, because an empty answer from a dead runtime would read as nothing running. A truncated `worktree ps` dies. [review-batch:orcaOrDie] [review-batch:plan] [review-batch:sweep]
- When the review command is in `LOUPE_REVIEW_CMDS`, loupe must be on PATH at version 0.26.0 or later (`LOUPE_MIN`). Every failed loupe read through `loupeJson` dies, and its callers MUST check `loupeVersion()` first. [review-batch:loupeMode] [review-batch:loupeVersion] [review-batch:loupeJson]
- `plan` removes duplicate references, dies when a batch repo has no local clone or when Orca does not track that clone, and dies when a repo has 1000 or more open PRs (`OPEN_PR_LIMIT`). [review-batch:plan]
- `plan` skips a PR in this order: a live agent in its worktree, a finished and unpublished loupe round at this head, a published loupe round at this head, a GitHub review at this head, a review worktree already at this head. `--force` lifts only the last three. The last two are tested only outside loupe mode, so in loupe mode `--force` lifts one skip. An unfinished round at this head is not a skip: the PR launches and the review resumes it. [review-batch:plan]
- A re-plan of the same references reaches the same plan path and carries `launched` over. Only a missing plan file is a first plan: a plan that cannot be read or parsed dies. [review-batch:plan] [review-batch:existingLaunched]
- The plan file is written to a randomly named temporary file created with flag `wx` and mode `0o600`, and then renamed onto the plan path. [review-batch:writePlanFile]
- `launch` and `wait` refuse a plan whose `plan_path` names another file. [review-batch:loadPlan]
- `launch` checks the prompt files of the whole wave before it opens anything, and refuses a wave in which two PRs map to one prompt file name. [review-batch:launch] [review-batch:promptName]
- `launch` skips a PR that `launchedFor` already finds in the plan, and writes the plan after every launch. A `launch-tab` failure stops the wave at once. [review-batch:launch]
- A PR launches as trusted only when its plan entry has `trusted === true`. [review-batch:launch]
- `wait` requires each watched record to carry `ref`, `launched_at`, `worktree_id` and `pane_key`. When the plan records loupe mode and loupe is on PATH, a stopped or monitoring pane counts as done only on loupe's evidence. Without loupe, a stopped pane is done and a monitoring pane stays pending. [review-batch:wait] [review-batch:loupeEvidenceFor]
- One sweep runs at a time. The lock is created with flag `wx`, a stale lock is taken over only through the `.takeover` folder, and a sweep removes only its own lock. [review-batch:takeSweepLock] [review-batch:releaseSweepLock]
- Only a missing state file is a first sweep. A state file that cannot be read or parsed dies, because reading it as empty would send every nudge again. The state is written through a temporary file and a rename. [review-batch:readSweepState] [review-batch:writeSweepState]
- `sweep` nudges, closes finished tabs and retires reviews before it plans, and saves the state before the planning can die. The save comes after those three steps. A death inside them, such as an `orca` timeout on a later agent or a failed `orca repo list`, loses the record of a nudge that was already sent, and the next sweep can send it again. [review-batch:sweep] [review-batch:orcaCall]
- `sweep --dry-run` sends no nudge, closes and removes nothing, and writes no state. It still takes the lock, and `plan` still writes its plan files. [review-batch:sweep] [review-batch:nudgeStalled]
- A nudge is one message, once per `nudgeKey` that the state file records, to a pane whose status is `idle` or `interrupted` and whose screen `classifyStall` reads as a stall. The text is exactly `<review_cmd> <PR number>`. A session-limit stall is held until its reset time has passed. A pane that is working, monitoring or blocked MUST NOT be sent anything. [review-batch:nudgeStalled]
- The stall check trusts a plan file only when it is a regular file, owned by this user, with no group or other write bit. It uses a `launched` record only when `review_cmd` matches `/^\/[\w:-]+$/` and `ref` matches `owner/repo#N`. [review-batch:earlierAgents]
- A housekeeping failure is reported and does not stop the sweep, with one exception: `closeFinishedTabs` and `retireClosedReviews` list the review trees through `orcaClones`, which reads `orca repo list` with `orcaOrDie`, so a failure of that call ends the sweep. A subagent tree is removed only when `keepReason` returns nothing. A removal counts only when the folder is gone afterwards. [review-batch:cleanupSubagentTrees] [review-batch:retireClosedReviews]
- When loupe cannot be read, the sweep keeps every review tab, review worktree and orphaned ref. [review-batch:housekeepingLoupeRuns] [review-batch:closeFinishedTabs] [review-batch:retireClosedReviews]
- `closeFinishedTabs` never removes a worktree, and keeps a tab whose agent was nudged in the same sweep. [review-batch:closeFinishedTabs]
- `retireClosedReviews` leaves a review whose PR is `OPEN` untouched. It judges the branch before the worktree goes. When the worktree removal fails, it deletes neither the branch nor the private ref. A `refs/review-batch/` ref does not count as another ref that holds a commit. [review-batch:retireClosedReviews]
- A tree whose facts cannot be gathered is kept: no `lsof` output, or a failed `git` call, becomes an `error` fact. [review-batch:cwdListing] [review-batch:treeFacts]
- `close-session` refuses to start its worker when Orca shows no agent in its pane. The worker reads the pane again right before the close, and leaves the tab open when a read fails, when the session changed, or when `CLOSE_DEADLINE_S` passes. [review-batch:closeSession] [review-batch:closeSessionWorker]
- `launch-tab` does not set or unset `CLAUDE_CONFIG_DIR`, because Orca owns the account. [launch-tab:CLAUDE_CONFIG_DIR]
- With `--untrusted`, `launch-tab` skips the repo setup, starts `claude` with `--setting-sources user`, creates the worktree at the base, moves it to the PR head with git hooks off, and marks the path's mise config untrusted before and after the move. [launch-tab:--untrusted] [launch-tab:untrust_mise]
- `launch-tab` fetches the PR head into the private ref `refs/review-batch/pr<N>`, not into a branch and not into `FETCH_HEAD`. It dies when `origin/<base>` does not resolve after the fetch. [launch-tab:fetched]
- `launch-tab` reuses an existing worktree only when it is on the branch for that worktree name and has no uncommitted changes. A new worktree must be at the fetched head. [launch-tab:existing]
- A dispatcher that is itself a `review-` worktree is not used as the parent. Any failure of `orca worktree current` other than `selector_not_found` stops the launch. [launch-tab:dispatcher]
- The repo setup is chained before the agent with `&&`, so a failed setup leaves no agent on a broken tree. Its marker line, `review-batch: setup failed (exit N)`, is what `pickupOutcome` in `lib/settle.js` matches, so the two must change together. [launch-tab:setup] [review-batch:confirmPickup]
- A caller that captures `orca_json` in a command substitution MUST add `|| exit 1`, or test the result as the `terminal show` call does, because `die` there ends only the subshell. [launch-tab:orca_json]
- After `orca terminal create` the agent is running, so the source states that nothing below may exit before the JSON line is printed. `review-batch` records only what is printed. [launch-tab:handle]
- Two commands after the create can still exit `launch-tab` with status 1 before that line. The check for a handle in the create answer calls `die`. The `orca_json terminal close` call for a stale shell runs outside a command substitution, so a failed or refused close exits through `die`, and the warning after its `||` is never reached. In both cases `review-batch launch` reports `launch-tab failed` for an agent that is running and not recorded. This is read from the code and was not run. [launch-tab:handle] [launch-tab:stale_shells] [review-batch:launch]

## Side Effects

- **GitHub.** Reads only, through `gh`. Nothing here posts, comments, approves or merges. [review-batch:gh] [review-batch:prStateOf]
- **Agents.** `launch-tab` creates an Orca terminal that runs the repo setup and then `claude` with the prompt file's text. That starts an agent that spends quota. [launch-tab:cmd]
- **Orca state changed by `launch-tab`.** It creates a worktree, sets its display name, workspace status, comment and parent, creates a terminal, and closes the plain shells that a new worktree opens. [launch-tab:orca_json] [launch-tab:stale_shells]
- **Orca state changed by `review-batch`.** It types the review command into a stalled agent's terminal with `orca terminal send`, closes terminals or tabs with `orca terminal close`, and removes worktrees with `orca worktree rm --force`. [review-batch:nudgeStalled] [review-batch:closeFinishedTabs] [review-batch:closeSessionWorker] [review-batch:cleanupSubagentTrees] [review-batch:retireClosedReviews]
- **Git state changed by `review-batch`.** `git worktree remove`, `git worktree prune`, `git branch -D` and `git update-ref -d` on `refs/review-batch/pr<N>`. `git status --porcelain` refreshes a tree's index. [review-batch:cleanupSubagentTrees] [review-batch:retireClosedReviews] [review-batch:treeFacts]
- **Git state changed by `launch-tab`.** `git fetch` from `origin` force-updates `refs/review-batch/pr<N>` and `refs/remotes/origin/<base>`. For a stack it also updates `refs/review-batch/pr<n>` for each `--stack-pr` and `refs/remotes/origin/<stack-base>`. `git reset --hard` moves a review worktree to the PR head. [launch-tab:fetched] [launch-tab:existing]
- **mise.** `mise trust --untrust` on the worktree path of an untrusted PR. [launch-tab:untrust_mise]
- **Files written.** The plan file and its temporary file, `sweep-state.json`, `sweep.lock` and its `.takeover` folder, `close-session.log`, and the setup script file that `mktemp` creates under `TMPDIR` or `/tmp`. [review-batch:writePlanFile] [review-batch:writeSweepState] [review-batch:takeSweepLock] [review-batch:closeSession] [launch-tab:setup_file]
- **Files read.** The plan files in the plan folder, the state and lock files, the prompt files, the label table through `lib/env.js`, and the folders under each clone root. [review-batch:earlierAgents] [review-batch:readSweepState] [review-batch:launch] [review-batch:plan] [review-batch:safeChildren]
- **Processes.** Every child process runs synchronously through `execFileSync`, except the `close-session-worker`, which is spawned detached with its output appended to the log. `lsof -a -d cwd -Fn` reads every process's working directory. `process.kill(pid, 0)` probes the lock holder and delivers no signal. The `timeout` on each `orca` call makes Node end a call that overruns. `sleep` blocks between polls. [review-batch:run] [review-batch:closeSession] [review-batch:cwdListing] [review-batch:pidAlive] [review-batch:wait]
- **Output.** Reports and progress lines go to stdout. Errors and warnings go to stderr. [review-batch:die] [launch-tab:die]

## Verification

- Run: `node --test 'skills/gadfly-review-batch/scripts/lib/*.test.js'` from the repository root. `npm test` in the root `package.json` runs it together with the queue skill's tests, and it is one of the ten steps of `mise run check`.
- Do not run `review-batch` or `launch-tab` against a real plan to verify a change: `launch` starts agents, and `sweep` closes tabs and removes worktrees.

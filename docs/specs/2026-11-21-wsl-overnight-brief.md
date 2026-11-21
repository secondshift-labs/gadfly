# Overnight brief: the WSL side of the automated bench

This brief is for a Claude session on the WSL machine. It MUST be deleted before `benchmark` merges.

## Why

The plan is `docs/specs/2026-11-21-automated-bench-plan.md` on `origin/benchmark`. Read it first, then `AGENTS.md` and `bench/README.md`. Only this machine holds the harness (`~/.local/share/gadfly-bench/`), the stored runs, the launcher's run store and the logged-in config folders. Tonight a Mac agent builds stage A (ledger and registry) and stage C (agent containers). This session does the part that needs this machine's data. The engineer is asleep, so nobody answers questions until the morning.

Done looks like this:

1. Sample files are pushed early, so the Mac agent can build its test fixtures on real shapes.
2. Stage B steps 0 to 4 are done: the harness is compared with upstream CRB, scrubbed, and pushed to a new private repo.
3. A report is pushed.
4. Once stage A lands, the seed rows are computed and pushed.

## Rules for tonight

- You MUST NOT spend bench quota. That rules out `bench/run.sh` beyond what runs offline, a review or judge call through `bench/launch.py`, a dry run and a login. The pre-push review below is the one exception: it MAY use quota, through Codex or a Claude sub-agent.
- You MUST NOT change the config folders under `~/.local/state/gadfly-bench/`, the run store, or the harness repo at `~/.local/share/gadfly-bench/`. Work on copies.
- You MAY push anything to a branch that starts with `wip/`, on gadfly's `origin` and on the new repo. You MUST NOT push any other branch, and you MUST NOT open a PR, merge, tag or release.
- Before every push, run gadfly's deny-strings check over what you push: `python3 scripts/check_package.py` covers gadfly's own folders, and `scripts/deny-strings.txt` holds the patterns to grep other files with. A hit is scrubbed or dropped, never pushed.
- Before every push, a read-only review on a model other than yours MUST run. Use `codex exec -s read-only` when Codex is installed here. Otherwise, use a read-only Claude sub-agent on Sonnet. Name the reviewing model in the report.
- When a decision is not covered here, make the conservative call, record it in the report, and continue with the work that does not depend on it.

## Tasks

### 0. Preflight

Record each item in the report. A failed item stops only the tasks that need it.

- `git fetch origin`, and confirm that `origin/benchmark` holds the plan.
- `uname -m`, and whether `docker info` answers.
- `gh auth status`, and whether you can create a repo under `secondshift-labs`.
- Whether `codex` is installed.

### 1. Samples, first

Push these to gadfly on `wip/bench-wsl-samples`, under `bench/samples/`, from one public CRB case:

- one `run-N.json`
- one launcher record from the run store, with the first 50 lines of its events file
- one judge result file
- a listing (`find -maxdepth 4`) of one label folder

Do this first. The Mac agent checks for this branch while it writes the cost-join tests.

### 2. Stage B, steps 0 to 4

Follow the plan's stage B.

- Step 0: compare the harness with `withmartian/code-review-benchmark`. Record the upstream commit that the CRB clone sits at, and the counts of files that are upstream unchanged, upstream changed, and local only.
- Step 1: run the deny-strings check over the changed and local-only files. Give each hit a keep, scrub or drop verdict.
- Step 2: decide between "pin upstream and keep only local changes" and "the whole scrubbed tree", by the step 0 counts.
- Step 3: create the private repo with `gh repo create secondshift-labs/gadfly-bench --private`. Build its first commit from a `git archive` of the scrubbed copy, so no old history comes along. Put the baseline agent files in `baseline-agents/`, and add CRB's `LICENSE`. Push to `wip/initial`.
- Step 4: measure the stored runs and judge results. At 100 MB or less, add them under `store/` on the same branch. Above that, do not push them, and record the size.

### 3. Report

Write `docs/specs/2026-11-21-wsl-bench-report.md` and push it to gadfly on `wip/bench-wsl`. Lead with an `## At a glance` block. Cover:

- the preflight results
- the upstream CRB commit and the step 0 counts
- the keep, scrub and drop list, with each path only if it passes the deny-strings check (otherwise a category and a count)
- the store size, and whether it was pushed
- what was pushed where, and which model reviewed it
- every call you made that this brief did not cover

Update and push the report again after task 4.

### 4. Seed rows, after stage A lands

Stage A lands when `origin/chore/repeatable-bench` moves past `56dc3f1` and holds `bench/results.py`. Wait for that with a `Monitor` until-loop that runs `git ls-remote` every 10 minutes and gives up after 8 hours.

1. Check that commit out read-only under `$TMPDIR`, detached, and remove the checkout when you are done.
2. Run stage A's verification from `docs/designs/repeatable-bench.md` on that commit. `pass_rule.py` on the three stored labels MUST print the six seed F1 values in `docs/designs/repeatable-bench-handoff.md`. The 2d6ab2a candidate MUST print precision 0.227, recall 0.613 and 13.6 findings per run. The cost join MUST give a cost for all 48 runs of the 2d6ab2a candidate arm.
3. When all of that holds, record the three labels in date order with `bench/results.py record`, and push `bench/results.jsonl` and `bench/RESULTS.md` to gadfly on `wip/bench-seed-rows`, based on the stage A commit.
4. When any value differs, push nothing for this task, and put the expected and actual values in the report.

### 5. Tell simplify-f6

When the samples are pushed, find the `simplify-f6` session with `ListAgents`. If it is there, send it one message: the automated-bench plan is approved, stage A of the repeatable bench is being built tonight, and its seed rows land on `wip/bench-seed-rows`.

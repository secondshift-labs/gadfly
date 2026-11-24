# Bench runbook

This runbook takes a fresh machine from nothing to a recorded gate in 12 steps. The terms are defined in [bench/README.md](../../bench/README.md). The details of each step are in the [reference](reference.md).

The setup spends no quota. It takes about 3 minutes, 3.2 GB of disk and three browser logins. The quota that a gate spends is in [Quota figures](reference.md#quota-figures).

## Before you start

1. Start Docker.
2. Install mise.
3. Make sure that the machine can reach github.com.
4. Make sure that the disk has about 3.2 GB free for the bench data.
5. Make sure that the disk also has free space for the gate's sandboxes. [Disk space](reference.md#disk-space) gives the sizes.
6. Run `mise trust && mise install` once in this checkout.
7. On Linux, use a uid-1000 user for every bench command (see [Containers](reference.md#containers)).

## Steps

1. Build the agent image: `mise run bench:image`. The last line that it prints is the tag, `gadfly-bench:<sha12>`. A cached rebuild takes about a second. You MUST repeat this step after each commit, because the tag names the commit.
2. Fetch the bench data: `mise run bench:fetch`. It prints the folder of the copy, `${XDG_DATA_HOME:-~/.local/share}/gadfly-bench-src/<sha12>`. The copy is about 30 MB, so the clone takes seconds on a fast connection. It spends no quota.
3. Build the CRB clone and the case checkouts: `mise run bench:prepare`. It prints `built` or `present` for each case. Then it prints `16/16 cases materialized` and `16/16 cases checked`. It takes about 3 minutes and 3.2 GB. It spends no quota.
4. Log in the baseline folder: `mise run bench:login baseline`. Log in with the Claude subscription account. On success, it prints `login.sh: baseline is ready in <folder>`.
5. Log in the candidate folder: `mise run bench:login candidate`. On success, it prints `login.sh: candidate is ready in <folder>`.
6. Log in the judge folder: `mise run bench:login judge`. On success, it prints `login.sh: judge is ready in <folder>`.
7. Run the dry run: `mise run bench --dry-run`. It runs one review per arm. On success, it prints `DRY RUN PASSED`.
8. Run the gate on the 10 small cases: `BENCH_CASES=bench/cases-pilot.txt BENCH_QUOTA_STOP=0.85 mise run bench`. It stops after the export and prints the judge command.
9. Run the gate on all 16 cases and judge it: `BENCH_QUOTA_STOP=0.85 mise run bench --judge`. `--skip-complete` reuses the runs of step 8. It prints `PASS`, `FAIL`, `RERUN` (exit 3) or `INCOMPLETE` (exit 2). On `RERUN`, run the command that it prints (see [D5 = A pass rule](reference.md#d5--a-pass-rule)).
10. Run the two [manual checks](reference.md#manual-checks-also-required-by-d5): one PR review and one repository review with both versions.
11. On `PASS` with both manual checks passed, add the line that [Recording a pass](reference.md#recording-a-pass) describes to `bench/passes.txt`. Commit it.
12. On `main`, record the run in the ledger: `python3 bench/results.py record <label folder>`. Commit `bench/results.jsonl` and `bench/RESULTS.md` together (see [Recording a run](reference.md#recording-a-run)).

Steps 8 and 9 run both arms, because a fresh workspace holds no runs of the baseline. The same holds for the first gate after a release that moves the baseline, a release with a new benchmarked method (see [The benched baseline](reference.md#the-baseline)). A later gate on the same machine MAY set `BENCH_ARMS=candidate` to reuse them (see [Case subsets and the quota stop](reference.md#case-subsets-and-the-quota-stop)). Each invocation of steps 8 and 9 repeats the dry run. Each invocation also checks the free disk first, and exits 2 when the disk is too full.

## After the gate

1. List what finished gates left on the disk: `mise run bench:clean`.
2. Read the list.
3. Remove it: `mise run bench:clean --apply`.

## Traps

- **Docker tests skip.** Every Docker test skips unless `GADFLY_DOCKER_TESTS=1` is set and Docker answers. `tests/bench_plugin_path_docker_test.py` also skips until the image for HEAD is built. So you MUST run `mise run bench:image` after each commit. A skip is not a pass. Run the tests with `-v` and read each line.
- **Gates at once.** Gates share the config folders, the launcher's run store and the quota meter. You MUST NOT start a login or a dry run while a gate runs. A second gate MAY start only on the terms in [Running gates at once](reference.md#running-gates-at-once).
- **Prepare during a gate.** `mise run bench:prepare` writes the CRB clone into the shared workspace that every copy links to. It MUST NOT run while a gate runs.
- **A full disk.** A disk that fills during a gate stops the reviews in flight. You MUST NOT set `BENCH_MIN_FREE_GB=0` to start a gate on a full disk. Run `mise run bench:clean` instead.
- **Scratch state.** To try the setup steps without the real state, set `XDG_DATA_HOME`, `XDG_STATE_HOME` and `GADFLY_BENCH_RUNS` to scratch folders for every command. `fetch.py`, `prepare.py`, `login.sh` and `run.sh` read the XDG variables. `launch.py` and `pass_rule.py` alone default the run store to `~/.local/state/gadfly-bench/runs`, whatever `XDG_STATE_HOME` says.

# Bench runbook

This runbook takes a fresh machine from nothing to a recorded gate. The bench overview is in [bench/README.md](../../bench/README.md), and the reference is in [reference.md](reference.md).

## Steps

Before you start, the machine needs Docker running, mise, network access to github.com, and about 4 GB of free disk. Run `mise trust && mise install` once in this checkout. On Linux, run the bench as a uid-1000 user (see [Containers](reference.md#containers)). The quota figures below are fractions of the weekly subscription quota. They come from the gate on 2026-11-17, and other work in the same week adds to them.

1. Build the agent image: `mise run bench:image`. The last line it prints is the tag, `gadfly-bench:<sha12>`. A cached rebuild takes about a second. You MUST repeat this step after each commit, because the tag names the commit.
2. Fetch the bench data: `mise run bench:fetch`. It prints the copy's folder, `${XDG_DATA_HOME:-~/.local/share}/gadfly-bench-src/<sha12>`. The copy is about 30 MB, so the clone takes seconds on a fast connection. It spends no quota.
3. Build the CRB clone and the case checkouts: `mise run bench:prepare`. It prints `built` or `present` for each case, then `16/16 cases materialized` and `16/16 cases checked`. It takes about 3 minutes and 3.2 GB, and it spends no quota.
4. Log in the baseline folder: `mise run bench:login baseline`. Log in with the Claude subscription account. Success prints `login.sh: baseline is ready in <folder>`.
5. Log in the candidate folder: `mise run bench:login candidate`. Success prints `login.sh: candidate is ready in <folder>`.
6. Log in the judge folder: `mise run bench:login judge`. Success prints `login.sh: judge is ready in <folder>`.
7. Run the dry run: `mise run bench --dry-run`. Success prints `DRY RUN PASSED`. It runs one review per arm, about 2% of the weekly quota.
8. Run the gate on the 10 small cases: `BENCH_CASES=bench/cases-pilot.txt BENCH_QUOTA_STOP=0.85 mise run bench`. It stops after the export and prints the judge command. It costs about 20%: 10% per arm.
9. Run the gate on all 16 cases and judge it: `BENCH_QUOTA_STOP=0.85 mise run bench --judge`. `--skip-complete` reuses the runs of step 8. It prints `PASS`, `FAIL`, `RERUN` (exit 3) or `INCOMPLETE` (exit 2). The six large cases cost about 48%: 4% per case per arm. The judge adds 1 to 2%. On `RERUN`, run the command it prints (see [D5 = A pass rule](reference.md#d5--a-pass-rule)).
10. Run the two manual checks in [Manual checks](reference.md#manual-checks-also-required-by-d5): one PR review and one repository review with both versions.
11. On `PASS` with both manual checks passed, add the line that [Recording a pass](reference.md#recording-a-pass) describes to `bench/passes.txt`, and commit it.
12. Record the run in the ledger on `main`: `python3 bench/results.py record <label folder>` (see [Recording a run](reference.md#recording-a-run)).

Steps 8 and 9 run both arms, because a fresh workspace holds no runs of the baseline. A later gate on the same machine MAY set `BENCH_ARMS=candidate` to reuse them (see [Case subsets and the quota stop](reference.md#case-subsets-and-the-quota-stop)). Each invocation of steps 8 and 9 repeats the dry run.

## Traps

- **Docker tests skip.** Every Docker test skips unless `GADFLY_DOCKER_TESTS=1` is set and Docker answers. `tests/bench_plugin_path_docker_test.py` also skips until the image for HEAD is built, so you MUST run `mise run bench:image` after each commit. A skip is not a pass. Run the tests with `-v` and read each line.
- **One gate at a time.** Gates share the config folders, the launcher's run store and the quota meter. You MUST NOT start a second gate, a login or a dry run while a gate runs.
- **Prepare during a gate.** `mise run bench:prepare` writes the CRB clone into the shared workspace that every copy links to. It MUST NOT run while a gate runs.
- **Scratch state.** To try the setup steps without touching the real state, set `XDG_DATA_HOME`, `XDG_STATE_HOME` and `GADFLY_BENCH_RUNS` to scratch folders for every command. `fetch.py`, `prepare.py`, `login.sh` and `run.sh` read the XDG variables. `launch.py` and `pass_rule.py` alone default the run store to `~/.local/state/gadfly-bench/runs` whatever `XDG_STATE_HOME` says.

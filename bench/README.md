# Gadfly bench

The gadfly bench is the regression check that gates each gadfly release, for maintainers who change the review method.

A change to a review skill can lose findings that the old version made, and reading a few reviews does not show it. The bench runs the `gadfly-review-local` skill on 16 stored *cases* and compares two *arms*. A case is one pull request from the Code Review Bench (CRB) with the golden comments that a good review makes. An arm is one version of the skill: the *baseline* that the last release shipped, or the *candidate* that you want to release. Each review runs in its own container on the Claude subscription. An Opus judge scores each review against the golden comments, and the D5 = A pass rule turns the scores into PASS or FAIL.

## Quick start

The machine needs Docker running, mise, network access to github.com and free disk (see [Disk space](../docs/bench/reference.md#disk-space)). Run `mise trust && mise install` once in this checkout. Then build the image, fetch and prepare the bench data, log in the three config folders, and run the dry run:

```bash
mise run bench:image
mise run bench:fetch
mise run bench:prepare
mise run bench:login baseline
mise run bench:login candidate
mise run bench:login judge
mise run bench --dry-run
```

The setup steps spend no quota. The dry run runs one review per arm and prints `DRY RUN PASSED` when each arm loaded the right skill. The [runbook](../docs/bench/runbook.md) gives each step with its output, and takes a fresh machine to a recorded gate in 12 steps.

## Usage

A *gate* is one run of `bench/run.sh` that benches a candidate against the baseline. `mise run bench` runs it in containers of the image for the current commit. Each gate repeats the dry run first, and the full run starts only after a passing dry run.

Run a full gate with both arms on all 16 cases, judge it, and stop if the weekly quota reaches 85%:

```bash
BENCH_QUOTA_STOP=0.85 mise run bench --judge
```

It prints `PASS`, `FAIL`, `RERUN` (exit 3) or `INCOMPLETE` (exit 2). On `RERUN`, run the command that it prints. The judged result goes in a *label*, a folder named `gadfly-bench-<date>-<time>` under the workspace's `crb-run/`.

When the workspace already holds the baseline's runs, run a candidate-only gate in two steps, so a regression shows up before the six large cases spend their quota:

```bash
BENCH_ARMS=candidate BENCH_CASES=bench/cases-pilot.txt BENCH_QUOTA_STOP=0.85 mise run bench
BENCH_ARMS=candidate BENCH_QUOTA_STOP=0.85 mise run bench --judge
```

The second command reuses the runs of the first, because `--skip-complete` skips each finished run. After a gate, record the label in the *ledger*, `bench/results.jsonl`, on `main`:

```bash
python3 bench/results.py record <label folder>
git add bench/results.jsonl bench/RESULTS.md
```

A PASS also needs two manual checks and a line in `bench/passes.txt` before a release (see [Recording a pass](../docs/bench/reference.md#recording-a-pass)). To free the disk that finished gates leave, run `mise run bench:clean` to list what it would remove, then `mise run bench:clean --apply`.

## Configuration

`bench/run.sh` reads its settings from the environment, and exits 2 on a bad value. The main variables are:

| Variable | Default | Effect |
|---|---|---|
| `BENCH_ARMS` | `both` | `candidate` skips the baseline arm. `baseline` builds a baseline. |
| `BENCH_CASES` | `bench/cases.txt` | A cases file that replaces the 16 cases. |
| `BENCH_QUOTA_STOP` | unset | Stop at this weekly utilization, such as `0.85`, and exit 3. |
| `BENCH_MODEL` | `anthropic/claude-opus-5-5` | The candidate's model. Needs `BENCH_ARMS=candidate`. |
| `BENCH_PROMPT` | `single` | `team` asks the candidate for a multi-agent review. |
| `BENCH_CANDIDATE_REV` | the checkout | Bench the candidate at another commit of this checkout. |
| `BENCH_RERUN` | unset | Rerun the runs 4 to 6 of a judged label's lost-finding cases. |
| `BENCH_MIN_FREE_GB` | the estimate | The free GB a full run needs. `0` skips the check. |
| `BENCH_WORKERS` | `2` | Runs in parallel within an arm. |

The header of `bench/run.sh` and the [reference](../docs/bench/reference.md#variants) describe every variable.

## How it works

```mermaid
flowchart LR
    A[free-space check] --> B[dry run]
    B --> C[baseline arm]
    C --> D[candidate arm]
    D --> E[export]
    E --> F[judge]
    F --> G[pass rule]
    G --> H[ledger row]
```

- **Arms.** `bench/subjects.json` names each arm's install. Its `baseline` field is the *baseline pointer*, the one place that names the baseline. It is `latest-benched-release`, the commit of the oldest PASS line in `bench/passes.txt` that covers the newest benchmarked release. So the baseline moves only when a release ships a method that a recorded pass benchmarked. `python3 bench/subjects.py` prints it. Each arm runs 3 reviews of each case. The candidate's ID names its commit, so a new commit never reuses the runs of an earlier one.
- **Containers.** Each review and judge call runs in its own container of the agent image, with one config folder per role: baseline, candidate and judge. The launcher, `bench/launch.py`, refuses every metered credential that it can see, so the calls run on the subscription.
- **Judge.** `crb_judge.py` runs Claude Opus 4.5 on the subscription, and `run.sh` pins its model. It runs only when you pass `--judge`, because it spends weekly quota.
- **Pass rule.** The candidate passes when its mean F1 is at least the baseline's mean F1 minus one baseline SD, and no case loses a finding that all three baseline runs found. A lost finding gets one rerun before it fails the gate.
- **Ledger.** `bench/pass_rule.py` writes each label's ledger row, whatever the verdict. `bench/results.py record` appends it to `bench/results.jsonl` and regenerates `bench/RESULTS.md`.
- **One gate at a time.** Gates share the config folders, the run store and the quota meter. A candidate-only gate MAY run beside a baseline-only gate. Two candidate gates MUST NOT run at once (see [Running gates at once](../docs/bench/reference.md#running-gates-at-once)).
- **Disk.** Each review clones its case into a sandbox that stays after the run. Before a full run, `run.sh` exits 2 when the volume lacks the space that the run's sandboxes need.

## Development

`mise run check` runs the unit tests. They run `bench/run.sh` against a stub harness and a fake docker, so they spend no quota and need no network.

The Docker tests skip unless `GADFLY_DOCKER_TESTS=1` is set and Docker answers. `tests/bench_plugin_path_docker_test.py` also skips until the image for HEAD is built, so you MUST run `mise run bench:image` after each commit. A skipped test is not a passing one. Run the tests with `-v` and read each line.

`tests/bench_e2e_docker_test.py` runs `bench/run.sh --judge` on two cases in containers, with a stub `claude` that returns fixed findings and costs. It spends no quota and makes no network call:

```bash
GADFLY_DOCKER_TESTS=1 python3 -m unittest tests.bench_e2e_docker_test -v
```

`GADFLY_BENCH_TEST_SOURCE` names the prepared copy that it reads, and `GADFLY_BENCH_TEST_HARNESS` names another harness (see [End-to-end test](../docs/bench/reference.md#end-to-end-test)).

## Links

- [Runbook](../docs/bench/runbook.md): a fresh machine to a recorded gate.
- [Reference](../docs/bench/reference.md): every part of the bench in detail.
- [Releasing](../docs/releasing.md): how the release gate reads `bench/passes.txt`.
- [Results](RESULTS.md): every recorded gate.

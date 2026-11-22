# Gadfly bench regression check

This directory holds the regression check that gates each gadfly release. It runs the gadfly-review-local skill in two configurations against the CRB bench's 16 stored cases, scores the result with the bench's Opus judge, and reports PASS or FAIL by the D5 = A rule.

## At a glance

- The runbook below takes a fresh machine from nothing to a recorded gate in 12 steps.
- Setup costs no quota: about 3 minutes and 3.2 GB for the bench data, plus three browser logins.
- A first gate on a fresh machine runs both arms and costs about 70% of the weekly quota.
- Only one gate runs on a machine at a time, and `bench:prepare` MUST NOT run during a gate.
- A skipped Docker test is not a passing one.

## Runbook

Before you start, the machine needs Docker running, mise, network access to github.com, and about 4 GB of free disk. Run `mise trust && mise install` once in this checkout. On Linux, run the bench as a uid-1000 user (see Containers). The quota figures below are fractions of the weekly subscription quota. They come from the gate on 2026-11-17, and other work in the same week adds to them.

1. Build the agent image: `mise run bench:image`. The last line it prints is the tag, `gadfly-bench:<sha12>`. A cached rebuild takes about a second. You MUST repeat this step after each commit, because the tag names the commit.
2. Fetch the bench data: `mise run bench:fetch`. It prints the copy's folder, `${XDG_DATA_HOME:-~/.local/share}/gadfly-bench-src/<sha12>`. The copy is about 30 MB, so the clone takes seconds on a fast connection. It spends no quota.
3. Build the CRB clone and the case checkouts: `mise run bench:prepare`. It prints `built` or `present` for each case, then `16/16 cases materialized` and `16/16 cases checked`. It takes about 3 minutes and 3.2 GB, and it spends no quota.
4. Log in the baseline folder: `mise run bench:login baseline`. Log in with the Claude subscription account. Success prints `login.sh: baseline is ready in <folder>`.
5. Log in the candidate folder: `mise run bench:login candidate`. Success prints `login.sh: candidate is ready in <folder>`.
6. Log in the judge folder: `mise run bench:login judge`. Success prints `login.sh: judge is ready in <folder>`.
7. Run the dry run: `mise run bench --dry-run`. Success prints `DRY RUN PASSED`. It runs one review per arm, about 2% of the weekly quota.
8. Run the gate on the 10 small cases: `BENCH_CASES=bench/cases-pilot.txt BENCH_QUOTA_STOP=0.85 mise run bench`. It stops after the export and prints the judge command. It costs about 20%: 10% per arm.
9. Run the gate on all 16 cases and judge it: `BENCH_QUOTA_STOP=0.85 mise run bench --judge`. `--skip-complete` reuses the runs of step 8. It prints `PASS`, `FAIL`, `RERUN` (exit 3) or `INCOMPLETE` (exit 2). The six large cases cost about 48%: 4% per case per arm. The judge adds 1 to 2%. On `RERUN`, run the command it prints (see D5 = A pass rule).
10. Run the two manual checks in Manual checks: one PR review and one repository review with both versions.
11. On `PASS` with both manual checks passed, add the line that Recording a pass describes to `bench/passes.txt`, and commit it.
12. Record the run in the ledger on `main`: `python3 bench/results.py record <label folder>` (see Recording a run).

Steps 8 and 9 run both arms, because a fresh workspace holds no runs of the baseline. A later gate on the same machine MAY set `BENCH_ARMS=candidate` to reuse them (see Case subsets and the quota stop). Each invocation of steps 8 and 9 repeats the dry run.

### Traps

- **Docker tests skip.** Every Docker test skips unless `GADFLY_DOCKER_TESTS=1` is set and Docker answers. `tests/bench_plugin_path_docker_test.py` also skips until the image for HEAD is built, so you MUST run `mise run bench:image` after each commit. A skip is not a pass. Run the tests with `-v` and read each line.
- **One gate at a time.** Gates share the config folders, the launcher's run store and the quota meter. You MUST NOT start a second gate, a login or a dry run while a gate runs.
- **Prepare during a gate.** `mise run bench:prepare` writes the CRB clone into the shared workspace that every copy links to. It MUST NOT run while a gate runs.
- **Scratch state.** To try the setup steps without touching the real state, set `XDG_DATA_HOME`, `XDG_STATE_HOME` and `GADFLY_BENCH_RUNS` to scratch folders for every command. `fetch.py`, `prepare.py`, `login.sh` and `run.sh` read the XDG variables. `launch.py` and `pass_rule.py` alone default the run store to `~/.local/state/gadfly-bench/runs` whatever `XDG_STATE_HOME` says.

## Setup details

**Bench copy.** `run.sh` reads the bench folder of the copy that `mise run bench:fetch` makes (see Bench data). `BENCH_DIR` names another copy, such as the WSL machine's hand-kept `~/.local/share/gadfly-bench/bench/`. A copy MUST hold the CRB clone at `evals/.workspace/crb/` and a checkout of each case under `evals/corpus/checkouts/`. `run.sh` refuses to start without them, and `mise run bench:prepare` builds them.

**Launcher.** The harness launches each review through the program that `BENCH_LAUNCHER` names, and it stops when the variable is unset. `bench/run.sh` sets it to `bench/launch.py`. The launcher runs `claude -p` with stream-json output, the findings schema as `--json-schema`, and `--permission-prompts none`. It removes the variables that route Claude Code to metered billing, and it refuses to start when a settings file the run could load sets `apiKeyHelper` or one of those variables in `env`. So every review runs on the logged-in Claude Code account. The launcher also stops a run as soon as its init event names a key source other than `none`. That stop is best effort: nothing holds the first model call until the launcher reads the event. One path stays open: settings that an organization's server supplies can set `ANTHROPIC_AUTH_TOKEN`, and the run still reports `apiKeySource: "none"`. No local check can see those settings before the run starts. You MUST NOT run the bench from an account whose organization pushes credentials through server-managed settings. Each run leaves a record and its events in `GADFLY_BENCH_RUNS`, which `run.sh` sets to `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/runs/` when it is unset. `claude` MUST be on `PATH` and logged in.

**Config folders.** The bench uses three isolated config folders, one per role. The defaults are:

- Baseline: `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/baseline` (`BASELINE_CONFIG_DIR`)
- Candidate: `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/candidate` (`CANDIDATE_CONFIG_DIR`)
- Judge: `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/judge` (`JUDGE_CONFIG_DIR`)

You MUST log in to each folder once with the Claude Code subscription, in the agent image: `mise run bench:login <role>` (see Containers). You MUST NOT use the default `~/.claude` folder. You MUST NOT set `EVAL_ANTHROPIC_API_KEY`, because the bench uses the subscription route.

A host run (`BENCH_HOST=1`) logs in on the host instead, with `CLAUDE_CONFIG_DIR=<folder> claude` and `/login`. It does not work on macOS: there Claude Code keeps the login in the Keychain, and `config.py` needs `.credentials.json` in the folder.

Before each run, `bench/config.py` writes each folder's `settings.json` whole, from the arm's kind, so nothing from an earlier run or another checkout stays in it. It refuses a folder with no login (no `.credentials.json`), and it never deletes the login or the plugin install record. The judge folder's settings name no plugin and no folders.

**Plugin install.** Each folder whose arm loads gadfly as a plugin MUST have that arm's folder in its plugin record: the candidate folder, and the baseline folder when the baseline's kind is `plugin-at-rev`. The arm's folder is the exported rev `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/rev-src/<sha12>` for a `plugin-at-rev` entry or a `BENCH_CANDIDATE_REV`, and the checkout otherwise. A container run does this by itself: before any review, `run.sh` runs `bench/login.sh --plugin-only <role>` for each plugin arm, so a new rev needs no human step. That mode needs no TTY and no login. It runs `claude plugin marketplace add` and `claude plugin install` only when the record names another folder, and it stops the run with a named error when the record still names another folder afterwards. `mise run bench:login <role> --plugin-only` runs it by hand. It reads `BENCH_BASELINE_ID` and `BENCH_CANDIDATE_REV` as `run.sh` does. A host run does not register the folder, and a failed host dry run prints the interactive commands.

**Judge.** The bench's judge, `crb_judge.py`, runs Claude Opus 4.5 (`claude-opus-4-5-20251101`) on the subscription with `--transport cli`. Each judge call goes through `bench/launch.py ask`, so it gets the launcher's credential checks: the scrub, the settings refusal and the key-source stop. The call runs with no tools, no skills, no MCP servers and no settings files, from an empty folder, in the judge config folder. A plugin that the environment injects still loads: under Orca, each call loads Orca's `orca-agent-view`. Each run record lists the plugins that the call loaded, in `plugins`. The launcher fails a call that any other model answers, and a refusal stops the whole judge. The judge never falls back to another transport or model, and it takes no API key. `run.sh` pins the model. The judge spends weekly quota, so `run.sh` starts it only when you pass `--judge`. Without it, `run.sh` stops after the export and prints the judge command. The judge's method section says how it departs from CRB.

## The baseline

`bench/subjects.json` is the only place that names the baseline. Its top-level `baseline` field points at one entry, and `run.sh`, `export.py` and `pass_rule.py` read it. Changing the baseline is a one-line edit. Each entry has an install `kind`:

- `skill-folder`: a skill folder inside the run's working folder. The 68c6c35 baseline is one.
- `plugin-at-rev`: the gadfly plugin at the entry's `rev`. `config.py export-rev` writes `git archive <rev>` once under `rev-src/<sha12>`, and the settings point at that folder.
- `plugin-from-checkout`: the gadfly plugin from this checkout. The candidate is one.

Each entry also names its dry-run check: the skill name that a run MUST call, and whether its output MUST name an overlay.

The pointer names `gadfly-baseline-0e2fd3801e41-20261121`, gadfly 3.3.0 at `v3.3.0`, as a `plugin-at-rev` entry built in containers. `gadfly-candidate-d53295ef1d4d` holds the stored 2026-11-06 runs of gadfly 3.0.0 plus 5 commits, and its manifest names the marketplace `gadfly-bench`. A label judged against another baseline, such as a seed label judged against `gadfly-baseline-68c6c35`, MUST be scored with `pass_rule.py --baseline-id <that id>`.

## Bench data

`bench/source.json` pins the bench data repository, `secondshift-labs/gadfly-bench`, by commit. `mise run bench:fetch` clones it at that commit into `${XDG_DATA_HOME:-~/.local/share}/gadfly-bench-src/<sha12>` and prints the folder. A copy that is already at the pinned commit with a clean tree is reused, and any other copy there is refused. `run.sh` reads that copy unless `BENCH_DIR` names another.

The copy's `bench/evals/.workspace` links to `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/workspace`, so the runs, the judge results and the CRB clone stay when a new pin makes a new copy. The repository's stored runs and judged labels under `store/` are not linked in. New runs and labels always go to the workspace, never into the copy.

`--store` makes `pass_rule.py` and `export.py` read the runs from the copy's `store/variance` instead of the workspace. One label reads its runs from one folder only, and `pass_rule.py` prints that folder on its first line, `Runs from:`. To score a stored label, such as a seed label, on a fresh copy:

```bash
COPY=$(python3 bench/fetch.py)
python3 bench/pass_rule.py --store --bench-dir "$COPY/bench" --cases bench/cases.txt \
    --eval-dir "$COPY/store/crb-run/gadfly-bench-20261117-215501/results/claude-opus-4-5-20251101-batched-cli" \
    --baseline-id gadfly-baseline-68c6c35 --candidate-id gadfly-candidate-2d6ab2a4ae60
```

A stored run has no launcher record, and the clone resets its file times. So with `--store` the cost join does not run, and each run's cost is unknown with the reason `stored-run`. The F1 values, the verdict and the lost findings do not change. With `--store`, the row records `runs_from: store`. `pass_rule.py` refuses a label in `store/` without `--store`, and refuses `--json-out` inside `store/`, because `fetch.py` refuses a copy with local changes.

To re-judge stored runs, run `export.py --store --label <new label>`. The label goes to the workspace, and `results/runs-from.txt` records `store`. `pass_rule.py` then refuses to score that label without `--store`, and refuses `--store` on a label whose `runs-from.txt` names the workspace. `export.py` refuses `--store` with `--rerun`, because runs 4 to 6 are new runs in the workspace.

`mise run bench:prepare` builds what a first run reads in that copy: the CRB clone at the harness's pin, and a checkout of each case in `bench/cases.txt`, the five padded cases (`-pad`) included. Pass `--cases <file>` to build only those cases. It calls the harness's `crb.materialize_all`, the function behind `crb.py --materialize`. That keeps a checkout that already matches its manifest entry and builds the others. Then `prepare` checks each case with the harness's `corpus.require`, which rejects an empty, partial or wrongly pinned checkout, and it exits 2 naming each case that failed. Each case fetches from github.com. A padded case also fetches its older `pad_from` commit, and its build fails when its line and file counts differ from the manifest. A harness without `crb.py --materialize`, such as gadfly-bench `f4e3f8d`, is refused before anything is written.

## Containers

`mise run bench` runs each review and judge call in its own container of the agent image, so a review sees only its sandbox, the plugin folder and one config folder. The orchestrator (`run.sh`, the harness, the judge driver) stays on the host.

1. Run `mise run bench:image`. It builds `bench/image/Dockerfile` and tags it `gadfly-bench:<commit>`. The image pins its base by digest and Claude Code by version and checksum, and it turns the autoupdater and claude.ai connectors off.
2. Run `mise run bench:login <role>` once for each of `baseline`, `candidate` and `judge`. It runs `claude auth login --claudeai` in the image for that folder. For a folder whose arm loads gadfly as a plugin, it then registers the arm's folder as `--plugin-only` does.
3. Run `mise run bench`, with the same arguments as `bench/run.sh`. It sets `BENCH_IMAGE` to the commit's tag, and `run.sh` refuses to start when that image is not built. `bench/run.sh` alone refuses to run reviews without `BENCH_IMAGE`, unless `BENCH_HOST=1` asks for a host run. A host run sees the whole machine, and its runs share subject IDs with container runs.

`bench/launch.py` mounts each folder at its host path: the working folder read-write, the arm's plugin folder read-only, and the config folder read-write. The container gets `CLAUDE_CONFIG_DIR` and no other host variable. The credential checks run on the host before the container starts, and they also read the managed settings in the image. A timeout, a signal or a credential stop runs `docker kill` on the container. The ledger row records the image ID.

The image runs as uid 1000. Docker Desktop on macOS maps bind-mount ownership, but a Linux host does not, so on Linux the bench MUST run as a uid-1000 user. `launch.py` and `login.sh` refuse any other uid there.

A session loads gadfly from the folder that the config folder's `plugins/known_marketplaces.json` names, not from `settings.json` or the version-keyed copy under `plugins/cache/`. The session rewrites that record from `settings.json` only during its own startup. So without the `--plugin-only` step, the first review after the settings name a new rev can load the old rev, and in one trial its init event named the new folder while it loaded the old skills. The dry run also fails an arm whose init event names any folder other than the arm's own as the plugin's path.

## Dry run

Always run the dry run first. It runs one case per arm and verifies that each arm loaded the correct skill. It fails fast with a named cause if the skill did not load.

```bash
mise run bench --dry-run
```

A passing dry run prints `DRY RUN PASSED`. A failing dry run names one of two causes:

1. **Default config folder used.** `bench/launch.py` dropped `CLAUDE_CONFIG_DIR`. The launcher MUST pass the environment through. Report it and do not proceed.
2. **Plugin not loaded.** The plugin loaded from another folder, or did not load. In a container run the plugin record named the arm's folder before the review, so read the init event's `plugins` in the run's events. For a host run, run the commands that the output names, with the run's variables, and repeat the dry run.

**How the dry run proves the skill loaded.** `run_variance.py` does not record the launcher's run id. So `run.sh` records each arm's start and end time, and `bench/skill_call.py` finds the Claude runs in the launcher's run store that started in that window. The arm passes only when one of those runs' `tool_use` events is a Skill call to the exact skill name: `gadfly-review-local` for the baseline, `gadfly:gadfly-review-local` for the candidate. The candidate's prompt is a slash command, which expands the skill inline and makes no Skill call. So for the candidate, a `tool_use` on a path under the gadfly folder also counts, because only the skill text names that folder. A prompt that names the skill or the folder is not evidence. For a plugin arm, the run's init event MUST also name the arm's folder as the plugin's path. The candidate's output MUST also name its overlay, which the old skill never does. The form varies: `overlay: none`, or "The overlay is not resolved" when the run denies the overlay probe.

**Candidate permissions.** The plugin loads from the gadfly folder, which is outside the run's working folder, and a headless run denies anything that needs approval. So `run.sh` adds the gadfly folder to the candidate's `permissions.additionalDirectories`, and allows `python3 <gadfly>/core/scripts/route.py`. The baseline's skill sits inside its working folder and needs neither.

## Full run

After a passing dry run:

```bash
mise run bench            # runs and export, then stops before the judge
mise run bench --judge    # also runs the judge and the pass rule
```

The full run:

1. Repeats the dry run. It stops if the dry run fails.
2. Runs both arms (3 runs each) across the 16 cases. Each arm runs against the pilot manifest (10 cases) and the large manifest (6 cases) in sequence.
3. Runs `bench/export.py` to build the judge input. It also writes `routing.json` beside it, with the routing line that each run recorded in Coverage, or `null`.
4. With `--judge` only: runs `crb_judge.py` with `--transport cli` and the pinned judge model. Its results go to `results/claude-opus-4-5-20251101-batched-cli/` under the label.
5. With `--judge` only: runs `bench/pass_rule.py` to print PASS or FAIL.

The run is resumable: `--skip-complete` is passed to run_variance, so a re-run picks up where it left off. The candidate subject is named `gadfly-candidate-<commit>`, so a run of a new gadfly commit never reuses the runs of an earlier one. `run.sh` refuses a checkout with uncommitted or untracked files for that reason, because the skills find slot files by listing folders.

`export.py` keys each case as `<golden_url>#<case id>`, because the pad cases share a URL with their source case. `pass_rule.py` scores only complete input: every case in `cases.txt`, with three scored runs per arm. Otherwise, or when the judge reported errors for a run, it prints `INCOMPLETE` with what is missing and exits 2. `export.py` leaves out a run whose findings list is empty, because the record cannot tell a review that failed from one that found nothing, and the judge would otherwise score the run's prose. Read that run's Coverage to decide which it was.

## The judge's method

The judge runs CRB's three steps: extraction of candidate issues from each run, dedup of the candidates, and the match of candidates to golden comments. Extraction and dedup use the prompts that `crb_judge.py` reads from the pinned CRB clone. The match uses the harness's own batched prompt, `BATCH_PROMPT` in `crb_judge.py`. Its results depart from CRB's in four ways:

- **One candidate per golden comment.** One call per case and run judges every golden comment at once and picks the single best candidate for each, or none. CRB judges each pair of golden comment and candidate in its own call.
- **No temperature.** `claude -p` sets neither temperature nor thinking, so the CLI judge runs at the CLI's defaults, and its answers can vary from call to call. The earlier API judge ran at temperature 0 with no thinking. The harness's `http` transport also sets temperature 0.
- **Dedup groups are not validated.** The judge uses the groups that the dedup call returns and drops only indices that are out of range. Nothing checks that the groups cover each candidate once. An unreadable reply falls back to one group per candidate.
- **Zero-finding runs are dropped.** `export.py` leaves out a run whose findings list is empty, so the judge never scores it. `pass_rule.py` then reports the arm `INCOMPLETE`, and a person reads that run's Coverage.

So the subscription judge is a new series. Scores from a `-batched-anthropic` folder MUST NOT be compared with scores from a `-batched-cli` folder. A gate re-judges the baseline's stored runs in the same label as the candidate, so both arms are scored by the same judge.

## Variants

Three environment variables change what one run measures. `run.sh` checks each value before it does anything else, and exits 2 on a bad one.

- `BENCH_ARMS=candidate` skips the baseline arm in the dry run and the full run. The default is `both`. `BENCH_ARMS=baseline` builds a baseline, as below. The baseline's runs are keyed by its ID and stored in the variance workspace, so the export still reads them, and `pass_rule.py` scores the candidate against them.
- `BENCH_MODEL=vendor/model` runs every run on that model. `run_variance.py` reads it, and its default is `anthropic/claude-opus-5-5`. When it is set, the candidate ID gains `_<vendor>_<model>`, such as `gadfly-candidate-<commit>_anthropic_claude-sonnet-5-5`, so `--skip-complete` never reuses a run of another model. Neither part of a model name can hold `_`, so no two configurations share an ID. It MUST be used with `BENCH_ARMS=candidate`, because the baseline ID names no model.
- `BENCH_CANDIDATE_REV=<commit>` runs the candidate from a git archive of that commit of this checkout instead of from the checkout itself, so a release that predates the bench's current scripts can be benched. Its ID and the ledger row's `gadfly_commit` name that commit.
- `BENCH_PROMPT=team` adds "Run an in-depth review with multiple agents." to the candidate's prompt and `_team` to its ID. The default is `single`. Lenses run only in a team review, so a lens change needs this variant to show up in the scores.

**Baseline builds.** `BENCH_ARMS=baseline` runs only one baseline subject, from `BENCH_BASELINE_ID` or, by default, the pointer. The subject MUST be in `subjects.json`. Its dry run goes to the scratch subject `<id>-dryrun`, so it never rewrites a stored run. `--skip-complete` then runs only the missing runs, which is how a baseline is extended on more cases. A baseline build refuses `--judge`, `BENCH_MODEL`, `BENCH_RERUN` and `BENCH_PROMPT=team`. It does not judge. It prints the export, judge and score commands that compare the build with the pointer.

```bash
BENCH_ARMS=baseline BENCH_BASELINE_ID=<id> BENCH_CASES=bench/cases-pilot.txt mise run bench
```

`bench/run.sh --print-candidate-id` checks the variables and prints the ID that a run would use. Pass that ID to `pass_rule.py --candidate-id`.

```bash
BENCH_ARMS=candidate BENCH_MODEL=anthropic/claude-sonnet-5-5 mise run bench --dry-run
```

## Case subsets and the quota stop

Two more variables control what a run spends, and `run.sh` checks them the same way. Neither changes the candidate ID, so runs from several invocations add up to one arm.

- `BENCH_CASES=<file>` names a cases file that replaces `bench/cases.txt` for the dry run, the full run and the export. Every case in it MUST be in `bench/cases.txt`, because a case outside it has no baseline runs to score against. `run.sh` skips a manifest that holds none of the listed cases. Pass the same file to `pass_rule.py --cases`.
- `BENCH_QUOTA_STOP=<fraction>`, such as `0.85`, stops the runs when the weekly utilization reaches it. A watcher reads the newest `rate_limit_event` reading from the launcher's run store every minute. A reading counts only when its file changed in the last 10 minutes and its window has not reset. On a stop, `run.sh` sends SIGTERM to `run_variance.py` and to every launcher it started, and each launcher stops its review. Then `run.sh` lists the missing runs, prints the command that resumes them, and exits 3. The reading arrives only as reviews report it, so the runs in flight MAY take the utilization past the limit.

Run a gate in two steps, so a regression shows up before the large cases spend their quota. The commands below set `BENCH_ARMS=candidate`, so the workspace MUST already hold the baseline's runs. The Runbook runs both arms instead. The 10 small cases cost about 10% of weekly per arm, and each large case costs about 4% per arm. The judge adds about 1 to 2% for a full gate. These figures come from the gate on 2026-11-17. The meter is account-wide, so other work in the same week adds to them.

```bash
BENCH_ARMS=candidate BENCH_CASES=bench/cases-pilot.txt BENCH_QUOTA_STOP=0.85 mise run bench
# Then the whole set. --skip-complete reuses the small cases' runs.
BENCH_ARMS=candidate BENCH_QUOTA_STOP=0.85 mise run bench
```

## Cost

The design puts the 16-case, 3-run-per-arm sweep at about **$580** as an upper bound, priced at the most expensive recorded local run. The arms and the judge run on the subscription, so that figure is quota, not a bill.

## D5 = A pass rule

The candidate passes when both conditions hold:

1. Candidate mean F1 ≥ baseline mean F1 − baseline SD. The SD is the standard deviation of the baseline's per-run mean F1 values across its three runs (run-to-run variability of the baseline arm).
2. No case loses a finding that all three baseline runs found. A finding is "found" when the judge records it as a true positive. A case loses a finding when at least one matched golden comment that all three baseline runs found does not appear in any candidate run.

**A lost finding gets one rerun.** An unchanged skill loses a finding on about 18% of gate runs by chance alone. The 3.2.x analysis measured this from the stored judged runs. So when the F1 check passes and a case loses a finding, `pass_rule.py` prints `RERUN` with the command and exits 3, instead of failing. The rerun runs the candidate's runs 4 to 6 of each such case, judges them in a second label, and scores both labels together:

```bash
printf '%s\n' <lost cases> > /tmp/rerun-cases.txt
BENCH_ARMS=candidate BENCH_CASES=/tmp/rerun-cases.txt BENCH_RERUN=<first label> mise run bench --judge
```

Run it from the same commit, with the same `BENCH_MODEL` and `BENCH_PROMPT` as the first run. It skips the dry run, which would redo run 1. The case fails only if runs 4 to 6 miss the finding too, which brings the chance of a false fail down to about 3%. The cost is weaker detection of a partial drop: a finding the baseline always makes and the candidate now makes one time in three gets caught 9% of the time, against 30% without the rerun. A finding the skill can no longer make at all is still caught every time.

## Cost, versions and the ledger row

Beside the verdict, `pass_rule.py` prints, for each arm, precision, recall and findings per run as totals over all runs, the Claude Code versions, and the cost: the total, the mean per run and the SD of per-run totals. Then it prints ΔF1 beside the baseline SD, and Δcost beside both arms' SDs. Cost is Claude Code's list-price estimate (`total_cost_usd`), not a bill. It joins each stored run to the launcher record that made it: the newest exit-0 record for that sandbox that finished before `run-N.json` was written. A run with no such record makes the arm's cost `cost-unknown`, never 0. A run from before the run store opened counts as `predates-run-store`, and its version as `unknown`. Cost and versions never change the verdict or the exit code.

With `--json-out`, `pass_rule.py` writes the ledger row for any verdict. `run.sh` writes it to `results-row.json` in the label folder. A value that is not known is `null` beside a `<field>_reason`, such as `image_id_reason: host-run`. Each arm lists the images its joined runs ran in, with `host` for a host run, and a row that joins a host run has `image_id_reason: includes-host-runs`.

## Manual checks (also required by D5)

The automated bench does not cover the PR skill or the repo skill. You MUST also:

- Run one real PR review with both versions and compare the finding lists.
- Run one real repository review with both versions and compare the finding lists.

A release needs these alongside a PASS from `pass_rule.py`.

## Recording a pass

The release gate reads `bench/passes.txt`. After `pass_rule.py` prints PASS and both manual checks pass, add one line for the benched commit, and commit it with the subject `chore(bench): record regression pass for <short sha>`:

```
<40-char commit sha> <YYYY-MM-DD> <run label> PASS F1 <candidate> >= <threshold>
```

After a rerun, the run label is the first label, and the notes name the rerun label.

The sha is the commit in the candidate ID, in full. The run MUST use the configuration that the release ships: the default `BENCH_MODEL` and `BENCH_PROMPT`, plus a `BENCH_PROMPT=team` run when a lens changed. You MUST NOT add a line for a run that printed FAIL or INCOMPLETE. `docs/releasing.md` describes how the gate matches a line to a release.

## Recording a run

Every judged run MAY go in the ledger, whatever its verdict. On `main`, record the label and commit the two files together:

```bash
python3 bench/results.py record <label folder>
git add bench/results.jsonl bench/RESULTS.md
```

`results.py record` refuses a label that is already recorded, a case that `bench/cases.txt` does not list, and a null without its reason. It never rewrites a past row. `bench/RESULTS.md` is generated, and `mise run check` fails when it is out of date. Recording a run is separate from recording a pass: only `bench/passes.txt` gates a release.

## End-to-end test

`tests/bench_e2e_docker_test.py` runs `bench/run.sh --judge` on two cases, with both arms, in containers of an image built on `bench/image` that replaces `claude` with a stub. The stub returns fixed findings and costs, and it answers the judge's prompts. The test then checks the verdict, the F1 figures and the cost in `results-row.json`. It spends no quota and makes no network call. It builds a scratch copy of the gadfly checkout, the bench copy, the CRB clone and the case checkouts, and it writes nothing outside that copy.

```bash
GADFLY_DOCKER_TESTS=1 python3 -m unittest tests.bench_e2e_docker_test -v
```

It stands in for steps 7 to 9 of the Runbook when no quota may be spent. It reads the prepared copy that `bench/source.json` pins under `XDG_DATA_HOME`, or the copy that `GADFLY_BENCH_TEST_SOURCE` names. It is skipped when that copy has no CRB clone or no checkout of `keycloak-33832` and `keycloak-36880`, the two cases it runs. To try another harness commit before the pin moves, set `GADFLY_BENCH_TEST_HARNESS` to a checkout of the bench data repository. The test uses that checkout's HEAD. `mise run check` skips the test.

## Failure causes

**run.sh exits non-zero after the dry run.** See the named cause in the output.

**pass_rule.py prints FAIL.** Either the candidate's mean F1 fell more than one baseline SD below the baseline, or at least one case lost a finding all three baseline runs found and its rerun missed it too. The report names which condition failed and which cases are affected.

**pass_rule.py prints RERUN and exits 3.** A case lost a finding while the F1 check passed. Run the command it prints, which reruns those cases' candidate runs 4 to 6 and scores both labels.

**crb_judge.py exits non-zero.** `judge incomplete` names cells that failed. Rerun the printed judge command, which resumes and judges only the missing cells. `the launcher refused the judge call` means a metered credential could load, or another model answered. Fix the cause that it names. Do not change the transport or the model.

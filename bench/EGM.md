# bench

## Overview

`bench/` holds the regression check that gates a gadfly release. It reviews a fixed list of stored code-review cases with two configurations of the `gadfly-review-local` skill, exports both sets of findings for a judge model, and scores the judged result as PASS or FAIL.

This file is the contract for the code in this directory: what each program accepts, what it enforces, and what it changes. [README.md](./README.md) is the operator guide. It covers setup, cost, the manual checks, and how to record a pass.

The directory is a driver. Most of what it drives lives outside this repository, so these terms recur below:

- **Arm**: one of the two configurations under comparison. The baseline arm is the stored subject `gadfly-baseline-68c6c35`. The candidate arm is this checkout at `HEAD`, loaded as a plugin. `[subjects.json:subjects]` `[run.sh:ARM_SUBJECTS]`
- **Subject**: the harness's record of one configuration: an ID, a prompt, and an install folder. `[subjects.json:subjects]`
- **Bench copy**: an external checkout at `BENCH_DIR`. It holds the harness programs `evals/harness/run_variance.py` and `evals/harness/crb_judge.py`, the case manifests `evals/corpus/crb-pilot.json` and `evals/corpus/crb-large.json`, and the workspace `evals/.workspace/`. `[run.sh:BENCH_DIR]` `[run.sh:HARNESS]` `[run.sh:MANIFESTS]`
- **Variance workspace**: `${BENCH_DIR}/evals/.workspace/variance/<subject>/<case>/delegated/run-<N>.json` and `run-<N>.md`. No program in this directory writes these files. They come from the harness, which is outside this repository. `[export.py:build_export]` `[pass_rule.py:load_run_records]`
- **Run store**: the folder `GADFLY_BENCH_RUNS`, where `launch.py` writes one record and one event stream for each `claude` process it starts. `[launch.py:launch]`
- **Label**: `RUN_LABEL`, of the form `gadfly-bench-<YYYYmmdd-HHMMSS>`. It names the folder `${BENCH_DIR}/evals/.workspace/crb-run/<label>/results/`, which holds one export and its judge results. `[run.sh:RUN_LABEL]` `[export.py:main]`

A full run of `run.sh` goes through these stages in order:

1. Check the environment variables, and exit 2 on a bad value. `[run.sh:BENCH_WORKERS]`
2. Compute the candidate ID from the commit, the model, and the prompt mode. `[run.sh:CANDIDATE_ID]`
3. Prepare the two config folders, then refuse a checkout that is not clean. `[run.sh:CANDIDATE_SETTINGS]`
4. Run itself with `--dry-run` as a child process: one case per arm, then proof that each arm loaded its skill. `[run.sh:verify_dry_run]`
5. Run `run_variance.py` for each arm and each manifest that holds one of the listed cases. `manifest_holds` reads `cases[].id` from the manifest, and a manifest that holds none of the cases, or that it cannot read, is skipped with a message. `[run.sh:manifest_holds]` `run.sh` exports `BENCH_LAUNCHER` as `launch.py`, and its comment says that the harness starts every review through that program. `[run.sh:run_one_arm]` `[run.sh:BENCH_LAUNCHER]`
6. Run `export.py` to build the judge input. `[export.py:main]`
7. With `--judge` only: run `crb_judge.py`, then `pass_rule.py`. `[run.sh:JUDGE_CMD]` `[run.sh:SCORE_ARGS]`

## Interface

### Commands

**`run.sh`** is the entry point. `mise run bench` runs it with no arguments. `[mise.toml:tasks.bench]`

```text
bench/run.sh [--dry-run] [--judge] [--print-candidate-id] [--help]
```

- It takes no positional argument. `-h` means `--help`. Any other argument prints `run.sh: unknown argument: <arg>` and exits 1. `[run.sh:--help]`
- `--dry-run` runs the first listed case once per arm, checks that each arm loaded its skill, prints `=== DRY RUN PASSED ===`, and exits. It does not export, judge, or score. `[run.sh:DRY_RUN]`
- `--judge` runs the judge and the pass rule after the export. Without it, `run.sh` prints `=== STOPPED BEFORE THE JUDGE ===` with the judge command and the score command, and exits 0. `[run.sh:RUN_JUDGE]`
- `--print-candidate-id` checks the environment, prints the candidate ID on stdout, and exits 0. It exits before any file is written and before the clean-checkout test. `[run.sh:PRINT_ID]`
- `run.sh` writes its own progress and error messages to stderr. `[run.sh:report_quota_stop]`

**`pilot.sh`** runs one candidate review of one case, for a comparison of two commits without the full bench.

```text
bench/pilot.sh <case id> <run number>
```

- It stores the review as run `<run number>` under the candidate ID that `run.sh` would use, and prints that run's line from `usage.py`. `[pilot.sh:CANDIDATE_ID]`
- It needs exactly two arguments, and the run number must match `^[1-9][0-9]*$`. Otherwise it prints its usage line and exits 2. `[pilot.sh:RUN]`
- A run that is already complete is not repeated. The script prints its usage line, if the run store has one, and exits 0. `[pilot.sh:completed]`
- Its only harness call is `run_variance.py`. It never starts the judge. `[pilot.sh:HARNESS]`

**`launch.py`** is the launcher that `BENCH_LAUNCHER` names. Its docstring says that the harness calls `run` for a review and the judge calls `ask`.

```text
bench/launch.py run --model anthropic/<id> (--prompt TEXT | --prompt-file FILE)
                    [--harness claude] [--cwd DIR] [--schema FILE] [--timeout T] --json
bench/launch.py ask --model anthropic/<id> --prompt-file FILE
                    [--system-prompt TEXT] [--timeout T] --json
```

- `run` starts one headless review in `--cwd` (default `.`), with a default timeout of `90m`. `ask` answers one prompt from a new, empty temporary folder with no tools, with a default timeout of `20m`. `[launch.py:parse]` `[launch.py:claude_args]` `[launch.py:main]`
- `--json` is required. `--model` must match `anthropic/([A-Za-z0-9][A-Za-z0-9._-]*)`. `--timeout` is a whole number with an optional `s`, `m`, or `h`, and counts seconds when it has no suffix. `[launch.py:options]` `[launch.py:seconds]`
- `run` accepts only the options in `VALUE_OPTIONS`, and `ask` only those in `ASK_OPTIONS`. `--harness` must be `claude`. `run` needs exactly one of `--prompt` and `--prompt-file`. `[launch.py:VALUE_OPTIONS]` `[launch.py:ASK_OPTIONS]` `[launch.py:parse]`
- Stdout is one JSON envelope with `id`, `route` (`claude-code`), and `exitCode`. It also holds, when they apply, `error`, `stopReason`, `result` (for `ask`), `structured` (for `run` with a schema), and `stderr` (the last 400 characters, on failure). `[launch.py:launch]`
- A refusal before the launch prints `bench/launch.py: refused...` on stderr and prints no envelope. A `--prompt-file` or `--schema` file that cannot be read, and a schema that is not valid JSON, are refusals too. `[launch.py:main]` `[launch.py:launch]`
- An error that the launcher does not catch, such as a `claude` executable that is not found, ends it with a traceback and status 1, with no envelope and no run record. A signal exit prints no envelope either. `[launch.py:main]` `[launch.py:launch]`

**`export.py`** builds the judge input from the variance workspace.

```text
python3 bench/export.py --bench-dir DIR --gadfly-dir DIR --label LABEL --cases FILE
                        [--candidate-id ID] [--rerun]
```

- It writes `benchmark_data.json` and `routing.json` under `<bench-dir>/evals/.workspace/crb-run/<label>/results/`. `[export.py:main]`
- By default it exports runs 1 to 3 of `SUBJECTS[0]` and of `--candidate-id` (default `gadfly-candidate`). With `--rerun` it exports only runs 4 to 6 of the candidate. `[export.py:RERUN_RUNS]` `[export.py:main]`
- `--gadfly-dir` is required, but the code never reads its value. `[export.py:main]`
- All of its messages go to stderr. `[export.py:main]`

**`pass_rule.py`** scores a judged label. The file and [README.md](./README.md) call its rule `D5 = A`.

```text
python3 bench/pass_rule.py --eval-dir DIR --bench-dir DIR --cases FILE
                           [--candidate-id ID] [--rerun-eval-dir DIR]
```

- It reads `<eval-dir>/evaluations.json` and prints a report headed `GADFLY BENCH RESULT`, with a verdict line that is exactly `PASS` or `FAIL`. For exit 2 it prints `INCOMPLETE: ...` and the problems instead. For exit 3 it prints `RERUN: ...` and the command to run in place of the verdict. `[pass_rule.py:load_evaluations]` `[pass_rule.py:main]`
- The baseline is always `SUBJECTS[0]`. Only the candidate ID is an option (default `gadfly-candidate`). `[pass_rule.py:main]`

**`quota.py`** reads the weekly quota from the run store and lists unfinished runs.

```text
python3 bench/quota.py check --runs-dir DIR --limit L [--now T]
python3 bench/quota.py missing --bench-dir DIR --runs N --subject S... --case C...
```

- `check` prints `weekly: <value>, limit <limit>` or `weekly: unknown`. `--now` is a time in epoch seconds, and defaults to the current time. `[quota.py:main]`
- `missing` prints `<count> runs missing:`, then one line per subject and case with the run numbers that are not complete. `[quota.py:missing]` `[quota.py:main]`

**`skill_call.py`** proves that a run loaded a skill.

```text
python3 bench/skill_call.py --since EPOCH --until EPOCH --skill NAME
                            [--runs-dir DIR] [--plugin-root DIR]
```

- It prints the ID of each run in the run store that started in the window and shows that the skill loaded. `[skill_call.py:find]` `[skill_call.py:main]`

**`usage.py`** summarizes token use, time, and tool calls.

```text
python3 bench/usage.py EVENTS.jsonl ...
python3 bench/usage.py --runs-dir DIR --subject ID [--case ID]
```

- It prints one JSON object per events file: the run's model, exit code, duration, token totals, use per model, and a per-thread split of API calls and tool calls. Its top-level keys are `run_id`, `subject`, `case`, `sandbox`, `model`, `claude_code_version`, `gadfly_path`, `gadfly_version`, `api_key_source`, `exit_code`, `error`, `result_subtype`, `is_error`, `result_events`, `duration_ms`, `duration_api_ms`, `num_turns`, `api_equiv_cost_usd`, `totals`, `by_model`, `subagent_stats`, `permission_denials`, `tool_calls_total`, and `threads`. `subject` and `case` are the two path parts after `variance` in the run's working folder, and `sandbox` is that folder's last part. `[usage.py:summarize]`
- `--runs-dir` needs `--subject`. With no events file given or matched, it stops with an argument error. `--subject` and `--case` select an events file whose init event has a `cwd` that contains `/variance/<subject>/`, followed by `<case>/` when `--case` is given. `[usage.py:main]` `[usage.py:select]`

### Exit codes

| Program | Code | Condition |
| --- | --- | --- |
| `run.sh` | 0 | `--help`, `--print-candidate-id`, a passed dry run, or a stop before the judge. `[run.sh:--help]` `[run.sh:PRINT_ID]` `[run.sh:DRY_RUN]` `[run.sh:RUN_JUDGE]` |
| `run.sh` | 1 | An unknown argument, a config folder that is the primary one, a checkout that is not clean, or a failed dry run. `[run.sh:PRIMARY_CLAUDE]` `[run.sh:verify_dry_run]` `[run.sh:dry_rc]` |
| `run.sh` | 2 | A bad value in `BENCH_WORKERS`, `BENCH_ARMS`, `BENCH_PROMPT`, `BENCH_QUOTA_STOP`, `BENCH_MODEL`, `BENCH_CASES`, or `BENCH_RERUN`. `[run.sh:BENCH_ARMS]` |
| `run.sh` | 3 | A quota stop. `[run.sh:report_quota_stop]` |
| `run.sh` | other | With `--judge`, the status of `pass_rule.py`, so 1, 2, and 3 can also mean FAIL, INCOMPLETE, and RERUN. In the full run, a non-zero status of `run_variance.py` passes through. The script runs under `set -euo pipefail`, so a non-zero status of `export.py` or `crb_judge.py` also ends it with that status, before the score. `[run.sh:SCORE_ARGS]` `[run.sh:run_one_arm]` `[run.sh:pipefail]` |
| `pilot.sh` | 0 | The run was already stored, or the review ran and the last pipeline found its usage line. `[pilot.sh:completed]` |
| `pilot.sh` | 1 | The config folder is the primary one, the harness is missing, the checkout is not clean, the case is in no manifest, no run in the window loaded the skill, or the review ran and the last pipeline found no usage line. `[pilot.sh:primary]` `[pilot.sh:HARNESS]` `[pilot.sh:MANIFEST]` |
| `pilot.sh` | 2 | Bad arguments, a case that is not in `cases.txt`, an earlier run that is not complete, or a bad `BENCH_*` value that its `run.sh --print-candidate-id` call refuses. `[pilot.sh:CASE]` `[pilot.sh:completed]` `[pilot.sh:CANDIDATE_ID]` |
| `pilot.sh` | other | A non-zero status of `run_variance.py` passes through. `[pilot.sh:pipefail]` |
| `launch.py` | 0 | The review or the answer succeeded. `[launch.py:launch]` |
| `launch.py` | 1 | `claude` exited non-zero, no result event arrived, or the result is an error. `[launch.py:launch]` |
| `launch.py` | 2 | Refused arguments, a refused settings file, no init event, or a key source other than `none`. `[launch.py:main]` `[launch.py:settings_refusal]` |
| `launch.py` | 6 | `run` with `--schema`: no structured output that holds every required top-level field. `[launch.py:matches]` |
| `launch.py` | 7 | The timeout fired. `[launch.py:launch]` |
| `launch.py` | 8 | `ask`: a model other than the one asked for answered. `[launch.py:served_models]` |
| `launch.py` | 128 + signal | SIGTERM or SIGINT reached the launcher. `[launch.py:launch]` |
| `export.py` | 0 | Both files were written, even when runs were skipped. `[export.py:main]` |
| `export.py` | 1 | Two cases share one key. `[export.py:build_export]` |
| `pass_rule.py` | 0, 1, 2, 3 | PASS, FAIL, INCOMPLETE input, and RERUN needed, in that order. Exit 1 is also the status of four fatal stops, which print a message on stderr and no report: no `evaluations.json`, an empty cases file, two judge entries for one case, and a bad `cost_usd`. A missing judge output therefore reads as FAIL by status, not as INCOMPLETE. `[pass_rule.py:main]` `[pass_rule.py:SystemExit]` |
| `quota.py check` | 0, 1 | 0 when a fresh reading is at or above `--limit`. 1 otherwise, which includes an unknown reading. `[quota.py:main]` |
| `quota.py missing` | 0 | The listing was printed. A harness module that is missing or that fails ends it with a traceback and status 1, which `run.sh` ignores. `[quota.py:main]` `[quota.py:missing]` `[run.sh:report_quota_stop]` |
| `skill_call.py` | 0, 1 | 0 when at least one run matches, 1 when none does. `[skill_call.py:main]` |
| `usage.py` | 0 | One line was printed per events file. `[usage.py:main]` |

`export.py`, `pass_rule.py`, `quota.py`, `skill_call.py`, and `usage.py` parse their options with argparse, so a bad or missing option exits 2. For `pass_rule.py` that status is shared with INCOMPLETE.

`launch.py` tests its outcomes in this order: timeout (7), key source (2), served model (8), `claude` exit status (1), missing result (1), error result (1), `ask` success (0), schema (6), success (0). `[launch.py:launch]`

### Environment variables

`STATE_ROOT` below is `${XDG_STATE_HOME:-${HOME}/.local/state}/gadfly-bench`. `[run.sh:STATE_ROOT]`

| Variable | Default | Read by | Effect |
| --- | --- | --- | --- |
| `BENCH_DIR` | `${HOME}/.local/share/gadfly-bench/bench` | `run.sh`, `pilot.sh` | The bench copy. `[run.sh:BENCH_DIR]` |
| `BASELINE_CONFIG_DIR` | `${STATE_ROOT}/baseline` | `run.sh` | `CLAUDE_CONFIG_DIR` for the baseline arm and for the judge. `[run.sh:JUDGE_ENV]` |
| `CANDIDATE_CONFIG_DIR` | `${STATE_ROOT}/candidate` | `run.sh`, `pilot.sh` | `CLAUDE_CONFIG_DIR` for the candidate arm. Its `settings.json` is rewritten. `[run.sh:CANDIDATE_SETTINGS]` |
| `GADFLY_BENCH_RUNS` | `${STATE_ROOT}/runs` in the scripts | `run.sh`, `pilot.sh`, `launch.py`, `skill_call.py` | The run store. The scripts export it. Without it, `launch.py` and `skill_call.py` use `~/.local/state/gadfly-bench/runs`. `[run.sh:GADFLY_BENCH_RUNS]` `[launch.py:launch]` `[skill_call.py:main]` |
| `BENCH_WORKERS` | `2` | `run.sh` | `--workers` for the full run. It must match `^[1-9][0-9]*$`. `[run.sh:BENCH_WORKERS]` |
| `BENCH_ARMS` | `both` | `run.sh` | `both` or `candidate`. `candidate` leaves the baseline arm out of the dry run and the full run. `[run.sh:BENCH_ARMS]` |
| `BENCH_PROMPT` | `single` | `run.sh`, `pilot.sh` | `single` or `team`. `team` adds a sentence to the candidate prompt and `_team` to the candidate ID. `[run.sh:BENCH_PROMPT]` |
| `BENCH_MODEL` | unset | `run.sh` | A lowercase `vendor/model`. It needs `BENCH_ARMS=candidate`, and adds `_<vendor>_<model>` to the candidate ID. `run.sh` passes no model flag: its header says that `run_variance.py` reads the variable (comment only). `[run.sh:MODEL_SLUG]` |
| `BENCH_CASES` | unset | `run.sh` | A cases file that replaces `cases.txt` for the runs, the export, and the score. It must name an existing file with at least one non-blank line. Under `BENCH_RERUN` the score reads `first-cases.txt` instead, built from the first label's export. `[run.sh:CASES_FILE]` `[run.sh:set_score_args]` |
| `BENCH_RERUN` | unset | `run.sh` | The label of an earlier judged run, which must match `^[A-Za-z0-9][A-Za-z0-9._-]*$`. It sets the candidate's run count to 6, skips the dry run, adds `--rerun` to the export, and scores with `--rerun-eval-dir`. `[run.sh:CAND_RUNS]` `[run.sh:set_score_args]` |
| `BENCH_QUOTA_STOP` | unset | `run.sh` | A fraction above 0 and at most 1. It starts the quota watcher. `[run.sh:BENCH_QUOTA_STOP]` `[run.sh:start_quota_watch]` |
| `BENCH_QUOTA_POLL` | `60` | `run.sh` | Seconds between quota checks. It is not validated. `[run.sh:start_quota_watch]` |
| `RUN_JUDGE` | unset | `run.sh` | Any non-empty value starts the judge. `--judge` sets it. `[run.sh:RUN_JUDGE]` |
| `_BENCH_RESUME` | unset | `run.sh` | Internal. The full run sets it for its child dry run, so a quota stop there prints the full run's resume command. `[run.sh:resume_command]` |
| `TMPDIR` | `/tmp` | `run.sh`, `pilot.sh` | The parent of the temporary files. `[run.sh:SUBJECTS_TMP]` `[pilot.sh:SUBJECTS_TMP]` |
| `GADFLY_BENCH_CLAUDE` | `claude` | `launch.py` | The executable that the launcher starts. `[launch.py:claude_args]` |
| `HOME`, `CLAUDE_CONFIG_DIR` | `CLAUDE_CONFIG_DIR` defaults to `${HOME}/.claude` | `launch.py` | They locate the settings files that the launcher checks. `[launch.py:settings_refusal]` |

`run.sh` exports `BENCH_LAUNCHER`, `GADFLY_BENCH_RUNS`, and `RUN_LABEL` to the programs it starts, and `pilot.sh` exports the first two. Each script sets `CLAUDE_CONFIG_DIR` on its harness command, and `run.sh` also sets it on the judge command. `[run.sh:BENCH_LAUNCHER]` `[run.sh:RUN_LABEL]` `[run.sh:run_one_arm]` `[run.sh:JUDGE_ENV]` `[pilot.sh:BENCH_LAUNCHER]`

### Data files

- `cases.txt` lists one case ID per line: 16 lines, with no comment syntax. `run.sh` reads it as the case list and as the allowed set for `BENCH_CASES`. `pilot.sh` requires its case to be a whole line of it. `[run.sh:CASES_FILE]` `[pilot.sh:CASE]`
- `subjects.json` holds a `subjects` array of two entries with the keys `id`, `install`, `installed_skill`, `prompt`, `ready_marker`, and `note`. Both scripts copy it to a temporary file for the harness. In the copy, the ID `gadfly-candidate` becomes the candidate ID, `__GADFLY_DIR__` becomes the checkout path, and `run.sh` makes a relative `install` absolute under `BENCH_DIR`. `[subjects.json:subjects]` `[run.sh:SUBJECTS_TMP]` `[pilot.sh:SUBJECTS_TMP]`
- `passes.txt` records one pass per line as `<40-char commit sha> <YYYY-MM-DD> <run label> PASS [notes]`, after `#` comment lines. No program in this directory reads or writes it. The release gate reads it. `[passes.txt:PASS]` `[scripts/release_gate.py:PASSES]`
- `empty-subject/` holds only `.gitkeep`. The candidate's `install` points at it, and it has no contract. `[subjects.json:install]`
- `experiments/` holds one Markdown record of a measurement. It holds no code and has no contract.

### Files exchanged with other programs

- **Run record** `<runs>/<run id>.json`, written by `launch.py`. The run ID is the local time as `%Y%m%dT%H%M%S`, a hyphen, and 8 hex characters. The record holds `id`, `harness` (`claude`), `route`, `command`, `model`, `cwd`, `prompt`, `startedAt`, `exitCode`, `error`, `finishedAt`, and `plugins` when an init event arrived. The times are in epoch milliseconds. `[launch.py:launch]`
- **Events file** `<runs>/<run id>.events.jsonl`, written by `launch.py`: the stream-json lines of the `claude` process, unchanged. `[launch.py:launch]`
- **`benchmark_data.json`**, written by `export.py`: an object keyed by `<golden_url>#<case id>`. Each value has `pr_title`, `original_url`, `source_repo`, `golden_comments`, `golden_source_file`, `az_comment`, and `reviews`. Each review has `tool` (`<subject>-run<N>`), `repo_name`, `pr_url`, and `review_comments`. Each review comment has `path`, `line`, `body`, and `created_at`. When the run's prose is long enough, there is one comment that holds the whole text, with `path` and `line` null. Otherwise there is one comment per finding, with `path` from the finding's `file`, `line` from its `line`, and `body` from its `title` or `text`, after `[<label>] ` when the finding has a label. `[export.py:build_export]` `[export.py:case_key]` `[export.py:_review_comments_from_record]`
- **`routing.json`**, written by `export.py` beside it: for each case key and each `<subject>-run<N>`, the routing line found in `run-<N>.md`, or `null`. `[export.py:collect_routing]` `[export.py:ROUTING_LINE]`
- **`evaluations.json`**, read by `pass_rule.py`: an object with the same case keys. Each value maps `<subject>-run<N>` to `tp`, `fp`, `fn`, and `true_positives[].golden_comment`, with optional `skipped`, `errors_count`, and `errors`. `[pass_rule.py:by_case]` `[pass_rule.py:completeness_problems]` `[pass_rule.py:matched]`
- **Variance workspace records**: `export.py` reads `findings` and `is_error` from `run-<N>.json` and the text of `run-<N>.md`. `pass_rule.py` reads `cost_usd`. `run.sh` reads `config`. `[export.py:build_export]` `[pass_rule.py:arm_cost]` `[run.sh:verify_dry_run]`

### Python symbols

No module here imports another module of this directory. Each list gives the top-level names of one file.

- `launch.py`: `METERED`, `VALUE_OPTIONS`, `ASK_OPTIONS`, `Refused`, `options(argv, allowed)`, `parse(argv)`, `seconds(text)`, `scrubbed(env)`, `metered_setting(name)`, `metered(name)`, `main_checkout(cwd)`, `settings_refusal(env, cwd, managed=Path("/etc/claude-code"))`, `kill(proc)`, `matches(structured, schema)`, `claude_args(req)`, `served_models(events, init)`, `main(argv)`, `launch(req)`.
- `export.py`: `SUBJECTS`, `RUNS`, `RERUN_RUNS`, `ARM`, `FENCED`, `PROSE_FLOOR`, `ROUTING_LINE`, `load_cases(cases_file, bench_dir)`, `load_golden(cases, bench_dir)`, `case_key(url, case_id)`, `build_export(cases, golden, variance_ws, subjects=None, run_numbers=None)`, `collect_routing(cases, variance_ws, subjects=None, run_numbers=None)`, `main()`. Private: `_captured_prose`, `_review_comments_from_record`.
- `pass_rule.py`: `SUBJECTS`, `RUNS`, `RERUN_RUNS`, `ARM`, `f1(tp, fp, fn)`, `load_evaluations(eval_dir)`, `load_cases(cases_file)`, `load_run_records(bench_dir, case_ids, subjects)`, `arm_cost(run_records, subject, case_ids)`, `format_cost(total, known, expected)`, `by_case(evaluations)`, `completeness_problems(cases, case_ids, subjects)`, `per_run_f1s(cases, case_ids, subject)`, `matched(result)`, `find_lost_findings(cases, case_ids, baseline, candidate)`, `rerun_problems(rerun, lost, candidate)`, `still_lost(rerun, lost, candidate)`, `main()`. Private: `_stddev`.
- `quota.py`: `MAX_AGE`, `reading(runs_dir, now=None, max_age=MAX_AGE)`, `missing(bench_dir, subjects, cases, runs)`, `main(argv)`.
- `skill_call.py`: `started(record)`, `skill_calls(events_path)`, `tool_inputs(events_path)`, `root_pattern(plugin_root)`, `find(runs_dir, since, until, skill, plugin_root=None)`, `main(argv=None)`.
- `usage.py`: `USAGE_KEYS`, `MODEL_KEYS`, `add(a, b)`, `load(path)`, `summarize(path)`, `select(runs_dir, subject, case)`, `main(argv)`.

`load_cases` exists in both `export.py` and `pass_rule.py` with different arguments and return types. `[export.py:load_cases]` `[pass_rule.py:load_cases]`

### Programs this directory calls

- `python3 ${BENCH_DIR}/evals/harness/run_variance.py --subjects FILE --subject ID --runs N --manifest M --case C...`. The full run adds `--workers ${BENCH_WORKERS}` and `--skip-complete`, and `pilot.sh` adds `--workers 1` and `--skip-complete`. `[run.sh:run_one_arm]` `[run.sh:DRY_MANIFEST]` `[pilot.sh:MANIFEST]`
- `python3 ${BENCH_DIR}/evals/harness/crb_judge.py --label LABEL --transport cli --model claude-opus-4-5-20251101`, run from `BENCH_DIR`. `[run.sh:JUDGE_CMD]`
- Harness modules loaded in-process: `corpus.load_manifest` and `crb.golden_comments` by `export.py`, and `run_variance.completed_run` by `quota.py` and `pilot.sh`. `[export.py:load_cases]` `[export.py:load_golden]` `[quota.py:missing]` `[pilot.sh:completed]`
- `claude -p --output-format stream-json --verbose --model <id> --permission-prompts none`. For `run` it adds `--json-schema <schema as JSON>` when `--schema` was given, and then the prompt as the last argument. For `ask` it adds `--tools "" --strict-mcp-config --disable-slash-commands --setting-sources "" --no-session-persistence`, then `--system-prompt <text>` when that option was given, and it sends the prompt on the child's stdin. `[launch.py:claude_args]`
- `git`, for read-only queries only: `rev-parse` and `status` on this checkout, `show` on a second repository, and `rev-parse --git-common-dir` in the review's working folder. `[run.sh:CANDIDATE_ID]` `[run.sh:68c6c35]` `[launch.py:main_checkout]`
- `realpath` in both scripts, and `pgrep` and `pkill` in the quota stop. `[run.sh:realpath]` `[run.sh:pgrep]` `[pilot.sh:realpath]`

## Invariants

### Runtime requirements

- `run.sh` needs bash 4 or later. Its dry run declares associative arrays with `declare -A`, which bash 3.2 rejects, and every full run without `BENCH_RERUN` starts with the dry run. The dry run also expands an empty array under `set -u` for the baseline arm, which bash before 4.4 treats as an unbound variable, so a two-arm dry run may need 4.4. That reading rests on bash's documented behaviour and was not run. `pilot.sh` runs `run.sh --print-candidate-id`, which exits before that line. `[run.sh:ARM_START]` `[pilot.sh:CANDIDATE_ID]`
- The header of `run.sh` lists its other prerequisites: `claude` on `PATH` and logged in, python3 3.12 or later, and the bench copy (comment only). `run.sh` checks none of them. `pilot.sh` exits 1 when `${HARNESS}/run_variance.py` does not exist. `[run.sh:HARNESS]` `[pilot.sh:HARNESS]`

### Billing and credentials

- Every `claude` process starts without the variables whose names begin with `ANTHROPIC_` or `CLAUDE_CODE_USE_`, or are in `METERED`. Every other variable passes through. `CLAUDE_CONFIG_DIR` MUST keep passing through. The dry run has no test of its own for the config folder: when an arm shows no skill load, it reads the run's `config` and names a dropped `CLAUDE_CONFIG_DIR` as the cause. `[launch.py:scrubbed]` `[launch.py:metered]` `[run.sh:verify_dry_run]`
- The launcher refuses to start, with exit 2 and no run record, when a settings file that the run could load is unreadable, is not a JSON object, has an `apiKeyHelper` key, has an `env` value that is not an object, or has an `env` name that `metered_setting` accepts. `metered_setting` accepts a name in `METERED`, a name that starts with `CLAUDE_CODE_USE_`, and a name that starts with `ANTHROPIC_` and holds `KEY`, `TOKEN`, `BASE_URL`, or `HEADERS`. It checks the managed settings under `/etc/claude-code`, `settings.json` and `settings.local.json` in the config folder, and `.claude/settings.json` and `.claude/settings.local.json` in the working folder, in each of its parents except the home folder, and in the main checkout of a git worktree. `[launch.py:settings_refusal]` `[launch.py:metered_setting]` `[launch.py:main_checkout]`
- The init event must report `apiKeySource` as `none`. Any other value kills the child at once. A run with no init event also fails. `[launch.py:launch]`
- `ask` fails when the init event, or the `modelUsage` of any result event, names a model other than the one asked for. `run` has no such check. `[launch.py:served_models]` `[launch.py:launch]`
- `run.sh` and `pilot.sh` unset `EVAL_ANTHROPIC_API_KEY`, `JUDGE_ANTHROPIC_API_KEY`, and `GADFLY_OVERLAY` before any review. `[run.sh:EVAL_ANTHROPIC_API_KEY]` `[pilot.sh:EVAL_ANTHROPIC_API_KEY]`
- The judge model is the constant `JUDGE_MODEL`, and the transport is `cli`. No environment variable changes either. `[run.sh:JUDGE_MODEL]` `[run.sh:JUDGE_CMD]`
- `BENCH_LAUNCHER` is always `launch.py` in this directory. A value from the environment is overwritten. `[run.sh:BENCH_LAUNCHER]` `[pilot.sh:BENCH_LAUNCHER]`
- The judge starts only when `RUN_JUDGE` is non-empty. `run.sh` does not clear that variable at its start, as it does `DRY_RUN` and `PRINT_ID`, so a value inherited from the environment also starts the judge. `[run.sh:RUN_JUDGE]` `[run.sh:DRY_RUN]`

### Isolation and run identity

- `run.sh` exits 1 when `BASELINE_CONFIG_DIR` or `CANDIDATE_CONFIG_DIR` resolves to `${HOME}/.claude`. `pilot.sh` applies the same test to `CANDIDATE_CONFIG_DIR`. `[run.sh:PRIMARY_CLAUDE]` `[pilot.sh:primary]`
- A review starts only from a checkout with no uncommitted and no untracked files. `pilot.sh` applies the test only when it is about to start a new review. `[run.sh:--untracked-files=all]` `[pilot.sh:--untracked-files=all]`
- The candidate ID is `gadfly-candidate-<12-character commit>`, then `_<vendor>_<model>` when `BENCH_MODEL` is set, then `_team` when `BENCH_PROMPT=team`. A stored run of another commit, model, or prompt mode therefore never counts as complete for this one. `[run.sh:CANDIDATE_ID]` `[run.sh:MODEL_SLUG]`
- The environment checks run before the arguments are read, so a bad value exits 2 even with `--help` or `--print-candidate-id`. One check is the exception: the test that `BENCH_RERUN` names a label with a `benchmark_data.json` runs after both. `[run.sh:BENCH_ARMS]` `[run.sh:--help]` `[run.sh:FIRST_RESULTS]`
- `BENCH_MODEL` and `BENCH_RERUN` each need `BENCH_ARMS=candidate`. `BENCH_RERUN` also needs `BENCH_CASES` and an existing `benchmark_data.json` under the label it names. `[run.sh:MODEL_SLUG]` `[run.sh:CAND_RUNS]` `[run.sh:FIRST_RESULTS]`
- Every case in a `BENCH_CASES` file must be a whole line of `cases.txt`. `[run.sh:CASES_FILE]`
- The run counts are fixed: 1 in the dry run, 3 for the baseline, and `CAND_RUNS` for the candidate, which is 3, or 6 under `BENCH_RERUN`. `[run.sh:CAND_RUNS]` `[run.sh:run_one_arm]`
- A full run without `BENCH_RERUN` starts only after its child `run.sh --dry-run` exits 0. A child status of 3 is passed on, and any other failure becomes exit 1. `[run.sh:dry_rc]`
- An arm passes the dry run only when `run-1.md` exists and `skill_call.py` finds a run in the arm's time window, extended by 5 seconds, that called the Skill tool with the exact name: `gadfly-review-local` for the baseline, and `gadfly:gadfly-review-local` for the candidate. For the candidate, a tool call on a path under the checkout also counts, and `run-1.md` must contain `overlay:` in any letter case. `[run.sh:verify_dry_run]` `[skill_call.py:find]`
- `skill_call.py` counts a record only when its `harness` is `claude`, its `startedAt` lies in the window, and its events file exists. With `--plugin-root`, a tool input that names the root is evidence only when the run's prompt does not name the root. `[skill_call.py:find]` `[skill_call.py:root_pattern]`
- The full run and `pilot.sh` pass `--skip-complete` to the harness, and the dry run does not. `RUN_LABEL` is new on each invocation. `[run.sh:run_one_arm]` `[run.sh:RUN_LABEL]` `[pilot.sh:MANIFEST]`
- Under `BENCH_RERUN`, `run.sh` asks the harness for `--runs 6 --skip-complete`. It does not check that runs 1 to 3 are complete under the current candidate ID. `[run.sh:CAND_RUNS]` `[run.sh:run_one_arm]`
- `pilot.sh` exits 2 unless every run before `<run number>` is complete by the harness's `completed_run`. `[pilot.sh:completed]`

### Launcher outcome

- A timer of `--timeout` seconds kills the child, and a timeout outranks every other outcome. `[launch.py:launch]`
- The structured answer is the last result event that has a `structured_output` key. The error state is that of the last result event or of the answer event. `[launch.py:launch]`
- The schema check covers only the top-level `required` list: the structured output must be an object that holds each of those keys. `[launch.py:matches]`
- The child runs in its own session, and the launcher stops it only by killing its process group. `[launch.py:kill]` `[launch.py:launch]`
- The launcher flushes each event line to the events file as it arrives. `quota.py` depends on this to read the quota during a run. `[launch.py:launch]` `[quota.py:reading]`
- The events file is opened before the child starts, so a run store that cannot be written stops the run first. `[launch.py:launch]`

### Export

- A run is exported only when `run-<N>.json` exists, `findings` is neither null nor empty, and `is_error` is false. Each other run is skipped with a stderr line, and the export still exits 0. `[export.py:build_export]`
- A skipped run has no review in the export. `pass_rule.py` reports a run with no scored result as INCOMPLETE, which is the intent that the comment in `build_export` states. `[export.py:build_export]` `[pass_rule.py:completeness_problems]`
- The review body is the whole `run-<N>.md` text when that text, without its fenced blocks, has at least `PROSE_FLOOR` (500) characters. Otherwise the review is one comment per finding. `[export.py:_captured_prose]` `[export.py:PROSE_FLOOR]`
- A second case with the same key stops the export. `[export.py:build_export]`
- A case ID that no manifest holds only prints a warning. `[export.py:load_cases]`

### Pass rule

- F1 is `tp / (tp + 0.5 * (fp + fn))`, and 0.0 when that denominator is 0. `[pass_rule.py:f1]`
- Scoring needs complete input: for each case in the cases file, a judge entry, and for both subjects and runs 1 to `RUNS`, a result that is not skipped and has no judge errors. Otherwise `pass_rule.py` prints `INCOMPLETE` and exits 2 before it scores. `[pass_rule.py:completeness_problems]` `[pass_rule.py:main]`
- A subject's mean F1 is the mean of its per-run means. The baseline SD is the sample standard deviation (n - 1) of the baseline's per-run means. `[pass_rule.py:per_run_f1s]` `[pass_rule.py:_stddev]`
- The F1 check is `candidate_mean >= baseline_mean - baseline_sd`. `[pass_rule.py:main]`
- A lost finding is a `golden_comment` that every baseline run 1 to 3 matched and no candidate run 1 to 3 matched. `[pass_rule.py:find_lost_findings]`
- Without `--rerun-eval-dir`, a lost finding gives exit 3 when the F1 check passes, and exit 1 when it fails. `[pass_rule.py:main]`
- With `--rerun-eval-dir`, each lost case needs a scored result for candidate runs 4, 5, and 6, or the exit is 2. A finding stays lost only when none of those runs matched it. `[pass_rule.py:rerun_problems]` `[pass_rule.py:still_lost]`
- PASS needs a passing F1 check and no lost finding. `[pass_rule.py:main]`
- Cost is reported and is not part of the verdict. A `cost_usd` that is neither null nor a finite number of at least 0 stops the program. `[pass_rule.py:arm_cost]` `[pass_rule.py:format_cost]`

### Quota and usage

- `reading` returns the highest seven-day `utilization` in the `rate_limit_event` lines of the events files changed in the last `MAX_AGE` (600) seconds, from a window whose `resetsAt` is later than now. With no such line it returns `None`, and `check` exits 1. `[quota.py:reading]` `[quota.py:MAX_AGE]`
- With `BENCH_QUOTA_STOP` set, a watcher runs `quota.py check` every `BENCH_QUOTA_POLL` seconds. `run.sh` acts on a stop before each manifest, before each dry-run arm, and after a failed `run_variance.py`. It then prints `=== STOPPED AT THE QUOTA LIMIT ===`, runs `quota.py missing`, prints a resume command, and exits 3. `[run.sh:start_quota_watch]` `[run.sh:quota_stopped]` `[run.sh:report_quota_stop]`
- `usage.py` takes its totals only from the `modelUsage` of the last result event. A sum is null when any part of it is missing, and the per-thread `output_tokens` is always null. `[usage.py:summarize]` `[usage.py:add]`

### Values that must agree across files

- `SUBJECTS`, `RUNS`, `RERUN_RUNS`, and `ARM` are defined in both `export.py` and `pass_rule.py`, and MUST stay equal. `[export.py:SUBJECTS]` `[pass_rule.py:SUBJECTS]`
- The baseline ID `gadfly-baseline-68c6c35` is also a literal in `run.sh`, in the report of `pass_rule.py`, and in `subjects.json`. `[run.sh:ARM_SUBJECTS]` `[pass_rule.py:main]` `[subjects.json:id]`
- The arm folder `delegated` is the value of `ARM`, and a literal in `quota.py`, `run.sh`, and `pilot.sh`. `[export.py:ARM]` `[quota.py:missing]` `[run.sh:verify_dry_run]` `[pilot.sh:completed]`
- The subject ID `gadfly-candidate` in `subjects.json` is matched as a literal by both scripts, and is the default of `--candidate-id` in `export.py` and `pass_rule.py`. Both programs MUST get the same candidate ID. `[run.sh:SUBJECTS_TMP]` `[pilot.sh:SUBJECTS_TMP]` `[export.py:main]` `[pass_rule.py:main]`
- The case key `<golden_url>#<case id>` is written by `export.py`, and split at its last `#` by `pass_rule.py` and `run.sh`. `[export.py:case_key]` `[pass_rule.py:by_case]` `[run.sh:set_score_args]`
- The tool name `<subject>-run<N>` is written by `export.py` and looked up by `pass_rule.py`. `[export.py:build_export]` `[pass_rule.py:completeness_problems]`
- The run store's file names and the record keys `harness`, `startedAt`, `prompt`, `id`, `exitCode`, `error`, and `cwd` are written by `launch.py`, and read by `skill_call.py`, `quota.py`, and `usage.py`. `[launch.py:launch]` `[skill_call.py:find]` `[quota.py:reading]` `[usage.py:summarize]`
- The merge into the candidate's `settings.json` is written twice, once in each script, and MUST stay the same. `[run.sh:CANDIDATE_SETTINGS]` `[pilot.sh:CANDIDATE_CONFIG_DIR]`
- `pass_rule.py` takes the label for its rerun instructions from the second parent of `--eval-dir`, so that path MUST be `<label>/results/<slug>`. `[pass_rule.py:main]` `[run.sh:EVAL_DIR]`
- `JUDGE_SLUG` is `<JUDGE_MODEL>-batched-cli`, on the assumption that the judge names its output folder that way (comment only). `[run.sh:JUDGE_SLUG]`
- `pilot.sh` picks its usage line by the text `sandbox-<run number>`, so it depends on the `sandbox` key of `usage.py` and on the harness naming a run's working folder `sandbox-<N>`. `[pilot.sh:sandbox-]` `[usage.py:summarize]`
- Three more literals are written in both scripts and MUST stay equal: the sentence that `BENCH_PROMPT=team` adds, the manifest list, and the skill name `gadfly:gadfly-review-local`. The commit `68c6c35` in the `git show` of `run.sh` MUST match the baseline ID. `[run.sh:MANIFESTS]` `[pilot.sh:MANIFEST]` `[run.sh:68c6c35]`

## Side Effects

### `run.sh`

`--help` and `--print-candidate-id` write nothing. Every other mode does the following. `[run.sh:PRINT_ID]`

- It creates `${BASELINE_CONFIG_DIR}/agents` and `${CANDIDATE_CONFIG_DIR}`. `[run.sh:BASELINE_CONFIG_DIR]`
- It overwrites `reviewer.md`, `verifier.md`, and `codebase-reviewer.md` in `${BASELINE_CONFIG_DIR}/agents/` with the output of `git show 68c6c35:agents/<agent>.md` in the repository at `${HOME}/.dotclaude`. A failed read prints a warning and leaves an empty file. `[run.sh:68c6c35]`
- It merges into `${CANDIDATE_CONFIG_DIR}/settings.json`. It sets `extraKnownMarketplaces.gadfly` to this checkout and `enabledPlugins["gadfly@gadfly"]` to true, removes the `gadfly-bench` marketplace and the `gadfly@gadfly-bench` plugin entry, and adds the checkout to `permissions.additionalDirectories` and a `route.py` rule to `permissions.allow`. `[run.sh:CANDIDATE_SETTINGS]`
- These three writes come before the clean-checkout test, so a run that the test refuses has already made them. A full run without `BENCH_RERUN` makes them twice, once itself and once in its child dry run. `[run.sh:CANDIDATE_SETTINGS]` `[run.sh:dry_rc]`
- It creates a temporary subjects file, and under `BENCH_QUOTA_STOP` a temporary folder. `cleanup` removes both on exit. `[run.sh:SUBJECTS_TMP]` `[run.sh:QUOTA_DIR]` `[run.sh:cleanup]`
- Under `BENCH_QUOTA_STOP` it starts a background watcher. At the limit the watcher writes `${QUOTA_DIR}/stopped`. On every poll after that, for each `run_variance.py` child of the main shell, it sends SIGSTOP to the child, SIGTERM to the child's own children, and then SIGTERM and SIGCONT to the child. `stop_quota_watch` ends the watcher with SIGTERM. `[run.sh:start_quota_watch]` `[run.sh:stop_runs]`
- It starts `run_variance.py`, and with `RUN_JUDGE` set it starts `crb_judge.py`. Both are outside this repository. The comments and messages in `run.sh` say that the reviews and the judge spend subscription quota through the launcher. `[run.sh:run_one_arm]` `[run.sh:JUDGE_CMD]`
- Under `BENCH_RERUN`, a full run writes `first-cases.txt` under `${BENCH_DIR}/evals/.workspace/crb-run/<label>/results/`. This happens with or without `--judge`. `[run.sh:set_score_args]`
- Its `git` calls on this checkout are `rev-parse` and `status`. It runs no commit, checkout, tag, or push. `[run.sh:CANDIDATE_ID]`

### `pilot.sh`

- It makes the same merge into `${CANDIDATE_CONFIG_DIR}/settings.json` as `run.sh`, but only after its clean-checkout test, and not at all for a run that is already stored. It writes nothing in the baseline config folder. `[pilot.sh:CANDIDATE_CONFIG_DIR]`
- It creates a temporary subjects file that holds only the candidate, and removes it on exit. `[pilot.sh:SUBJECTS_TMP]`
- It starts one review through `run_variance.py`, which is outside this repository. The review is meant to run on the subscription through the launcher. `[pilot.sh:MANIFEST]` `[pilot.sh:BENCH_LAUNCHER]`

### `launch.py`

- It creates the run store folder, and writes `<run id>.events.jsonl` and `<run id>.json` there. The record holds the whole prompt. `[launch.py:launch]`
- The signal handler kills the child and exits at once. A launcher that is stopped this way before it writes the record leaves only the events file. `[launch.py:launch]`
- `ask` creates a temporary folder with the prefix `gadfly-bench-ask-`, and removes it afterward. `[launch.py:main]`
- It starts the `claude` process in a new session with the scrubbed environment. That process is the one that reaches the model. `[launch.py:launch]` `[launch.py:claude_args]`
- It sends SIGKILL to the child's process group on a timeout, on a key source other than `none`, on a wrong `ask` model, on SIGTERM or SIGINT, and on an error while it reads the child's output. `[launch.py:kill]` `[launch.py:launch]`
- It installs SIGTERM and SIGINT handlers, and starts daemon threads for the stderr drain, the `ask` prompt, and the timer. `[launch.py:launch]`
- It runs `git rev-parse` in the working folder, and reads the settings, prompt, and schema files without changing them. `[launch.py:main_checkout]` `[launch.py:settings_refusal]` `[launch.py:parse]`

### The other programs

- `export.py` creates `<bench-dir>/evals/.workspace/crb-run/<label>/results/` and overwrites `benchmark_data.json` and `routing.json` there. It also puts `<bench-dir>/evals/harness` first on `sys.path` and imports `corpus` and `crb`, so harness code runs in its process. `[export.py:main]` `[export.py:load_cases]` `[export.py:load_golden]`
- `quota.py` writes nothing. `missing` loads `<bench-dir>/evals/harness/run_variance.py` with `importlib`, so that module's top-level code runs in its process. `[quota.py:missing]`
- `pass_rule.py`, `skill_call.py`, and `usage.py` only read files and print. `pass_rule.py` prints a command that writes `/tmp/rerun-cases.txt`, but does not run it. `[pass_rule.py:main]` `[skill_call.py:find]` `[usage.py:summarize]`

### What no program here does

- No program in this directory writes `passes.txt`. A person adds each line, as the comment at the top of the file says. `[passes.txt:PASS]`
- With the default settings, no program writes a file in this repository's working tree. The writes go to the two config folders, the run store, `BENCH_DIR`, and `TMPDIR`. `[run.sh:STATE_ROOT]` `[run.sh:BENCH_DIR]` `[run.sh:SUBJECTS_TMP]`
- No program here calls a network client or a `git` command that fetches or pushes. The `git` calls are the read-only queries listed under Interface. `[run.sh:CANDIDATE_ID]` `[launch.py:main_checkout]`

## Verification

- Run: `mise run check`
- Run it from the repository root. It runs `scripts/check_package.py`, the unit tests under `tests/`, which include `tests/bench_*_test.py`, and the node tests. `[mise.toml:tasks.check]`
- Do not use `mise run bench` as a test. It runs `bench/run.sh`, which spends real subscription quota. `[mise.toml:tasks.bench]`

# Bench reference

This reference covers every part of the bench in detail. The overview is in [bench/README.md](../../bench/README.md), and the fresh-machine steps are in [runbook.md](runbook.md).

## Setup details

**Bench copy.** `run.sh` reads the bench folder of the copy that `mise run bench:fetch` makes (see [Bench data](#bench-data)). `BENCH_DIR` names another copy, such as the WSL machine's hand-kept `~/.local/share/gadfly-bench/bench/`. A copy MUST hold the CRB clone at `evals/.workspace/crb/` and a checkout of each case under `evals/corpus/checkouts/`. `run.sh` refuses to start without them, and `mise run bench:prepare` builds them.

**Launcher.** The harness launches each review through the program that `BENCH_LAUNCHER` names, and it stops when the variable is unset. `bench/run.sh` sets it to `bench/launch.py`. The launcher runs `claude -p` with stream-json output, the findings schema as `--json-schema`, and `--permission-prompts none`. It removes the variables that route Claude Code to metered billing, and it refuses to start when a settings file the run could load sets `apiKeyHelper` or one of those variables in `env`. So every review runs on the logged-in Claude Code account. The launcher also stops a run as soon as its init event names a key source other than `none`. That stop is best effort: nothing holds the first model call until the launcher reads the event. One path stays open: settings that an organization's server supplies can set `ANTHROPIC_AUTH_TOKEN`, and the run still reports `apiKeySource: "none"`. No local check can see those settings before the run starts. You MUST NOT run the bench from an account whose organization pushes credentials through server-managed settings. Each run leaves a record and its events in `GADFLY_BENCH_RUNS`, which `run.sh` sets to `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/runs/` when it is unset. `claude` MUST be on `PATH` and logged in.

**Config folders.** The bench uses three isolated config folders, one per role. The defaults are:

- Baseline: `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/baseline` (`BASELINE_CONFIG_DIR`)
- Candidate: `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/candidate` (`CANDIDATE_CONFIG_DIR`)
- Judge: `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/judge` (`JUDGE_CONFIG_DIR`)

You MUST log in to each folder once with the Claude Code subscription, in the agent image: `mise run bench:login <role>` (see Containers). You MUST NOT use the default `~/.claude` folder. You MUST NOT set `EVAL_ANTHROPIC_API_KEY`, because the bench uses the subscription route.

A host run (`BENCH_HOST=1`) logs in on the host instead, with `CLAUDE_CONFIG_DIR=<folder> claude` and `/login`. It does not work on macOS: there Claude Code keeps the login in the Keychain, and `config.py` needs `.credentials.json` in the folder.

Before each run, `bench/config.py` writes each folder's `settings.json` whole, from the arm's kind, so nothing from an earlier run or another checkout stays in it. It refuses a folder with no login (no `.credentials.json`), and it never deletes the login or the plugin install record. The judge folder's settings name no plugin and no folders.

**Plugin install.** Each folder whose arm loads gadfly as a plugin MUST have that arm's folder in its plugin record: the candidate folder, and the baseline folder when the baseline's kind is `plugin-at-rev`. The arm's folder is the exported rev `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/rev-src/<sha12>` for a `plugin-at-rev` entry or a `BENCH_CANDIDATE_REV`, and the checkout otherwise. A container run does this by itself: before any review, `run.sh` runs `bench/login.sh --plugin-only <role>` for each plugin arm, so a new rev needs no human step. That mode needs no TTY and no login. It runs `claude plugin marketplace add` and `claude plugin install` only when the record names another folder, and it stops the run with a named error when the record still names another folder afterwards. `mise run bench:login <role> --plugin-only` runs it by hand. It reads `BENCH_BASELINE_ID` and `BENCH_CANDIDATE_REV` as `run.sh` does. A host run does not register the folder, and a failed host dry run prints the interactive commands.

**Judge.** The bench's judge, `crb_judge.py`, runs Claude Opus 4.5 (`claude-opus-4-5-20251101`) on the subscription with `--transport cli`. Each judge call goes through `bench/launch.py ask`, so it gets the launcher's credential checks: the scrub, the settings refusal and the key-source stop. The call runs with no tools, no skills, no MCP servers and no settings files, from an empty folder, in the judge config folder. A plugin that the environment injects still loads: under Orca, each call loads Orca's `orca-agent-view`. Each run record lists the plugins that the call loaded, in `plugins`. The launcher fails a call that any other model answers, and a refusal stops the whole judge. The judge never falls back to another transport or model, and it takes no API key. `run.sh` pins the model. The judge spends weekly quota, so `run.sh` starts it only when you pass `--judge`. Without it, `run.sh` stops after the export and prints the judge command. [The judge's method](#the-judges-method) says how it departs from CRB.

## The baseline

`bench/subjects.json` is the only place that names the baseline. Its top-level `baseline` field, the pointer, names one entry or `latest-benched-release`. `run.sh`, `login.sh`, `export.py` and `pass_rule.py` read it through `bench/subjects.py`. Each entry has an install `kind`:

- `skill-folder`: a skill folder inside the run's working folder. The 68c6c35 baseline is one.
- `plugin-at-rev`: the gadfly plugin at the entry's `rev`. `config.py export-rev` writes `git archive <rev>` once under `rev-src/<sha12>`, and the settings point at that folder.
- `plugin-from-checkout`: the gadfly plugin from this checkout. The candidate is one.

Each entry also names its dry-run check: the skill name that a run MUST call, and whether its output MUST name its flavor, or its overlay for a release before flavors.

**The benched baseline.** The pointer is `latest-benched-release`: the commit of the oldest PASS line that covers the newest benchmarked release. `bench/subjects.py` finds the newest release tag, up to the version in the checkout's `.release-please-manifest.json`, that a PASS line in `bench/passes.txt` covers. It matches them with the release gate's own check in `scripts/release_gate.py`: the line's commit is an ancestor of the release, and the method differs only in its version lines. Of the lines that cover the release, the oldest wins. The pointer resolves to the subject `gadfly-baseline-<sha12>` of that line's commit, a copy of the template entry `latest-benched-release` at that commit. The runs and the ledger rows name that resolved ID, never `latest-benched-release`. `python3 bench/subjects.py` prints it with the pass and the release it comes from, and `run.sh` prints the same line before a gate. On 2026-11-24 it printed:

```
gadfly-baseline-88bcb7762b23: the PASS line for 88bcb7762b23 (gadfly-bench-20261117-215501, 2026-11-18), which covers v3.4.0
```

So the baseline moves only to a method that a recorded pass benchmarked and a release shipped:

- A release that changes the method needs a new PASS line before the release gate lets it out. Once it ships, the baseline moves to the commit of that line.
- A release that leaves the method alone reuses the last pass, so the baseline and its stored runs stay.
- A later PASS line of the same method, such as a second bench of a release, does not move the baseline either, because the oldest line wins.
- A release that no pass covers, which only a release that skipped the gate can be, leaves the baseline on the newest release that one covers.
- A PASS line for a method that no release has shipped yet does not move the baseline.

When the baseline moves, the new ID has no stored runs. So the first gate after that MUST run both arms, the default, or a `BENCH_ARMS=baseline` run MUST build the baseline first. The pointer follows the checkout, so a branch that predates a release still reads the release before it. Rebase onto `origin/main` before a gate. The resolver reads the tags with git, so every bench command that reads the pointer needs the release tags in the clone. The resolver stops with a hint to run `git fetch --tags` when the manifest's tag is missing. It also refuses a shallow clone, which could hide the oldest PASS line's commit and pick a later one. `run.sh --help`, `run.sh --print-candidate-id`, a candidate-only dry run, a rerun and `export.py --rerun` do not read the pointer. To pin another baseline, set the pointer to an entry's ID. The IDs `gadfly-baseline-<sha12>` belong to the resolver, so the bench refuses an entry written out under one: a pin takes another ID, such as the 3.3.0 entry's.

The 3.3.0 baseline, `gadfly-baseline-0e2fd3801e41-20261121`, is gadfly 3.3.0 at `v3.3.0` as a `plugin-at-rev` entry built in containers. It is the baseline of the gates from 2026-11-21 to 2026-11-23. `gadfly-candidate-d53295ef1d4d` holds the stored 2026-11-06 runs of gadfly 3.0.0 plus 5 commits, and its manifest names the marketplace `gadfly-bench`. A label judged against another baseline, such as a seed label judged against `gadfly-baseline-68c6c35`, MUST be scored with `pass_rule.py --baseline-id <that id>`.

## Bench data

`bench/source.json` pins the bench data repository, `secondshift-labs/gadfly-bench`, by commit. `mise run bench:fetch` clones it at that commit into `${XDG_DATA_HOME:-~/.local/share}/gadfly-bench-src/<sha12>` and prints the folder. A copy that is already at the pinned commit with a clean tree is reused, and any other copy there is refused. `run.sh` reads that copy unless `BENCH_DIR` names another.

The copy's `bench/evals/.workspace` links to `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/workspace`, so the runs, the judge results and the CRB clone stay when a new pin makes a new copy. The repository's stored runs and judged labels under `store/` are not linked in. New runs and labels always go to the workspace, never into the copy.

`--store` makes `pass_rule.py` and `export.py` read the runs from the copy's `store/variance` instead of the workspace. One label reads its runs from one folder only, and `pass_rule.py` prints that folder on its first line, `Runs from:`. To score a stored label, such as a seed label, on a fresh copy:

```bash
COPY=$(python3 bench/fetch.py)
python3 bench/lock.py shared -- python3 bench/pass_rule.py --store --bench-dir "$COPY/bench" --cases bench/cases.txt \
    --eval-dir "$COPY/store/crb-run/gadfly-bench-20261117-215501/results/claude-opus-4-5-20251101-batched-cli" \
    --baseline-id gadfly-baseline-68c6c35 --candidate-id gadfly-candidate-2d6ab2a4ae60
```

A stored run has no launcher record, and the clone resets its file times. So with `--store` the cost join does not run, and each run's cost is unknown with the reason `stored-run`. The F1 values, the verdict and the lost findings do not change. With `--store`, the row records `runs_from: store`. `pass_rule.py` refuses a label in `store/` without `--store`, and refuses `--json-out` inside `store/`, because `fetch.py` refuses a copy with local changes.

To re-judge stored runs, run `python3 bench/lock.py shared -- python3 bench/export.py --store --label <new label>`, with the other arguments that `run.sh` prints for an export. The label goes to the workspace, and `results/runs-from.txt` records `store`. `pass_rule.py` then refuses to score that label without `--store`, and refuses `--store` on a label whose `runs-from.txt` names the workspace. `export.py` refuses `--store` with `--rerun`, because runs 4 to 6 are new runs in the workspace.

`mise run bench:prepare` builds what a first run reads in that copy: the CRB clone at the harness's pin, and a checkout of each case in `bench/cases.txt`, the five padded cases (`-pad`) included. Pass `--cases <file>` to build only those cases. It calls the harness's `crb.materialize_all`, the function behind `crb.py --materialize`. That keeps a checkout that already matches its manifest entry and builds the others. Then `prepare` checks each case with the harness's `corpus.require`, which rejects an empty, partial or wrongly pinned checkout, and it exits 2 naming each case that failed. Each case fetches from github.com. A padded case also fetches its older `pad_from` commit, and its build fails when its line and file counts differ from the manifest. A harness without `crb.py --materialize`, such as gadfly-bench `f4e3f8d`, is refused before anything is written.

## Containers

`mise run bench` runs each review and judge call in its own container of the agent image, so a review sees only its sandbox, the plugin folder, one config folder and the arm's `gadfly`. The orchestrator (`run.sh`, the harness, the judge driver) stays on the host.

1. Run `mise run bench:image`. It builds `bench/image/Dockerfile` and tags it `gadfly-bench:<commit>`. The image pins its base by digest and Claude Code by version and checksum, and it turns the autoupdater and claude.ai connectors off.
2. Run `mise run bench:login <role>` once for each of `baseline`, `candidate` and `judge`. It runs `claude auth login --claudeai` in the image for that folder. For a folder whose arm loads gadfly as a plugin, it then registers the arm's folder as `--plugin-only` does.
3. Run `mise run bench`, with the same arguments as `bench/run.sh`. It sets `BENCH_IMAGE` to the commit's tag, and `run.sh` refuses to start when that image is not built. `bench/run.sh` alone refuses to run reviews without `BENCH_IMAGE`, unless `BENCH_HOST=1` asks for a host run. A host run sees the whole machine, and its runs share subject IDs with container runs.

`bench/launch.py` mounts each folder at its host path: the working folder read-write, the arm's plugin folder read-only, and the config folder read-write. It mounts the arm's `gadfly`, where the arm has one, read-only at `/usr/local/bin/gadfly`. The container gets `CLAUDE_CONFIG_DIR` and no other host variable. The credential checks run on the host before the container starts, and they also read the managed settings in the image. A timeout, a signal or a credential stop runs `docker kill` on the container. The ledger row records the image ID.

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

**How the dry run proves the skill loaded.** `run_variance.py` does not record the launcher's run id. So `run.sh` records each arm's start and end time, and `bench/skill_call.py` finds the Claude runs in the launcher's run store that started in that window. The arm passes only when one of those runs' `tool_use` events is a Skill call to the exact skill name: `gadfly-review-local` for the baseline, `gadfly:gadfly-review-local` for the candidate. The candidate's prompt is a slash command, which expands the skill inline and makes no Skill call. So for the candidate, a `tool_use` on a path under the gadfly folder also counts, because only the skill text names that folder. A prompt that names the skill or the folder is not evidence. For a plugin arm, the run's init event MUST also name the arm's folder as the plugin's path. The candidate's output MUST also name its flavor, which the old skill never does. The skill of a release before flavors names its overlay there, and the dry run takes either word. The form varies: `flavor: default`, `overlay: none`, or "The overlay is not resolved" when the run denies the overlay probe.

**An arm's gadfly.** From the release in which a skill's file is a stub, the skill loads its guide from the `gadfly` on `PATH`, and an arm's guide MUST be the guide of that arm's own commit. So `run.sh` and `pilot.sh` build a gadfly for each arm whose plugin folder holds `skill-guides/`: from the checkout, or from the export of a pinned rev. The build goes to `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/bin/bench-<commit>/`, or to `bench-<commit>-linux-<arch>/` for a run in an image, and it carries the version `bench-<commit>`. `bench/launch.py` reads the folder from `BENCH_GADFLY_BIN`. On the host it puts the folder first on the review's `PATH`, and in a container it mounts the binary. The build needs `go` on `PATH` at the version in `go.mod`, which `mise run bench` supplies, and `BENCH_GO` names another go program. An arm with an older plugin, or with a skill folder, gets no gadfly.

**How the dry run proves which guide was read.** The last line of a guide that `gadfly skills get` prints names the binary that printed it. An arm that has a gadfly passes only when a tool result of its run holds that line for its own build: `<!-- end of the guide gadfly-review-local, from gadfly bench-<commit> -->`. A run that found no `gadfly` stops at the stub, and fails. So does a run that read the guide of another gadfly, such as an installed one that a shell profile puts first on `PATH` in a host run. An arm that fails has its run set aside, so that no later run takes it for a run of this commit's skill.

**Candidate permissions.** The plugin loads from the gadfly folder, which is outside the run's working folder, and a headless run denies anything that needs approval. So `config.py` adds the gadfly folder to the `permissions.additionalDirectories` of an arm that loads the plugin, and allows `python3 <gadfly>/core/scripts/route.py`, `gadfly skills get gadfly-review-local`, the command that loads the guide, and `gadfly method resolve`, which the skill's first step asks for the flavor in effect. `run.sh` and `pilot.sh` set `GADFLY_FLAVOR` and `GADFLY_OVERLAY` to nothing, so that a review on the host uses the default flavor alone whatever a settings file says. A container has no settings file of gadfly's. The baseline's skill sits inside its working folder and needs neither.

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

Four environment variables change what one run measures. `run.sh` checks each value before it does anything else, and exits 2 on a bad one.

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

Run a gate in two steps, so a regression shows up before the large cases spend their quota. The commands below set `BENCH_ARMS=candidate`, so the workspace MUST already hold the baseline's runs. The [runbook](runbook.md) runs both arms instead. [Quota figures](#quota-figures) gives what each step spends. The meter is account-wide, so other work in the same week adds to it.

```bash
BENCH_ARMS=candidate BENCH_CASES=bench/cases-pilot.txt BENCH_QUOTA_STOP=0.85 mise run bench
# Then the whole set. --skip-complete reuses the small cases' runs.
BENCH_ARMS=candidate BENCH_QUOTA_STOP=0.85 mise run bench
```

## Running gates at once

Gates share the config folders, the launcher's run store and the quota meter. So one gate runs at a time, with one exception:

- Two gates MAY run at once only when one is a candidate-only gate (`BENCH_ARMS=candidate`) and the other is a baseline-only gate (`BENCH_ARMS=baseline`). The two gates run different arms, so they use different config folders.
- Two candidate gates MUST NOT run at once.
- `BENCH_WORKERS` MUST stay at its default of 2 in each gate. It sets how many runs of an arm go in parallel.
- After each gate that ran beside another, every run's `run-N.json` MUST show `skill_loaded` true. A run that does not MUST be rerun, or noted in the `notes` field of the label's `results-row.json` before `results.py record`.
- You MUST NOT start a login, a dry run or `mise run bench:prepare` while a gate runs.

Every `run.sh`, a dry run included, holds `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/bench.lock` shared for its whole life. `mise run bench:clean` holds the same lock exclusive. So gates can share it, and the cleanup never runs beside a gate. `run.sh` exits 2 when the cleanup holds the lock. The lock is an `flock` on the shell's file descriptor 9, so the kernel drops it when the gate and every process that it started have exited.

The export, judge and score commands that `run.sh` prints for a person to run start with `python3 bench/lock.py shared --state-dir <state folder> --`. `lock.py` takes the same shared lock, then runs the command, which holds the lock until it and its children exit. It exits 2 while the cleanup holds the lock. Any other bench command that you start by hand, such as `export.py`, `crb_judge.py`, `pass_rule.py` or `run_variance.py`, MUST go through `python3 bench/lock.py shared --` too.

## Disk space

Each review clones its case checkout into a sandbox at `variance/<subject>/<case>/delegated/sandbox-N` under the workspace, `${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/workspace`. The sandbox stays on disk after its run. Nothing reads it once the run's `run-N.json` and `run-N.md` beside it are stored: a rerun deletes the sandbox and clones it again, and the transcripts live in the config folder.

**The free-space check.** Before the dry run of a full run, `run.sh` calls `bench/disk.py`. It exits 2 when the volume that holds the workspace has less free space than the run needs. The error names the need, the free space and `mise run bench:clean`. A dry run alone makes no check. The need is one sandbox for each run that the gate will clone, plus a 2 GB margin for the run store, the transcripts, the judge's output and Docker's disk image:

- `git clone --local` hardlinks the checkout's `.git/objects` when the workspace and the checkout share a volume. So one sandbox costs the checkout without its object store, about 0.6 to 0.9 of the checkout. On another volume, git copies the object store, and one sandbox costs the whole checkout.
- A run that `--skip-complete` will skip costs nothing. A sandbox that an unfinished run left costs a whole sandbox, because it can be a partial clone, and the harness deletes it and clones it whole.
- A dry run clones run 1 of the first case of each arm without `--skip-complete`, so that run costs one sandbox.

At bench data pin 3a3b84a, the estimate is about 6.6 GB for a 10-case candidate arm (30 sandboxes), 9.6 GB for a 16-case candidate arm, 11.3 GB for a 10-case gate with both arms, and 17.4 GB for a full 16-case gate with both arms (97 sandboxes), each with the margin. A finished 10-case candidate arm leaves about 4.6 GB of sandboxes, and the 45 runs of the baseline subject leave about 7.2 GB.

`BENCH_MIN_FREE_GB` replaces the estimate with a number of GB. `0` skips the check. `run.sh` refuses a value that is not a number.

**Cleaning up.** `mise run bench:clean` runs `bench/clean.py`. Without `--apply` it prints what it would remove and the bytes that the removal frees. With `--apply` it removes them. Its safety rules are:

- It removes the `sandbox-N` folders of each candidate subject that a row in `bench/results.jsonl` names, and of a recorded baseline's `<id>-dryrun` scratch subject.
- A recorded baseline's sandboxes go only with `--baseline`, because later gates share that baseline.
- A subject that no ledger row names stays, because its gate may not be recorded yet.
- A sandbox stays when its `run-N.json` is not beside it.
- It never touches `runs/`, a `run-N.json`, a `run-N.md` or `crb-run/`. It leaves a linked sandbox alone, and it stops on a path that leads outside the workspace.
- It removes the `gadfly-bench:*` images other than the image for this checkout's HEAD, and every `gadfly-bench-test:*` image.
- It refuses to run, and exits 2, while a gate holds `bench.lock`. It takes the lock exclusive and holds it until it exits, so no gate can start while it removes.
- It also refuses, and exits 2, while any process whose command line names `bench/run.sh`, `run_variance.py` or `crb_judge.py` runs, unless that process's program only reads files, such as `grep`, `less` or `vim`. That check covers a command started by hand without `lock.py`, and a gate from a checkout without the lock. It MAY refuse for a process that is no gate, such as a shell command that names a script. The refusal names each process it matched.
- Each docker call has a 20-second timeout. When docker does not answer, it reports that and exits 1, and it still handles the sandboxes.

## Quota figures

The figures are points of the seven-day utilization that Claude Code reports, where 100 points is the whole weekly quota. They were measured from 2026-11-21 to 2026-11-22 on one subscription account. The reviews ran in containers, at 2 workers per arm, at bench data pin 3a3b84a, on the default model, Claude Opus 5.5, unless a row names another.

Each figure is read from the launcher records in `~/.local/state/gadfly-bench/runs/`. The reading is the highest `rate_limit_event` utilization in a run's events, as `bench/quota.py` reads it. A figure is the reading of the last run in the work less the reading of the last run before it. Readings come in whole points, so each figure is good to about 1 point. The meter is account-wide, and work outside the bench is not in the run store. So each figure is an upper bound.

| Work | Window (EST) | Reading | Points |
|---|---|---|---|
| 10-case baseline arm, gadfly 3.3.0, 30 runs | 2026-11-21 22:53 to 2026-11-22 00:29 | 0.01 to 0.05 | 4 |
| 10-case candidate arm, gadfly 88bcb77, 30 runs | 2026-11-22 00:29 to 02:02 | 0.05 to 0.08 | 3 |
| 10-case candidate arm, gadfly f62c369, 30 runs | 2026-11-22 15:42 to 17:27 | 0.45 to 0.48 | 3 |
| 10-case candidate arm, gadfly acfcfeb, 30 runs | 2026-11-22 18:01 to 19:59 | 0.49 to 0.52 | 3 |
| 10-case candidate arm on Claude Sonnet 5.5, gadfly dd757cb, 27 runs | 2026-11-22 20:35 to 21:55 | 0.53 to 0.56 | 3 |
| Judge of a 10-case gate with both arms, 180 calls | after each candidate arm above | | 1 |
| Padded large-case baseline arm, gadfly 3.3.0, 15 runs and its dry run, label `gadfly-bench-20261122-115744` | 2026-11-22 11:57 to 14:45 | 0.12 to 0.44 | about 25, not isolated |

So one 10-case, 3-run arm spends about 3 to 4 points, and its judge about 1 more. The padded arm shared its window with the end of the 98d7c65 candidate arm, that gate's judge, and most of the b9dd25e candidate arm. The window rose 32 points. Those three take about 6 to 8 points at the rates above, which leaves about 24 to 26 points for the padded arm, about 1.6 points per padded review. `sentry-greptile-5`, the sixth large case, has no measured figure. A first gate on a fresh machine runs both arms, so it spends about twice the arm figures.

## Cost

The design puts the 16-case, 3-run-per-arm sweep at about **$580** as an upper bound, priced at the most expensive recorded local run. The arms and the judge run on the subscription, so that figure is quota, not a bill. The cost of each recorded gate, as a mean per run and an SD, is in `bench/results.jsonl` and its view, `bench/RESULTS.md`, which are the source of record.

## D5 = A pass rule

The candidate passes when both conditions hold:

1. Candidate mean F1 ≥ baseline mean F1 − baseline SD. The SD is the standard deviation of the baseline's per-run mean F1 values across its three runs (run-to-run variability of the baseline arm).
2. No case loses a finding that all three baseline runs found. A finding is "found" when the judge records it as a true positive. A case loses a finding when at least one matched golden comment that all three baseline runs found does not appear in any candidate run.

**A lost finding gets one rerun.** An unchanged skill loses a finding on about 18% of gate runs by chance alone. The 3.2.x analysis measured this from the stored judged runs. So when the F1 check passes and a case loses a finding, `pass_rule.py` prints `RERUN` with the command and exits 3, instead of failing. The rerun runs the candidate's runs 4 to 6 of each such case, judges them in a second label, and scores both labels together:

```bash
printf '%s\n' <lost cases> > /tmp/rerun-cases.txt
BENCH_ARMS=candidate BENCH_CASES=/tmp/rerun-cases.txt BENCH_RERUN=<first label> mise run bench --judge
```

Run it from the same commit, with the same `BENCH_MODEL` and `BENCH_PROMPT` as the first run. The rerun scores against the baseline that the first label was judged against, read from that label's `results-row.json`, which names both arms, even when the pointer has moved since. It exits 2 when that row is missing, holds a verdict other than RERUN, or names another candidate. A label that scored stored runs gets no rerun, and `run.sh` refuses one before it spends quota. Run a new gate instead. It skips the dry run, which would redo run 1. The case fails only if runs 4 to 6 miss the finding too, which brings the chance of a false fail down to about 3%. The cost is weaker detection of a partial drop: a finding the baseline always makes and the candidate now makes one time in three gets caught 9% of the time, against 30% without the rerun. A finding the skill can no longer make at all is still caught every time.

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

**The README figures.** The `## Benchmark` section of `README.md` is generated from one ledger row. After a release's gate is recorded, point the section at that row:

```bash
python3 bench/results.py readme --commit <candidate sha> --release vX.Y.Z
```

`--label <label>` picks a row by label instead. `--commit` takes the newest row whose `gadfly_commit` starts with the given sha. The command rewrites the block between the `<!-- bench-results label=... release=... -->` and `<!-- /bench-results -->` markers. The marker keeps the label and the release, so `python3 bench/results.py readme` with no options regenerates the same block. The figures come from the candidate arm's per-case counts in the row. For each run, F1 is the mean of the per-case F1, precision and recall pool the counts over the cases, and cost per review is the run's cost over the case count. The section shows the mean and the SD of those per-run values. The command refuses a row with an unscored run or an unknown cost. `mise run check` fails when the committed block differs from the generated one.

## End-to-end test

`tests/bench_e2e_docker_test.py` runs `bench/run.sh --judge` on two cases, with both arms, in containers of an image built on `bench/image` that replaces `claude` with a stub. The stub returns fixed findings and costs, and it answers the judge's prompts. The test then checks the verdict, the F1 figures and the cost in `results-row.json`. It spends no quota and makes no network call. It builds a scratch copy of the gadfly checkout, the bench copy, the CRB clone and the case checkouts, and it writes nothing outside that copy.

```bash
GADFLY_DOCKER_TESTS=1 python3 -m unittest tests.bench_e2e_docker_test -v
```

It stands in for steps 7 to 9 of the [runbook](runbook.md) when no quota may be spent. It reads the prepared copy that `bench/source.json` pins under `XDG_DATA_HOME`, or the copy that `GADFLY_BENCH_TEST_SOURCE` names. It is skipped when that copy has no CRB clone or no checkout of `keycloak-33832` and `keycloak-36880`, the two cases it runs. To try another harness commit before the pin moves, set `GADFLY_BENCH_TEST_HARNESS` to a checkout of the bench data repository. The test uses that checkout's HEAD. `mise run check` skips the test.

## Failure causes

**run.sh exits non-zero after the dry run.** See the named cause in the output.

**pass_rule.py prints FAIL.** Either the candidate's mean F1 fell more than one baseline SD below the baseline, or at least one case lost a finding all three baseline runs found and its rerun missed it too. The report names which condition failed and which cases are affected.

**pass_rule.py prints RERUN and exits 3.** A case lost a finding while the F1 check passed. Run the command it prints, which reruns those cases' candidate runs 4 to 6 and scores both labels.

**crb_judge.py exits non-zero.** `judge incomplete` names cells that failed. Rerun the printed judge command, which resumes and judges only the missing cells. `the launcher refused the judge call` means a metered credential could load, or another model answered. Fix the cause that it names. Do not change the transport or the model.

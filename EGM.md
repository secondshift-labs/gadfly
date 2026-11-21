# gadfly Blueprint

## System Overview

gadfly is a code-review package for Claude Code, Pi, and Codex. It reviews local changes, pull requests, whole repositories, and batches of PRs. [README.md](./README.md) is the guide for people who install and use it, and [AGENTS.md](./AGENTS.md) holds the rules for changing it.

Most of the package is Markdown that an agent reads: the skills, the shared method in `core`, the agent contracts, and the harness mappings. This file and the contract files it links to cover the executable code only, which sits in five places:

- A routing script that proposes a review depth and a lens list for a change.
- A fallback launcher that runs one review agent as a read-only Codex job.
- The scripts of the batch skill, which plan, launch, and tidy up one review agent per pull request in Orca.
- The maintenance scripts: the package check, the commit-msg hook, the release gate, and the release command.
- The regression bench that a method change must pass before a release.

The repository root holds no source code. Its own files are manifests and configuration, among them `package.json`, `mise.toml`, `lefthook.yml`, `renovate.json`, `release-please-config.json`, `.release-please-manifest.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, and the two `marketplace.json` files. One piece of automation sits outside the five code folders: the workflow `.github/workflows/release.yml`, which runs release-please on each push to `main`.

Each entry below cites its source as `[file:symbol_or_flag]`, with the file path given from the repository root.

## Subdirectories & System Boundaries

- bench: [bench/EGM.md](./bench/EGM.md) - The regression check that gates a release. `run.sh` drives an external harness under `BENCH_DIR` to review 16 stored cases with a baseline arm and a candidate arm, through `launch.py`, which starts headless `claude` processes. `export.py` builds the judge input, and `pass_rule.py` prints PASS, FAIL, INCOMPLETE, or RERUN. It spends subscription quota.
- core: [core/EGM.md](./core/EGM.md) - The shared review method. Only its scripts folder holds code: `route.py` proposes a depth (`quick`, `standard`, or `deep`) and a lens list from the rules in `routing.json` and the routing fields in each lens's frontmatter. The lenses, checklists, recon, and references folders are Markdown only.
- harnesses: [harnesses/EGM.md](./harnesses/EGM.md) - One folder per harness, each with a `runtime.md` that maps the skills' Claude Code mechanics onto that harness. Only the Codex folder holds code: `review-agent.py` runs one agent contract as a `codex exec` job under a fixed read-only permission profile.
- scripts: [scripts/EGM.md](./scripts/EGM.md) - Maintenance tooling that never runs during a review. `check_package.py` is the eight-rule package check, `check_commit_msg.py` is the commit-msg hook, `release_gate.py` refuses a release whose method has no recorded bench pass, and `release.sh` pushes the release branch's head to `main` on `origin`.
- skills: [skills/gadfly-review-batch/EGM.md](./skills/gadfly-review-batch/EGM.md) - The four gadfly skills, one folder each. `gadfly-review-local`, `gadfly-review-pr` and `gadfly-review-repo` are Markdown only and have no contract. The batch skill ships two executables, `review-batch` and `launch-tab`, and twelve decision modules. The `skills` folder has no blueprint of its own.
- agents: the agent contracts (`reviewer`, `verifier`, `codebase-reviewer`). Markdown only, no contract file.
- docs: the user guides and the release procedure. Markdown only, no contract file.
- assets: the logo and the emoji. No code, no contract file.
- tests: the tests that `mise run check` runs. Test code only, so it has no contract file.

## Global Invariants

- **The method and the release gate.** The method is `METHOD_PATHS`: `skills`, `core`, `agents`, `harnesses`, `package.json`, and the two `plugin.json` files, without `skills/gadfly-review-batch`. A release is refused unless a line of `bench/passes.txt` covers it. A record covers a release only when its commit is in the clone, is the release commit or an ancestor of it, and the diff of those paths holds version lines alone. A new, deleted, or renamed file under those paths counts as a change to the method. `[scripts/release_gate.py:METHOD_PATHS]` `[scripts/release_gate.py:gate]` `[scripts/release_gate.py:non_version_changes]`
- **Contract files are inside that rule.** An `EGM.md` under `core`, `harnesses`, `agents`, or `skills` (outside the batch skill) is a new file in the method, so the gate treats it as a method change. `[scripts/release_gate.py:non_version_changes]`
- **No contract file directly in `skills`.** The package manifest hands that folder to a harness as the place to load skills from, so it holds skill folders only. `[package.json:pi]`
- **No contract file in `agents`.** The package check treats every `*.md` file directly in `agents` as an agent contract, and the Pi harness's adapter pattern then requires an adapter file for it. A contract file there fails the check. `[scripts/check_package.py:check_adapters]`
- **`bench/passes.txt` is written by a person.** No program in `bench` reads or writes it, and the release gate is the only program that parses its records. `[scripts/release_gate.py:PASSES]`
- **The package check reads every Markdown file under `SCAN_DIRS`.** That set is `skills`, `core`, `agents`, and `harnesses`, and it includes the contract files there. Such a file MUST NOT link to a slot file or name its path in backticks, MUST NOT match a deny pattern, and MUST name only paths that exist. `[scripts/check_package.py:SCAN_DIRS]` `[scripts/check_package.py:check_slot_link]` `[scripts/check_package.py:check_deny]` `[scripts/check_package.py:check_paths]`
- **A slot folder holds slot files only.** The package check requires slot frontmatter in every `*.md` file directly inside a slot folder, and the routing script loads every `*.md` file in a lens folder as a lens. A contract file MUST NOT be added there. `[scripts/check_package.py:check_frontmatter]` `[core/scripts/route.py:load_lenses]`
- **Depth names are written in several places.** `DEPTHS` and the `"deep"` and `"quick"` literals in the routing script, `LENS_DEPTHS` and an error message in the package check, and in `routing.json` the `depths` list, the `thresholds.quick` and `thresholds.deep` keys, `thresholds.otherwise`, and each signal's `minDepth`. A rename needs all of them. `[core/scripts/route.py:DEPTHS]` `[core/scripts/route.py:route]` `[scripts/check_package.py:LENS_DEPTHS]`
- **Two frontmatter parsers MUST agree.** The routing script parses lens frontmatter on its own, and it MUST read a bracketed list and an empty value as the package check does. `[core/scripts/route.py:read_frontmatter]` `[scripts/check_package.py:parse_frontmatter]`
- **A lens's risk signals come from the routing config.** The package check refuses a `risk-signals` name that `routing.json` does not define. `[scripts/check_package.py:check_lens_routing]`
- **Versions MUST be equal.** `package.json`, both `plugin.json` files, the `.` key of `.release-please-manifest.json`, and every `SKILL.md` hold the same semver version, and each `SKILL.md` version line carries the release-please marker. `[scripts/check_package.py:check_version]`
- **Every harness declares its agent adapters.** A harness folder with a `runtime.md` sets `agent-adapters` to `none`, or to a path pattern whose path exists for each agent contract. `[scripts/check_package.py:check_adapters]`
- **The Codex launcher fixes its roles in code.** `--role` accepts `reviewer`, `verifier`, and `codebase-reviewer` only, and the reviewer and codebase-reviewer models MUST each differ from the verifier model. A new table in `models.toml` is not enough to add a role. `[harnesses/codex/review-agent.py:main]` `[harnesses/codex/review-agent.py:prepare]`
- **The bench needs a clean checkout.** Before a new review, `run.sh` and `pilot.sh` refuse a checkout with uncommitted or untracked files, so an untracked file that git does not ignore stops a bench run. `[bench/run.sh:--untracked-files=all]` `[bench/pilot.sh:--untracked-files=all]`
- **The bench names the routing script by path.** The candidate arm's settings allow `core/scripts/route.py`, so a move of that file needs a change in `bench` too. `[bench/run.sh:route.py]`
- **Commit subjects are Conventional Commits.** The commit-msg hook runs `check_commit_msg.py`, and the pre-commit hook runs `mise run check` with git's hook variables unset. `[lefthook.yml:commit-msg]` `[lefthook.yml:pre-commit]`

## Global Side Effects

- **The remote.** In the five code folders, `scripts/release.sh` is the only program that pushes: without `--dry-run` it runs `git push origin "$head:refs/heads/main"`, and every run fetches `main`, the release branch, and the tags from `origin`. After that push, the workflow `.github/workflows/release.yml` tags the release and creates the GitHub Release. On other pushes to `main` it opens or updates the release pull request. `launch-tab` fetches a PR head from `origin` into a private ref, and force-updates the remote-tracking ref of the base branch. `[.github/workflows/release.yml:release-please]` `[scripts/release.sh:git push]` `[scripts/release.sh:git fetch]` `[skills/gadfly-review-batch/scripts/launch-tab:fetched]`
- **GitHub.** The batch scripts read GitHub through `gh` and post nothing. The other four code folders make no GitHub call. `[skills/gadfly-review-batch/scripts/review-batch:gh]`
- **Agents and quota.** Three programs start a model process: `bench/launch.py` starts `claude -p`, `launch-tab` starts `claude` in an Orca terminal, and `review-agent.py` starts `codex exec`. The bench and the batch launch both spend quota. `review-batch sweep` also types the review command into the terminal of a stalled agent, which restarts a review without a new process. `[skills/gadfly-review-batch/scripts/review-batch:nudgeStalled]` `[bench/launch.py:claude_args]` `[skills/gadfly-review-batch/scripts/launch-tab:cmd]` `[harnesses/codex/review-agent.py:prepare]`
- **Orca and git state.** The batch scripts create and remove Orca worktrees and terminals, and remove git worktrees, delete branches, and delete `refs/review-batch/` refs. `launch-tab` also runs `git reset --hard` in a review worktree, and `mise trust --untrust` on the worktree of an untrusted PR. `[skills/gadfly-review-batch/scripts/launch-tab:untrust_mise]` `[skills/gadfly-review-batch/scripts/review-batch:retireClosedReviews]` `[skills/gadfly-review-batch/scripts/launch-tab:orca_json]`
- **State outside the repository.** The bench writes under `XDG_STATE_HOME` (two config folders and the run store) and under `BENCH_DIR`. The batch scripts write a plan file under `/tmp` and state files under `XDG_STATE_HOME`. The Codex launcher writes inside its `--output` job directory, and creates any missing parent folder of it. The routing script's own code writes only inside a temporary folder, and one of its git calls reads the real index. The bench, `launch-tab`, and `release.sh` also create temporary files or folders. `[bench/run.sh:STATE_ROOT]` `[skills/gadfly-review-batch/scripts/review-batch:STATE_DIR]` `[skills/gadfly-review-batch/scripts/lib/placement.js:planPathFor]` `[harnesses/codex/review-agent.py:main]` `[core/scripts/route.py:working_tree_numstat]`
- **Signals.** The bench launcher and the Codex launcher each kill their child's process group on a timeout or an interrupt, and the bench's quota watcher stops its harness processes at the limit. `[bench/launch.py:kill]` `[harnesses/codex/review-agent.py:main]` `[bench/run.sh:stop_runs]`
- **The overlay.** `GADFLY_OVERLAY` is read by the routing script, for extra lens folders, and by the batch scripts, for the repo label table. The bench scripts unset it before a review. `[core/scripts/route.py:default_lens_dirs]` `[skills/gadfly-review-batch/scripts/lib/env.js:abbrevOverrides]` `[bench/run.sh:GADFLY_OVERLAY]`
- **Read-only programs.** `check_package.py`, `check_commit_msg.py`, and `release_gate.py` write no file and change no ref. `[scripts/check_package.py:main]` `[scripts/release_gate.py:gate]`

## System Verification

- Run: `mise run check`
- That task runs `python3 scripts/check_package.py`, then `python3 -m unittest discover -s tests -p '*_test.py'`, then `node --test 'skills/gadfly-review-batch/scripts/lib/*.test.js'`. `[mise.toml:tasks.check]`
- `npm test` runs the node tests only. `[package.json:scripts]`
- `mise run bench` and `mise run release` are not verification commands. The first spends real quota. The second pushes to `main` on `origin`, after which the release workflow tags and publishes the release. `[mise.toml:tasks.bench]` `[mise.toml:tasks.release]`

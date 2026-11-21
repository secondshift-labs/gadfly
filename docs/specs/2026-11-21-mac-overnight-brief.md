# Overnight brief: the Mac side of the automated bench

This brief is for a Claude agent in its own Orca worktree on the Mac. It MUST be deleted before `benchmark` merges.

## Why

The release bench runs on one hand-prepared machine. The plan, `docs/specs/2026-11-21-automated-bench-plan.md` on `origin/benchmark`, makes it a one-command run from a clean clone, with each review agent in its own container. Read the plan first, then `AGENTS.md`, `bench/README.md`, and `docs/designs/repeatable-bench.md` on `origin/chore/repeatable-bench`.

Tonight you build stage A and stage C of the plan. A separate session on the WSL machine does the work that needs the stored runs. The engineer is asleep, so nobody answers questions until the morning.

Done looks like this:

1. **Stage A** is on `chore/repeatable-bench`, pushed. These are stages 0 and 1 of `docs/designs/repeatable-bench.md`, built test-first, with the two changes that the plan's stage A names. `bench/results.jsonl` holds no rows. The WSL session adds the seed rows.
2. **Stage C** is on `feat/bench-agent-containers`, branched from stage A's head, pushed. It is built to the plan's stage C, and it meets that stage's exit.
3. **A morning report** is in `TODAY.md` at the worktree root. `TODAY.md` is excluded from git.

## Branches

- Your worktree starts on a branch that Orca named. Before your first commit, make it track stage A's branch: `git fetch origin`, `git branch -m chore/repeatable-bench`, `git branch -u origin/chore/repeatable-bench`. Then confirm that it sits at `origin/chore/repeatable-bench` (`56dc3f1`).
- After stage A is pushed, run `git switch -c feat/bench-agent-containers` for stage C.

## Facts

Verified on 2026-11-21:

- Docker 27.4.0 runs on this Mac, aarch64 (`docker info`).
- This Mac has no harness, no stored runs and no config folders. `~/.local/share/gadfly-bench` and `~/.local/state/gadfly-bench` do not exist.
- `mise run check` passes on `benchmark` (365 Python tests, 187 node tests).
- The newest Codex Astra model is `gpt-6-astra` (`~/.codex/models_cache.json`).
- CRB is `withmartian/code-review-benchmark`, MIT-licensed.
- The plan passed a Codex review. Its three findings are fixed in the plan text: the user settings scope, Python in the image, and container cancellation.

Claims to check:

- The shapes of `run-N.json` and the launcher records. Existing tests in `tests/bench_*_test.py` hold fixtures. The WSL session pushes real samples to `origin/wip/bench-wsl-samples` under `bench/samples/` early in the night. Use them when they are there. Do not wait for them.
- Line numbers in `docs/designs/repeatable-bench.md` were taken on 2026-11-20 and may have moved.

## Out of scope

- Any change under `core/`, `skills/`, `agents/` or `harnesses/`. That would change the method and need a bench run.
- Stage B (the harness move) and stage D (measurements). Stage D needs logins and quota.
- The seed rows in `bench/results.jsonl`.
- An egress firewall. The plan leaves it open.

## Rules

- You MUST NOT spend quota or log in. That rules out `claude -p`, `claude auth login`, `bench/run.sh` beyond what tests run offline, the judge, and any dry run. Building and running the image with a stub `claude` is fine.
- A test that needs Docker MUST skip when Docker is not available, so `mise run check` stays fast and runs anywhere. Run the Docker tests by hand, and show their output in the report.
- Work test-first. Commit each logical change on its own, with `mise run check` passing. Commit subjects follow `AGENTS.md`. Run the `cleanup-comments` skill over each diff before you commit.
- Before each push, run `codex exec -m gpt-6-astra -s read-only "Use the gadfly-review-local skill on <range>" < /dev/null`. Fix the small, clear findings, and record the rest in the report. Then push only `chore/repeatable-bench` or `feat/bench-agent-containers`. You MUST NOT push `main`, force-push, open a PR, tag or release.
- When a decision is not covered by the plan or this brief, make the conservative call, record it in the report, and continue with the work that does not depend on it. Stop a stage only when its exit check cannot pass. Then report what you tried.
- After the stage C push, check whether `secondshift-labs/gadfly-bench` exists (`gh repo view`). If it does, also build stage B steps 5 and 6 on `feat/bench-agent-containers`: `bench/source.json` and the `bench:fetch` task. Point `run.sh` at the fetched copy only behind a variable that defaults to today's behavior, because its content is not reviewed yet.

## Report

`TODAY.md` leads with an `## At a glance` block. It covers:

- each stage's state, with its pushed commit
- the commands that verified it, and what they printed
- what you did not verify
- each call you made that the plan did not cover
- the Codex findings you did not fix

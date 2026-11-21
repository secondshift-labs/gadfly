# Handoff: repeatable bench (2026-11-20)

This file carries the state of the `chore/repeatable-bench` track from the WSL machine to the Mac. It MUST be deleted before the branch merges.

## At a glance

- **Where it stands:** the EGM brainstorm is done, and the design draft is written. Erik has not approved the draft yet. No code is written, and no bench quota was spent.
- **The design:** `docs/designs/repeatable-bench.md`. The brainstorm brief, with the 15 Goldfish findings, is `docs/designs/repeatable-bench-brief.md`.
- **Next:** Erik approves the draft or sends notes. Then stage 0 is implemented test-first.
- **Main limit on the Mac:** the harness, the stored runs, the launcher's run store and the config folders exist only on the WSL machine. Stage 0's code and unit tests can be written on the Mac. Its seed rows and its no-score-change check need the WSL machine.

## Read first

1. `AGENTS.md`, for the repository rules, the commit format and the bench rules.
2. `docs/designs/repeatable-bench.md`, the plan. Its "Decisions Made" section lists every choice Erik has made.
3. `bench/README.md`, for how the bench runs today.

## Process

- Erik chose EGM. Models cannot invoke EGM skills. Erik runs `/egm:egm-review` himself if he wants a review of the draft. He said he wants to get to implementation as soon as possible.
- The draft was written in one pass, without per-section gates, at Erik's request. He asked to keep it from being over-engineered, and its "kept small" decision lists what was cut.
- Implementation MUST NOT start before Erik approves the draft. Work test-first. Commit each logical change on its own, with `mise run check` passing.

## Facts verified on 2026-11-20 (WSL machine)

- **Seed F1 reproduces.** `bench/pass_rule.py --eval-dir <label>/results/claude-opus-4-5-20251101-batched-cli --cases bench/cases.txt --bench-dir ~/.local/share/gadfly-bench/bench --candidate-id gadfly-candidate-<sha12>` prints these values for the labels under `bench/evals/.workspace/crb-run/` in the harness:

| Version | Label | Candidate F1 | Baseline F1 |
|---|---|---|---|
| rc.3 `1832ddfceaa9` | gadfly-rejudge-20261119-1832ddf | 0.3621 | 0.3427 |
| 3.3.0 `d53295ef1d4d` | gadfly-rejudge-20261119-d53295e | 0.3368 | 0.3369 |
| 3.4.0 `2d6ab2a4ae60` (`88bcb77` on `main`) | gadfly-bench-20261117-215501 | 0.3609 | 0.3430 |

- **Precision and recall are totals over runs.** For 3.4.0, tp/(tp+fp) = 0.227, tp/(tp+fn) = 0.613 and (tp+fp)/runs = 13.6, which match `REPORT.md`. Averages per run give 0.272 and 0.591.
- **The run store starts on 2026-11-11.** It is `~/.local/state/gadfly-bench/runs/`. The 68c6c35 and 1832ddf runs (2026-11-04) and the d53295e runs (2026-11-06) predate it, so they have no cost and no Claude Code version. `cost_usd` is null in all 192 `run-N.json` records of those four arms.
- **The cost join works without a harness change.** Each launcher record's `cwd` ends in `variance/<subject>/<case>/delegated/sandbox-<n>`. The 2d6ab2a arm has 49 records for 48 runs.
- **d53295e escalated to a team** under the default prompt in all 15 stored runs of the five team cases: `grafana-79265-pad`, `sentry-77754-pad`, `cal-com-10600-pad`, `keycloak-33832-pad` and `sentry-greptile-5`. That fact comes from each run's own Coverage text. simplify-f6 has it.
- **CRB's 173 answer-key comments** hold no duplication or reuse category. So the CRB gate can show only that a simplicity lens does not hurt.
- **`ledger.py` is a denied string** (a home script). The new files are named `results.*`.

## Machine-local state (WSL only)

- The harness at `~/.local/share/gadfly-bench/` is a local git repository that holds work material. It MUST NOT be pushed, published or copied into gadfly. Copying it to the Mac is Erik's call.
- The config folders are under `~/.local/state/gadfly-bench/` (`baseline`, `candidate`), and each is logged in. On 2026-11-20 the simplicity-review session backed up the candidate's settings to `settings.json.bak-20261120` and pruned them by hand.
- The untracked EGM working files `concepts_brief.md` and `design_draft.md` are in the WSL worktree root. Both are copied into `docs/designs/`.

## Other sessions

- **simplify-f6** (the `eriksaulnier/simplify` track) waits on this track before its gated slimming batches. Its needs: gates scored against `gadfly-baseline-d53295ef1d4d` from one baseline source, cost per arm and case with the baseline spread, and the baseline re-judged in each gate's label. Message it when the design is approved and when the branch merges. It runs on the WSL machine, so a Mac session cannot reach it through `SendMessage`.
- **feat/simplicity-review** paused its bench gate at the quota limit on 2026-11-20. It resumes after the weekly reset on 2026-11-24 at 18:00 EST, and it needs the candidate's `additionalDirectories` pruned first. Stage 0's settings fix removes that hand step.
- Only one bench run can happen at a time. Before any spend, check `pgrep -fa 'run_variance\.py|crb_judge\.py'`, read `bench/quota.py check`, and get Erik's go.

## Open after this handoff

1. Erik's approval of the draft. It was open in Plannotator on the WSL machine as session `pn-e917eb`.
2. Docker isolation, as the next design. Erik's coworker may share a repository with a Docker setup for benchmarking. On the WSL machine, `docker` was installed, but the daemon did not answer.
3. Stages 3 and 4 (planted cases, plain-Claude arm) need the harness question in the design's Open Questions answered first.

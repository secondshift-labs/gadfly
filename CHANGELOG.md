# Changelog

## 3.0.0 (unreleased)

The first release from the gadfly repository. It imports the gadfly skills, agents, and shared review material from dotclaude commit `68c6c35`, in a layout that ships one package to Claude Code, Pi, and Codex.

### Changed

- The skills read the shared method from `core/` by root-relative paths, not through symlinks.
- Lenses, checklists, and recon axes are slot files that the skills find by listing a folder. An overlay folder named by `GADFLY_OVERLAY` adds slot files for one setting.
- Agents are `gadfly:reviewer`, `gadfly:verifier`, and `gadfly:codebase-reviewer` in Claude Code, and `gadfly.<agent>` in Pi.
- `GADFLY_CLONE_ROOT` replaces `DOTCLAUDE_CLONE_ROOT`, `REVIEW_CLONE_ROOT`, and `REVIEW_BATCH_CLONE_ROOT`. Batch still reads `REVIEW_BATCH_CLONE_ROOT` for this release.
- The Codex runner moves to `harnesses/codex/review-agent.py`, takes `--root`, and accepts `--role codebase-reviewer`.

### Added

- Routing, report only. `core/scripts/route.py` proposes a review depth and a lens list from the changed files. Both diff-review skills copy its one-line result into Coverage. It does not change which reviewers run.
- Local review runs compression and selection before it presents findings, and lists what selection withdrew in a Withdrawn section. Both references now live in `core/references/`.
- Recon axes that fit both diff reviews now run in both. That includes build output, cross-repo dependency, deploy tree, rendered artifact, setup runbook, toolchain pin, and the seven axes that were local-only.
- Selection keeps any finding that breaks a written rule, and a withdrawal reason MUST be one of a fixed list of no-effect kinds.
- The bench takes `BENCH_ARMS`, `BENCH_MODEL`, `BENCH_PROMPT`, and `BENCH_WORKERS`, and `--print-candidate-id`.

### Behavior changes

- Quoted brief material keeps its line breaks, and "execution unavailable" is not incomplete coverage.
- The core Kotlin checklist no longer carries one team's conventions. They belong in that team's overlay.
- With no overlay set, a review runs no design-system grounding step and no retrospective.
- Batch's pre-launch gate no longer quotes a usage command, and batch finds `pr-queue` only through `PR_QUEUE_BIN`.
- The search-blind-spots recon axis runs `git check-ignore --no-index`, so it now reports a tracked file under an ignore rule.
- In Claude Code, the local orchestrator writes git as one plain command per Bash call, and it presents nothing before its single reviewer reports.

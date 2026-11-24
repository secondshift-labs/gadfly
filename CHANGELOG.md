# Changelog

## [3.4.0](https://github.com/secondshift-labs/gadfly/compare/v3.3.0...v3.4.0) (2026-11-24)


### Features

* **codex:** move review models to gpt-6.2 ([f779054](https://github.com/secondshift-labs/gadfly/commit/f7790542d9a893252852d05f1ac806a6aa4148bb))
* let a written repo rule outrank a core checklist line ([a18d9c8](https://github.com/secondshift-labs/gadfly/commit/a18d9c8d21c9e6e55c1bbd821dd5dee677a89e49))
* read the repo's written standards in local and pr reviews ([7338dff](https://github.com/secondshift-labs/gadfly/commit/7338dff673c9ccc80796f51bbcadd4605a83115e))


### Bug Fixes

* **batch:** keep checkout hooks and mise config off untrusted prs ([0845858](https://github.com/secondshift-labs/gadfly/commit/0845858f9d9345e16a916e41fabc76e05d81d301))
* **batch:** move untrusted prs to their head with git hooks off ([7bf0a46](https://github.com/secondshift-labs/gadfly/commit/7bf0a460a245494cf6801e04a6a1d6b7010050b0))
* **batch:** retire and sweep reviews whose label holds . or _ ([e4c9a4e](https://github.com/secondshift-labs/gadfly/commit/e4c9a4e98ced472627ef373a38d17121c3abe8ac))
* **batch:** review untrusted prs by reading only ([ef6c0f2](https://github.com/secondshift-labs/gadfly/commit/ef6c0f2573a0ac7b87c14f53b2340c52258900f8))
* **batch:** untrust mise config again once the pr head is in place ([f4416d9](https://github.com/secondshift-labs/gadfly/commit/f4416d9f36fb8dd575fb334f7bac20e72b2d1fa2))
* **batch:** untrust mise config before an untrusted pr's tree arrives ([b0b41ba](https://github.com/secondshift-labs/gadfly/commit/b0b41ba458af3d966c317c944408e25bc24fc463))
* **kotlin:** leave team conventions to an overlay checklist ([fc9c6cd](https://github.com/secondshift-labs/gadfly/commit/fc9c6cd603ab26dcff4966de6dc305a3aceb45c0))
* point loupe install hints at the curl installer ([d236d34](https://github.com/secondshift-labs/gadfly/commit/d236d34437214193e3d407c7e05ccd80325f56b3))
* read repo standards at the base so a diff cannot rewrite its rules ([4c2b730](https://github.com/secondshift-labs/gadfly/commit/4c2b730b33a9d856b24dafdecdafb200d0ca9751))
* **route:** match workspace globs in linear time ([af9a9a1](https://github.com/secondshift-labs/gadfly/commit/af9a9a1c0f33c9d457e0c8fd4a414f9c0ae565f1))


### Performance Improvements

* **checklists:** pass checklist paths instead of reading their bodies ([807995c](https://github.com/secondshift-labs/gadfly/commit/807995ce2e5f4f23db96aabc008b43e9b11051b8))


### Reverts

* **checklists:** read checklist bodies in the skill again ([42498af](https://github.com/secondshift-labs/gadfly/commit/42498afa7a3054fa2613ecd66e7714d7d7b3874e))

## [3.3.0](https://github.com/eriksaulnier/gadfly/compare/v3.2.0...v3.3.0) (2026-11-12)


### Features

* **batch:** port stack-aware reviews, dispatcher nesting and overlay labels ([cf4c867](https://github.com/eriksaulnier/gadfly/commit/cf4c867f3ce75948bd3e93468f5b403d1dcbcea0))

## [3.2.0](https://github.com/eriksaulnier/gadfly/compare/v3.1.1...v3.2.0) (2026-11-09)


### Features

* **batch:** close finished review tabs and retire merged reviews ([f4e9939](https://github.com/eriksaulnier/gadfly/commit/f4e99393e5442e8f75d9127f5e33ed89692caadf))
* **batch:** port dotclaude's sweep tab close and loupe 0.12.0 floor ([5f9fc42](https://github.com/eriksaulnier/gadfly/commit/5f9fc428682b8985ffa2c87f59598a3d3e3e0553))

## [3.1.1](https://github.com/eriksaulnier/gadfly/compare/v3.1.0...v3.1.1) (2026-11-08)


### Bug Fixes

* **plugin:** name the claude code marketplace gadfly ([2aa1d7d](https://github.com/eriksaulnier/gadfly/commit/2aa1d7de21dd3c275a9579fbdd62d943a1f2fc9a))

## 3.1.0 (2026-11-06)

### Changed

- In Claude Code, local review runs its single reviewer on Sonnet when routing counts fewer than 700 meaningful lines. Larger changes, and runs where routing failed, keep Opus. Pi and Codex keep their configured reviewer. On the bench, small diffs scored +0.010 F1 over the baseline at about 40% less list cost per review ($1.76 against $2.91). The regression check passed: 0.3482 against a threshold of 0.3352, with no lost findings.
- The skills prescribe git forms that run without approval: `git log` replaces `git rev-list` in local Step 1, and `git ls-files --cached --ignored --exclude-standard` replaces `git check-ignore` in the blind-spot recon axis. In Claude Code, a denied Bash call MUST NOT end a review, and a denied overlay read records `overlay: not resolved`.
- Local review reads gadfly's own files with the Read tool.
- The bench export leaves out a run with an empty findings list, so the pass rule reports the arm INCOMPLETE for a person to check.

## 3.0.0 (2026-11-06)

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

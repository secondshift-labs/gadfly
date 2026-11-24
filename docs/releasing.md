# Releasing gadfly

release-please cuts every release from `main`, in `.github/workflows/release.yml`. `mise run release` merges the release, and it runs a release gate first, which refuses a release that no regression pass covers. Nothing is tagged, released, or written into `.release-please-manifest.json` by hand.

## The flow

1. Each push to `main` runs `release.yml`. release-please opens or updates the release pull request on the branch `release-please--branches--main`. That pull request bumps `.release-please-manifest.json`, `CHANGELOG.md`, and every file under `extra-files` in `release-please-config.json`.
2. Run the regression check on a commit on `main` with the method you will release, normally `main`'s head. A rebase merge gives each commit a new SHA, so a pass recorded on a feature branch's commit fails the release gate's ancestor check. `bench/README.md` says how, and what it costs. On a pass, add its line to `bench/passes.txt`, as [Recording a pass](bench/reference.md#recording-a-pass) describes, and land that commit on `main` through a pull request. The workflow then refreshes the release pull request, so the line reaches the release branch.
3. Run `mise run release -- --dry-run`, then `mise run release`. The task fetches `main` and the release branch, checks that the branch contains `main`, runs the release gate and the package check on the branch's head, and pushes that head to `main` as a fast-forward. GitHub marks the release pull request as merged.
4. That push runs `release.yml` again. release-please tags `vX.Y.Z` at the release commit and creates the GitHub Release, with the changelog section as its notes.
5. When the release changed the method, the bench's baseline moves to the commit of the PASS line that covers it, because its pointer reads `bench/passes.txt` (see [The baseline](bench/reference.md#the-baseline)). Nothing needs an edit, but the first gate after that builds the new baseline's runs. A release that left the method alone keeps the baseline.

Daily work lands through pull requests with **Rebase and merge**, as [CONTRIBUTING.md](../CONTRIBUTING.md) describes. The release pull request is the exception: you MUST merge it with `mise run release`. A merge with GitHub's button skips the gate, and nothing else stops the tag.

## Commit subjects

release-please reads the commit subjects on `main` since the last release. The subject decides the version bump and the changelog entry:

- `feat:` bumps the minor version, under Features.
- `fix:`, `perf:`, and `revert:` bump the patch version, under Bug Fixes, Performance Improvements, and Reverts.
- `!` after the type, as in `feat!:`, or a `BREAKING CHANGE:` footer bumps the major version.
- `docs`, `style`, `refactor`, `test`, `build`, `ci`, and `chore` cut no release and get no changelog entry. `changelog-sections` in `release-please-config.json` sets this.

Pick the type for what a user of gadfly would notice. A change to what a review finds or reports is `feat` or `fix`. The commit-msg hook in `lefthook.yml` refuses a subject that is not a Conventional Commit. Run `mise exec -- lefthook install` once per clone to enable it.

## The release gate

`scripts/release_gate.py` judges the release branch's head, which becomes the release commit. A release is pending when the version in its `.release-please-manifest.json` has no `v<version>` tag. The gate passes when `bench/passes.txt` at that commit holds a PASS line for a commit that meets two conditions:

- It is an ancestor of the release commit.
- The method is the same at both commits, apart from the version lines that release-please bumps: `version:` in each SKILL.md, and `"version"` in `package.json` and both plugin manifests. The method is `skills/`, `core/`, `agents/`, `harnesses/`, `package.json`, `.claude-plugin/plugin.json`, and `.codex-plugin/plugin.json`, except `skills/gadfly-review-batch/`, which the bench never runs, and the `EGM.md` contract files, which no skill, agent or harness reads.

So a release that changes only docs, the bench, scripts, or tests reuses the last pass. A release that changes the method needs a new bench run. The line is the evidence, so you MUST NOT add one for a run that did not pass.

## One-time setup

The owner runs these steps once.

1. In the repository settings, open Actions, then General. Under Workflow permissions, select "Allow GitHub Actions to create and approve pull requests". release-please opens its pull request with `GITHUB_TOKEN` and fails without it.
2. In each clone, run `mise install` and `mise exec -- lefthook install`.

A pull request opened with `GITHUB_TOKEN` starts no workflow, so the release pull request shows no checks. `mise run release` is its check.

## Recovering

- **The gate refused.** `main` has not moved. Record a pass that covers the release, land it on `main`, wait for the release pull request to refresh, and run `mise run release` again. If the method changed since the last pass, bench `main`'s head first.
- **`mise run release` says the branch is behind `main`.** The workflow has not refreshed the release pull request yet. Wait for the run on `main`'s newest push, then try again.
- **A release went out wrong.** You MUST NOT move or delete its tag. Fix forward and cut the next patch release.
- **A commit with no recognized type reached `main`.** It gets no changelog entry and no bump. If it should have bumped the version, a maintainer pushes an empty commit with the right subject straight to `main`, such as `git commit --allow-empty -m "fix: <summary>"`. A rebase merge drops an empty commit, so this fix cannot go through a pull request.

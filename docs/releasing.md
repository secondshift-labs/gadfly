# Releasing gadfly

release-please cuts every release from `main`, in `.github/workflows/release.yml`. A release gate in the same workflow stops the tag until a regression pass covers the release. Nothing is tagged, released, or written into `.release-please-manifest.json` by hand.

## The flow

1. Each push to `main` runs `release.yml`. Its `gate` job runs `mise run check` and `scripts/release_gate.py`. When both pass, release-please opens or updates the release pull request on the branch `release-please--branches--main`. That pull request bumps `.release-please-manifest.json`, `CHANGELOG.md`, and every file under `extra-files` in `release-please-config.json`.
2. Run the regression check on a commit with the method you will release, normally `main`'s head. `bench/README.md` says how, and what it costs. On a pass, add its line to `bench/passes.txt`, as **Recording a pass** in `bench/README.md` describes, and push that commit to `main`. The workflow then refreshes the release pull request.
3. Run `mise run release -- --dry-run`, then `mise run release`. The task fetches `main` and the release branch, checks that the branch contains `main`, runs the release gate on the branch's head, and pushes that head to `main` as a fast-forward. GitHub marks the release pull request as merged.
4. That push runs `release.yml` again. The gate judges the release commit. release-please then tags `vX.Y.Z` at the release commit and creates the GitHub Release, with the changelog section as its notes.

Daily work does not change: commit on a branch, fast-forward `main`, and push. Only the release goes through a pull request. You SHOULD merge it with `mise run release`, which runs the gate before `main` moves. A merge with GitHub's button still passes the gate on `main` before the tag.

## Commit subjects

release-please reads the commit subjects on `main` since the last release. The subject decides the version bump and the changelog entry:

- `feat:` bumps the minor version, under Features.
- `fix:`, `perf:`, and `revert:` bump the patch version, under Bug Fixes, Performance Improvements, and Reverts.
- `!` after the type, as in `feat!:`, or a `BREAKING CHANGE:` footer bumps the major version.
- `docs`, `style`, `refactor`, `test`, `build`, `ci`, and `chore` cut no release and get no changelog entry. `changelog-sections` in `release-please-config.json` sets this.

Pick the type for what a user of gadfly would notice. A change to what a review finds or reports is `feat` or `fix`. The commit-msg hook in `lefthook.yml` refuses a subject that is not a Conventional Commit. Run `mise exec -- lefthook install` once per clone to enable it.

## The release gate

A release is pending when the version in `.release-please-manifest.json` has no `v<version>` tag. The release commit is the last commit that changed the manifest, because release-please tags that commit. The gate passes when `bench/passes.txt` holds a PASS line for a commit that meets two conditions:

- It is an ancestor of the release commit.
- The method is the same at both commits, apart from version lines. The method is `skills/`, `core/`, `agents/`, `harnesses/`, `package.json`, `.claude-plugin/plugin.json`, and `.codex-plugin/plugin.json`.

So a release that changes only docs, the bench, scripts, or tests reuses the last pass. A release that changes the method needs a new bench run. With no release pending, the gate passes and does nothing.

The gate reads `bench/passes.txt` at `main`'s head, not at the release commit. A pass recorded after the merge still counts. The line is the evidence, so you MUST NOT add one for a run that did not pass. To check a release before you push it, run `python3 scripts/release_gate.py --ref origin/release-please--branches--main`.

## One-time setup

The owner runs these steps once.

1. In the repository settings, open Actions, then General. Under Workflow permissions, select "Allow GitHub Actions to create and approve pull requests". release-please opens its pull request with `GITHUB_TOKEN` and fails without it.
2. In each clone, run `mise install` and `mise exec -- lefthook install`.

A pull request opened with `GITHUB_TOKEN` starts no workflow, so the release pull request shows no checks. The gate on `main` covers it.

## Recovering

- **The gate refused after the release reached `main`.** `main` holds an untagged release commit, and release-please waits. Record a pass that covers the release commit and push it. The next run tags the release. If the method changed since the last pass, bench the release commit itself.
- **`mise run release` says the branch is behind `main`.** The workflow has not refreshed the release pull request yet. Wait for the run on `main`'s newest push, then try again.
- **A release went out wrong.** You MUST NOT move or delete its tag. Fix forward and cut the next patch release.
- **A commit with no recognized type reached `main`.** It gets no changelog entry and no bump. If it should have bumped the version, push an empty commit with the right subject, such as `git commit --allow-empty -m "fix: <summary>"`.

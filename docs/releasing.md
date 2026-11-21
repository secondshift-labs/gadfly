# Releasing gadfly

release-please cuts every release from `main`, in `.github/workflows/release.yml`. `mise run release` merges the release, and it runs a release gate first, which refuses a release that no regression pass covers. Nothing is tagged, released, or written into `.release-please-manifest.json` by hand.

## The flow

1. Each push to `main` runs `release.yml`. release-please opens or updates the release pull request on the branch `release-please--branches--main`. That pull request bumps `.release-please-manifest.json`, `CHANGELOG.md`, and every file under `extra-files` in `release-please-config.json`.
2. Run the regression check on a commit on `main` with the method you will release, normally `main`'s head. A rebase merge gives each commit a new SHA, so a pass recorded on a feature branch's commit fails the release gate's ancestor check. `bench/README.md` says how, and what it costs. On a pass, add its line to `bench/passes.txt`, as [Recording a pass](bench/reference.md#recording-a-pass) describes, and land that commit on `main` through a pull request. The workflow then refreshes the release pull request, so the line reaches the release branch.
3. Run `mise run release -- --dry-run`, then `mise run release`. The task fetches `main` and the release branch, checks that the branch contains `main`, runs the release gate and the package check on the branch's head, and pushes that head to `main` as a fast-forward. GitHub marks the release pull request as merged.
4. That push runs `release.yml` again. release-please tags `vX.Y.Z` at the release commit and creates the GitHub Release as a draft, with the changelog section as its notes.
5. The `goreleaser` job of the same run then builds the `gadfly` binary for Linux and macOS on `amd64` and `arm64`, signs and notarizes the macOS binaries, adds the four archives, `checksums.txt` and `install.sh` to the draft, and publishes it. The job runs `mise run check` first. `.goreleaser.yaml` holds its config.
6. When the release changed the method, the bench's baseline moves to the commit of the PASS line that covers it, because its pointer reads `bench/passes.txt` (see [The baseline](bench/reference.md#the-baseline)). Nothing needs an edit, but the first gate after that builds the new baseline's runs. A release that left the method alone keeps the baseline.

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

## Trying the build

`mise exec -- goreleaser release --snapshot --clean` builds the four archives into `dist/` and publishes nothing. The macOS binaries of a snapshot are not signed, because the signing secrets exist only in the `release` environment.

## One-time setup

The owner runs these steps once.

1. In the repository settings, open Actions, then General. Under Workflow permissions, select "Allow GitHub Actions to create and approve pull requests". release-please opens its pull request with `GITHUB_TOKEN` and fails without it.
2. In each clone, run `mise install` and `mise exec -- lefthook install`.
3. In the repository settings, open Environments and create one named `release`. Under Deployment branches and tags, allow `main` alone. The `goreleaser` job runs in it, so a workflow on another branch cannot read its secrets.
4. In that environment, set five secrets. They are gadfly's own, and not the ones of another project: revoking one project's credentials then leaves the other's releases alone.
   - `MACOS_SIGN_P12`: a Developer ID Application certificate with its private key, exported as a `.p12` file and encoded in base64.
   - `MACOS_SIGN_PASSWORD`: the password of that file.
   - `MACOS_NOTARY_KEY`: the private key of an App Store Connect API key, the contents of its `.p8` file.
   - `MACOS_NOTARY_KEY_ID` and `MACOS_NOTARY_ISSUER_ID`: that key's id and its issuer's id.

   The job stops before it builds anything when one of the five is empty. The certificate MUST belong to the same Apple team for every release: `gadfly update` refuses a new binary whose team differs from the running one's.

A pull request opened with `GITHUB_TOKEN` starts no workflow, so the release pull request shows no checks. `mise run release` is its check.

## Recovering

- **The gate refused.** `main` has not moved. Record a pass that covers the release, land it on `main`, wait for the release pull request to refresh, and run `mise run release` again. If the method changed since the last pass, bench `main`'s head first.
- **`mise run release` says the branch is behind `main`.** The workflow has not refreshed the release pull request yet. Wait for the run on `main`'s newest push, then try again.
- **The `goreleaser` job failed.** The release is still a draft, and nobody can install it. Mend the cause and run the job again from the workflow run's page: it adds to the same draft, and replaces a file that an earlier attempt uploaded.
- **A release went out wrong.** You MUST NOT move or delete its tag. Fix forward and cut the next patch release. `gadfly update` skips a release whose binary failed on a machine, and installs the next one.
- **A commit with no recognized type reached `main`.** It gets no changelog entry and no bump. If it should have bumped the version, a maintainer pushes an empty commit with the right subject straight to `main`, such as `git commit --allow-empty -m "fix: <summary>"`. A rebase merge drops an empty commit, so this fix cannot go through a pull request.

# Releasing gadfly

release-please cuts every release from `main`, in `.github/workflows/release.yml`. `mise run release` merges the release, and it runs a release gate first, which refuses a release that no regression pass covers. Nothing is tagged, released, or written into `.release-please-manifest.json` by hand.

## The flow

1. Each push to `main` runs `release.yml`. release-please opens or updates the release pull request on the branch `release-please--branches--main`. That pull request bumps `.release-please-manifest.json`, `CHANGELOG.md`, and every file under `extra-files` in `release-please-config.json`.
2. Run the regression check on a commit on `main` with the method you will release, normally `main`'s head. A rebase or squash merge gives each commit a new SHA, so a pass recorded on a feature branch's commit fails the release gate's ancestor check. `bench/README.md` says how, and what it costs. On a pass, add its line to `bench/passes.txt`, as [Recording a pass](bench/reference.md#recording-a-pass) describes, and land that commit on `main` through a pull request. The workflow then refreshes the release pull request, so the line reaches the release branch.
3. Run `mise run release -- --dry-run`, then `mise run release`. The task fetches `main` and the release branch, checks that the branch contains `main`, runs the release gate and the package check on the branch's head, and pushes that head to `main` as a fast-forward. GitHub marks the release pull request as merged.
4. That push runs `release.yml` again. release-please tags `vX.Y.Z` at the release commit and creates the GitHub Release as a draft, with the changelog section as its notes.
5. The `check` job of the same run runs `mise run check` on the release commit. It is the workflow `ci.yml`, called from `release.yml`, with a token that only reads.
6. The `goreleaser` job then builds the `gadfly` binary for Linux and macOS on `amd64` and `arm64`, signs and notarizes the macOS binaries, adds the four archives, `checksums.txt` and `install.sh` to the draft, and publishes it. `.goreleaser.yaml` holds its config. This job holds the signing keys, so it runs no test and installs only Go and goreleaser.
7. The `attest` job then downloads the four archives from the release, checks each against `checksums.txt`, and attests it with `actions/attest`. `gadfly update` verifies that attestation before it installs an archive. The job holds no signing key and reads no secret, and it is skipped while the repository is private, where GitHub offers no attestation. Between step 6 and the end of this job, the release is public with no attestation of its build. A machine that has installed a release with one refuses it until then, and a command that updates by itself tries again a day later.
8. When the release changed the method, the bench's baseline moves to the commit of the PASS line that covers it, because its pointer reads `bench/passes.txt` (see [The baseline](bench/reference.md#the-baseline)). Nothing needs an edit, but the first gate after that builds the new baseline's runs. A release that left the method alone keeps the baseline.

9. If `release-please-config.json` holds `release-as`, remove it now, as [Setting the version by hand](#setting-the-version-by-hand) says.

The release is public only after step 6. Until then `gh release view` and the download URLs give the release before it, so `gadfly update`, its notice and `install.sh` never see a release with no archives.

Daily work lands through pull requests with **Rebase and merge** or **Squash and merge**, as [CONTRIBUTING.md](../CONTRIBUTING.md) describes. The release pull request is the exception: you MUST merge it with `mise run release`. A merge with GitHub's button skips the gate, and nothing else stops the tag.

## Commit subjects

release-please reads the commit subjects on `main` since the last release. The subject decides the version bump and the changelog entry:

- `feat:` bumps the minor version, under Features.
- `fix:`, `perf:`, and `revert:` bump the patch version, under Bug Fixes, Performance Improvements, and Reverts.
- `!` after the type, as in `feat!:`, or a `BREAKING CHANGE:` footer bumps the major version.
- `docs`, `style`, `refactor`, `test`, `build`, `ci`, and `chore` cut no release and get no changelog entry. `changelog-sections` in `release-please-config.json` sets this.

Pick the type for what a user of gadfly would notice. A change to what a review finds or reports is `feat` or `fix`. The commit-msg hook in `lefthook.yml` refuses a subject that is not a Conventional Commit. Run `mise exec -- lefthook install` once per clone to enable it.

## Setting the version by hand

`release-as` under `packages["."]` in `release-please-config.json` gives the next release that version, whatever the commit subjects say. Use it when the subjects ask for a version that gadfly's users MUST NOT get. A flavor's `supports` MUST equal gadfly's major version, so after a new major, every review that loads a flavor of the old major stops until someone edits that flavor. A `feat!` that changes nothing a flavor reads does not need that.

The key does not expire. While it is there, release-please gives every release pull request that same version, even after the tag exists, and `mise run release` then refuses it as already tagged. So after the release is tagged, you MUST remove the key through a pull request with a `chore:` subject.

## The release gate

`scripts/release_gate.py` judges the release branch's head, which becomes the release commit. A release is pending when the version in its `.release-please-manifest.json` has no `v<version>` tag. The gate passes when `bench/passes.txt` at that commit holds a PASS line for a commit that meets two conditions:

- It is an ancestor of the release commit.
- The method is the same at both commits, apart from the version lines that release-please bumps: `version:` in each SKILL.md, and `"version"` in `package.json` and both plugin manifests. The method is `skills/`, `core/`, `agents/`, `harnesses/`, `package.json`, `.claude-plugin/plugin.json`, and `.codex-plugin/plugin.json`, except `skills/gadfly-review-batch/`, which the bench never runs, and the `EGM.md` contract files, which no skill, agent or harness reads.

So a release that changes only docs, the bench, scripts, or tests reuses the last pass. A release that changes the method needs a new bench run. The line is the evidence, so you MUST NOT add one for a run that did not pass.

## Trying the build

`mise exec -- goreleaser release --snapshot --clean` builds the four archives into `dist/` and publishes nothing. The macOS binaries of a snapshot are not signed, because the signing secrets exist only in the `release` environment.

`mise run check` runs `goreleaser check`, which reads `.goreleaser.yaml` and builds nothing. `mise.toml` pins the goreleaser that `release.yml` runs, and a test fails when the two versions differ. To move to a new goreleaser, change both, and run a snapshot build.

## One-time setup

The owner runs these steps once.

1. In the repository settings, open Actions, then General. Under Workflow permissions, select "Allow GitHub Actions to create and approve pull requests". release-please opens its pull request with `GITHUB_TOKEN` and fails without it.
2. In each clone, run `mise install` and `mise exec -- lefthook install`.
3. In the repository settings, open Environments and create one named `release`. Under Deployment branches and tags, allow `main` alone. The `goreleaser` job runs in it, so a workflow on another branch cannot read its secrets.
4. In that environment, set five secrets. They are gadfly's own, and not the ones of another project: revoking one project's credentials then leaves the other's releases alone. The forms are the ones that loupe's release uses.
   - `MACOS_SIGN_P12`: the base64 of a `.p12` file that holds a Developer ID Application certificate, its private key, and the full chain up to Apple Root CA.
   - `MACOS_SIGN_PASSWORD`: the password of that file.
   - `MACOS_NOTARY_KEY`: the base64 of an App Store Connect API key, which is a `.p8` file.
   - `MACOS_NOTARY_KEY_ID`: that key's id.
   - `MACOS_NOTARY_ISSUER_ID`: the issuer id that the App Store Connect keys page shows.

   The `.p12` MUST include Apple Root CA. Without it the signature names no Apple root, `codesign --verify` rejects the binary, and macOS stops it when it starts. Export the file with `openssl pkcs12 -export -legacy` from OpenSSL 3. The `openssl` that macOS ships is LibreSSL, which rejects `-legacy`.

   The secrets MUST be secrets of the environment, and MUST NOT be secrets of the repository, which a workflow on any branch can read. The job stops before it builds anything when one of the five is empty. The certificate MUST belong to the same Apple team for every release: `gadfly update` refuses a new binary that the running one's team did not sign.
5. Make the repository public before the first release that is to carry an attestation: the `attest` job is skipped on a private one, and a release that was cut then is not to be counted on to get one later. Once this flow is on `main`, turn on immutable releases: in the repository settings, go to the Releases section and select Enable release immutability. A published release then takes no new file and its tag cannot move, so nobody who can write to the repository can replace an archive and `checksums.txt` together. It applies to releases that are published afterward. It MUST NOT be turned on before `"draft": true` is on `main`, because without the draft a release is published before its archives exist.
6. In the repository settings, open Pages, and under Build and deployment set Source to GitHub Actions. The workflow `pages.yml` then publishes the `install.sh` of `main` at `https://secondshift-labs.github.io/gadfly/install.sh`, at each change of that file on `main`. Start it once by hand, from the Actions page, so that the address answers before the first release. Then open Environments, `github-pages`, and check that its deployment branches are `main` alone. The workflow tests the branch itself, but in a file that a branch can change, so that rule is what keeps a branch from publishing an installer that people pipe into `sh`.
7. After the first release that carries the binary, check it: `gh release view vX.Y.Z --json isDraft,isImmutable,assets --jq '{isDraft, isImmutable, assets: [.assets[].name]}'` MUST show `isDraft: false`, `isImmutable: true`, four archives, `checksums.txt` and `install.sh`. Download one archive, and `gh attestation verify <the archive> --repo secondshift-labs/gadfly` MUST pass.

A pull request opened with `GITHUB_TOKEN` starts no workflow, so the release pull request shows no checks. `mise run release` is its check.

## Recovering

- **The gate refused.** `main` has not moved. Record a pass that covers the release, land it on `main`, wait for the release pull request to refresh, and run `mise run release` again. If the method changed since the last pass, bench `main`'s head first.
- **`mise run release` says the branch is behind `main`.** The workflow has not refreshed the release pull request yet. Wait for the run on `main`'s newest push, then try again.
- **The `check` job or the `goreleaser` job failed, and the cause is outside the commit,** such as a secret that is empty or a service that was down. The release is still a draft, and `gadfly update` and `install.sh` do not see a draft. Mend the cause and re-run the failed jobs from the workflow run's page. goreleaser adds to the same draft, and replaces a file that an earlier attempt uploaded.
- **The `attest` job failed.** The release is public by then, with no attestation of its build. A machine that has not yet installed a release with one installs it all the same, and a machine that has refuses it. Re-run the failed job from the workflow run's page: it attests the archives that the release holds, and it can run again where `goreleaser` cannot.
- **The `pages` workflow failed.** Nothing was published, and the address serves what it served before. Within a day, start the failed job again from the run's page: it deploys the artifact that the run uploaded. After that the artifact is gone, so run all the jobs again, or start the workflow by hand from the Actions page. Each attempt uploads an artifact under its own name, so an earlier attempt's artifact does not stand in the way. The usual cause is GitHub's list of a run's artifacts, which sometimes lags behind an upload by longer than the workflow's three retries last. A run that passed can show errors of a first try that failed.
- **One of those jobs failed, and the cause is in the commit,** such as a test, `.goreleaser.yaml` or the workflow. A re-run uses the same commit and the same workflow file, so it fails the same way. Fix forward: land the fix on `main` with a `fix:` subject, or follow it with an empty `fix:` commit, so that release-please opens the next patch release, and release that one. The draft of the failed version stays a draft. You MUST NOT publish it by hand: it has no archives, so `gadfly update` would find a release that it cannot install, every day. You MAY delete that draft once the next release is published. Its tag stays where it is.
- **A release went out wrong.** You MUST NOT move or delete its tag. Fix forward and cut the next patch release. `gadfly update` skips a release whose binary failed on a machine, and installs the next one.
- **A commit with no recognized type reached `main`.** It gets no changelog entry and no bump. If it should have bumped the version, a maintainer pushes an empty commit with the right subject straight to `main`, such as `git commit --allow-empty -m "fix: <summary>"`. A rebase merge drops an empty commit, so this fix cannot go through a pull request.

# Working in the gadfly repository

This file is for coding agents that change gadfly. [CONTRIBUTING.md](CONTRIBUTING.md) holds the setup, the layout, the workflow, the commit rules, and how to extend gadfly. You MUST read it before you change a file, and its rules bind you. The rules below are for agents only.

## Rules

- You MUST run `mise run check` before a commit, and it MUST pass.
- You MUST NOT merge a pull request, push to `main`, or force-push a branch that someone else pushed. A maintainer decides when a change reaches `main`. The one exception is `mise run release`, run with a maintainer's go, which pushes the release to `main`.
- You MUST NOT commit `REPORT.md`, `TODAY.md`, or `overlay-extracts/`. They are local working files that the maintainer excludes through `.git/info/exclude`, so `git status` can show them in another clone.

## Releases and the bench

- Read `bench/README.md` before `mise run bench`, because a full run costs real quota.
- You MUST NOT change or remove a past row of `bench/results.jsonl`. Add a row only with `bench/results.py record`. `bench/RESULTS.md` is generated from the ledger, so you MUST NOT edit it by hand. `mise run check` fails when it is out of date.
- You MUST NOT add a line to `bench/passes.txt` unless `pass_rule.py` printed PASS for that commit and a maintainer confirmed the manual checks. The release gate trusts that file.
- You MUST NOT cut a release before a recorded pass covers it. You MUST NOT tag, create a GitHub Release, or edit `.release-please-manifest.json` by hand.
- You MUST NOT run `mise run release` without a maintainer's go. It pushes to `main` and publishes a release.
- You MUST NOT merge the release pull request on `release-please--branches--main` any way other than `mise run release`.

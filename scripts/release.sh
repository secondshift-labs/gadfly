#!/usr/bin/env bash
# Release gadfly: fast-forward main to the open release pull request's branch and push it.
# The release workflow then tags the release and creates its GitHub Release.
# Usage: scripts/release.sh [--dry-run]
set -euo pipefail

BRANCH="release-please--branches--main"
DRY_RUN=0
case "${1-}" in
  "") ;;
  --dry-run) DRY_RUN=1 ;;
  *) echo "usage: scripts/release.sh [--dry-run]" >&2; exit 2 ;;
esac

die() { echo "release: $*" >&2; exit 1; }

git fetch --quiet --tags origin main "$BRANCH" \
  || die "cannot fetch main and $BRANCH from origin. Is a release pull request open?"
head="$(git rev-parse "refs/remotes/origin/$BRANCH")"

git merge-base --is-ancestor refs/remotes/origin/main "$head" \
  || die "$BRANCH is behind main. Wait for the release workflow on main's newest push to refresh it."

version="$(git show "$head:.release-please-manifest.json" | python3 -c 'import json, sys; print(json.load(sys.stdin)["."])')"
git rev-parse -q --verify "refs/tags/v$version" >/dev/null \
  && die "v$version is already tagged, so $BRANCH holds no new release."

python3 "$(dirname "$0")/release_gate.py" --ref "$head" || die "the release gate refused v$version."

# The gate ignores version lines, so the package check confirms the release's versions and metadata. It runs the
# local checker on the release's files as data, so no code from the release branch runs.
tree="$(mktemp -d)"
trap 'rm -rf "$tree"' EXIT
git archive "$head" | tar -x -C "$tree"
python3 "$(dirname "$0")/check_package.py" --root "$tree" || die "the package check failed on v$version at $head."

if [ "$DRY_RUN" = 1 ]; then
  echo "release: dry run. Would fast-forward main to $head and release v$version."
  exit 0
fi
git push origin "$head:refs/heads/main"
echo "release: pushed v$version to main. Watch the release workflow tag it."

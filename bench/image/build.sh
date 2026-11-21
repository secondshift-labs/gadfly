#!/usr/bin/env bash
# Build the bench agent image and tag it gadfly-bench:<commit>.
set -euo pipefail

IMAGE_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DOCKER="${GADFLY_BENCH_DOCKER:-docker}"
if [[ -n "$(git -C "${IMAGE_DIR}" status --porcelain --untracked-files=all -- .)" ]]; then
    echo "build.sh: bench/image has uncommitted changes; commit them, because the tag names the commit" >&2
    exit 1
fi
TAG="gadfly-bench:$(git -C "${IMAGE_DIR}" rev-parse --short=12 HEAD)"
"${DOCKER}" build -t "${TAG}" "${IMAGE_DIR}"
echo "${TAG}"

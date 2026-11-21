#!/usr/bin/env bash
# Log in one bench config folder from inside the agent image, and install the plugin by command.
#
#   bench/login.sh baseline|candidate|judge
#
# The login runs in a container that sees only that folder, so the credentials land where each
# bench container reads them.
#
# Environment: BENCH_IMAGE (default gadfly-bench:<commit>), and BASELINE_CONFIG_DIR,
# CANDIDATE_CONFIG_DIR, JUDGE_CONFIG_DIR, BENCH_BASELINE_ID and BENCH_CANDIDATE_REV as for
# bench/run.sh. The plugin MUST come from the rev the run mounts.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
GADFLY_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
STATE_ROOT="${XDG_STATE_HOME:-${HOME}/.local/state}/gadfly-bench"
DOCKER="${GADFLY_BENCH_DOCKER:-docker}"
IMAGE="${BENCH_IMAGE:-gadfly-bench:$(git -C "${GADFLY_DIR}" rev-parse --short=12 HEAD)}"

ROLE="${1:-}"
case "${ROLE}" in
    baseline) CONFIG_DIR="${BASELINE_CONFIG_DIR:-${STATE_ROOT}/baseline}" ;;
    candidate) CONFIG_DIR="${CANDIDATE_CONFIG_DIR:-${STATE_ROOT}/candidate}" ;;
    judge) CONFIG_DIR="${JUDGE_CONFIG_DIR:-${STATE_ROOT}/judge}" ;;
    *) echo "usage: bench/login.sh baseline|candidate|judge" >&2; exit 2 ;;
esac
# Docker Desktop maps bind-mount ownership. A Linux host does not, so its user MUST share the image's uid.
if [[ "$(uname -s)" == "Linux" && "$(id -u)" != "1000" ]]; then
    echo "login.sh: the host user is uid $(id -u), but the image runs as uid 1000; run it as a uid-1000 user" >&2
    exit 2
fi
if ! "${DOCKER}" image inspect "${IMAGE}" >/dev/null 2>&1; then
    echo "login.sh: no image ${IMAGE}; build it first with: mise run bench:image" >&2
    exit 2
fi
primary="$(realpath "${HOME}/.claude" 2>/dev/null || echo "${HOME}/.claude")"
mkdir -p "${CONFIG_DIR}"
CONFIG_DIR="$(realpath "${CONFIG_DIR}")"
if [[ "${CONFIG_DIR}" == "${primary}" ]]; then
    echo "login.sh: ${CONFIG_DIR} is the primary Claude config folder; use an isolated folder" >&2
    exit 1
fi

# The folder that the role's arm loads gadfly from, or nothing for an arm without the plugin.
PLUGIN_ROOT=""
case "${ROLE}" in
    candidate)
        PLUGIN_ROOT="${GADFLY_DIR}"
        if [[ -n "${BENCH_CANDIDATE_REV:-}" ]]; then
            PLUGIN_ROOT="$(python3 "${SCRIPT_DIR}/config.py" export-rev --rev "${BENCH_CANDIDATE_REV}" \
                --gadfly-dir "${GADFLY_DIR}" --out-root "${STATE_ROOT}/rev-src")"
        fi
        ;;
    baseline)
        pointer="$(python3 - "${SCRIPT_DIR}/subjects.json" "${BENCH_BASELINE_ID:-}" <<'PYEOF'
import json, sys
data = json.load(open(sys.argv[1]))
want = sys.argv[2] or data["baseline"]
entry = next((s for s in data["subjects"] if s["id"] == want), None)
if entry is None:
    print(f"login.sh: BENCH_BASELINE_ID {want!r} names no entry in subjects.json", file=sys.stderr)
    sys.exit(2)
print(entry["kind"], entry.get("rev") or "-")
PYEOF
)"
        read -r kind rev <<<"${pointer}"
        case "${kind}" in
            plugin-at-rev)
                PLUGIN_ROOT="$(python3 "${SCRIPT_DIR}/config.py" export-rev --rev "${rev}" \
                    --gadfly-dir "${GADFLY_DIR}" --out-root "${STATE_ROOT}/rev-src")" ;;
            plugin-from-checkout) PLUGIN_ROOT="${GADFLY_DIR}" ;;
        esac
        ;;
esac

# in_image [-it] COMMAND...: run COMMAND in the image, which sees only the folder and the plugin root.
in_image() {
    local tty=() mounts=(--mount "type=bind,src=${CONFIG_DIR},dst=${CONFIG_DIR}")
    if [[ "$1" == "-it" ]]; then
        tty=(-it)
        shift
    fi
    [[ -n "${PLUGIN_ROOT}" ]] && mounts+=(--mount "type=bind,src=${PLUGIN_ROOT},dst=${PLUGIN_ROOT},readonly")
    "${DOCKER}" run --rm --init --pull never ${tty[@]+"${tty[@]}"} "${mounts[@]}" \
        -e "CLAUDE_CONFIG_DIR=${CONFIG_DIR}" -w "${CONFIG_DIR}" "${IMAGE}" "$@"
}

echo "Logging in ${ROLE} (${CONFIG_DIR}) in ${IMAGE}. Use the Claude subscription account." >&2
in_image -it claude auth login --claudeai
if [[ -n "${PLUGIN_ROOT}" ]]; then
    echo "Installing the gadfly plugin from ${PLUGIN_ROOT}" >&2
    in_image claude plugin marketplace add "${PLUGIN_ROOT}"
    in_image claude plugin install gadfly@gadfly
fi
echo "login.sh: ${ROLE} is ready in ${CONFIG_DIR}" >&2

#!/usr/bin/env bash
# Log in one bench config folder from inside the agent image, and install the plugin by command.
#
#   bench/login.sh [--plugin-only] baseline|candidate|judge
#
# The login runs in a container that sees only that folder, so the credentials land where each
# bench container reads them. --plugin-only skips the login and needs no TTY. It registers the
# plugin only when the folder's record names another folder, and prints the arm's plugin folder.
# bench/run.sh runs it before each plugin arm.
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

PLUGIN_ONLY=""
ROLE=""
for arg in "$@"; do
    case "${arg}" in
        --plugin-only) PLUGIN_ONLY=1 ;;
        *) [[ -z "${ROLE}" ]] && ROLE="${arg}" || ROLE="-" ;;
    esac
done
case "${ROLE}" in
    baseline) CONFIG_DIR="${BASELINE_CONFIG_DIR:-${STATE_ROOT}/baseline}" ;;
    candidate) CONFIG_DIR="${CANDIDATE_CONFIG_DIR:-${STATE_ROOT}/candidate}" ;;
    judge) CONFIG_DIR="${JUDGE_CONFIG_DIR:-${STATE_ROOT}/judge}" ;;
    *) echo "usage: bench/login.sh [--plugin-only] baseline|candidate|judge" >&2; exit 2 ;;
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
        pointer="$(python3 - "${SCRIPT_DIR}" "${GADFLY_DIR}" "${BENCH_BASELINE_ID:-}" <<'PYEOF'
import sys
script_dir, gadfly_dir, want = sys.argv[1:]
sys.path.insert(0, script_dir)
import subjects  # noqa: E402
data = subjects.load()
try:
    want = want or subjects.pointer(data, gadfly_dir)
    entry = subjects.entry(data, want, gadfly_dir)
except subjects.Refused as e:
    print(f"login.sh: subjects.json: {e}", file=sys.stderr)
    sys.exit(2)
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

# record_names_root: whether the folder's plugin record names PLUGIN_ROOT. A session loads gadfly
# from the folder that plugins/known_marketplaces.json names, and rewrites that record from
# settings.json only during its own startup. So the first session after a settings change can load
# the old rev while its init event names the new one.
record_names_root() {
    python3 - "${CONFIG_DIR}/plugins" "${PLUGIN_ROOT}" <<'PYEOF'
import json, os, sys
plugins, root = sys.argv[1], os.path.realpath(sys.argv[2])
def read(name):
    try:
        return json.load(open(os.path.join(plugins, name)))
    except (OSError, ValueError):
        return {}
entry = read("known_marketplaces.json").get("gadfly") or {}
source = entry.get("source") or {}
named = [source.get("path"), entry.get("installLocation")]
installed = "gadfly@gadfly" in (read("installed_plugins.json").get("plugins") or {})
ok = (source.get("source") == "directory" and installed
      and all(p and os.path.realpath(p) == root for p in named))
if not ok:
    print(f"marketplace gadfly names {named[0] or 'no folder'}, installed: {installed}")
sys.exit(0 if ok else 1)
PYEOF
}

install_plugin() {
    echo "Installing the gadfly plugin from ${PLUGIN_ROOT}" >&2
    in_image claude plugin marketplace add "${PLUGIN_ROOT}" >&2
    in_image claude plugin install gadfly@gadfly >&2
    local found
    if ! found="$(record_names_root)"; then
        echo "login.sh: after the install, ${CONFIG_DIR}/plugins/known_marketplaces.json still does not name ${PLUGIN_ROOT} (${found})." >&2
        echo "  A review in this folder could load another rev. Inspect the record, then run: bench/login.sh --plugin-only ${ROLE}" >&2
        exit 1
    fi
}

if [[ -n "${PLUGIN_ONLY}" ]]; then
    [[ -z "${PLUGIN_ROOT}" ]] && exit 0
    record_names_root >/dev/null || install_plugin
    echo "${PLUGIN_ROOT}"
    exit 0
fi

echo "Logging in ${ROLE} (${CONFIG_DIR}) in ${IMAGE}. Use the Claude subscription account." >&2
in_image -it claude auth login --claudeai
[[ -n "${PLUGIN_ROOT}" ]] && install_plugin
echo "login.sh: ${ROLE} is ready in ${CONFIG_DIR}" >&2

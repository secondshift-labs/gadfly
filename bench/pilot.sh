#!/usr/bin/env bash
# Run one review of one bench case with the gadfly checkout at HEAD, and print its usage.
#
#   bench/pilot.sh <case id> <run number>
#
# A pilot compares two gadfly commits on a few cases without the full bench. Check out a
# commit, run this, check out the other commit, run this again. The run lands in the bench
# variance workspace under the candidate ID bench/run.sh would use for the commit, as run
# <run number>. A run that is already on disk is reused, not repeated. It never runs the judge.
#
# It uses the bench/run.sh launcher, run store, candidate config folder and subject prompt.
# Environment: BENCH_DIR, CANDIDATE_CONFIG_DIR, GADFLY_BENCH_RUNS, as for bench/run.sh. It writes the
# candidate folder's settings whole, as bench/run.sh does.

set -euo pipefail

if [[ $# -ne 2 ]] || ! [[ "$2" =~ ^[1-9][0-9]*$ ]]; then
    echo "usage: bench/pilot.sh <case id> <run number>" >&2
    exit 2
fi
CASE="$1"
RUN="$2"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
GADFLY_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
BENCH_DIR="${BENCH_DIR:-$(python3 "${SCRIPT_DIR}/fetch.py" --print-dir)/bench}"
# The pilot reviews this checkout, so a rev's candidate ID would label HEAD's results.
if [[ -n "${BENCH_CANDIDATE_REV:-}" ]]; then
    echo "pilot.sh: BENCH_CANDIDATE_REV is for bench/run.sh; pilot.sh reviews the checkout itself" >&2
    exit 2
fi
STATE_ROOT="${XDG_STATE_HOME:-${HOME}/.local/state}/gadfly-bench"
CANDIDATE_CONFIG_DIR="${CANDIDATE_CONFIG_DIR:-${STATE_ROOT}/candidate}"
HARNESS="${BENCH_DIR}/evals/harness"
export BENCH_LAUNCHER="${SCRIPT_DIR}/launch.py"
export GADFLY_BENCH_RUNS="${GADFLY_BENCH_RUNS:-${STATE_ROOT}/runs}"
unset EVAL_ANTHROPIC_API_KEY JUDGE_ANTHROPIC_API_KEY
# The default flavor alone: set and empty turns the flavor off, whatever a settings file says.
export GADFLY_FLAVOR="" GADFLY_OVERLAY=""

if ! grep -qxF "${CASE}" "${SCRIPT_DIR}/cases.txt"; then
    echo "pilot.sh: ${CASE} is not in bench/cases.txt" >&2
    exit 2
fi
primary="$(realpath "${HOME}/.claude" 2>/dev/null || echo "${HOME}/.claude")"
if [[ "$(realpath "${CANDIDATE_CONFIG_DIR}" 2>/dev/null || echo "${CANDIDATE_CONFIG_DIR}")" == "${primary}" ]]; then
    echo "pilot.sh: ${CANDIDATE_CONFIG_DIR} is the primary Claude config folder; set CANDIDATE_CONFIG_DIR to an isolated folder" >&2
    exit 1
fi
CANDIDATE_ID="$(BENCH_ARMS=candidate "${SCRIPT_DIR}/run.sh" --print-candidate-id)"

if [[ ! -f "${HARNESS}/run_variance.py" ]]; then
    echo "pilot.sh: no bench harness at ${HARNESS}; set BENCH_DIR to the bench copy" >&2
    exit 1
fi
# The harness's own rule for a finished run: a failed or cut-off run counts as missing.
completed() {
    python3 -I -c 'import sys; from pathlib import Path; sys.path.insert(0, sys.argv[1]); import run_variance
sys.exit(0 if run_variance.completed_run(sys.argv[2], sys.argv[3], "delegated", int(sys.argv[4]), root=Path(sys.argv[5])) else 1)' \
        "${HARNESS}" "${CANDIDATE_ID}" "${CASE}" "$1" "${BENCH_DIR}/evals/.workspace/variance"
}
# run_variance.py --runs N runs every missing run from 1 to N, so run N needs the runs before it.
for (( k = 1; k < RUN; k++ )); do
    if ! completed "${k}"; then
        echo "pilot.sh: ${CANDIDATE_ID} ${CASE} has no run ${k}; run it first, or this call would review more than once" >&2
        exit 2
    fi
done
if completed "${RUN}"; then
    echo "pilot.sh: ${CANDIDATE_ID} ${CASE} run ${RUN} is already stored; no review started" >&2
    line="$(python3 "${SCRIPT_DIR}/usage.py" --runs-dir "${GADFLY_BENCH_RUNS}" --subject "${CANDIDATE_ID}" \
        --case "${CASE}" 2>/dev/null | grep "sandbox-${RUN}\"" | tail -1 || true)"
    if [[ -n "${line}" ]]; then
        echo "${line}"
    else
        echo "pilot.sh: no usage record for that run in ${GADFLY_BENCH_RUNS}" >&2
    fi
    exit 0
fi
if [[ -n "$(git -C "${GADFLY_DIR}" status --porcelain --untracked-files=all)" ]]; then
    echo "pilot.sh: the gadfly checkout has uncommitted or untracked files; the run is keyed by its commit" >&2
    exit 1
fi

python3 "${SCRIPT_DIR}/config.py" build --dir "${CANDIDATE_CONFIG_DIR}" --kind plugin-from-checkout \
    --plugin-root "${GADFLY_DIR}"

# The candidate's skill is a stub that loads its guide from the gadfly on PATH. Build the checkout's gadfly,
# as bench/run.sh does, for the host or for the image.
# shellcheck source=bench/gadfly_bin.sh
source "${SCRIPT_DIR}/gadfly_bin.sh"
CANDIDATE_GADFLY_BIN=""
GUIDE_LINE=""
if needs_gadfly "${GADFLY_DIR}"; then
    CANDIDATE_GADFLY_BIN="$(build_gadfly "${GADFLY_DIR}")" || exit 1
    GUIDE_LINE="$(guide_line "${GADFLY_DIR}")"
fi

SUBJECTS_TMP="$(mktemp "${TMPDIR:-/tmp}/gadfly-pilot-subjects.XXXXXX")"
trap 'rm -f "${SUBJECTS_TMP}"' EXIT
python3 - "${SCRIPT_DIR}/subjects.json" "${GADFLY_DIR}" "${SUBJECTS_TMP}" "${CANDIDATE_ID}" "${BENCH_PROMPT:-single}" <<'PYEOF'
import json, sys
src, gadfly_dir, out, candidate_id, prompt_mode = sys.argv[1:]
data = json.loads(open(src).read())
data.pop("baseline", None)
data["subjects"] = [s for s in data["subjects"] if s["id"] == "gadfly-candidate"]
s = data["subjects"][0]
for key in ("kind", "rev", "dry_run"):
    s.pop(key, None)
s["id"] = candidate_id
if prompt_mode == "team":
    s["prompt"] = s["prompt"].rstrip() + " Run an in-depth review with multiple agents."
s["install"] = s["install"].replace("__GADFLY_DIR__", gadfly_dir)
open(out, "w").write(json.dumps(data, indent=2) + "\n")
PYEOF

MANIFEST=""
for m in evals/corpus/crb-pilot.json evals/corpus/crb-large.json; do
    if python3 -c 'import json,sys; sys.exit(0 if any(c["id"]==sys.argv[2] for c in json.load(open(sys.argv[1]))["cases"]) else 1)' \
            "${BENCH_DIR}/${m}" "${CASE}"; then
        MANIFEST="${m}"
        break
    fi
done
[[ -n "${MANIFEST}" ]] || { echo "pilot.sh: ${CASE} is in no manifest" >&2; exit 1; }

echo "pilot: ${CANDIDATE_ID} ${CASE} run ${RUN} ($(git -C "${GADFLY_DIR}" rev-parse HEAD))" >&2
START="$(date +%s)"
CLAUDE_CONFIG_DIR="${CANDIDATE_CONFIG_DIR}" BENCH_PLUGIN_ROOT="${GADFLY_DIR}" \
    BENCH_GADFLY_BIN="${CANDIDATE_GADFLY_BIN}" python3 "${HARNESS}/run_variance.py" \
    --subjects "${SUBJECTS_TMP}" --subject "${CANDIDATE_ID}" --runs "${RUN}" --workers 1 \
    --manifest "${MANIFEST}" --case "${CASE}" --skip-complete
END="$(date +%s)"

if ! python3 "${SCRIPT_DIR}/skill_call.py" --runs-dir "${GADFLY_BENCH_RUNS}" --since "${START}" \
        --until "$(( END + 5 ))" --skill gadfly:gadfly-review-local --plugin-root "${GADFLY_DIR}" >/dev/null; then
    echo "pilot.sh: no run in this window loaded the gadfly skill from ${GADFLY_DIR}" >&2
    set_run_aside "${BENCH_DIR}/evals/.workspace/variance/${CANDIDATE_ID}/${CASE}/delegated" "${RUN}"
    exit 1
fi
if ! python3 "${SCRIPT_DIR}/skill_call.py" --runs-dir "${GADFLY_BENCH_RUNS}" --since "${START}" \
        --until "$(( END + 5 ))" --skill gadfly:gadfly-review-local --plugin-root "${GADFLY_DIR}" \
        --guide-line "${GUIDE_LINE}" >/dev/null; then
    echo "pilot.sh: no run in this window read its guide from the gadfly that this script built (${GUIDE_LINE})" >&2
    set_run_aside "${BENCH_DIR}/evals/.workspace/variance/${CANDIDATE_ID}/${CASE}/delegated" "${RUN}"
    exit 1
fi
python3 "${SCRIPT_DIR}/usage.py" --runs-dir "${GADFLY_BENCH_RUNS}" --subject "${CANDIDATE_ID}" --case "${CASE}" \
    | grep "sandbox-${RUN}\"" | tail -1

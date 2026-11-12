#!/usr/bin/env bash
# Regression check: run both gadfly arms on the CRB bench and score the result.
#
# Usage:
#   bench/run.sh [--dry-run] [--judge] [--print-candidate-id] [--help]
#
# MUST be run from the gadfly repository root, or any working directory;
# the script resolves its own location.
#
# Prerequisites:
#   - claude (Claude Code) on PATH, logged in. bench/launch.py runs each review.
#   - python3 3.12+ on PATH
#   - Bench copy at ~/.local/share/type40-reference/bench/
#   - One-time login per config folder (see README.md)
#
# Environment (all optional):
#   BASELINE_CONFIG_DIR   config dir for the baseline arm
#                         (default: ${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/baseline)
#   CANDIDATE_CONFIG_DIR  config dir for the candidate arm
#                         (default: ${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/candidate)
#   BENCH_DIR             path to bench copy
#                         (default: ~/.local/share/type40-reference/bench)
#   JUDGE_ANTHROPIC_API_KEY  judge key for the Anthropic API (--judge only).
#                         Set it in the shell, never in a file.
#   BENCH_WORKERS         runs in parallel within an arm (default: 2). More
#                         workers cost no more quota, only reach a usage cap sooner.
#   BENCH_MODEL           model for every run, as vendor/model (read by
#                         run_variance.py, default anthropic/claude-opus-5-5).
#                         When set, the candidate ID gains _<vendor>_<model>,
#                         and BENCH_ARMS MUST be candidate.
#   BENCH_ARMS            both (default) or candidate. candidate skips the
#                         baseline arm in the dry run and the full run. The
#                         export still reads the baseline's stored runs.
#   BENCH_PROMPT          single (default) or team. team asks the candidate for
#                         a multi-agent review and adds _team to its ID.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
GADFLY_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"

BENCH_DIR="${BENCH_DIR:-${HOME}/.local/share/type40-reference/bench}"
STATE_ROOT="${XDG_STATE_HOME:-${HOME}/.local/state}/gadfly-bench"
BASELINE_CONFIG_DIR="${BASELINE_CONFIG_DIR:-${STATE_ROOT}/baseline}"
CANDIDATE_CONFIG_DIR="${CANDIDATE_CONFIG_DIR:-${STATE_ROOT}/candidate}"
BENCH_WORKERS="${BENCH_WORKERS:-2}"
# The harness launches each review as `type40 run`. bench/bin/type40 answers that call
# with bench/launch.py, which runs Claude Code and keeps its own run store.
export PATH="${SCRIPT_DIR}/bin:${PATH}"
export GADFLY_BENCH_RUNS="${GADFLY_BENCH_RUNS:-${STATE_ROOT}/runs}"
if ! [[ "${BENCH_WORKERS}" =~ ^[1-9][0-9]*$ ]]; then
    echo "run.sh: BENCH_WORKERS must be a positive whole number, got '${BENCH_WORKERS}'" >&2
    exit 2
fi
BENCH_ARMS="${BENCH_ARMS:-both}"
case "${BENCH_ARMS}" in
    both|candidate) ;;
    *) echo "run.sh: BENCH_ARMS must be both or candidate, got '${BENCH_ARMS}'" >&2; exit 2 ;;
esac
BENCH_PROMPT="${BENCH_PROMPT:-single}"
case "${BENCH_PROMPT}" in
    single|team) ;;
    *) echo "run.sh: BENCH_PROMPT must be single or team, got '${BENCH_PROMPT}'" >&2; exit 2 ;;
esac
MODEL_SLUG=""
if [[ -n "${BENCH_MODEL:-}" ]]; then
    if ! [[ "${BENCH_MODEL}" =~ ^[a-z0-9][a-z0-9-]*/[a-z0-9][a-z0-9.-]*$ ]]; then
        echo "run.sh: BENCH_MODEL must be vendor/model in lowercase, got '${BENCH_MODEL}'" >&2
        exit 2
    fi
    # The baseline's ID names no model, so a baseline run on another model
    # would reuse, or mix with, the stored runs of the default model.
    if [[ "${BENCH_ARMS}" != "candidate" ]]; then
        echo "run.sh: BENCH_MODEL needs BENCH_ARMS=candidate, because the baseline ID names no model" >&2
        exit 2
    fi
    MODEL_SLUG="${BENCH_MODEL/\//_}"
fi

HARNESS="${BENCH_DIR}/evals/harness"
CASES_FILE="${SCRIPT_DIR}/cases.txt"

DRY_RUN=0
PRINT_ID=0

usage() {
    cat <<'EOF'
bench/run.sh [--dry-run] [--judge] [--help]

Run the gadfly regression check on the CRB bench.

  --dry-run   Run one case per arm, verify skill loading, then stop.
              The full run proceeds only after a passing dry run.
  --judge     After the runs and the export, also run the judge and the
              pass rule. The judge calls Claude Opus 4.5 through the
              Anthropic API, which is billed per token. Without this flag, run.sh stops
              after the export and prints the judge and score commands.
  --print-candidate-id
              Check the environment, print the candidate ID, and exit.
  --help      Print this message and exit.

Reads cases from bench/cases.txt (16 cases).
Writes run outputs to the bench variance workspace.
Writes benchmark_data.json under the bench crb-run workspace.
The judge step (--judge only) requires JUDGE_ANTHROPIC_API_KEY and uv.
EOF
}

for arg in "$@"; do
    case "$arg" in
        --help|-h) usage; exit 0 ;;
        --dry-run) DRY_RUN=1 ;;
        --judge) RUN_JUDGE=1 ;;
        --print-candidate-id) PRINT_ID=1 ;;
        *) echo "run.sh: unknown argument: $arg" >&2; exit 1 ;;
    esac
done

# The candidate subject is keyed by its commit, model, and prompt, so
# --skip-complete never reuses a run of another configuration. Neither part of
# a model name can hold _, so _ separates the fields and no two IDs collide.
CANDIDATE_ID="gadfly-candidate-$(git -C "${GADFLY_DIR}" rev-parse --short=12 HEAD)"
[[ -n "${MODEL_SLUG}" ]] && CANDIDATE_ID="${CANDIDATE_ID}_${MODEL_SLUG}"
[[ "${BENCH_PROMPT}" == "team" ]] && CANDIDATE_ID="${CANDIDATE_ID}_team"
if [ "${PRINT_ID}" = "1" ]; then
    echo "${CANDIDATE_ID}"
    exit 0
fi

# Never bill per token.
unset EVAL_ANTHROPIC_API_KEY
# The judge key goes to the judge alone. Every review this script starts would
# otherwise inherit it, and a review agent can read its environment.
_JUDGE_KEY="${JUDGE_ANTHROPIC_API_KEY:-}"
unset JUDGE_ANTHROPIC_API_KEY
unset GADFLY_OVERLAY

# ---------------------------------------------------------------------------
# Guard: refuse the user's primary config dir
# ---------------------------------------------------------------------------
PRIMARY_CLAUDE="${HOME}/.claude"
primary_real="$(realpath "${PRIMARY_CLAUDE}" 2>/dev/null || echo "${PRIMARY_CLAUDE}")"

for dir in "${BASELINE_CONFIG_DIR}" "${CANDIDATE_CONFIG_DIR}"; do
    dir_real="$(realpath "${dir}" 2>/dev/null || echo "${dir}")"
    if [ "${dir_real}" = "${primary_real}" ]; then
        echo "run.sh: ${dir} is the primary Claude config folder." >&2
        echo "  Set BASELINE_CONFIG_DIR / CANDIDATE_CONFIG_DIR to isolated folders." >&2
        exit 1
    fi
done

# ---------------------------------------------------------------------------
# Prepare config dirs
# ---------------------------------------------------------------------------
mkdir -p "${BASELINE_CONFIG_DIR}/agents"
mkdir -p "${CANDIDATE_CONFIG_DIR}"

# Copy the three dotclaude reviewer agents at 68c6c35 into the baseline config.
# TODO(verify): confirm which three agents gadfly-review-local needs at this
# commit. reviewer.md is required. verifier.md and codebase-reviewer.md are
# included as the most likely other two; remove any that cause preflight errors.
for agent in reviewer verifier codebase-reviewer; do
    git -C "${HOME}/.dotclaude" show "68c6c35:agents/${agent}.md" \
        > "${BASELINE_CONFIG_DIR}/agents/${agent}.md" 2>/dev/null || {
        echo "run.sh: WARNING: could not read 68c6c35:agents/${agent}.md from ~/.dotclaude" >&2
    }
done

# ---------------------------------------------------------------------------
# Write candidate settings.json (merge into existing if present)
# ---------------------------------------------------------------------------
CANDIDATE_SETTINGS="${CANDIDATE_CONFIG_DIR}/settings.json"
python3 - "${CANDIDATE_SETTINGS}" "${GADFLY_DIR}" <<'PYEOF'
import json, sys
path, gadfly_dir = sys.argv[1], sys.argv[2]
import pathlib
p = pathlib.Path(path)
existing = json.loads(p.read_text()) if p.is_file() else {}
existing.setdefault("extraKnownMarketplaces", {})
# The marketplace was once named gadfly-bench. A stale entry would load a second copy of the plugin.
existing["extraKnownMarketplaces"].pop("gadfly-bench", None)
existing["extraKnownMarketplaces"]["gadfly"] = {
    "source": {"source": "directory", "path": gadfly_dir}
}
existing.setdefault("enabledPlugins", {})
existing["enabledPlugins"].pop("gadfly@gadfly-bench", None)
existing["enabledPlugins"]["gadfly@gadfly"] = True
# The plugin loads from gadfly_dir, outside the run's working folder. A headless run
# denies what needs approval, so without these the skill cannot read its own files.
# The baseline's skill sits inside the working folder and needs neither.
perms = existing.setdefault("permissions", {})
dirs = perms.setdefault("additionalDirectories", [])
if gadfly_dir not in dirs:
    dirs.append(gadfly_dir)
allow = perms.setdefault("allow", [])
route = f"Bash(python3 {gadfly_dir}/core/scripts/route.py:*)"
if route not in allow:
    allow.append(route)
p.parent.mkdir(parents=True, exist_ok=True)
p.write_text(json.dumps(existing, indent=2) + "\n")
PYEOF

# ---------------------------------------------------------------------------
# Build temp subjects.json with absolute paths
# ---------------------------------------------------------------------------
if [[ -n "$(git -C "${GADFLY_DIR}" status --porcelain --untracked-files=all)" ]]; then
    echo "run.sh: the gadfly checkout has uncommitted or untracked files; commit or remove them first, because the candidate is keyed by its commit and the skills discover files by listing folders." >&2
    exit 1
fi

SUBJECTS_TMP="$(mktemp "${TMPDIR:-/tmp}/gadfly-bench-subjects.XXXXXX")"
trap 'rm -f "${SUBJECTS_TMP}"' EXIT

python3 - "${SCRIPT_DIR}/subjects.json" "${GADFLY_DIR}" "${BENCH_DIR}" "${SUBJECTS_TMP}" "${CANDIDATE_ID}" "${BENCH_PROMPT}" <<'PYEOF'
import json, sys
src, gadfly_dir, bench_dir, out, candidate_id, prompt_mode = sys.argv[1:]
data = json.loads(open(src).read())
for s in data["subjects"]:
    if s.get("id") == "gadfly-candidate":
        s["id"] = candidate_id
        if prompt_mode == "team":
            s["prompt"] = s["prompt"].rstrip() + " Run an in-depth review with multiple agents."
    if "install" in s:
        s["install"] = s["install"].replace("__GADFLY_DIR__", gadfly_dir)
        # Resolve bench-relative paths to absolute
        import pathlib
        p = pathlib.Path(s["install"])
        if not p.is_absolute():
            p = pathlib.Path(bench_dir) / s["install"]
        s["install"] = str(p)
open(out, "w").write(json.dumps(data, indent=2) + "\n")
PYEOF

# ---------------------------------------------------------------------------
# Build --case flags from cases.txt
# ---------------------------------------------------------------------------
mapfile -t CASES < "${CASES_FILE}"
CASE_ARGS=()
for c in "${CASES[@]}"; do
    [[ -z "${c}" ]] && continue
    CASE_ARGS+=(--case "${c}")
done

# Pilot and large manifests each contain a subset of the 16 cases.
# run_variance.py filters --case ids against the loaded manifest, so passing
# all 16 --case flags to each manifest silently selects only the matching ones.
# This requires two calls per arm instead of the one the design describes.
# TODO(verify): confirm whether a combined manifest exists that covers all 16.
MANIFESTS=("evals/corpus/crb-pilot.json" "evals/corpus/crb-large.json")

RUN_LABEL="gadfly-bench-$(date +%Y%m%d-%H%M%S)"
export RUN_LABEL

# ---------------------------------------------------------------------------
# run_one_arm: run_variance.py for one subject across both manifests
# ---------------------------------------------------------------------------
run_one_arm() {
    local subject_id="$1"
    local config_dir="$2"
    local runs="$3"

    echo "=== arm: ${subject_id} (config: ${config_dir}) ===" >&2

    for manifest in "${MANIFESTS[@]}"; do
        echo "--- manifest: ${manifest} ---" >&2
        CLAUDE_CONFIG_DIR="${config_dir}" python3 "${HARNESS}/run_variance.py" \
            --subjects "${SUBJECTS_TMP}" \
            --subject "${subject_id}" \
            --runs "${runs}" \
            --workers "${BENCH_WORKERS}" \
            --manifest "${manifest}" \
            --skip-complete \
            "${CASE_ARGS[@]}"
    done
}

# ---------------------------------------------------------------------------
# Dry run
# ---------------------------------------------------------------------------
if [ "${DRY_RUN}" = "1" ]; then
    echo "=== DRY RUN ===" >&2

    # One case, one run per arm.
    DRY_CASE="${CASES[0]}"
    DRY_CASE_ARGS=(--case "${DRY_CASE}")

    VARIANCE_WS="${BENCH_DIR}/evals/.workspace/variance"

    # Find the manifest that holds the dry-run case.
    DRY_MANIFEST=""
    for manifest in "${MANIFESTS[@]}"; do
        if python3 -c "
import json, sys
from pathlib import Path
mf = json.load(open(Path(sys.argv[1]) / sys.argv[2]))
sys.exit(0 if sys.argv[3] in {c['id'] for c in mf.get('cases', [])} else 1)
" "${BENCH_DIR}" "${manifest}" "${DRY_CASE}"; then
            DRY_MANIFEST="${manifest}"
            break
        fi
    done
    if [ -z "${DRY_MANIFEST}" ]; then
        echo "run.sh: DRY RUN FAIL: case ${DRY_CASE} is in no manifest: ${MANIFESTS[*]}" >&2
        exit 1
    fi

    declare -A ARM_START ARM_END
    DRY_ARMS=("${CANDIDATE_ID}:${CANDIDATE_CONFIG_DIR}")
    [[ "${BENCH_ARMS}" == "both" ]] && DRY_ARMS=("gadfly-baseline-68c6c35:${BASELINE_CONFIG_DIR}" "${DRY_ARMS[@]}")
    for arm_info in "${DRY_ARMS[@]}"; do
        subj="${arm_info%%:*}"
        cfgdir="${arm_info##*:}"
        echo "--- dry run: ${subj} ---" >&2
        ARM_START[${subj}]="$(date +%s)"
        if ! CLAUDE_CONFIG_DIR="${cfgdir}" python3 "${HARNESS}/run_variance.py" \
                --subjects "${SUBJECTS_TMP}" \
                --subject "${subj}" \
                --runs 1 \
                --manifest "${DRY_MANIFEST}" \
                "${DRY_CASE_ARGS[@]}"; then
            echo "run.sh: DRY RUN FAIL: run_variance.py failed for ${subj}" >&2
            exit 1
        fi
        ARM_END[${subj}]="$(date +%s)"
    done

    verify_dry_run() {
        local subject_id="$1"
        local expected_skill_marker="$2"
        local overlay_check="$3"
        local plugin_root="${4:-}"

        local run_md="${VARIANCE_WS}/${subject_id}/${DRY_CASE}/delegated/run-1.md"
        if [ ! -f "${run_md}" ]; then
            echo "run.sh: DRY RUN FAIL: no output at ${run_md}" >&2
            return 1
        fi

        # Evidence no prompt contains: a Skill tool_use in this arm's launcher runs, or for a
        # slash-command prompt, which makes no Skill call, a tool call under the plugin root.
        local root_args=()
        [ -n "${plugin_root}" ] && root_args=(--plugin-root "${plugin_root}")
        if ! python3 "${SCRIPT_DIR}/skill_call.py" --runs-dir "${GADFLY_BENCH_RUNS}" --since "${ARM_START[${subject_id}]}" \
                --until "$(( ${ARM_END[${subject_id}]} + 5 ))" --skill "${expected_skill_marker}" \
                "${root_args[@]}" >/dev/null; then
            # Check whether the run used the default config dir
            local run_json="${run_md%.md}.json"
            local run_config
            run_config="$(python3 -c "import json,sys; r=json.load(open(sys.argv[1])); print(r.get('config',''))" "${run_json}" 2>/dev/null || echo "")"
            local primary_real
            primary_real="$(realpath "${HOME}/.claude" 2>/dev/null || echo "${HOME}/.claude")"
            if [ "${run_config}" = "${primary_real}" ] || [ "${run_config}" = "${HOME}/.claude" ]; then
                echo "run.sh: DRY RUN FAIL: ${subject_id} ran with the default config folder." >&2
                echo "  bench/launch.py dropped CLAUDE_CONFIG_DIR. It MUST pass the environment through." >&2
            else
                echo "run.sh: DRY RUN FAIL: ${subject_id} did not load the expected skill." >&2
                echo "  No Skill call to '${expected_skill_marker}' in the launcher run events for this arm." >&2
                echo "  Config dir was: ${run_config}" >&2
                echo "  The plugin likely was not installed in that folder." >&2
                echo "  Run an interactive Claude Code session with:" >&2
                echo "    CLAUDE_CONFIG_DIR=${CANDIDATE_CONFIG_DIR} claude" >&2
                echo "  then: /plugin marketplace add ${GADFLY_DIR}" >&2
                echo "  then: /plugin install gadfly@gadfly" >&2
                echo "  Then re-run bench/run.sh --dry-run." >&2
            fi
            return 1
        fi

        if [ "${overlay_check}" = "1" ]; then
            if ! grep -qiE "overlay:" "${run_md}"; then
                echo "run.sh: DRY RUN FAIL: candidate output names no overlay ('overlay:')." >&2
                echo "  Only the new gadfly skill writes this. Check the plugin loaded correctly." >&2
                return 1
            fi
        fi

        echo "DRY RUN OK: ${subject_id}" >&2
        return 0
    }

    if [[ "${BENCH_ARMS}" == "both" ]]; then
        verify_dry_run "gadfly-baseline-68c6c35" "gadfly-review-local" "0" || exit 1
    fi
    verify_dry_run "${CANDIDATE_ID}" "gadfly:gadfly-review-local" "1" "${GADFLY_DIR}" || exit 1

    echo "=== DRY RUN PASSED ===" >&2
    exit 0
fi

# ---------------------------------------------------------------------------
# Full run: dry run first, then all cases
# ---------------------------------------------------------------------------
echo "Running dry run before full sweep..." >&2
"${BASH_SOURCE[0]}" --dry-run || {
    echo "run.sh: dry run failed — aborting full run." >&2
    exit 1
}

echo "=== FULL RUN ===" >&2
if [[ "${BENCH_ARMS}" == "both" ]]; then
    run_one_arm "gadfly-baseline-68c6c35" "${BASELINE_CONFIG_DIR}" 3
fi
run_one_arm "${CANDIDATE_ID}" "${CANDIDATE_CONFIG_DIR}" 3

# ---------------------------------------------------------------------------
# Export, judge, and score
# ---------------------------------------------------------------------------
echo "=== EXPORT ===" >&2
python3 "${SCRIPT_DIR}/export.py" \
    --bench-dir "${BENCH_DIR}" \
    --gadfly-dir "${GADFLY_DIR}" \
    --label "${RUN_LABEL}" \
    --candidate-id "${CANDIDATE_ID}" \
    --cases "${CASES_FILE}"

# Judge through the Anthropic API (requires JUDGE_ANTHROPIC_API_KEY). The judge
# model is Claude, billed per token, so it runs only on an explicit --judge.
if [[ -z "${RUN_JUDGE:-}" ]]; then
    echo "=== STOPPED BEFORE THE JUDGE ===" >&2
    echo "The judge calls Claude through the Anthropic API, billed per token. Run it only on the engineer's decision," >&2
    echo "with JUDGE_ANTHROPIC_API_KEY set in the shell (read -rs JUDGE_ANTHROPIC_API_KEY && export JUDGE_ANTHROPIC_API_KEY):" >&2
    echo "  cd ${BENCH_DIR} && uv run --with openai python ${HARNESS}/crb_judge.py --label ${RUN_LABEL} --transport anthropic" >&2
    echo "Then rerun with --judge, or run bench/pass_rule.py on the judge's results." >&2
    exit 0
fi
# crb_judge.py --label reads from bench crb-run workspace.
echo "=== JUDGE ===" >&2
if [[ -z "${_JUDGE_KEY}" ]]; then
    echo "run.sh: --judge needs JUDGE_ANTHROPIC_API_KEY in the shell. Set it with: read -rs JUDGE_ANTHROPIC_API_KEY && export JUDGE_ANTHROPIC_API_KEY" >&2
    exit 1
fi
echo "Command: uv run --with openai python ${HARNESS}/crb_judge.py --label ${RUN_LABEL} --transport anthropic" >&2
(cd "${BENCH_DIR}" && JUDGE_ANTHROPIC_API_KEY="${_JUDGE_KEY}" uv run --with openai python "${HARNESS}/crb_judge.py" \
    --label "${RUN_LABEL}" \
    --transport anthropic)

# Score by D5 rule.
echo "=== SCORE ===" >&2
JUDGE_SLUG="$(python3 -c "
import sys
sys.path.insert(0, '${HARNESS}')
import crb_judge, crb_score
model = crb_judge.MODEL
slug = model.replace('/', '_') + '-batched-anthropic'
print(slug)
")"
EVAL_DIR="${BENCH_DIR}/evals/.workspace/crb-run/${RUN_LABEL}/results/${JUDGE_SLUG}"

python3 "${SCRIPT_DIR}/pass_rule.py" \
    --eval-dir "${EVAL_DIR}" \
    --bench-dir "${BENCH_DIR}" \
    --candidate-id "${CANDIDATE_ID}" \
    --cases "${CASES_FILE}"

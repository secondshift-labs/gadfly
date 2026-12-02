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
#   - the agent image from `mise run bench:image`, and one login per config folder from
#     `mise run bench:login <role>` (see docs/bench/runbook.md). bench/launch.py runs each review in it.
#   - python3 3.12+ on PATH
#   - go on PATH, at the version in go.mod. `mise run bench` supplies it. An arm whose skills are
#     stubs loads each guide from a gadfly that this script builds from that arm's plugin folder.
#   - the bench copy from `mise run bench:fetch`, prepared once with `mise run bench:prepare`
#
# Environment (all optional):
#   BASELINE_CONFIG_DIR   config dir for the baseline arm
#                         (default: ${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/baseline)
#   CANDIDATE_CONFIG_DIR  config dir for the candidate arm
#                         (default: ${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/candidate)
#   JUDGE_CONFIG_DIR      config dir for the judge, which holds a login and no plugin
#                         (default: ${XDG_STATE_HOME:-~/.local/state}/gadfly-bench/judge)
#   BENCH_DIR             path to bench copy
#                         (default: the bench folder of the copy bench/source.json pins)
#   BASELINE_AGENTS_REPO  git repository that holds the baseline's agents
#                         (default: ~/.dotagents)
#   BASELINE_AGENTS_REV   the commit in it to copy them from (default: 68c6c35)
#   BENCH_WORKERS         runs in parallel within an arm (default: 2). More
#                         workers cost no more quota, only reach a usage cap sooner.
#   BENCH_MODEL           model for every run, as vendor/model (read by
#                         run_variance.py, default anthropic/claude-opus-5-5).
#                         When set, the candidate ID gains _<vendor>_<model>,
#                         and BENCH_ARMS MUST be candidate.
#   BENCH_ARMS            both (default), candidate or baseline. candidate skips
#                         the baseline arm in the dry run and the full run. The
#                         export still reads the baseline's stored runs. baseline
#                         builds or extends one baseline subject and does not judge.
#   BENCH_BASELINE_ID     the subject that BENCH_ARMS=baseline builds (default: the
#                         pointer in bench/subjects.json). A baseline's dry run goes
#                         to <id>-dryrun, so it never rewrites a stored run.
#   BENCH_CANDIDATE_REV   a commit of this checkout for the candidate arm, loaded from
#                         a git archive of it. The candidate ID and the ledger row's
#                         commit name it. Default: the checkout's HEAD.
#   BENCH_PROMPT          single (default) or team. team asks the candidate for
#                         a multi-agent review and adds _team to its ID.
#   BENCH_CASES           a cases file that replaces bench/cases.txt for the dry
#                         run, the full run and the export. Every case in it MUST
#                         be in bench/cases.txt.
#   BENCH_RERUN           the label of a judged gate whose lost-findings check asked
#                         for a rerun. Runs the candidate's runs 4 to 6 of the
#                         BENCH_CASES cases, with no dry run, and scores them with
#                         pass_rule.py --rerun-eval-dir. Needs BENCH_ARMS=candidate.
#   BENCH_GO              the go program that builds an arm's gadfly (default: go).
#   BENCH_IMAGE           an agent image, such as gadfly-bench:<commit> from
#                         `mise run bench:image`. When set, bench/launch.py runs each
#                         review and judge call in its own container of that image,
#                         and the ledger row records the image ID. `mise run bench`
#                         sets it.
#   BENCH_HOST            1 runs the reviews on the host without BENCH_IMAGE. A host
#                         run sees the whole machine, and its runs share subject IDs
#                         with container runs.
#   BENCH_QUOTA_STOP      a fraction in (0, 1]. Stop the runs when a fresh weekly
#                         utilization reading reaches it, list the missing runs,
#                         print the command that resumes them, and exit 3.
#   BENCH_MIN_FREE_GB     the free GB a full run needs on the workspace's volume, in
#                         place of the estimate: a sandbox per run it will clone, plus
#                         a 2 GB margin. 0 skips the check. A dry run makes no check.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ORIG_ARGS=("$@")
GADFLY_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"

BENCH_DIR="${BENCH_DIR:-$(python3 "${SCRIPT_DIR}/fetch.py" --print-dir)/bench}"
STATE_ROOT="${XDG_STATE_HOME:-${HOME}/.local/state}/gadfly-bench"
BASELINE_CONFIG_DIR="${BASELINE_CONFIG_DIR:-${STATE_ROOT}/baseline}"
CANDIDATE_CONFIG_DIR="${CANDIDATE_CONFIG_DIR:-${STATE_ROOT}/candidate}"
JUDGE_CONFIG_DIR="${JUDGE_CONFIG_DIR:-${STATE_ROOT}/judge}"
BENCH_WORKERS="${BENCH_WORKERS:-2}"
# The harness launches each review through BENCH_LAUNCHER. bench/launch.py runs Claude Code
# and keeps its own run store.
export BENCH_LAUNCHER="${SCRIPT_DIR}/launch.py"
# The judge runs on the subscription through `launch.py ask`, in its own config folder, which
# holds a login and no plugin. The model is pinned: scores from another judge model are
# a different series, so this MUST NOT be overridable from the environment.
JUDGE_MODEL="claude-opus-4-5-20251101"
export GADFLY_BENCH_RUNS="${GADFLY_BENCH_RUNS:-${STATE_ROOT}/runs}"
if ! [[ "${BENCH_WORKERS}" =~ ^[1-9][0-9]*$ ]]; then
    echo "run.sh: BENCH_WORKERS must be a positive whole number, got '${BENCH_WORKERS}'" >&2
    exit 2
fi
BENCH_ARMS="${BENCH_ARMS:-both}"
case "${BENCH_ARMS}" in
    both|candidate|baseline) ;;
    *) echo "run.sh: BENCH_ARMS must be both, candidate or baseline, got '${BENCH_ARMS}'" >&2; exit 2 ;;
esac
BENCH_PROMPT="${BENCH_PROMPT:-single}"
case "${BENCH_PROMPT}" in
    single|team) ;;
    *) echo "run.sh: BENCH_PROMPT must be single or team, got '${BENCH_PROMPT}'" >&2; exit 2 ;;
esac
# The team prompt changes only the candidate's prompt and ID, so a baseline build would ignore it.
if [[ "${BENCH_PROMPT}" == "team" && "${BENCH_ARMS}" == "baseline" ]]; then
    echo "run.sh: BENCH_PROMPT=team needs BENCH_ARMS=both or candidate, because it changes only the candidate" >&2
    exit 2
fi
if [[ -n "${BENCH_BASELINE_ID:-}" && "${BENCH_ARMS}" != "baseline" ]]; then
    echo "run.sh: BENCH_BASELINE_ID needs BENCH_ARMS=baseline; a gate always scores against the pointer" >&2
    exit 2
fi
if [[ -n "${BENCH_QUOTA_STOP:-}" ]] && { ! [[ "${BENCH_QUOTA_STOP}" =~ ^(0?\.[0-9]+|1(\.0+)?)$ ]] \
        || [[ "${BENCH_QUOTA_STOP}" =~ ^0?\.0+$ ]]; }; then
    echo "run.sh: BENCH_QUOTA_STOP must be a fraction above 0 and at most 1, such as 0.85, got '${BENCH_QUOTA_STOP}'" >&2
    exit 2
fi
if [[ -n "${BENCH_MIN_FREE_GB:-}" ]] && ! [[ "${BENCH_MIN_FREE_GB}" =~ ^[0-9]+(\.[0-9]+)?$ ]]; then
    echo "run.sh: BENCH_MIN_FREE_GB must be a number of GB, such as 40, or 0 to skip the free-space check, got '${BENCH_MIN_FREE_GB}'" >&2
    exit 2
fi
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
if [[ -n "${BENCH_CASES:-}" ]]; then
    if [[ ! -f "${BENCH_CASES}" ]]; then
        echo "run.sh: BENCH_CASES names no file: ${BENCH_CASES}" >&2
        exit 2
    fi
    CASES_FILE="$(realpath "${BENCH_CASES}")"
    if ! grep -q '[^[:space:]]' "${CASES_FILE}"; then
        echo "run.sh: BENCH_CASES lists no case: ${CASES_FILE}" >&2
        exit 2
    fi
    # A case outside bench/cases.txt has no stored baseline runs to score against.
    unknown="$(grep -v '^[[:space:]]*$' "${CASES_FILE}" | grep -vxF -f "${SCRIPT_DIR}/cases.txt" | tr '\n' ' ' || true)"
    if [[ -n "${unknown}" ]]; then
        echo "run.sh: BENCH_CASES lists cases that are not in bench/cases.txt: ${unknown% }" >&2
        exit 2
    fi
fi
CAND_RUNS=3
if [[ -n "${BENCH_RERUN:-}" ]]; then
    if ! [[ "${BENCH_RERUN}" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]]; then
        echo "run.sh: BENCH_RERUN must be a judged label, such as gadfly-bench-20261112-110414, got '${BENCH_RERUN}'" >&2
        exit 2
    fi
    if [[ "${BENCH_ARMS}" != "candidate" ]]; then
        echo "run.sh: BENCH_RERUN needs BENCH_ARMS=candidate, because only the candidate reruns" >&2
        exit 2
    fi
    if [[ -z "${BENCH_CASES:-}" ]]; then
        echo "run.sh: BENCH_RERUN needs BENCH_CASES, the cases that lost a finding" >&2
        exit 2
    fi
    CAND_RUNS=6
fi

SUBJECTS_FILE="${SCRIPT_DIR}/subjects.json"
# subject_vars PREFIX ID WHAT: set PREFIX_ID, PREFIX_KIND, PREFIX_REV, PREFIX_SKILL,
# PREFIX_OVERLAY and PREFIX_FROM from one subjects.json entry. ID "baseline" reads the pointer,
# which bench/subjects.py resolves. PREFIX_FROM names the bench pass that a resolved entry comes
# from, and is empty for an entry written out. WHAT names the source of ID in an error. A bad
# entry exits 2 with the field named.
subject_vars() {
    local out
    out="$(python3 - "${SUBJECTS_FILE}" "${SCRIPT_DIR}" "${GADFLY_DIR}" "$@" <<'PYEOF'
import shlex, sys
path, script_dir, gadfly_dir, prefix, want, what = sys.argv[1:]
sys.path.insert(0, script_dir)
import subjects  # noqa: E402


def refuse(message):
    print(f"run.sh: subjects.json: {message}", file=sys.stderr)
    sys.exit(2)


data = subjects.load(path)
if want == "baseline":
    want = data.get("baseline")
    if not isinstance(want, str) or not want:
        refuse("has no baseline pointer")
try:
    # The value of the pointer goes to entry, which reads the release history once for the alias.
    entry = subjects.entry(data, want, gadfly_dir)
except subjects.Refused as e:
    refuse(str(e))
if entry is None:
    refuse(f"{what} {want!r} names no entry")
kind = entry.get("kind")
if kind not in ("skill-folder", "plugin-at-rev", "plugin-from-checkout"):
    refuse(f"{want}: kind must be skill-folder, plugin-at-rev or plugin-from-checkout, got {kind!r}")
rev = entry.get("rev") or ""
if kind == "plugin-at-rev" and not rev:
    refuse(f"{want}: kind plugin-at-rev needs a rev")
dry = entry.get("dry_run") or {}
if not dry.get("skill") or dry.get("overlay_check") not in (0, 1):
    refuse(f"{want}: dry_run needs a skill and an overlay_check of 0 or 1")
benched = subjects.describe(entry["benched"]) if "benched" in entry else ""
for name, value in (("ID", entry["id"]), ("KIND", kind), ("REV", rev), ("SKILL", dry["skill"]),
                    ("OVERLAY", dry["overlay_check"]), ("FROM", benched)):
    print(f"{prefix}_{name}={shlex.quote(str(value))}")
PYEOF
)" || exit $?
    eval "${out}"
}
# The pointer reads the release tags and bench/passes.txt, so it resolves only after --help and
# --print-candidate-id, which never use it. Here a named baseline is only checked, without git, to
# name a written entry, the alias or a resolved ID. It resolves with the pointer.
if [[ -n "${BENCH_BASELINE_ID:-}" ]]; then
    python3 - "${SUBJECTS_FILE}" "${SCRIPT_DIR}" "${BENCH_BASELINE_ID}" <<'PYEOF' || exit $?
import sys
path, script_dir, want = sys.argv[1:]
sys.path.insert(0, script_dir)
import subjects  # noqa: E402
if not subjects.may_name(subjects.load(path), want):
    print(f"run.sh: subjects.json: BENCH_BASELINE_ID {want!r} names no entry", file=sys.stderr)
    sys.exit(2)
PYEOF
fi
subject_vars CANDIDATE gadfly-candidate "the candidate template"

DRY_RUN=0
PRINT_ID=0

usage() {
    cat <<'EOF'
bench/run.sh [--dry-run] [--judge] [--help]

Run the gadfly regression check on the CRB bench.

  --dry-run   Run one case per arm, verify skill loading, then stop.
              The full run proceeds only after a passing dry run.
  --judge     After the runs and the export, also run the judge and the
              pass rule. The judge runs Claude Opus 4.5 through claude -p
              on the subscription, so it spends weekly quota. Without this
              flag, run.sh stops after the export and prints the judge and
              score commands.
  --print-candidate-id
              Check the environment, print the candidate ID, and exit.
  --help      Print this message and exit.

Reads cases from bench/cases.txt (16 cases), or from the file BENCH_CASES names.
With BENCH_RERUN set, runs the candidate's runs 4 to 6 of a lost finding's case.
With BENCH_QUOTA_STOP set, stops at that weekly utilization and exits 3.
Before a full run, exits 2 when the workspace's volume has less free space than the
run's sandboxes need. BENCH_MIN_FREE_GB sets that threshold, and 0 skips the check.
With BENCH_ARMS=baseline, builds or extends one baseline subject, and prints the
commands that export, judge and score it instead of running them.
Writes run outputs to the bench variance workspace.
Writes benchmark_data.json under the bench crb-run workspace.
The judge step (--judge only) runs in the judge config folder.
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
if [[ -n "${RUN_JUDGE:-}" && "${BENCH_ARMS}" == "baseline" ]]; then
    echo "run.sh: BENCH_ARMS=baseline does not judge; it prints the export, judge and score commands" >&2
    exit 2
fi

CANDIDATE_REV=""
if [[ -n "${BENCH_CANDIDATE_REV:-}" ]]; then
    if [[ "${BENCH_ARMS}" == "baseline" ]]; then
        echo "run.sh: BENCH_CANDIDATE_REV needs BENCH_ARMS=both or candidate, because it changes only the candidate" >&2
        exit 2
    fi
    if ! CANDIDATE_REV="$(git -C "${GADFLY_DIR}" rev-parse --verify --quiet "${BENCH_CANDIDATE_REV}^{commit}")"; then
        echo "run.sh: BENCH_CANDIDATE_REV names no commit of ${GADFLY_DIR}: ${BENCH_CANDIDATE_REV}" >&2
        exit 2
    fi
fi
# The candidate subject is keyed by its commit, model, and prompt, so
# --skip-complete never reuses a run of another configuration. Neither part of
# a model name can hold _, so _ separates the fields and no two IDs collide.
CANDIDATE_ID="gadfly-candidate-$(git -C "${GADFLY_DIR}" rev-parse --short=12 "${CANDIDATE_REV:-HEAD}")"
[[ -n "${MODEL_SLUG}" ]] && CANDIDATE_ID="${CANDIDATE_ID}_${MODEL_SLUG}"
[[ "${BENCH_PROMPT}" == "team" ]] && CANDIDATE_ID="${CANDIDATE_ID}_team"
if [ "${PRINT_ID}" = "1" ]; then
    echo "${CANDIDATE_ID}"
    exit 0
fi
# A rerun takes its baseline from its first label, below, and a candidate-only dry run runs no
# baseline, so neither resolves the pointer. A gate resolves it once, and only a full baseline build
# of a named subject reads the pointer apart from it, to name the subject to compare.
BASELINE_ID=""
BASELINE_FROM=""
POINTER_ID=""
if [[ -z "${BENCH_RERUN:-}" ]] && ! [[ "${BENCH_ARMS}" == "candidate" && "${DRY_RUN}" == "1" ]]; then
    if [[ -n "${BENCH_BASELINE_ID:-}" ]]; then
        subject_vars BASELINE "${BENCH_BASELINE_ID}" BENCH_BASELINE_ID
        if [[ "${DRY_RUN}" == "0" ]]; then
            subject_vars POINTER baseline baseline
        fi
    else
        subject_vars BASELINE baseline baseline
        POINTER_ID="${BASELINE_ID}"
    fi
fi

if [[ ! -d "${BENCH_DIR}" ]]; then
    echo "run.sh: no bench copy at ${BENCH_DIR}. Fetch it with: mise run bench:fetch" >&2
    exit 2
fi

# bench/clean.py takes this lock exclusive while it removes sandboxes, so it cannot remove one
# that a gate is about to use. A gate holds it shared, so a candidate gate and a baseline gate
# can run together. macOS has no flock(1), so Python locks the shell's fd 9, and the kernel
# drops the lock when the last process that holds fd 9 exits.
mkdir -p "${STATE_ROOT}"
exec 9>>"${STATE_ROOT}/bench.lock"
lock_rc=0
python3 "${SCRIPT_DIR}/lock.py" shared --fd 9 || lock_rc=$?
# The commands printed for a person to run take the same shared lock.
LOCKED="$(printf '%q ' python3 "${SCRIPT_DIR}/lock.py" shared --state-dir "${STATE_ROOT}" --)"
LOCKED="${LOCKED% }"
if (( lock_rc == 3 )); then
    echo "run.sh: mise run bench:clean is removing sandboxes. Start the gate again when it ends." >&2
    exit 2
elif (( lock_rc != 0 )); then
    echo "run.sh: could not take the shared lock on ${STATE_ROOT}/bench.lock" >&2
    exit 1
fi
if [[ -z "${BENCH_IMAGE:-}" && "${BENCH_HOST:-}" != "1" ]]; then
    echo "run.sh: set BENCH_IMAGE to run each review in a container, as mise run bench does." >&2
    echo "  A host run sees the whole machine and shares subject IDs with container runs." >&2
    echo "  To run on the host anyway, set BENCH_HOST=1." >&2
    exit 2
fi

IMAGE_ID=""
if [[ -n "${BENCH_IMAGE:-}" ]]; then
    if ! IMAGE_ID="$("${GADFLY_BENCH_DOCKER:-docker}" image inspect --format '{{.Id}}' "${BENCH_IMAGE}" 2>/dev/null)"; then
        echo "run.sh: BENCH_IMAGE names no local image: ${BENCH_IMAGE}. Build it with: mise run bench:image" >&2
        exit 2
    fi
    export BENCH_IMAGE
    echo "Each review and judge call runs in a container of ${BENCH_IMAGE} (${IMAGE_ID})." >&2
fi

# Never bill per token. The judge runs on the subscription and takes no key.
unset EVAL_ANTHROPIC_API_KEY JUDGE_ANTHROPIC_API_KEY
# The bench reviews with the default flavor alone. Each variable is set and empty, which turns the flavor off
# whatever a settings file says. An unset variable would let that file choose one.
export GADFLY_FLAVOR="" GADFLY_OVERLAY=""

if [[ -n "${BENCH_RERUN:-}" ]]; then
    FIRST_RESULTS="${BENCH_DIR}/evals/.workspace/crb-run/${BENCH_RERUN}/results"
    if [[ ! -f "${FIRST_RESULTS}/benchmark_data.json" ]]; then
        echo "run.sh: BENCH_RERUN names no judged label: there is no ${FIRST_RESULTS}/benchmark_data.json" >&2
        exit 2
    fi
    # A label of stored runs scores only with --store, and the rerun scores without it, so the score
    # would fail after the rerun spent its quota.
    if [[ "$(cat "${FIRST_RESULTS}/runs-from.txt" 2>/dev/null)" == "store" ]]; then
        echo "run.sh: the BENCH_RERUN label ${BENCH_RERUN} scored stored runs, and a rerun scores only workspace runs. Run a new gate instead." >&2
        exit 2
    fi
    # A rerun scores with the first label's baseline runs, so it takes that label's baseline from the
    # row its pass rule wrote, which names both arms. The pointer may have moved since.
    BASELINE_ID="$(python3 - "${FIRST_RESULTS%/results}/results-row.json" "${CANDIDATE_ID}" "${BENCH_RERUN}" <<'PYEOF'
import json, sys
path, candidate, label = sys.argv[1:]
try:
    row = json.load(open(path))
    baseline, judged = row["arms"]["baseline"]["subject"], row["arms"]["candidate"]["subject"]
except (OSError, ValueError, KeyError, TypeError) as e:
    print(f"run.sh: the BENCH_RERUN label {label} has no results-row.json that names both arms ({e}). "
          "Score it with pass_rule.py --json-out first.", file=sys.stderr)
    sys.exit(2)
verdict = row.get("verdict")
if verdict != "RERUN":
    print(f"run.sh: the BENCH_RERUN label {label} has the verdict {verdict}, and only a RERUN verdict asks "
          "for a rerun.", file=sys.stderr)
    sys.exit(2)
if judged != candidate:
    print(f"run.sh: the BENCH_RERUN label {label} judged the candidate {judged}, and this run is {candidate}. "
          "Run it from the commit of the first label, with its BENCH_MODEL and BENCH_PROMPT.", file=sys.stderr)
    sys.exit(2)
print(baseline)
PYEOF
)" || exit $?
    BASELINE_FROM="the baseline that ${BENCH_RERUN} was judged against"
fi
if [[ -n "${BASELINE_FROM}" ]]; then
    echo "run.sh: the baseline is ${BASELINE_ID}, ${BASELINE_FROM}" >&2
fi

# ---------------------------------------------------------------------------
# Guard: refuse the user's primary config dir
# ---------------------------------------------------------------------------
PRIMARY_CLAUDE="${HOME}/.claude"
primary_real="$(realpath "${PRIMARY_CLAUDE}" 2>/dev/null || echo "${PRIMARY_CLAUDE}")"

for dir in "${BASELINE_CONFIG_DIR}" "${CANDIDATE_CONFIG_DIR}" "${JUDGE_CONFIG_DIR}"; do
    dir_real="$(realpath "${dir}" 2>/dev/null || echo "${dir}")"
    if [ "${dir_real}" = "${primary_real}" ]; then
        echo "run.sh: ${dir} is the primary Claude config folder." >&2
        echo "  Set BASELINE_CONFIG_DIR / CANDIDATE_CONFIG_DIR / JUDGE_CONFIG_DIR to isolated folders." >&2
        exit 1
    fi
done

# ---------------------------------------------------------------------------
# Write each config folder's settings whole
# ---------------------------------------------------------------------------
BASELINE_AGENTS_REPO="${BASELINE_AGENTS_REPO:-${HOME}/.dotagents}"
BASELINE_AGENTS_REV="${BASELINE_AGENTS_REV:-68c6c35}"
config_build() {
    python3 "${SCRIPT_DIR}/config.py" build "$@"
}

# plugin_register ROLE ROOT: make the folder's plugin record name ROOT before any review reads it.
# A session loads gadfly from the folder that record names, not from settings.json, so a new rev
# needs this step. A host run has no image to run it in, so it keeps the hand install.
plugin_register() {
    [[ -n "${BENCH_IMAGE:-}" ]] || return 0
    local got
    got="$(BASELINE_CONFIG_DIR="${BASELINE_CONFIG_DIR}" CANDIDATE_CONFIG_DIR="${CANDIDATE_CONFIG_DIR}" \
        JUDGE_CONFIG_DIR="${JUDGE_CONFIG_DIR}" BENCH_BASELINE_ID="${BASELINE_ID}" \
        BENCH_CANDIDATE_REV="${CANDIDATE_REV}" "${SCRIPT_DIR}/login.sh" --plugin-only "$1")" || exit 1
    if [[ "${got}" != "$2" ]]; then
        echo "run.sh: login.sh registered ${got:-no folder} for the $1 arm, but the arm mounts $2" >&2
        exit 1
    fi
}

BASELINE_PLUGIN_ROOT=""
if [[ "${BENCH_ARMS}" != "candidate" ]]; then
    case "${BASELINE_KIND}" in
        skill-folder)
            # TODO(verify): confirm which three agents gadfly-review-local needs at this
            # commit. reviewer.md is required. verifier.md and codebase-reviewer.md are
            # included as the most likely other two; remove any that cause preflight errors.
            AGENTS_SRC="${STATE_ROOT}/baseline-agents-${BASELINE_AGENTS_REV}"
            mkdir -p "${AGENTS_SRC}"
            for agent in reviewer verifier codebase-reviewer; do
                dest="${AGENTS_SRC}/${agent}.md"
                # A failed or empty copy stops the run. Otherwise the baseline arm runs without its agents.
                if ! git -C "${BASELINE_AGENTS_REPO}" show "${BASELINE_AGENTS_REV}:agents/${agent}.md" > "${dest}.tmp" \
                    || [[ ! -s "${dest}.tmp" ]]; then
                    rm -f "${dest}.tmp" "${dest}"
                    echo "run.sh: cannot read ${BASELINE_AGENTS_REV}:agents/${agent}.md from ${BASELINE_AGENTS_REPO}, or it is empty." >&2
                    echo "  Set BASELINE_AGENTS_REPO to a clone that holds commit ${BASELINE_AGENTS_REV}." >&2
                    exit 2
                fi
                mv "${dest}.tmp" "${dest}"
            done
            config_build --dir "${BASELINE_CONFIG_DIR}" --kind skill-folder --agents-from "${AGENTS_SRC}"
            ;;
        plugin-at-rev)
            BASELINE_PLUGIN_ROOT="$(python3 "${SCRIPT_DIR}/config.py" export-rev --rev "${BASELINE_REV}" \
                --gadfly-dir "${GADFLY_DIR}" --out-root "${STATE_ROOT}/rev-src")"
            config_build --dir "${BASELINE_CONFIG_DIR}" --kind plugin-at-rev --plugin-root "${BASELINE_PLUGIN_ROOT}"
            plugin_register baseline "${BASELINE_PLUGIN_ROOT}"
            ;;
        plugin-from-checkout)
            BASELINE_PLUGIN_ROOT="${GADFLY_DIR}"
            config_build --dir "${BASELINE_CONFIG_DIR}" --kind plugin-from-checkout --plugin-root "${GADFLY_DIR}"
            plugin_register baseline "${BASELINE_PLUGIN_ROOT}"
            ;;
    esac
fi
CANDIDATE_PLUGIN_ROOT="${GADFLY_DIR}"
if [[ "${BENCH_ARMS}" != "baseline" ]]; then
    if [[ -n "${CANDIDATE_REV}" ]]; then
        CANDIDATE_PLUGIN_ROOT="$(python3 "${SCRIPT_DIR}/config.py" export-rev --rev "${CANDIDATE_REV}" \
            --gadfly-dir "${GADFLY_DIR}" --out-root "${STATE_ROOT}/rev-src")"
        config_build --dir "${CANDIDATE_CONFIG_DIR}" --kind plugin-at-rev --plugin-root "${CANDIDATE_PLUGIN_ROOT}"
    else
        config_build --dir "${CANDIDATE_CONFIG_DIR}" --kind plugin-from-checkout --plugin-root "${GADFLY_DIR}"
    fi
    plugin_register candidate "${CANDIDATE_PLUGIN_ROOT}"
fi
config_build --dir "${JUDGE_CONFIG_DIR}" --kind judge

# plugin_root SUBJECT: the folder that subject's arm loads gadfly from, or nothing. A container
# mounts only this folder of the host's plugins, so the arm's settings cannot widen what it sees.
plugin_root() {
    if [[ "$1" == "${CANDIDATE_ID}" ]]; then
        echo "${CANDIDATE_PLUGIN_ROOT}"
    else
        echo "${BASELINE_PLUGIN_ROOT}"
    fi
}

# ---------------------------------------------------------------------------
# Build temp subjects.json with absolute paths
# ---------------------------------------------------------------------------
if [[ -n "$(git -C "${GADFLY_DIR}" status --porcelain --untracked-files=all)" ]]; then
    echo "run.sh: the gadfly checkout has uncommitted or untracked files; commit or remove them first, because the candidate is keyed by its commit and the skills discover files by listing folders." >&2
    exit 1
fi

# An arm whose skills are stubs loads each guide from the gadfly on PATH, so it gets the gadfly of its own
# plugin folder. An arm with an older plugin, or with a skill folder, needs none.
# shellcheck source=bench/gadfly_bin.sh
source "${SCRIPT_DIR}/gadfly_bin.sh"
BASELINE_GADFLY_BIN=""
BASELINE_GUIDE_LINE=""
CANDIDATE_GADFLY_BIN=""
CANDIDATE_GUIDE_LINE=""
if [[ "${BENCH_ARMS}" != "candidate" ]] && needs_gadfly "${BASELINE_PLUGIN_ROOT}"; then
    BASELINE_GADFLY_BIN="$(build_gadfly "${BASELINE_PLUGIN_ROOT}")" || exit 1
    BASELINE_GUIDE_LINE="$(guide_line "${BASELINE_PLUGIN_ROOT}")"
fi
if [[ "${BENCH_ARMS}" != "baseline" ]] && needs_gadfly "${CANDIDATE_PLUGIN_ROOT}"; then
    CANDIDATE_GADFLY_BIN="$(build_gadfly "${CANDIDATE_PLUGIN_ROOT}")" || exit 1
    CANDIDATE_GUIDE_LINE="$(guide_line "${CANDIDATE_PLUGIN_ROOT}")"
fi

# gadfly_bin SUBJECT: the folder that holds the gadfly of that subject's arm, or nothing. bench/launch.py
# reads it from BENCH_GADFLY_BIN, as it reads the plugin folder from BENCH_PLUGIN_ROOT.
gadfly_bin() {
    if [[ "$1" == "${CANDIDATE_ID}" ]]; then
        echo "${CANDIDATE_GADFLY_BIN}"
    else
        echo "${BASELINE_GADFLY_BIN}"
    fi
}

SUBJECTS_TMP="$(mktemp "${TMPDIR:-/tmp}/gadfly-bench-subjects.XXXXXX")"
QUOTA_DIR=""
WATCH_PID=""
# Under set -e a failing command here would replace the exit status, such as the 3 of a quota stop.
cleanup() {
    # A failure before the quota watch is defined has no watch to stop.
    if declare -F stop_quota_watch >/dev/null; then
        stop_quota_watch
    fi
    rm -f "${SUBJECTS_TMP}"
    if [[ -n "${QUOTA_DIR}" ]]; then
        rm -rf "${QUOTA_DIR}"
    fi
}
trap cleanup EXIT

python3 - "${SCRIPT_DIR}/subjects.json" "${GADFLY_DIR}" "${BENCH_DIR}" "${SUBJECTS_TMP}" "${CANDIDATE_ID}" \
    "${BENCH_PROMPT}" "${BASELINE_ID}" "${SCRIPT_DIR}" "${BENCH_ARMS}" <<'PYEOF'
import json, sys
src, gadfly_dir, bench_dir, out, candidate_id, prompt_mode, baseline_id, script_dir, arms = sys.argv[1:]
sys.path.insert(0, script_dir)
import subjects  # noqa: E402
data = subjects.load(src)
# The harness finds a subject by its ID, so the benched baseline goes in under its resolved ID,
# and the template, which no run uses, stays out.
# A candidate-only gate, a rerun among them, runs no baseline, so it needs no baseline entry.
base = subjects.entry(data, baseline_id, gadfly_dir) if arms != "candidate" else None
data["subjects"] = [s for s in data["subjects"] if s.get("id") not in (subjects.LATEST, baseline_id)]
if base is not None:
    data["subjects"].append(base)
    # A baseline build's dry run goes to a scratch subject, so it never rewrites a stored run.
    data["subjects"].append({**base, "id": f"{baseline_id}-dryrun"})
# The pointer, kinds, revs, dry-run checks and pass are run.sh's, so the harness gets the entries without them.
data.pop("baseline", None)
for s in data["subjects"]:
    for key in ("kind", "rev", "dry_run", "benched"):
        s.pop(key, None)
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
CASES=()
CASE_ARGS=()
# A last line without a newline still names a case.
while read -r c || [[ -n "${c}" ]]; do
    [[ -z "${c}" ]] && continue
    CASES+=("${c}")
    CASE_ARGS+=(--case "${c}")
done < "${CASES_FILE}"

# The export reads the CRB clone after the whole sweep, so a missing clone or checkout stops here.
UNPREPARED=()
[[ -d "${BENCH_DIR}/evals/.workspace/crb/.git" ]] || UNPREPARED+=("the CRB clone")
for c in "${CASES[@]}"; do
    [[ -e "${BENCH_DIR}/evals/corpus/checkouts/${c}/.git" ]] || UNPREPARED+=("${c}")
done
if (( ${#UNPREPARED[@]} )); then
    echo "run.sh: ${BENCH_DIR} lacks ${UNPREPARED[*]}. Build them with:" >&2
    echo "  mise run bench:prepare --cases ${CASES_FILE}" >&2
    exit 2
fi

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
# manifest_holds MANIFEST CASE...: whether the manifest holds any of the cases. run_variance.py
# exits non-zero when none of its --case ids is in the manifest.
manifest_holds() {
    python3 -c '
import json, sys
from pathlib import Path
ids = {c["id"] for c in json.loads(Path(sys.argv[1]).read_text()).get("cases", [])}
sys.exit(0 if ids & set(sys.argv[2:]) else 1)
' "${BENCH_DIR}/$1" "${@:2}"
}

run_one_arm() {
    local subject_id="$1"
    local config_dir="$2"
    local runs="$3"
    local rc

    echo "=== arm: ${subject_id} (config: ${config_dir}) ===" >&2

    for manifest in "${MANIFESTS[@]}"; do
        if ! manifest_holds "${manifest}" "${CASES[@]}"; then
            echo "--- manifest: ${manifest}: none of the listed cases, skipped ---" >&2
            continue
        fi
        quota_stopped && report_quota_stop "${runs}" "${CASES[@]}"
        echo "--- manifest: ${manifest} ---" >&2
        rc=0
        CLAUDE_CONFIG_DIR="${config_dir}" BENCH_PLUGIN_ROOT="$(plugin_root "${subject_id}")" BENCH_GADFLY_BIN="$(gadfly_bin "${subject_id}")" \
            python3 "${HARNESS}/run_variance.py" \
            --subjects "${SUBJECTS_TMP}" \
            --subject "${subject_id}" \
            --runs "${runs}" \
            --workers "${BENCH_WORKERS}" \
            --manifest "${manifest}" \
            --skip-complete \
            "${CASE_ARGS[@]}" || rc=$?
        if (( rc != 0 )); then
            quota_stopped && report_quota_stop "${runs}" "${CASES[@]}"
            exit "${rc}"
        fi
    done
}

# ---------------------------------------------------------------------------
# Quota stop (BENCH_QUOTA_STOP)
# ---------------------------------------------------------------------------
ARM_SUBJECTS=("${CANDIDATE_ID}")
[[ "${BENCH_ARMS}" == "both" ]] && ARM_SUBJECTS=("${BASELINE_ID}" "${ARM_SUBJECTS[@]}")
[[ "${BENCH_ARMS}" == "baseline" ]] && ARM_SUBJECTS=("${BASELINE_ID}")

# run_alive PID: whether PID runs and is not a zombie. A killed run stays a zombie until its parent reaps it, and a
# parent that reads the run's output to the end reaps it only once this watch, which holds that output, exits.
# A sandbox can refuse ps, and a refused probe says nothing about the run, so the run then counts as alive.
run_alive() {
    local state
    kill -0 "$1" 2>/dev/null || return 1
    state="$(ps -o stat= -p "$1" 2>/dev/null)" || return 0
    [[ "${state}" != *Z* ]]
}

# stop_runs PID: stop the harness that PID started, and the launchers it started. The harness is
# frozen first, so it starts no new launcher while they are stopped. Each launcher stops its
# review when it gets SIGTERM.
stop_runs() {
    local rv
    for rv in $(pgrep -P "$1" -f run_variance.py || true); do
        kill -STOP "${rv}" 2>/dev/null || continue
        pkill -TERM -P "${rv}" 2>/dev/null || true
        kill -TERM "${rv}" 2>/dev/null || true
        kill -CONT "${rv}" 2>/dev/null || true
    done
}

start_quota_watch() {
    [[ -z "${BENCH_QUOTA_STOP:-}" ]] && return 0
    QUOTA_DIR="$(mktemp -d "${TMPDIR:-/tmp}/gadfly-bench-quota.XXXXXX")"
    local main_pid=$$
    echo "Quota stop at weekly ${BENCH_QUOTA_STOP}, read from ${GADFLY_BENCH_RUNS}" >&2
    (
        trap - EXIT
        # A run killed outright, such as by SIGKILL, never stops this watch, so the watch ends with it.
        while run_alive "${main_pid}"; do
            if reading="$(python3 "${SCRIPT_DIR}/quota.py" check --runs-dir "${GADFLY_BENCH_RUNS}" \
                    --limit "${BENCH_QUOTA_STOP}")"; then
                echo "${reading}" > "${QUOTA_DIR}/stopped"
                break
            fi
            sleep "${BENCH_QUOTA_POLL:-60}"
        done
        # Keep stopping: a harness that started just as the limit was read is stopped on the next pass.
        while [[ -f "${QUOTA_DIR}/stopped" ]] && run_alive "${main_pid}"; do
            stop_runs "${main_pid}"
            sleep "${BENCH_QUOTA_POLL:-60}"
        done
        # Only a run that is gone gets here, because a live run kills this watch first. Its cleanup never ran.
        rm -rf "${QUOTA_DIR}"
    ) &
    WATCH_PID=$!
}

stop_quota_watch() {
    if [[ -n "${WATCH_PID}" ]]; then
        kill "${WATCH_PID}" 2>/dev/null || true
    fi
    WATCH_PID=""
}

quota_stopped() {
    [[ -n "${QUOTA_DIR}" && -f "${QUOTA_DIR}/stopped" ]]
}

resume_command() {
    if [[ -n "${_BENCH_RESUME:-}" ]]; then
        echo "${_BENCH_RESUME}"
        return
    fi
    local parts=() v
    for v in BENCH_DIR BENCH_IMAGE BENCH_HOST BENCH_ARMS BENCH_BASELINE_ID BENCH_CANDIDATE_REV BENCH_MODEL BENCH_PROMPT \
             BENCH_WORKERS BENCH_QUOTA_STOP BENCH_MIN_FREE_GB BENCH_RERUN \
             BASELINE_CONFIG_DIR CANDIDATE_CONFIG_DIR JUDGE_CONFIG_DIR BASELINE_AGENTS_REPO BASELINE_AGENTS_REV; do
        [[ -n "${!v:-}" ]] && parts+=("${v}=$(printf '%q' "${!v}")")
    done
    [[ -n "${BENCH_CASES:-}" ]] && parts+=("BENCH_CASES=$(printf '%q' "${CASES_FILE}")")
    parts+=("$(printf '%q' "${SCRIPT_DIR}/run.sh")")
    (( ${#ORIG_ARGS[@]} )) && parts+=("${ORIG_ARGS[@]}")
    echo "${parts[*]}"
}

# report_quota_stop RUNS CASE...: say what is missing and how to resume, then exit 3.
report_quota_stop() {
    local runs="$1"
    shift
    local case_args=() subject_args=() c s
    for c in "$@"; do case_args+=(--case "${c}"); done
    for s in "${ARM_SUBJECTS[@]}"; do subject_args+=(--subject "${s}"); done
    echo "=== STOPPED AT THE QUOTA LIMIT ===" >&2
    echo "run.sh: $(cat "${QUOTA_DIR}/stopped")" >&2
    python3 "${SCRIPT_DIR}/quota.py" missing --bench-dir "${BENCH_DIR}" --runs "${runs}" \
        "${subject_args[@]}" "${case_args[@]}" >&2 || true
    echo "The runs are resumable. When the weekly window allows, run:" >&2
    echo "  $(resume_command)" >&2
    exit 3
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
        if manifest_holds "${manifest}" "${DRY_CASE}"; then
            DRY_MANIFEST="${manifest}"
            break
        fi
    done
    if [ -z "${DRY_MANIFEST}" ]; then
        echo "run.sh: DRY RUN FAIL: case ${DRY_CASE} is in no manifest: ${MANIFESTS[*]}" >&2
        exit 1
    fi

    start_quota_watch
    # Parallel arrays, not an associative one, because macOS ships bash 3.2.
    DRY_SUBJECTS=()
    DRY_STARTS=()
    DRY_ENDS=()
    DRY_ARMS=("${CANDIDATE_ID}:${CANDIDATE_CONFIG_DIR}")
    [[ "${BENCH_ARMS}" == "both" ]] && DRY_ARMS=("${BASELINE_ID}-dryrun:${BASELINE_CONFIG_DIR}" "${DRY_ARMS[@]}")
    [[ "${BENCH_ARMS}" == "baseline" ]] && DRY_ARMS=("${BASELINE_ID}-dryrun:${BASELINE_CONFIG_DIR}")
    for arm_info in "${DRY_ARMS[@]}"; do
        subj="${arm_info%%:*}"
        cfgdir="${arm_info##*:}"
        quota_stopped && report_quota_stop 1 "${DRY_CASE}"
        echo "--- dry run: ${subj} ---" >&2
        arm_start="$(date +%s)"
        if ! CLAUDE_CONFIG_DIR="${cfgdir}" BENCH_PLUGIN_ROOT="$(plugin_root "${subj}")" BENCH_GADFLY_BIN="$(gadfly_bin "${subj}")" \
                python3 "${HARNESS}/run_variance.py" \
                --subjects "${SUBJECTS_TMP}" \
                --subject "${subj}" \
                --runs 1 \
                --manifest "${DRY_MANIFEST}" \
                "${DRY_CASE_ARGS[@]}"; then
            quota_stopped && report_quota_stop 1 "${DRY_CASE}"
            echo "run.sh: DRY RUN FAIL: run_variance.py failed for ${subj}" >&2
            exit 1
        fi
        DRY_SUBJECTS+=("${subj}")
        DRY_STARTS+=("${arm_start}")
        DRY_ENDS+=("$(date +%s)")
    done

    # arm_window SUBJECT: print the start and end time of that subject's dry run.
    arm_window() {
        local i
        for i in "${!DRY_SUBJECTS[@]}"; do
            if [ "${DRY_SUBJECTS[$i]}" = "$1" ]; then
                echo "${DRY_STARTS[$i]} ${DRY_ENDS[$i]}"
                return 0
            fi
        done
        echo "run.sh: no dry-run window for $1" >&2
        return 1
    }

    verify_dry_run() {
        local subject_id="$1"
        local expected_skill_marker="$2"
        local overlay_check="$3"
        local config_dir="$4"
        local plugin_root="${5:-}"
        local guide_line="${6:-}"

        local run_md="${VARIANCE_WS}/${subject_id}/${DRY_CASE}/delegated/run-1.md"
        if [ ! -f "${run_md}" ]; then
            echo "run.sh: DRY RUN FAIL: no output at ${run_md}" >&2
            return 1
        fi

        # Evidence no prompt contains: a Skill tool_use in this arm's launcher runs, or for a
        # slash-command prompt, which makes no Skill call, a tool call under the plugin root.
        local root_args=() window since ended
        [ -n "${plugin_root}" ] && root_args=(--plugin-root "${plugin_root}")
        window="$(arm_window "${subject_id}")" || return 1
        since="${window% *}"
        ended="${window#* }"
        # bash 3.2 treats an empty array as unset under set -u, so it expands only when it has items.
        if ! python3 "${SCRIPT_DIR}/skill_call.py" --runs-dir "${GADFLY_BENCH_RUNS}" --since "${since}" \
                --until "$(( ended + 5 ))" --skill "${expected_skill_marker}" \
                ${root_args[@]+"${root_args[@]}"} >/dev/null; then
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
                if [ -n "${plugin_root}" ] && [ -n "${BENCH_IMAGE:-}" ]; then
                    local role=baseline
                    [ "${config_dir}" = "${CANDIDATE_CONFIG_DIR}" ] && role=candidate
                    echo "  The plugin record in ${config_dir} named ${plugin_root} before the review, so check" >&2
                    echo "  the init event's plugins in the run's events. If the folder lost its login: mise run bench:login ${role}" >&2
                elif [ -n "${plugin_root}" ]; then
                    echo "  The plugin record in ${config_dir} may name another folder. A host run does not register it." >&2
                    echo "  Run an interactive Claude Code session with:" >&2
                    echo "    CLAUDE_CONFIG_DIR=${config_dir} claude" >&2
                    echo "  then: /plugin marketplace add ${plugin_root}" >&2
                    echo "  then: /plugin install gadfly@gadfly" >&2
                else
                    echo "  The skill folder in the subject's install path did not load." >&2
                fi
                echo "  Then re-run bench/run.sh --dry-run." >&2
            fi
            return 1
        fi

        # The skill's file is a stub. The guide that the run followed MUST be the one that this arm's build of
        # gadfly printed, and the last line of that guide names the build.
        if [ -n "${guide_line}" ] && ! python3 "${SCRIPT_DIR}/skill_call.py" --runs-dir "${GADFLY_BENCH_RUNS}" \
                --since "${since}" --until "$(( ended + 5 ))" --skill "${expected_skill_marker}" \
                ${root_args[@]+"${root_args[@]}"} --guide-line "${guide_line}" >/dev/null; then
            echo "run.sh: DRY RUN FAIL: ${subject_id} did not read its guide from the gadfly that this run built." >&2
            echo "  No tool result in the run holds the line: ${guide_line}" >&2
            echo "  Either the run found no gadfly, and stopped at the skill's stub," >&2
            echo "  or another gadfly comes before $(gadfly_bin "${subject_id}") on the PATH of the agent's shell." >&2
            echo "  On the host, a shell profile that puts a folder with gadfly in front of PATH does the second." >&2
            return 1
        fi

        if [ "${overlay_check}" = "1" ]; then
            # The skill writes "flavor:", and the skill of a release before flavors writes "overlay:". One stored
            # run of 48 wrote "The overlay is not resolved", so the test is the word and not the line's form.
            if ! grep -qiwE "flavor|overlay" "${run_md}"; then
                echo "run.sh: DRY RUN FAIL: candidate output names no flavor and no overlay." >&2
                echo "  Only the new gadfly skill writes this. Check the plugin loaded correctly." >&2
                return 1
            fi
        fi

        echo "DRY RUN OK: ${subject_id}" >&2
        return 0
    }

    # An arm that fails has its run set aside. A later run with BENCH_RERUN starts with no dry run and skips the
    # runs that are stored, and pilot.sh reports a stored run with no check, so the run must not stay.
    reject_dry_run() {
        set_run_aside "${VARIANCE_WS}/$1/${DRY_CASE}/delegated" 1
        exit 1
    }
    if [[ "${BENCH_ARMS}" == "both" ]]; then
        verify_dry_run "${BASELINE_ID}-dryrun" "${BASELINE_SKILL}" "${BASELINE_OVERLAY}" "${BASELINE_CONFIG_DIR}" \
            "${BASELINE_PLUGIN_ROOT}" "${BASELINE_GUIDE_LINE}" || reject_dry_run "${BASELINE_ID}-dryrun"
    fi
    if [[ "${BENCH_ARMS}" == "baseline" ]]; then
        verify_dry_run "${BASELINE_ID}-dryrun" "${BASELINE_SKILL}" "${BASELINE_OVERLAY}" "${BASELINE_CONFIG_DIR}" \
            "${BASELINE_PLUGIN_ROOT}" "${BASELINE_GUIDE_LINE}" || reject_dry_run "${BASELINE_ID}-dryrun"
    else
        verify_dry_run "${CANDIDATE_ID}" "${CANDIDATE_SKILL}" "${CANDIDATE_OVERLAY}" "${CANDIDATE_CONFIG_DIR}" \
            "${CANDIDATE_PLUGIN_ROOT}" "${CANDIDATE_GUIDE_LINE}" || reject_dry_run "${CANDIDATE_ID}"
    fi

    echo "=== DRY RUN PASSED ===" >&2
    exit 0
fi

# ---------------------------------------------------------------------------
# Full run: dry run first, then all cases
# ---------------------------------------------------------------------------
# A disk that fills mid-sweep kills the reviews in flight, so the space is checked before the dry run spends quota.
DISK_ARGS=(--bench-dir "${BENCH_DIR}" --cases-file "${CASES_FILE}")
[[ "${BENCH_ARMS}" != "candidate" ]] && DISK_ARGS+=(--arm "${BASELINE_ID}=3")
[[ "${BENCH_ARMS}" != "baseline" ]] && DISK_ARGS+=(--arm "${CANDIDATE_ID}=${CAND_RUNS}")
if [[ -z "${BENCH_RERUN:-}" ]]; then
    [[ "${BENCH_ARMS}" != "candidate" ]] && DISK_ARGS+=(--dry-arm "${BASELINE_ID}-dryrun")
    [[ "${BENCH_ARMS}" != "baseline" ]] && DISK_ARGS+=(--dry-arm "${CANDIDATE_ID}")
fi
[[ -n "${BENCH_MIN_FREE_GB:-}" ]] && DISK_ARGS+=(--min-free-gb "${BENCH_MIN_FREE_GB}")
if ! disk_report="$(python3 "${SCRIPT_DIR}/disk.py" check "${DISK_ARGS[@]}")"; then
    echo "run.sh: ${disk_report:-the free-space check failed}" >&2
    exit 2
fi
echo "${disk_report}" >&2

if [[ -n "${BENCH_RERUN:-}" ]]; then
    # The first run of this commit already passed its dry run, and a dry run would redo run 1.
    echo "Rerun of ${BENCH_RERUN}: no dry run." >&2
else
    echo "Running dry run before full sweep..." >&2
    # A dry run stopped at the quota names this full run as the command to resume.
    dry_rc=0
    # The same bash runs the dry run, so a run started under bash 3.2 never switches shells.
    _BENCH_RESUME="$(resume_command)" "${BASH}" "${BASH_SOURCE[0]}" --dry-run || dry_rc=$?
    if (( dry_rc == 3 )); then
        exit 3
    elif (( dry_rc != 0 )); then
        echo "run.sh: dry run failed — aborting full run." >&2
        exit 1
    fi
fi

echo "=== FULL RUN ===" >&2
start_quota_watch
if [[ "${BENCH_ARMS}" != "candidate" ]]; then
    run_one_arm "${BASELINE_ID}" "${BASELINE_CONFIG_DIR}" 3
fi
if [[ "${BENCH_ARMS}" != "baseline" ]]; then
    run_one_arm "${CANDIDATE_ID}" "${CANDIDATE_CONFIG_DIR}" "${CAND_RUNS}"
fi
stop_quota_watch

if [[ "${BENCH_ARMS}" == "baseline" ]]; then
    compare="${BASELINE_ID}"
    [[ "${BASELINE_ID}" == "${POINTER_ID}" ]] && compare="<the subject to compare>"
    eval_dir="${BENCH_DIR}/evals/.workspace/crb-run/${RUN_LABEL}/results/${JUDGE_MODEL}-batched-cli"
    echo "=== BASELINE BUILT: ${BASELINE_ID} ===" >&2
    echo "run.sh does not judge a baseline build. To score it against another arm, export both:" >&2
    echo "  ${LOCKED} python3 ${SCRIPT_DIR}/export.py --bench-dir ${BENCH_DIR} --gadfly-dir ${GADFLY_DIR} --label ${RUN_LABEL} --baseline-id ${POINTER_ID} --candidate-id ${compare} --cases ${CASES_FILE}" >&2
    echo "Then judge them, which spends weekly quota:" >&2
    echo "  cd ${BENCH_DIR} && ${BENCH_IMAGE:+BENCH_IMAGE=${BENCH_IMAGE} }CLAUDE_CONFIG_DIR=${JUDGE_CONFIG_DIR} BENCH_LAUNCHER=${BENCH_LAUNCHER} GADFLY_BENCH_RUNS=${GADFLY_BENCH_RUNS} ${LOCKED} python3 ${HARNESS}/crb_judge.py --label ${RUN_LABEL} --transport cli --model ${JUDGE_MODEL}" >&2
    echo "Then score them:" >&2
    echo "  ${LOCKED} python3 ${SCRIPT_DIR}/pass_rule.py --eval-dir ${eval_dir} --cases ${CASES_FILE} --bench-dir ${BENCH_DIR} --baseline-id ${POINTER_ID} --candidate-id ${compare} --runs-dir ${GADFLY_BENCH_RUNS} --json-out ${BENCH_DIR}/evals/.workspace/crb-run/${RUN_LABEL}/results-row.json${IMAGE_ID:+ --image-id ${IMAGE_ID}}" >&2
    exit 0
fi

# ---------------------------------------------------------------------------
# Export, judge, and score
# ---------------------------------------------------------------------------
echo "=== EXPORT ===" >&2
python3 "${SCRIPT_DIR}/export.py" \
    --bench-dir "${BENCH_DIR}" \
    --gadfly-dir "${GADFLY_DIR}" \
    --label "${RUN_LABEL}" \
    --baseline-id "${BASELINE_ID}" \
    --candidate-id "${CANDIDATE_ID}" \
    --cases "${CASES_FILE}" \
    ${BENCH_RERUN:+--rerun}

# Score by the D5 rule. A rerun scores the first label's results with the rerun's
# runs 4 to 6 of each lost case, over the cases the first label exported.
set_score_args() {
    local eval_dir="$1"
    if [[ -n "${BENCH_RERUN:-}" ]]; then
        local first_cases="${BENCH_DIR}/evals/.workspace/crb-run/${RUN_LABEL}/results/first-cases.txt"
        mkdir -p "$(dirname "${first_cases}")"
        python3 -c '
import json, sys
keys = json.load(open(sys.argv[1]))
print("\n".join(k.rsplit("#", 1)[1] for k in keys))
' "${FIRST_RESULTS}/benchmark_data.json" > "${first_cases}"
        SCORE_ARGS=(--eval-dir "${FIRST_RESULTS}/${2}" --rerun-eval-dir "${eval_dir}" --cases "${first_cases}")
    else
        SCORE_ARGS=(--eval-dir "${eval_dir}" --cases "${CASES_FILE}")
    fi
    SCORE_ARGS+=(--bench-dir "${BENCH_DIR}" --baseline-id "${BASELINE_ID}" --candidate-id "${CANDIDATE_ID}"
                 --runs-dir "${GADFLY_BENCH_RUNS}" --gadfly-commit "$(git -C "${GADFLY_DIR}" rev-parse "${CANDIDATE_REV:-HEAD}")"
                 --json-out "${LABEL_DIR}/results-row.json")
    [[ -n "${IMAGE_ID}" ]] && SCORE_ARGS+=(--image-id "${IMAGE_ID}")
    return 0
}
LABEL_DIR="${BENCH_DIR}/evals/.workspace/crb-run/${RUN_LABEL}"
# The ledger row is recorded from main in its own commit, because run.sh refuses a dirty tree.
RECORD_CMD="python3 ${SCRIPT_DIR}/results.py record ${LABEL_DIR}"
# crb_judge.py names its output folder <model>-batched-<transport>.
JUDGE_SLUG="${JUDGE_MODEL}-batched-cli"
EVAL_DIR="${BENCH_DIR}/evals/.workspace/crb-run/${RUN_LABEL}/results/${JUDGE_SLUG}"
set_score_args "${EVAL_DIR}" "${JUDGE_SLUG}"

JUDGE_CMD=(python3 "${HARNESS}/crb_judge.py" --label "${RUN_LABEL}" --transport cli --model "${JUDGE_MODEL}")
JUDGE_ENV=(CLAUDE_CONFIG_DIR="${JUDGE_CONFIG_DIR}" BENCH_LAUNCHER="${BENCH_LAUNCHER}"
           GADFLY_BENCH_RUNS="${GADFLY_BENCH_RUNS}")
[[ -n "${BENCH_IMAGE:-}" ]] && JUDGE_ENV+=(BENCH_IMAGE="${BENCH_IMAGE}")
# The judge spends weekly quota, so it runs only on an explicit --judge.
if [[ -z "${RUN_JUDGE:-}" ]]; then
    echo "=== STOPPED BEFORE THE JUDGE ===" >&2
    echo "The judge runs ${JUDGE_MODEL} on the subscription and spends weekly quota. To judge this label:" >&2
    echo "  cd ${BENCH_DIR} && $(printf '%q ' "${JUDGE_ENV[@]}" python3 "${SCRIPT_DIR}/lock.py" shared \
        --state-dir "${STATE_ROOT}" -- "${JUDGE_CMD[@]}")" >&2
    echo "Then score it:" >&2
    echo "  ${LOCKED} python3 ${SCRIPT_DIR}/pass_rule.py ${SCORE_ARGS[*]}" >&2
    echo "Then, on main, record it in the ledger:" >&2
    echo "  ${RECORD_CMD}" >&2
    exit 0
fi
echo "=== JUDGE ===" >&2
echo "Command: $(printf '%q ' "${JUDGE_ENV[@]}" "${JUDGE_CMD[@]}")" >&2
(cd "${BENCH_DIR}" && env "${JUDGE_ENV[@]}" "${JUDGE_CMD[@]}")

echo "=== SCORE ===" >&2
score_rc=0
python3 "${SCRIPT_DIR}/pass_rule.py" "${SCORE_ARGS[@]}" || score_rc=$?
if [[ -f "${LABEL_DIR}/results-row.json" ]]; then
    echo "To record this run in the ledger, on main:" >&2
    echo "  ${RECORD_CMD}" >&2
fi
exit "${score_rc}"

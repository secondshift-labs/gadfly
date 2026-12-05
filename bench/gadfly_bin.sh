# shellcheck shell=bash
# Sourced by run.sh and pilot.sh, after they set GADFLY_DIR and STATE_ROOT. It holds what both scripts need
# since a skill's file became a stub: the binary that prints the guide, and what to do with a run that fails
# a check after its review.
#
# A stub loads the skill's guide from the gadfly on PATH, and an arm's guide MUST be the guide of that arm's
# own commit. So each arm whose plugin has stubs gets a gadfly that is built from its plugin folder: the
# checkout, or the export of a pinned rev. bench/launch.py puts that binary where the review finds it: first
# on PATH on the host, and at /usr/local/bin/gadfly in a container.
#
# A build is stamped with a version of its own, and the last line of a guide that it prints names that
# version. guide_line gives that line for the skill that the bench runs. `skill_call.py --guide-line` looks
# for it in a run's tool results, which is the proof that the run read this build's guide and no other.
#
# BENCH_GO names the go program (default: go). The tests of the two scripts set it to a stand-in.

# needs_gadfly ROOT: whether the plugin in ROOT has skills that load their guide from the binary.
needs_gadfly() {
    [[ -n "${1:-}" && -d "$1/skill-guides" ]]
}

# gadfly_stamp ROOT: the version that a build of ROOT carries. config.py export-rev names a pinned rev's
# folder by the first 12 characters of its commit, which is what the checkout's stamp holds too.
gadfly_stamp() {
    if [[ "$1" == "${GADFLY_DIR}" ]]; then
        echo "bench-$(git -C "${GADFLY_DIR}" rev-parse --short=12 HEAD)"
    else
        echo "bench-$(basename "$1")"
    fi
}

# guide_line ROOT: the last line of the guide that ROOT's build prints for the skill that the bench runs.
guide_line() {
    echo "<!-- end of the guide gadfly-review-local, from gadfly $(gadfly_stamp "$1") -->"
}

# build_gadfly ROOT: build ROOT's gadfly for where the reviews run, and print the folder that holds it.
# With BENCH_IMAGE the reviews run in a Linux container, so the build is for Linux and the image's
# architecture, and its folder says so.
build_gadfly() {
    local root="$1" dir arch
    local -a target=()
    dir="${STATE_ROOT}/bin/$(gadfly_stamp "${root}")"
    if [[ -n "${BENCH_IMAGE:-}" ]]; then
        if ! arch="$("${GADFLY_BENCH_DOCKER:-docker}" image inspect --format '{{.Architecture}}' "${BENCH_IMAGE}")" \
                || [[ -z "${arch}" ]]; then
            echo "bench: could not read the architecture of ${BENCH_IMAGE}, which the build of gadfly needs." >&2
            return 1
        fi
        target=(GOOS=linux GOARCH="${arch}")
        dir="${dir}-linux-${arch}"
    fi
    mkdir -p "${dir}"
    # bash 3.2 treats an empty array as unset under set -u, so it expands only when it has items.
    # An exported commit has no .git, so VCS stamping would read the repository of a parent folder, or fail on
    # one git refuses. The version comes from -ldflags instead.
    if ! (cd "${root}" && env CGO_ENABLED=0 ${target[@]+"${target[@]}"} "${BENCH_GO:-go}" build -buildvcs=false \
            -ldflags "-X github.com/secondshift-labs/gadfly/internal/cli.version=$(gadfly_stamp "${root}")" \
            -o "${dir}/gadfly" ./cmd/gadfly) >&2; then
        echo "bench: could not build gadfly from ${root}. That arm's skill loads its guide from that binary, so no review was started." >&2
        return 1
    fi
    echo "${dir}"
}

# set_run_aside <folder> <run number> renames a stored run's two files, so that the harness counts the run as
# missing. A run that fails a check after its review, such as one that did not read its own build's guide,
# would otherwise be reported as stored by pilot.sh, and skipped as complete and scored by a later run.sh.
# Each call gives the files a name of its own, so an earlier pair that was set aside stays.
set_run_aside() {
    local dir="$1" run="$2" stamp f moved=0
    stamp="$(date +%s)-$$"
    for f in "run-${run}.json" "run-${run}.md"; do
        if [[ -f "${dir}/${f}" ]]; then
            mv "${dir}/${f}" "${dir}/${f}.rejected-${stamp}"
            moved=1
        fi
    done
    if [[ "${moved}" == 1 ]]; then
        echo "bench: run ${run} was set aside as run-${run}.*.rejected-${stamp} in ${dir}" >&2
    fi
}

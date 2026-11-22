#!/bin/sh
# Records what the batch script prints for four sweeps: a dry run with a queue that has pull requests to
# launch, one with a queue that an unread review holds back, one with an empty queue, and a sweep of the first
# queue that is no dry run. Run it from anywhere, at a commit that still has
# skills/gadfly-review-batch/scripts/review-batch:
#
#   sh internal/batch/testdata/sweep/record.sh
#
# It rewrites the golden files beside it. README.md says what they were recorded from.
#
# A sweep is not a thing to run by accident: it closes tabs and removes worktrees, and it shares its lock and
# its state file with the sweep of the person who records. So this runs the script with a state folder and a
# home folder of its own, and with the stand-ins of bin/ before every other program on PATH. It checks all of
# that before it starts the script, and stops when one check fails. The sweep that is no dry run closes the
# stand-in's tabs and removes the worktrees of the recording's own clones, in a temporary folder. Nothing
# here starts an agent, and nothing reaches GitHub, Orca or loupe.
#
# The script keeps its plan files in /tmp, and no setting moves that folder. So the recording puts one plan
# file there, plans/review-batch-plan-5eed5eed5eed.json, which holds the earlier launches, and the script
# writes three more there for the queues. All four are removed when the recording ends. A real batch names
# its plan with six characters, so the first name is no real plan's, and the other three are hashes of the
# recording's own pull requests.
set -eu

here=$(CDPATH='' cd -- "$(dirname "$0")" && pwd)
scripts=$here/../../../../skills/gadfly-review-batch/scripts
script=$scripts/review-batch
[ -f "$script" ] || {
	echo "record: $script is not there, so there is nothing to record from" >&2
	exit 1
}
# The program itself, and not a shim that would pick a version from the folder that it is started in.
node=$(node -e 'process.stdout.write(process.execPath)')

# The time of the recording. clock.js gives it to the script, and the test gives it to the Go code.
now=2026-08-28T12:00:00Z
# Two hours before that time, and half an hour before it, as touch reads a time.
old=202608281000.00
recent=202608281130.00

# planpath prints the path of the plan that the script writes for a list of pull requests, which is a hash of
# their refs.
planpath() {
	"$node" -e 'const p = require(process.argv[1]); process.stdout.write(p.planPathFor(p.batchId(process.argv.slice(2))));' \
		"$scripts/lib/placement.js" "$@"
}
# The plan of the launches of earlier runs, the plan of every pull request of the queue that the sweep can
# host, the plan of the ones that it launches with no pick, and the plan of the queue that is held back.
earlier=/tmp/review-batch-plan-5eed5eed5eed.json
full=$(planpath 'acme/widget#40' 'acme/widget#41' 'acme/widget#42' 'acme/widget#12' 'acme/gadget#3')
auto=$(planpath 'acme/widget#40' 'acme/widget#41')
unread=$(planpath 'acme/widget#43' 'acme/widget#40')

root=$(CDPATH='' cd -- "$(mktemp -d)" && pwd -P)
trap 'rm -rf "$root"; rm -f "$earlier" "$full" "$auto" "$unread"' EXIT
# A recording that is stopped from the keyboard still removes what it put in /tmp.
trap 'exit 1' HUP INT TERM

# No setting of the person who records may reach git.
GIT_CONFIG_GLOBAL=/dev/null
GIT_CONFIG_SYSTEM=/dev/null
GIT_AUTHOR_NAME=Octo
GIT_AUTHOR_EMAIL=octo@example.com
GIT_COMMITTER_NAME=Octo
GIT_COMMITTER_EMAIL=octo@example.com
export GIT_CONFIG_GLOBAL GIT_CONFIG_SYSTEM GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL

repo=$root/widget
ws=$root/ws
mkdir "$ws" "$root/home" "$root/clones" "$root/state" "$root/state/gadfly-review-batch"

# clone makes a clone with one commit on main and an origin.
clone() {
	git init -q -b main "$1"
	git -C "$1" remote add origin "$2"
	echo base >"$1/f"
	git -C "$1" add -A
	git -C "$1" commit -q -m base
}
# The clones that Orca tracks: acme/widget and acme/gadget, two of acme/duo, and one with no origin, which
# the sweep passes over. Orca does not track the clone of acme/sprocket, which GADFLY_CLONE_ROOT leads to.
clone "$repo" git@github.com:acme/widget.git
clone "$root/gadget" https://github.com/acme/gadget.git
clone "$root/duo-a" git@github.com:acme/duo.git
clone "$root/duo-b" https://github.com/acme/duo
clone "$root/clones/sprocket" git@github.com:acme/sprocket.git
git init -q -b main "$root/tools"

# pr makes the head of a pull request: one commit that only the private ref refs/review-batch/pr<N> holds.
pr() {
	git -C "$repo" checkout -q -b "pr$1" main
	echo "$1" >"$repo/pr$1"
	git -C "$repo" add -A
	git -C "$repo" commit -q -m "pr $1"
	git -C "$repo" update-ref "refs/review-batch/pr$1" HEAD
	git -C "$repo" checkout -q main
	git -C "$repo" branch -q -D "pr$1"
}

# tree makes the review worktree of a pull request, on a branch of its own at the pull request's head.
# detached makes one with no branch.
tree() {
	git -C "$repo" worktree add -q -b "t/review-wi-$1" "$ws/review-wi-$1" "refs/review-batch/pr$1"
}
detached() {
	git -C "$repo" worktree add -q --detach "$ws/review-wi-$1" "refs/review-batch/pr$1"
}

# commit adds a commit to a worktree, which no other ref holds.
commit() {
	echo mine >"$1/local"
	git -C "$1" add -A
	git -C "$1" commit -q -m 'local work'
}

# aged sets the three times that say when a worktree was last touched: its folder, its index and its HEAD.
aged() {
	gitdir=$(git -C "$1" rev-parse --absolute-git-dir)
	TZ=UTC touch -t "$2" "$1" "$gitdir/index" "$gitdir/HEAD"
}

# README.md has the table of the pull requests. Each of these has a private ref.
for n in 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 27 28 29 30 31 32; do
	pr "$n"
done
# Pull requests 9, 10 and 25 have the ref and no worktree.
for n in 7 8 11 12 13 15 16 17 18 19 20 21 22 23 24 27 28 29 30 31 32; do
	tree "$n"
done
detached 14
commit "$ws/review-wi-13"
commit "$ws/review-wi-14"
# Uncommitted work, and a worktree that git holds for a process.
echo scratch >"$ws/review-wi-15/scratch"
git -C "$repo" worktree lock "$ws/review-wi-27"
# A worktree that is no review: a branch of the person's own.
git -C "$repo" worktree add -q -b feature-x "$ws/feature-x" main
# The leftover trees of subagents. Three of acme/widget: one with nothing to lose, one with uncommitted work,
# and one with a commit that no ref holds. Two of acme/gadget with nothing to lose, of which Orca tracks the
# second.
leftovers=$repo/.claude/worktrees
git -C "$repo" worktree add -q --detach "$root/widget-agent-0123abcd" main
git -C "$repo" worktree add -q --detach "$leftovers/agent-beef01" main
git -C "$repo" worktree add -q --detach "$leftovers/agent-cafe02" main
echo scratch >"$leftovers/agent-beef01/scratch"
commit "$leftovers/agent-cafe02"
git -C "$root/gadget" worktree add -q --detach "$root/gadget-agent-00ff" main
git -C "$root/gadget" worktree add -q --detach "$root/gadget-agent-11aa" main

# rest sets the times of every worktree: each was last touched two hours before the recording's time, and
# pull request 16's half an hour before it. A sweep runs `git status` in a worktree after it has read the
# times, which writes the index, so the times are set again before each sweep.
rest() {
	for dir in "$ws"/* "$leftovers"/* "$root/widget-agent-0123abcd" "$root"/gadget-agent-*; do
		aged "$dir" "$old"
	done
	aged "$ws/review-wi-16" "$recent"
}

# The state that the last sweep left, and the plan that holds the earlier launches. A plan that an earlier
# recording left at one of the other three paths would hand its launches to this one.
cp "$here/state/sweep-state.json" "$root/state/gadfly-review-batch/sweep-state.json"
cp "$here/plans/review-batch-plan-5eed5eed5eed.json" "$earlier"
chmod 644 "$earlier"
rm -f "$full" "$auto" "$unread"

# The stand-ins come first. After them come only the folders of node, git and lsof, and the system's own.
path=$here/bin:${node%/*}:$(dirname "$(command -v git)"):$(dirname "$(command -v lsof)"):/usr/bin:/bin
for name in orca gh loupe gadfly; do
	# shellcheck disable=SC2016
	found=$(env -i PATH="$path" /bin/sh -c 'command -v "$0"' "$name")
	[ "$found" = "$here/bin/$name" ] || {
		echo "record: $name is $found on the recording's PATH, and not the stand-in. Nothing was run." >&2
		exit 1
	}
done
[ -n "$root" ] && [ -d "$root/state/gadfly-review-batch" ] && [ -d "$root/home" ] || {
	echo "record: the recording has no state folder and no home folder of its own. Nothing was run." >&2
	exit 1
}

# marked prints a file with what differs from one run to the next replaced by a marker: the recording's
# folder, the folder of the plans, and each time. The script prints a time in the form of the machine's
# locale, which the Go code does not follow. The test replaces its own folders and its own form of a time by
# the same markers. keep writes a golden file so.
marked() {
	LC_ALL=C sed -E -e "s|$root|<root>|g" -e 's|/tmp/review-batch-plan-|<plans>/review-batch-plan-|g' \
		-e 's#[0-9]{1,2}/[0-9]{1,2}/[0-9]{4}, [0-9]{1,2}:[0-9]{2}:[0-9]{2}.{1,3}[AP]M#<time>#g' "$1"
}
keep() {
	marked "$1" >"$here/$2"
}

# sweep runs the script's sweep for one queue, as a dry run or not, and keeps what it printed, the calls that
# the stand-ins received, and its warnings. The script gets nothing in its environment but what is listed
# here. Its working folder is the recording's home folder, which is inside no worktree and no clone.
sweep() {
	mode=$1
	queue=$2
	name=$3
	shift 3
	real=
	case "$mode" in
	dry) set -- --dry-run "$@" ;;
	real) real=1 ;;
	esac
	rest
	: >"$root/calls"
	status=0
	(cd "$root/home" && env -i PATH="$path" HOME="$root/home" XDG_STATE_HOME="$root/state" TZ=UTC \
		GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null GADFLY_CLONE_ROOT="$root/clones" \
		SWEEP_ROOT="$root" SWEEP_CALLS="$root/calls" SWEEP_NOW="$now" SWEEP_QUEUE="$queue" SWEEP_REAL="$real" \
		"$node" --require "$here/clock.js" "$script" sweep "$@" >"$root/out" 2>"$root/err") || status=$?
	[ "$status" -eq 0 ] || {
		echo "record: the script ended with status $status for $queue:" >&2
		cat "$root/err" >&2
		exit 1
	}
	# A sweep gives its lock back, and a dry run writes no state.
	[ ! -e "$root/state/gadfly-review-batch/sweep.lock" ] || {
		echo "record: the sweep left its lock" >&2
		exit 1
	}
	[ "$mode" = real ] || cmp -s "$here/state/sweep-state.json" "$root/state/gadfly-review-batch/sweep-state.json" || {
		echo "record: the dry run changed the state file" >&2
		exit 1
	}
	keep "$root/out" "$name.golden"
	keep "$root/calls" "$name.calls.golden"
	# The script reads every plan file in /tmp, also the ones of the person who records, and it can warn
	# about one of those. Only the lines that name the recording's repository are kept.
	grep -F 'acme/widget' "$root/err" >"$root/warnings" || true
	keep "$root/warnings" "$name.stderr.golden"
}

# The queue with pull requests to launch, of which two launch at one time. A dry run still writes its plans.
sweep dry queue.json sweep_dry_run --max 2
grep -qxF "auto plan: $auto" "$root/out" || {
	echo "record: the sweep did not name $auto as its auto plan" >&2
	exit 1
}
keep "$full" sweep_full_plan.golden.json
keep "$auto" sweep_auto_plan.golden.json
rm -f "$full" "$auto"

# A queue whose first pull request has a finished review that nobody has read. It holds the sweep back: one
# plan is written, and nothing is to launch.
sweep dry unread.json sweep_dry_run_unread
[ -e "$unread" ] && [ ! -e "$auto" ] || {
	echo "record: the sweep that an unread review holds back did not write the one plan at $unread" >&2
	exit 1
}
rm -f "$unread"

# The empty queue, which ends the sweep after the housekeeping, and writes no plan.
sweep dry empty.json sweep_dry_run_empty
[ ! -e "$full" ] && [ ! -e "$auto" ] && [ ! -e "$unread" ] || {
	echo "record: the sweep of the empty queue wrote a plan" >&2
	exit 1
}

# The first queue again, and no dry run. It comes last, because it changes the clones. Beside what it
# printed, this keeps the state file that it wrote, and what it left of the clones: the worktrees and the
# refs of acme/widget, and the worktrees of acme/gadget.
sweep real queue.json sweep --max 2
keep "$root/state/gadfly-review-batch/sweep-state.json" sweep.state.golden.json
{
	git -C "$repo" worktree list --porcelain | grep '^worktree '
	git -C "$repo" for-each-ref --format='%(refname)'
	git -C "$root/gadget" worktree list --porcelain | grep '^worktree '
} >"$root/left"
keep "$root/left" sweep.left.golden
# The stand-ins answer a plan in the same way before and after the housekeeping, so the two plans are the
# ones of the dry run.
for plan in "$full" "$auto"; do
	golden=sweep_full_plan.golden.json
	[ "$plan" = "$full" ] || golden=sweep_auto_plan.golden.json
	marked "$plan" | cmp -s - "$here/$golden" || {
		echo "record: the plan at $plan is not the one that the dry run wrote" >&2
		exit 1
	}
done

echo "recorded with node $("$node" --version) and $(git --version)"

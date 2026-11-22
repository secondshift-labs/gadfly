#!/bin/sh
# Records the plan files that the batch script writes for the answers in answers/. Run it from anywhere, at a
# commit that still has skills/gadfly-review-batch/scripts/review-batch:
#
#   sh internal/batch/testdata/plan/record.sh
#
# It rewrites the four golden files beside it. README.md says what they were recorded from.
#
# The script writes its plan under /tmp, at a path that is a hash of the references. This reads the plan from
# there and removes it. It starts no agent, and it reaches no GitHub, Orca or loupe: the three are the
# stand-ins in bin/.
set -eu

here=$(CDPATH='' cd -- "$(dirname "$0")" && pwd)
script=$here/../../../../skills/gadfly-review-batch/scripts/review-batch
[ -f "$script" ] || {
	echo "record: $script is not there, so there is nothing to record from" >&2
	exit 1
}
# The program itself, and not a shim that would pick a version from the folder that it is started in.
node=$(node -e 'process.stdout.write(process.execPath)')

# The folder of the recording. mktemp has a line of its own, so that its failure stops this script before
# anything is built in another folder, or removed from one. The second line follows the folder's links, which
# is how git spells a folder.
root=$(mktemp -d)
case "$root" in
/*) ;;
*)
	echo "record: mktemp gave no folder" >&2
	exit 1
	;;
esac
root=$(CDPATH='' cd -- "$root" && pwd -P)
# plan is the path of the script's plan, once the script has printed one that is such a path.
plan=
trap 'rm -rf "$root"; [ -z "$plan" ] || rm -f "$plan"' EXIT

# No setting of the person who records may reach git, and the commit below has to come out the same on every
# machine.
GIT_CONFIG_GLOBAL=/dev/null
GIT_CONFIG_SYSTEM=/dev/null
GIT_AUTHOR_NAME=Octo
GIT_AUTHOR_EMAIL=octo@example.com
GIT_AUTHOR_DATE=2026-08-28T12:00:00Z
GIT_COMMITTER_NAME=Octo
GIT_COMMITTER_EMAIL=octo@example.com
GIT_COMMITTER_DATE=2026-08-28T12:00:00Z
export GIT_CONFIG_GLOBAL GIT_CONFIG_SYSTEM GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_AUTHOR_DATE
export GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL GIT_COMMITTER_DATE

# The two clones that Orca tracks. A plan reads the origin of each, and nothing else of it.
clone() {
	mkdir -p "$root/clones/$1"
	git -C "$root/clones/$1" init -q -b main
	git -C "$root/clones/$1" remote add origin "$2"
}
clone widget git@github.com:acme/widget.git
clone gizmo-api https://github.com/acme/gizmo-api.git

# The two review worktrees that an earlier round left. A plan with no loupe reads the HEAD of each: the one of
# pull request 108 is at that pull request's head, which answers/gh/view-acme-widget-108.json holds, and the
# one of pull request 101 is not at its head.
worktree() {
	mkdir -p "$root/worktrees/$1"
	git -C "$root/worktrees/$1" init -q -b main --object-format=sha1
	git -C "$root/worktrees/$1" commit -q --allow-empty -m "$2"
}
worktree review-wdg-101 'an earlier head of pull request 101'
worktree review-wdg-108 'the head of pull request 108'
head108=b5c531dbb4e10bd90346123605b0a773f23c09e3
[ "$(git -C "$root/worktrees/review-wdg-108" rev-parse HEAD)" = "$head108" ] || {
	echo "record: the commit of review-wdg-108 is not $head108, which the answers hold" >&2
	exit 1
}

# run starts the script in a folder, with nothing in its environment but what is listed here.
run() {
	dir=$1
	shift
	(cd "$dir" && env -i PATH="$here/bin:$PATH" HOME="$HOME" \
		GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null \
		PLAN_ROOT="$root" PLAN_CALLS="$root/calls" \
		GADFLY_OVERLAY="$here/overlay" REVIEW_BATCH_TICKET_PROJECTS='ghi, jkl' \
		"$node" "$script" plan "$@")
}

# keep writes the plan as a golden file, with the recording's folder and the folder of the plans replaced by a
# marker each. The test replaces its own two folders by the same markers.
keep() {
	sed -e "s|$root|<root>|g" -e 's|/tmp/review-batch-plan-|<plans>/review-batch-plan-|g' "$plan" >"$here/$1"
}

# The first plan: a review command that writes loupe runs, from the clone of acme/widget, so that a bare
# number and a bare name are completed from the working folder.
first() {
	run "$root/clones/widget" 101 '#102' 'widget#103' 'acme/widget#104' https://github.com/acme/widget/pull/105 \
		github.com/acme/widget/pull/106/files 'acme/widget#107' 108 112 'gizmo-api#7' \
		https://www.github.com/acme/widget/pull/101 'Acme/Widget#102' \
		--max 3 --neighbors 'gadget, acme/gizmo-api'
}

# A plan that an earlier recording left at the same path would hand its launches to this one. The path is a
# hash of the references, so one run finds it, and the plan there is removed before the run that is kept.
# This script writes a file to that path and removes it, so what the script printed has to be the path of a
# plan under /tmp, and nothing else.
found=$(first)
case "$found" in
/tmp/review-batch-plan-[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f].json) plan=$found ;;
*)
	echo "record: the script printed '$found', which is no path of a plan" >&2
	exit 1
	;;
esac
rm -f "$plan"
: >"$root/calls"
found=$(first)
[ "$found" = "$plan" ] || {
	echo "record: the plan is at $found now, and was at $plan" >&2
	exit 1
}
keep plan.golden.json
cp "$root/calls" "$here/calls.golden"

# The second plan: the same pull requests, a review command that writes no loupe runs, and a folder that is
# no clone, so that a bare name is completed from Orca's repositories. The plan that is there now is replaced
# by one that holds launches, which the second plan has to carry over.
cp "$here/launched-before.json" "$plan"
: >"$root/calls"
again=$(run "$root" 'widget#101' 'acme/widget#102' 'widget#103' 'widget#104' 'acme/widget#105' 'widget#106' \
	'widget#107' 'widget#108' 'widget#112' 'gizmo-api#7' --review-cmd /code-review --neighbors acme/gadget)
[ "$again" = "$plan" ] || {
	echo "record: the second plan is at $again, and the first at $plan" >&2
	exit 1
}
keep plan-no-loupe.golden.json
cp "$root/calls" "$here/calls-no-loupe.golden"

echo "recorded with node $("$node" --version) and $(git --version)"

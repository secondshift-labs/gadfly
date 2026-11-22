# shellcheck shell=sh
# What the three stand-ins of the recorded plan share. Each of them reads this file, and nothing runs it.
#
# It uses only what sh has built in, and /bin/cat, so that a test can make the stand-ins the whole of PATH.

# The answers are beside the folder of the stand-ins.
answers=${0%/*}/../answers

# record adds one call to the file that PLAN_CALLS names: the program, and each argument on a line of its own
# with its number before it. With no such variable, it writes nothing.
record() {
	[ -n "${PLAN_CALLS:-}" ] || return 0
	{
		echo "$1"
		shift
		i=0
		for a in "$@"; do
			i=$((i + 1))
			printf '[%s] %s\n' "$i" "$a"
		done
	} >>"$PLAN_CALLS"
}

# slug prints a repository's name, or a run's ref, as a part of a file's name: each of / # and @ is a dash.
slug() {
	s=$1
	for c in / '#' @; do
		while :; do
			case "$s" in
			*"$c"*) s=${s%%"$c"*}-${s#*"$c"} ;;
			*) break ;;
			esac
		done
	done
	printf '%s' "$s"
}

# answer prints one file of the answers. A call that has none is a mistake in the recording, and it is loud.
answer() {
	if [ ! -f "$answers/$1" ]; then
		echo "stand-in: there is no answer $1" >&2
		exit 97
	fi
	/bin/cat "$answers/$1"
}

# fill prints one file of the answers with each @ROOT@ replaced by the folder that PLAN_ROOT names, which is
# where the recording and the test build the clones and the worktrees.
fill() {
	root=${PLAN_ROOT:?the stand-ins need PLAN_ROOT}
	[ -f "$answers/$1" ] || {
		echo "stand-in: there is no answer $1" >&2
		exit 97
	}
	while IFS= read -r line || [ -n "$line" ]; do
		while :; do
			case "$line" in
			*@ROOT@*) line=${line%%@ROOT@*}$root${line#*@ROOT@} ;;
			*) break ;;
			esac
		done
		printf '%s\n' "$line"
	done <"$answers/$1"
}

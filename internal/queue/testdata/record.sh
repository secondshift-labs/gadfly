#!/bin/sh
# Records what the queue script prints for the answers in gh/. The script is gone from the repository, so
# bring it back first, as README.md says. Then run this from anywhere:
#
#   sh internal/queue/testdata/record.sh
#
# It rewrites the golden files beside it. README.md says what they were recorded from.
set -eu

here=$(CDPATH='' cd -- "$(dirname "$0")" && pwd)
script=$here/../../../skills/gadfly-pr-queue/scripts/pr-queue
[ -x "$script" ] || {
	echo "record: $script is not there, so there is nothing to record from" >&2
	exit 1
}

# The stand-ins come first on PATH. The script still finds the real bash, node, jq, sort and sed after them.
PATH=$here/bin:$PATH
PR_QUEUE_FIXTURES=$here/gh
GITHUB_ORGS='acme acme-internal'
# The script orders the pull requests with sort, in the machine's locale. C is the order by bytes, which is
# the one that the Go code uses on every machine.
LC_ALL=C
export PATH PR_QUEUE_FIXTURES GITHUB_ORGS LC_ALL

"$script" reviews >"$here/reviews.golden.json"
"$script" mine >"$here/mine.golden.json"
"$script" report >"$here/report.golden"
"$script" report reviews >"$here/report_reviews.golden"
"$script" report mine >"$here/report_mine.golden"

# The calls of one whole run, as the stand-in gh received them.
: >"$here/calls.golden"
PR_QUEUE_CALLS=$here/calls.golden
export PR_QUEUE_CALLS
"$script" all >"$here/all.golden.json"

echo "recorded with $(node --version) and $(jq --version)"

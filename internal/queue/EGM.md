# The pull-request queue

## Overview

This package answers two questions from GitHub and fixed rules: which pull requests in the configured organizations wait on the viewer's review, and which of the viewer's own open pull requests need something from the viewer. It reads no diff and judges no change.

It is the Go version of the script that the queue skill held, `pr-queue`, and of that script's two modules. [search.go](./search.go) holds the searches and the detail calls. [classify.go](./classify.go) is `classify.js`, and [report.go](./report.go) is `report.js`. [queue.go](./queue.go) holds the verbs. `internal/cli/queue.go` is the command.

The script is gone from the repository. `testdata` holds what it printed for a fixed queue, and a test requires the same bytes from this package. `gadfly sweep` reads the queue from this package too, through `Reviews`, and asks `ChangedSince` for its check.

## Interface

- `Env{Run, Settings, Version, Now, Exclude}` is what the queue reads from the process. `Exclude` holds search qualifiers for pull requests to leave out of one run, beside the setting's. [queue.go:Env]
- `Reviews(ctx, env)`, `Mine(ctx, env)` and `All(ctx, env)` return a `*Queue` with the pull requests that wait on the viewer's review, the viewer's own, or both. [queue.go:Reviews] [queue.go:Mine] [queue.go:All]
- `Report(ctx, env, which)` returns the queue as markdown with a newline at the end. `which` is `reviews`, `mine` or `all`. [queue.go:Report]
- `ChangedSince(ctx, env, since)` reports whether any pull request in the scope of the reviews was updated at or after a time. It runs the two searches of the reviews with `updated:>=<time>` added, and reads the count of each and no result. The check of `gadfly sweep --check` asks it first when the setting `sweep.checkChangedOnly` is on. [search.go:ChangedSince] [search.go:reviewQuery]
- `Preflight(ctx, env)` returns one line: `ok: gh authed as <login>, gadfly <version>, orgs: <list> (from <source>)`. The source is `the GITHUB_ORGS env var`, `the settings file` or `the flavor <name>`. [queue.go:Preflight] [queue.go:ready]
- `Queue{GeneratedAt, Viewer, Orgs, Reviews, Mine}` is a classified queue. A section that was not asked for is nil. A section that was asked for and holds nothing is an empty list. [classify.go:Queue]
- `(*Queue).JSON()` writes the queue with the script's keys in the script's order, an indent of two, and a newline at the end. Other tools read these keys by name. [classify.go:JSON]
- `Render(queue)` writes a queue as the markdown block that the queue skill prints, with no newline at the end. [report.go:Render]
- `Review` is one pull request that waits on the viewer, with its bucket, how the viewer was asked, the viewer's last review and last decision, its size, and the commits since the decision. `Own` is one of the viewer's own, with its `Signals`. [classify.go:Review] [classify.go:Own] [classify.go:Signals]
- The buckets are `never_reviewed`, `changed_since_review`, `blocked_on_author`, `clear` and `team_only`. [classify.go:NeverReviewed] [classify.go:bucketOrder]
- `*Failure` is why a verb stopped. Every error of a verb is one. The command prints its text after `pr-queue: ` and exits 1. [queue.go:Failure] [queue.go:failure]

## Invariants

- **The same bytes as the script.** For the answers in `testdata/gh`, at the recording's time, `Queue.JSON` and `Report` give the bytes of the six golden files, and a whole run makes the calls of `testdata/calls.golden`, with the same arguments in the same order. [compare_test.go:TestTheQueuePrintsTheScriptsBytes] [compare_test.go:TestTheReportPrintsTheScriptsBytes] [compare_test.go:TestTheQueueMakesTheScriptsCalls]
- **Go's own rules, and not Node's.** Go's `encoding/json` writes the JSON, from the fields of `Queue` in their order: `<`, `>` and `&` as they are, and a list that holds nothing as `[]`. A title is trimmed by Go's whitespace, and the width of a line is counted in characters. The script used JavaScript's whitespace and counted UTF-16 units, so the two can differ for a text that the recording does not hold: one with a character outside the first plane near the width limit, or with a byte-order mark at an end. No package copies Node's rules. [classify.go:JSON] [classify.go:orEmpty] [report.go:cleanTitle] [report.go:maxWidth]
- **Each case of the script's two test files is a test here,** with the same pull requests and the same expected values: 29 for the classifier and 19 for the report. [classify_test.go:TestAnAlreadyReviewedPRWithNoPendingRequestStillResolvesAssignmentDirect] [report_test.go:TestAFullThreeSectionRenderMatchesByteForByte]
- **The organizations are a boundary, and never a filter for convenience.** With no list, every verb stops before any search. A search with no organization would return pull requests from anywhere. The list is never worked out from the login's memberships. [queue.go:ready] [queue_test.go:TestNoOrganizationsIsARefusalAndNeverAWiderSearch]
- **The boundary is checked twice.** The classifier drops a pull request whose owner is not in the list, and refuses a queue with an empty list. [classify.go:withinOrgs] [classify.go:classify]
- **What a verb checks first, in order:** `gh` is on `PATH`, `gh auth status` succeeds, and the setting `orgs` has a value that passes its check. [queue.go:ready]
- **Two searches for the reviews, joined here.** A parenthesized OR in a search finds nothing, so `review-requested:@me` and `reviewed-by:@me` run one after the other. [search.go:reviewKeys]
- **What the queue leaves out is the setting `queue.exclude`:** a list of search qualifiers, each written with a dash before it in both searches, in the list's order. Its built-in value is `author:app/dependabot`, the one author that the script left out, so a machine that sets nothing sends the script's searches. An empty list leaves nothing out. [search.go:excluded] [queue.go:ready] [queue_test.go:TestTheQueueLeavesOutWhatTheSettingNames]
- **That list can only narrow a search.** An item is one qualifier, `name:value`, with no dash, no second qualifier, no parenthesis and no backslash, and it is always negated. Two items cannot pair their quotes. Should a search ever reach past the organizations, the classifier still drops every pull request from outside them. An item for one run is held to the same form, and one that fails it stops the verb before any search. [queue.go:ready] [queue_test.go:TestWhatTheQueueLeavesOutCanOnlyNarrowTheSearch]
- **Two filters.** The reviews leave out drafts. The viewer's own keep them, because the viewer's own old draft is what needs a nudge. [search.go:reviewFilter] [search.go:mineFilter]
- **A search reads one page of a hundred.** A search that reports more is a failure, and never a queue that is cut short. [search.go:search] [queue_test.go:TestASearchWithMoreThanAHundredResultsIsRefused]
- **The details are asked for 25 pull requests to a call,** each under an alias from `p0` up, with gh's own filter. One call for each pull request took more than two minutes on a queue of 23. [search.go:details] [search.go:document] [queue_test.go:TestTheDetailCallsHoldTwentyFivePullRequestsEach]
- **The keys of the pull requests are ordered by bytes,** on every machine. The script ordered them with `sort -u` in the machine's locale. The order shows where two entries tie. [search.go:unique]
- **A failed call stops the verb.** Any call to `gh` that fails, and an answer that cannot be read, is a `*Failure` with gh's message, and nothing of the queue is returned. The script's behaviour there differed by call. [queue.go:build] [queue_test.go:TestAGhCallThatFailsStopsTheQueueWithGhsMessage]
- **A review with no time is the viewer's own draft,** and does not count as a review. [classify.go:submittedReviews]
- **Who was asked is read from the type's name.** A requested reviewer is a User, a Team or a Bot, and a Bot has no login and no slug. [classify.go:userLogin] [classify.go:reviewerKey]
- **The viewer's direct request is read from the timeline's events,** with the pending requests as a second source, because a review removes the viewer's own pending request. [classify.go:assignment]
- **The anchor is the viewer's last decision,** an approval or a request for changes, and not the last review of any state: GitHub makes a COMMENTED review for every reply in a thread. With no decision the anchor is the opening of the pull request. The bucket and the count of commits use the same anchor. [classify.go:classifyReview]
- **The bucket is the first that fits:** a team's request, then no review by the viewer, then a standing request for changes with no push after it, then a head after the anchor, then clear. [classify.go:classifyReview]
- **`needs_model_pass` is set in one place:** the bucket is `changed_since_review`, and either more than three commits that are no merge landed since the anchor, or the viewer's request for changes stands. [classify.go:classifyReview] [classify.go:modelPassCommits]
- **A reviewer is silent after three whole days** from the latest request, with no review after that request. Teams are chased like people. [classify.go:classifyMine] [classify.go:unresponsiveDays]
- **The order.** Reviews are ordered by bucket, then by the newest head. The viewer's own are ordered by what they need, then by the days since the last update. Both sorts are stable, as Node's is. A pull request with no commit comes last in its bucket. [classify.go:classify] [classify.go:noHead]
- **A time is read as JavaScript's `Date.parse` reads it,** for the forms that GitHub gives, and a text that is no time is NaN, which compares false with everything. [classify.go:parseTime]
- **The report's layout is a contract of the skill.** A details line is at most 80 characters: the file count is dropped first, then the status, and the marker for an entry that nobody asked for is never dropped. [report.go:metaLine] [report.go:maxWidth]
- **A title cannot forge the marker.** A title that holds `NOTE-PENDING` is printed with `[note-pending]` in its place. [report.go:neutralizeMarker]
- **The report prints the sections that the queue holds,** and refuses a queue with neither. An unknown bucket is an error, and not an entry that vanishes from a headline that counts it. [report.go:Render] [report.go:renderReviews]

## Side Effects

- **GitHub.** Through `gh`: `gh auth status`, the viewer's login, up to three searches, and the detail calls. All of them read. Nothing is written to GitHub. [queue.go:build] [search.go:details]
- **Files.** It reads the settings file through `internal/settings`, and writes nothing.
- **The clock.** `Env.Now` gives the present time, which is printed as `generated_at` and is what the days are counted to. [queue.go:build]

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/queue/`.
- The tests use a stand-in `gh`. The recorded comparison uses the one in `testdata/bin`, whose folder is the whole of `PATH` for that test. No test calls GitHub.
- `testdata/README.md` says what the golden files were recorded from, and how to record them again from the last commit that holds the script.
- `gadfly queue` on a real machine reads the pull requests of the organizations that are set.

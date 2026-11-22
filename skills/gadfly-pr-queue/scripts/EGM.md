# pr-queue scripts

## Overview

This folder holds the one executable that the gadfly-pr-queue skill ran before `gadfly queue`. It has no file extension.

- [pr-queue](./pr-queue) is a bash script. It checks its prerequisites, reads the organization scope from `GITHUB_ORGS`, asks GitHub's GraphQL API through `gh` for the open PRs that wait on the viewer's review and for the viewer's own open PRs, and wraps the raw answers in one JSON envelope. It pipes that envelope through the two filters in [lib](./lib/EGM.md), and prints the classified queue as JSON or as markdown.

The split is deliberate: the script gathers facts and decides nothing. It reads no diff. Every rule that puts a PR in a bucket is in `scripts/lib/classify.js`, and the whole layout of the report is in `scripts/lib/report.js`. The code here does the prerequisite checks, the scope check, the GitHub reads and the pipeline. [pr-queue:envelope] [pr-queue:require_env]

## Interface

- **Verbs of `pr-queue`.** The first argument is the verb. [pr-queue:cmd]
  - `reviews`, `mine` and `all` take no argument, and die when given one. Each prints the classified queue as JSON on stdout. [pr-queue:reviews] [pr-queue:mine] [pr-queue:all]
  - `report [reviews|mine|all]` takes at most one argument, and `all` is the default. It prints the same queue as the markdown block that `scripts/lib/report.js` renders. An argument that is not one of the three dies, and so does an empty string. [pr-queue:report]
  - `preflight` runs the prerequisite checks and prints one line: `ok: gh authed as <login>, node <version>, orgs: <logins> (from the GITHUB_ORGS env var)`. It does not look at further arguments. [pr-queue:preflight] [pr-queue:ORGS_SOURCE]
  - No verb, `help`, `-h` or `--help` prints the script's header comment as the help text and exits 0. It runs no prerequisite check, reads no environment variable and calls nothing on GitHub. [pr-queue:help]
  - Any other verb dies with `unknown command '<verb>' (try: pr-queue help)`. [pr-queue:cmd]
- **Exit status.** A run that prints its answer exits 0. `die` writes `pr-queue: <message>` to stderr and exits 1. The script runs under `set -euo pipefail`, so a failed stage of the final pipeline also ends the run with a status other than 0: both filters exit 1 on empty input. A `die` inside `envelope` ends only that stage, and the filters then add their own lines, `classify: no envelope on stdin` and, for `report`, `report: no classified queue on stdin`. [pr-queue:die] [pr-queue:envelope]
- **Environment variable.** `GITHUB_ORGS` is the only one that the script names. It is a list of organization logins, split on whitespace, and it has no default. The script finds `gh`, `node`, `jq` and its other programs through `PATH`. [pr-queue:parse_orgs] [pr-queue:require_env]
  - Unset or empty: dies. The message starts with `$GITHUB_ORGS is not set`.
  - Only whitespace: dies. The message starts with `$GITHUB_ORGS is set but yields no org login`.
  - A token that does not match `^[A-Za-z0-9][A-Za-z0-9-]*$`: dies. The message starts with `invalid org login '<token>' in $GITHUB_ORGS`.
- **Programs.** `require_env` checks for `gh`, `node` and `jq` with `command -v`, then runs `gh auth status`, then `parse_orgs`, then checks that `classify.js` and `report.js` exist in `lib`. Every verb except the help runs it, so the JSON verbs also need `report.js`. The script also runs `sed`, `grep`, `sort`, `date` and `dirname` without a check. [pr-queue:require_env] [pr-queue:CLASSIFY] [pr-queue:REPORT]
- **GitHub calls.** Every one goes through `gh`. [pr-queue:require_env] [pr-queue:viewer_login] [pr-queue:search_prs] [pr-queue:fetch_details]
  - `gh auth status`, with its output discarded: once for every verb except the help.
  - The viewer: `gh api graphql` with the query `{viewer{login}}`. Once for every verb except the help.
  - A search: `gh api graphql` with `search(query: $q, type: ISSUE, first: 100)`, which selects `issueCount` and, for each PR, `number` and `repository { nameWithOwner }`. The review queue is two searches and the own PRs are one.
  - The details: `gh api graphql` with one document per 25 PRs. Each PR is an aliased `repository(owner:, name:) { pullRequest(number:) }` selection, `p0` to `p24`, that spreads the fragment `D`. A list with no PR makes no detail call.
  - A run of `all`, or of `report` with no argument, therefore makes `gh auth status`, one viewer call, three searches, and one detail call per 25 PRs of each list. `reviews` makes two searches and `mine` makes one. `preflight` makes `gh auth status` and one viewer call. The search limit caps the review list at 200 PRs and the own list at 100, so at most 8 and 4 detail calls.
  - The help, an unknown verb and an argument error make no call.
- **Search strings.** [pr-queue:REVIEW_FILTER] [pr-queue:MINE_FILTER] [pr-queue:org_qualifiers] [pr-queue:collect_reviews] [pr-queue:collect_mine]
  - Review queue: `is:pr state:open archived:false draft:false -author:app/dependabot`, then ` org:<login>` for each organization, then ` -author:@me`, then ` review-requested:@me` in one search and ` reviewed-by:@me` in the other.
  - Own PRs: `is:pr state:open archived:false -author:app/dependabot`, then ` org:<login>` for each organization, then ` author:@me`.
- **The fragment `D`.** It selects `number`, `title`, `url`, `createdAt`, `updatedAt`, `additions`, `deletions`, `changedFiles`, `reviewDecision`, `mergeable`, `isDraft`, the repository's `nameWithOwner` and the author's `login`. It also selects the last 100 `commits` (each with `oid`, `committedDate`, `messageHeadline`, the parent count, the first author and the `statusCheckRollup` state), the last 100 `reviews`, the first 20 `reviewRequests`, the last 100 `reviewThreads`, and the last 100 `timelineItems` of type `REVIEW_REQUESTED_EVENT`. [pr-queue:FRAGMENT]
- **The envelope**, which `envelope` writes for `classify.js`. Its keys are `viewer`, `orgs`, `generated_at`, `reviews_raw`, `mine_raw` and `only`. `orgs` is the parsed `GITHUB_ORGS` list. `generated_at` is the UTC time from `date`. `only` is the verb, or the argument of `report`. `reviews_raw` and `mine_raw` are arrays of PR objects in the shape of the fragment, and the one that the verb does not ask for is `[]`. [pr-queue:envelope]
- **Output of `reviews`, `mine` and `all`.** One JSON object with the keys `generated_at`, `viewer` and `orgs`, plus `reviews` for `reviews` and `all`, and `mine` for `mine` and `all`. [lib](./lib/EGM.md) gives the keys of each entry. `references/maintainer-notes.md` holds an example and says that other tooling reads these keys by name, so a rename is a breaking change. [pr-queue:envelope] [pr-queue:CLASSIFY]
- **The reader that this JSON was shaped for.** The `sweep` verb of the batch skill's `review-batch` script ran this script with the verb `reviews`, through `PR_QUEUE_BIN`. It now runs `gadfly queue requested --format json`, which prints the same JSON, and nothing starts this script. The sweep needs a `reviews` array whose entries each have a `repo` and a whole-number `number`, and it also reads `bucket`, `assignment`, `non_merge_count`, `title`, `url`, `author` and `size`. `skills/gadfly-review-batch/scripts/EGM.md` is that script's contract. [pr-queue:reviews] [skills/gadfly-review-batch/scripts/review-batch:sweep] [skills/gadfly-review-batch/scripts/lib/sweep.js:classifySweep] [skills/gadfly-review-batch/scripts/lib/sweep.js:renderSweep]
- **Subdirectory.** [lib](./lib/EGM.md) holds the two filters: `classify.js`, which assigns the buckets, the assignments and the signals, and `report.js`, which renders the markdown.

## Invariants

- The organization scope is a boundary and not a filter. `GITHUB_ORGS` has no default, and the script never derives the list, for example from the viewer's memberships. A value that yields no valid login dies before any search runs. The check is on the shape of each login: no code tests that the organization exists or that the viewer can read it. [pr-queue:parse_orgs]
- The scope is applied twice. Every search carries an `org:` qualifier for each login, and `classify.js` drops any PR whose owner is not in the envelope's `orgs`. [pr-queue:org_qualifiers] [pr-queue:envelope]
- `parse_orgs` turns globbing off with `set -f` while it splits the value, so a `*` reaches the validation and is refused there. [pr-queue:parse_orgs]
- The argument checks run before `require_env`, so a usage error touches neither `gh` nor `GITHUB_ORGS`. [pr-queue:reviews] [pr-queue:report]
- Both searches leave out archived repositories and PRs whose author is `app/dependabot`. The review searches also leave out drafts and the viewer's own PRs. The own-PR search keeps drafts and asks only for the viewer's PRs, so no PR is asked for in both lists. [pr-queue:REVIEW_FILTER] [pr-queue:MINE_FILTER] [pr-queue:collect_reviews] [pr-queue:collect_mine]
- The review queue is the union of two separate searches, joined with `sort -u`. They MUST stay separate: the source records that one search with a parenthesized `OR` returned zero results. [pr-queue:collect_reviews]
- A search reads only the first 100 results and has no cursor loop. `search_prs` dies, naming the count, when `issueCount` is above 100, so a search that was cut off stops the run and prints no partial queue. The limit applies to each search by itself. The `die` there ends only a subshell, and the run stops through `pipefail`: when the second review search is the one over the limit, the detail calls for the first search's results still run first. [pr-queue:search_prs] [pr-queue:collect_reviews]
- The caps inside the fragment have no such guard. It selects no total count for the commits, the reviews, the pending requests, the threads or the request events, so a PR that holds more than the cap is classified from the part that was read. [pr-queue:FRAGMENT]
- The detail fetch MUST stay batched, at most 25 PRs per call. The source records that one call per PR ran past a two-minute timeout on a queue of 23. [pr-queue:fetch_details]
- `fetch_details` drops a PR that GitHub returns as `null`, with no message. Nothing compares the number of PRs asked for with the number returned. [pr-queue:fetch_details]
- The search string reaches GitHub as the GraphQL variable `$q` and is never written into the query text. The detail document is different: `fetch_details` writes each owner, name and number into the query text with no escaping. Those values come from the search answer. [pr-queue:search_prs] [pr-queue:fetch_details]
- The fetched PR lists reach the final `jq -n` as command-line arguments, through `--argjson`. The system's limit on argument size therefore bounds the size of a queue, and the script has no guard for it. This is read from the code and was not run. [pr-queue:envelope]
- `@me` is resolved by GitHub and never comes back in an answer, so the viewer's login is read with its own call. `envelope` stops when that call fails, with no `pr-queue:` line, and dies when the login comes back empty. [pr-queue:viewer_login] [pr-queue:envelope]
- The script finds `lib` beside the path that it was started from. It takes that path from `BASH_SOURCE` and does not resolve a symbolic link. [pr-queue:SCRIPT_DIR]
- The help text is the header comment itself: the lines from line 2 up to the first line that does not start with `#`. A change to that comment changes the help. [pr-queue:help]
- An explicitly empty argument to `report` dies and does not mean `all`, because the script reads it with `${1-all}`. [pr-queue:report]
- `preflight` prints its `ok:` line whenever `require_env` passes. The login is a command substitution inside the `echo` argument, so a failed viewer call leaves the login blank and the status 0. No code tests the scopes of the `gh` token, although the `die` text names `read:org` and `repo`. This is read from the code and was not run. [pr-queue:preflight] [pr-queue:require_env]
- A failed `gh` call does not always stop a run. `search_prs` and `fetch_details` never test the status of `gh`. They run inside the command substitutions of `envelope`, where bash clears `-e`, and the script does not set `inherit_errexit`. Only what the call printed decides what happens next. A search call that prints nothing counts as zero results, and a detail call that prints nothing drops its PRs: the run then exits 0 with a shorter or an empty queue, and `report` can print `nothing waiting on you`. A search call that prints JSON with no `data.search` does stop the run, but through `set -u` on the count test, with bash's `null: unbound variable` and no `pr-queue:` line. A non-zero return of the first review search is lost, because the group in `collect_reviews` goes on and returns the status of the second. Stand-alone snippets of the same shape, with a stub in place of `gh`, behaved in these ways. `pr-queue` itself was not run, and what `gh` prints when it fails was not tested. [pr-queue:search_prs] [pr-queue:fetch_details] [pr-queue:collect_reviews] [pr-queue:envelope]

## Side Effects

- **GitHub.** Reads only, through `gh auth status` and `gh api graphql`. Every GraphQL document in the file is a query: the file holds no mutation, no `gh pr` command and no REST path. Nothing here posts, comments, approves or merges. [pr-queue:viewer_login] [pr-queue:search_prs] [pr-queue:fetch_details] [pr-queue:require_env]
- **Network.** Only through `gh`. [pr-queue:search_prs]
- **Processes.** `gh`, `jq`, `node` (once for the JSON verbs and `preflight`, twice for `report`), `sort`, `date`, `sed`, `grep` and `dirname`, each run to its end. Nothing is left running. [pr-queue:envelope] [pr-queue:cmd]
- **Files read.** The script reads its own file for the help text, and tests that the two files in `lib` exist before `node` loads them. [pr-queue:help] [pr-queue:require_env]
- **Files written.** None. The script names no file to write, calls no `mktemp` and keeps no state between runs. Bash itself may hold the one here-document in a short-lived temporary file, depending on its version. [pr-queue:envelope] [pr-queue:FRAGMENT]
- **Clock.** `date -u` once per envelope, for `generated_at`. `classify.js` uses that value as the present time. [pr-queue:envelope]
- **Shell state.** `set -euo pipefail` for the whole run, and `set -f` then `set +f` inside `parse_orgs`. The script exports no variable and does not change the working directory of its caller. [pr-queue:parse_orgs] [pr-queue:SCRIPT_DIR]
- **Output.** The answer goes to stdout. The `die` lines, the two filters' error lines, and whatever `gh`, `jq` or `node` write as errors go to stderr. The output of `command -v` and of `gh auth status` is discarded. [pr-queue:die] [pr-queue:require_env]

## Verification

- Run: `node --test 'skills/gadfly-pr-queue/scripts/lib/*.test.js'` from the repository root. It is one of the four steps of `mise run check`, and `npm test` in the root `package.json` runs it together with the batch skill's tests.
- `bash -n` on [pr-queue](./pr-queue) checks its syntax and calls nothing.
- Do not run `pr-queue` with a verb other than the help to verify a change unless a call to GitHub is intended: every other verb runs `gh` with the local login.

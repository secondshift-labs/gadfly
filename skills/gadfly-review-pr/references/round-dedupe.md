# Round dedupe — dropping what a prior round already raised

Read this at SKILL.md Step 9, after Step 8 finished the list and before Step 10 reports it. It is read-only: this step MUST NOT resolve, reply to, or otherwise write to any thread.

**The match is heuristic, and MUST be described that way.** Loupe's inline comments carry no finding hash, so there is no stable identity to compare. A reworded title slips through as a duplicate, and two different defects with near-identical titles on nearby lines collapse into one. When a match is doubtful, keep the finding and say so in chat — a duplicate the user excludes at `loupe review` costs one keystroke, a dropped real finding costs the defect.

## The read

One query, paginated, of every review thread on the PR, yours and everyone else's. The sixth column is the first comment's author and the seventh the thread's comment count. `$ME` and `$PR_NUM` come from Step 3.5:

```bash
gh api graphql --paginate -F owner="${PR_REPO%%/*}" -F repo="${PR_REPO##*/}" -F pr="$PR_NUM" -f query='
query($owner: String!, $repo: String!, $pr: Int!, $endCursor: String) {
  repository(owner: $owner, name: $repo) { pullRequest(number: $pr) {
    reviewThreads(first: 100, after: $endCursor) {
      pageInfo { hasNextPage endCursor }
      nodes { isResolved resolvedBy { login } path line originalLine
        comments(first: 1) { totalCount nodes { author { login } body } } } } } } }' \
  | jq -r '.data.repository.pullRequest.reviewThreads.nodes[]
      | [.path, (.line // .originalLine // "-"), (if .isResolved then "resolved:" + (.resolvedBy.login // "?") else "open" end),
         (.comments.nodes[0].body | split("\n")[0]), (.comments.nodes[0].body | gsub("\n"; " ")),
         (.comments.nodes[0].author.login // "?"), .comments.totalCount] | @tsv'
```

A failed or empty read fails open: skip this step, keep every finding, and record the gap in Coverage.

## Which threads count

Only threads whose first comment is yours **and** is loupe-published, meaning its first line (the read's fourth column) is loupe's summary line with no `<details>` wrapper: a dot, `<b>label:</b>` when the finding has a label or blocks, then the title, such as `🟡 <b>issue (blocking):</b> Title` or `⚪ Title`. The title is the rest of that first line, escaped for HTML and Markdown.

Any other thread of yours is a person's conversation, not a prior finding, and is never matched.

## Peer and bot threads

A thread another reviewer or a bot opened is never matched, and an overlap with one MUST NOT drop a finding. Check each finding against those threads by path and nearby line, as below, then judge from the body whether the thread raises the same defect. List every overlap at Step 10.9 as `overlaps <login>'s thread: <title> (<path>:<line>) — <state>`. A resolved thread with a comment count of 1 was closed without a reply, so say `resolved by <login>, no reply`. Measured: a bot review landed three minutes after capture and raised 2 of the run's 5 findings, and the author had resolved every bot thread without a reply.

## The match

A finding matches a thread when all three hold:

- **Path** — the finding's location path equals the thread's `path`. A general finding has no thread and is never matched.
- **Nearby line** — the finding's line is within 5 of the thread's `line`, or of `originalLine` where the thread is outdated.
- **Normalized title** — the thread's title comes from its first line only, never the flattened body, which also holds the location, body and suggested fix. Both titles lowercased, HTML entities decoded, backticks and punctuation dropped, whitespace collapsed; then equal, or one contains the other.

## What a match does

| thread | the finding | chat line |
|---|---|---|
| open | dropped — already posted, and the thread still applies | `already posted: <title> (<path>:<line>) — thread still open` |
| resolved by someone other than `$ME`, whose login does not end in `[bot]` | dropped — a person closed it, so it is treated as won't-fix | `resolved by <login>, treated as won't-fix: <title> (<path>:<line>)` |
| resolved by `$ME`, by a `[bot]` login, or by a resolver the read could not name (`?`) | **kept** — your own or automation's resolution says the finding was fixed or superseded, never that someone declined it, and it is back at this head | `kept, re-raised at this head: <title> (<path>:<line>) — resolved earlier by <login or ?>` |

Every drop and every kept re-raise goes to Step 10.9's chat hand-off; none is silent. A dropped finding is not reported into loupe, so it counts toward neither `--expect-findings` nor the draft; a kept one is reported as usual.

**A blocking drop still blocks.** Judge each finding that an open thread drops by Step 10's blocking test, as if it were filed. One that is blocking is still a defect at this head, and only its comment is posted already. So it counts as blocking for the verdict and for the headline, per [summary.md](summary.md), and its chat line ends ` — blocking`. loupe cannot see it, because it is in no draft, so the verdict rule is the only thing that keeps `approve` off such a round.

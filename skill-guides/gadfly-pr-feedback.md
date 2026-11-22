---
name: gadfly-pr-feedback
summary: Work through the review feedback on your own pull request
description: >-
  Work through code-review feedback on a GitHub pull request end-to-end: fetch the outstanding feedback from all three channels — the unresolved inline threads, the review bodies, and the top-level comments a clean review posts instead of a review — triage which ones genuinely need a code fix vs. a reply-and-resolve (stale, by-design, or won't-fix), get your sign-off on that triage BEFORE changing anything, then apply the approved fixes, commit, push (with a confirm), and reply + resolve the threads. Use whenever you want to address, respond to, action, or clean up review comments on your own PR: "address the PR feedback", "handle the review comments on #123", "go through the PR comments and fix what's needed", "resolve the review threads", "respond to the bot comments on my PR". This is the inverse of /gadfly-review-pr, if installed (which critiques someone else's PR) — this acts on the critique of yours.
argument-hint: "[PR number, URL, or blank for the current branch's PR]"
---

# PR Feedback

Address review feedback on a GitHub PR end-to-end: **triage → human sign-off → fix → verify → commit/push → reply + resolve threads.**

The human-approval gate is the whole point. Reviewers — bots especially — raise comments that are stale, already handled, or simply wrong. Blindly "fixing" every comment churns the code, can regress it, and resolves threads on changes the author never agreed to. So this skill does the mechanical work (fetching threads, applying changes, posting replies, resolving) around a decision that stays with the human: what's actually worth doing.

## Step 1 — Identify the PR

From `$ARGUMENTS`: a PR number (`106`), an `org/repo#number`, or a full URL. If blank, resolve the current branch's PR:

```bash
gh pr view --json number,url,title,headRefName,baseRefName
```

Derive `OWNER`, `REPO`, and the PR number (needed for the GraphQL calls below — `gh repo view --json owner,name` if you need owner/name explicitly). Confirm the resolved PR number and title before continuing so you're working on the right one. Before reading or editing any code, verify the local `HEAD` matches the PR's `headRefName`; if it doesn't (wrong branch checked out, or a fork PR whose head isn't local), stop — triaging or pushing against the wrong branch is worse than doing nothing.

## Step 2 — Fetch all three channels

**A thread is the smallest of the three places a finding lives.** Under loupe's default `--inline blocking`, a `gadfly-review-pr` review anchors every located blocking finding inline, whatever its label, as the skill's own posting rule did before 2.0.0. Everything else — every non-blocking issue, every observation — lives only in the review body, which in a loupe review also repeats the inline findings, so a review with no blockers produces a body full of work and **zero threads**. Measured across one automated reviewer's history: **290 findings posted to review bodies against 28 posted inline.** A run that reads `reviewThreads` alone sees under a tenth of the feedback and reports the PR as answered — and on a clean review, which posts a top-level comment and no review object, it sees none of it.

Fetch the threads first. They live behind the GraphQL API — `gh pr view --comments` shows issue comments but not the resolvable inline threads or their IDs. Fetch them all with resolve state, file/line, and full comment bodies:

```bash
gh api graphql -f query='
{ repository(owner:"OWNER", name:"REPO") {
    pullRequest(number:NUM) {
      reviewThreads(first:100) {
        pageInfo { hasNextPage endCursor }
        nodes {
          id
          isResolved
          isOutdated
          comments(first:20) {
            nodes { author{login} path line originalLine diffHunk body pullRequestReview{databaseId} }
          }
        }
      }
    }
  } }'
```

If the `gh`/GraphQL call errors or returns a partial payload, stop and report — you MUST NOT treat a failed fetch as "no unresolved threads." Skip threads already `isResolved` — don't reopen settled discussion. Keep each thread `id`; you need it to reply and resolve later. Keep each first comment's `pullRequestReview.databaseId` too: loupe's inline comments carry no marker, so a thread belongs to a loupe-published review only through that id, and it takes that review's ownership (below). If the JSON is large, pipe through `python3` to print a compact per-thread summary (id, resolved, path:line, author, body).

**Both `first:` numbers are caps, not totals.** Read `pageInfo.hasNextPage`: while it is true, re-issue with `after: "<endCursor>"` and concatenate. The threads cut by an unpaginated read are silently absent from every step below, which reads identically to a PR whose threads are all resolved. A truncated set MUST NOT be reported as a complete one. `comments(first:20)` is the same trap one level down, and worse: it truncates the *newest* replies, which is where an "already fixed" answer lives, so a thread with more than 20 comments gets triaged against a stale reading of itself.

Then fetch the review bodies, which carry the rest:

```bash
gh api "repos/OWNER/REPO/pulls/NUM/reviews" --paginate --jq '.[] | select((.body // "") != "") | {id, user: .user.login, state, submitted_at, body}'
gh api "repos/OWNER/REPO/issues/NUM/comments" --paginate --jq '.[] | {id, user: .user.login, body}'
```

The same fail-fast rule governs these two calls as governs the thread query: an error or a partial payload MUST stop the run. An empty result here is indistinguishable from "no body findings", and reporting a PR as answered on a failed fetch is the exact failure this step exists to prevent.

The issue-comments call carries two things, and reading it for only one of them is how the larger half goes missing.

- **It is a findings channel.** An `<!-- ai-review … -->` result can be a top-level comment with **no review object at all**, so `pulls/{n}/reviews` never returns it — a pre-2.0 `gadfly-review-pr` clean result is one. A loupe-published review is always a review object, clean or not, so the reviews call returns it. Read a marked comment exactly as you read a review body.
- **It is the answer channel.** A body finding has no thread, so the run's own grouped answer comment (Step 8) is the only record it was addressed, and both the duplicate check and the completion check read it from here.

Read every non-empty body, and take from each the findings it states — they are numbered or bulleted under headings like "non-blocking issues" and "observations". **Body findings have no thread, so they have no `isResolved` and nothing to resolve** — that is the asymmetry the rest of this skill has to respect, not a reason to skip them. They are triaged exactly like a thread and answered in Step 8's own channel.

**An automated review is recognized by its marker.** One row per known format:

| Format | Marker | Round |
|---|---|---|
| `gadfly-review-pr` direct post | footer `gadfly-review-pr v… • reviewed <sha>` plus `<!-- gadfly-review:manifest round=N sha=… hashes=<hash>:<file>,… -->` | manifest `round=N` |
| loupe | `<!-- loupe-meta v=1 round=N … -->` under a `` reviewed `<sha>` `` footer. Its inline threads match by `pullRequestReview.databaseId` | `round=N` |
| v0 in-session | footer `` in-session review · declared skill `gadfly-review-pr` · reviewed `<sha>` `` plus `loupe-meta` | none, so latest `submitted_at` |
| `ai-review` | `<!-- ai-review … -->` on a body, comment or thread. `src=` names the producer | none, so latest `submitted_at` |

**Ownership decides where an item is answered.** Resolve `ME=$(gh api user --jq .login)` once. An automated item is **ours** only when its marker matches **and** its author login equals `ME`. A marked review by anyone else is a reviewer's feedback, however it was produced.

- **Ours** is automation output. Triage and fix it like any bot thread, but **report it in chat rather than answering it on the PR** — nobody is waiting on a reply from us to ourselves, and publishing that exchange spends a notification on every watcher for nothing.
- **A reviewer's automated review** is triaged the same way and answered on the PR like a human review (Step 8).
- **A human's review body** is where a person put their intent, and it is the one input least safe to action unread. Surface it verbatim at the Step 4 gate rather than folding it into a bucket list.

**Where a census exists, it is the checklist.** A manifest names **every** finding in that round, body and inline alike, one entry each. A `loupe-meta` census counts them as `issues + suggestions + questions + other`, one `<details>` block each. That count is what the body owes an answer, and Step 9 checks the answer comment against it rather than against a re-read. Where it disagrees with the findings you extracted, you have missed one — the census is what the posting run actually wrote. A body with neither has the findings you extracted as its checklist.

**Automated reviews stack, one per round, and only each author's newest is live.** A published round is never edited — the next round publishes another, so a PR reviewed three times holds three marked bodies whose findings overlap heavily. Triaging all of them re-raises work an earlier round already reported fixed. Per author, take the current set from the highest round (the table's Round column) and treat that author's earlier rounds as superseded: an entry absent from the newest round is already fixed or suppressed. That round's delta line (`**Since round N:** …`) names what moved and is worth quoting in the Step 4 gate. A human review is never superseded — nothing supersedes a person's second look.

## Step 3 — Triage every item, whatever channel it came from

This is the judgment step, and it only works if you **read the current code at each referenced path/line rather than trusting the comment.** Bots comment on stale diffs, hallucinate APIs, and flag things that were already changed — treat every comment as a claim to verify, not a fact. Where a comment asserts a failure ("this breaks X"), actually check it: run the test it says fails, grep for the symbol it says is missing, read the surrounding code.

Two rules govern the dismissals, because a wrong dismissal here is more expensive than a wrong fix: it closes a reviewer's thread with an answer they now have to reopen.

- **A dismissal resting on an absence MUST carry its evidence.** "Nothing else calls this", "that pattern appears nowhere", "no test covers it" — each is a search result being reported as a fact, and a search narrowed to one directory reads identically to a repo-wide one. Quote the command you ran and what it returned, and say so when the scope was narrow. Measured on a review panel doing the same job: an annotation reported at zero hits was at four under a single-directory grep, and fifteen repo-wide.
- **`isOutdated` means the line moved, not that the finding died.** An outdated thread is the most likely place to dismiss something live: the diff hunk it quotes is gone, so the comment reads as addressed. Follow the mechanism, not the citation — find where that code lives now and check whether what the reviewer described still happens. A finding whose mechanism survived a line move is a **fix** with a corrected location, not a stale thread.

**A loupe finding published inline is one item, not two.** A body `<details>` block is covered by a loupe inline thread when its `<summary>` title matches the thread's first line. Strip the dot and any `<b>label:</b>` prefix from both, and drop the backslash loupe puts before each ASCII punctuation character in the inline title only. Triage it once, as the thread, since only the thread can be resolved. The `loupe-meta` census still counts it, and the thread's reply is its answer at Step 9 — or, for our own review, its line in the chat report.

Classify each item — thread or body finding — into exactly one bucket:

- **fix** — a real problem in the current code. Note the concrete, minimal change.
- **reply-and-resolve** — worth a response but no code change: *stale* (the code already moved on), *by-design* (intentional — ideally cite a documented convention, an ADR, or the legacy behavior being matched), or *won't-fix* with a clear reason. Draft the reply text now.
- **decide** — ambiguous, architectural, or a judgment call you shouldn't make alone (an API-shape change, a cross-cutting refactor, a real trade-off). Surface it with a recommendation; don't pre-decide.
- **praise / no-action** — positive or FYI comments. Will be resolved silently.

## Step 4 — Present the triage and get sign-off (the gate)

Show a compact summary grouped by bucket — one line each: file:line · reviewer · channel (thread or body) · your classification · the proposed action (the exact change you'd make, or the reply you'd post). Lead with the **decide** items and ask for the user's call on each.

You MUST make **no** code changes, replies, resolves, or public comments until the user approves — the grouped answer comment (Step 8) is outward-facing and is covered by this gate like everything else. They may reclassify anything (fix → won't-fix, reply → fix, defer a decide item). If they only wanted the triage ("just tell me what needs doing"), stop here.

## Step 5 — Apply the approved fixes

Make the code changes for the approved **fix** items. Keep each change minimal and scoped to its comment — this is feedback cleanup, not a refactor. Where a fix corrects a real bug, add or adjust a test so the issue can't silently regress.

## Step 6 — Verify

Run the repo's own checks before claiming anything is fixed — type-check, lint, and the relevant tests. Discover how from the repo (mise tasks, `package.json` scripts, Makefile, justfile). Don't move on while anything is red, and report the actual results rather than asserting success.

## Step 7 — Commit, then push (with a confirm)

Commit the fixes with a message that matches the repo's conventions (conventional commits, the PR's ticket key, any commit-msg hook length limits). Pushing is outward-facing: you **MUST confirm with the user before pushing.** MUST NOT bypass hooks (`--no-verify`, `LEFTHOOK=0`); pre-push hooks may run the full suite — let them. If the branch was rebased/amended, use `--force-with-lease`, never `--force`.

## Step 8 — Reply and resolve the threads

Only after the fix commit is pushed, so replies can reference its SHA. A thread from our own automated review (Step 2's ownership rule) MUST NOT get a reply in any bucket: resolve it silently, leave a deferred **decide** thread open, and put what the reply would have said in the chat report.

- **fix** threads → reply with what changed + the commit SHA, then resolve.
- **reply-and-resolve** threads → post the drafted reply, then resolve.
- **praise / no-action** → resolve without a reply.
- **decide** items the user deferred → leave unresolved.
- **Body findings from a reviewer's review**, human or automated, have no thread, so they get **one** top-level comment answering all of them together — grouped by outcome, one line each, naming the commit for the fixed ones. One comment, not one per finding: the body channel exists so a review does not spend a notification per finding, and answering it thread-style undoes that. Findings from our own automated bodies (Step 2's ownership rule) are not answered here at all — they go in the chat report.

  The comment MUST open with the marker `<!-- pr-feedback:answers -->` on its own first line. It is what makes the comment findable on a re-run, and what lets a review skill posting under the same login (for example `gadfly-review-pr`, where installed) tell this artifact from an accident.

**Keep the replies short.** A reply is read by the person whose comment it answers, and it needs to carry what changed and why — not a restatement of their comment, not an apology, not a paragraph of reasoning that repeats the diff. One or two sentences plus the SHA, written to [review-prose.md](references/review-prose.md).

**A mutation that reported failure may still have landed.** Neither the thread reply nor the answer comment is idempotent: retrying one that actually succeeded posts the same text twice under a reviewer's nose. Before re-issuing anything after an error or an interruption, re-read the channel it belongs to — Step 2's thread query for a reply, its issue-comments call for the marked answer comment — and check whether it is already there. Resolving twice is harmless; posting twice is not.

```bash
# reply to a thread
gh api graphql \
  -f query='mutation($id:ID!,$body:String!){addPullRequestReviewThreadReply(input:{pullRequestReviewThreadId:$id,body:$body}){comment{id}}}' \
  -F id="THREAD_ID" -f body="reply text"

# resolve a thread
gh api graphql \
  -f query='mutation($id:ID!){resolveReviewThread(input:{threadId:$id}){thread{isResolved}}}' \
  -F id="THREAD_ID"
```

Pass the body via `-f body=` (a variable), never `-F`: `-F` reads a value starting with `@` as a file path and turns `true`, `false`, `null` and numbers into JSON types. The variable also means backticks, quotes, and newlines in the text don't need shell escaping. Watch out for bare apostrophes inside single-quoted shell strings — rephrase ("does not" not "doesn't") or pass the text as a quoted heredoc (`-f body="$(cat <<'EOF' … EOF)"`). Where a prose-check hook is installed, it checks the reply and the answers comment against review-prose.md before they post, and it refuses a body it cannot read, such as a bare `$VAR`.

## Step 9 — Report and verify completion

Re-query all three of Step 2's calls to confirm the resolved/unresolved counts match what you intended — it's easy to miss one. A body finding has no resolve state, so the check on a reviewer's body findings is the marked answer comment: it MUST exist exactly once, and it MUST name every entry in each other author's newest census where one exists (Step 2), and otherwise every finding you extracted, less the loupe findings an inline thread answers (Step 3). Our own review gets no answer comment, so the chat report is its check: it MUST cover every entry in our newest census the same way. Then summarize: which threads were fixed (with the commit), which were reply-and-resolved (with the reasoning), and which were deliberately left open for the user.

## Guardrails

- You MUST NOT commit or push without the user's explicit go-ahead; MUST NOT bypass hooks.
- The sign-off in Step 4 covers every outward-facing action: thread replies, resolves, and the grouped answer comment. Don't post anything to the PR the user hasn't seen.
- MUST NOT resolve a thread you couldn't address — a deferred **decide** item stays open so it isn't silently buried.
- Verify before you assert. A triage or a "fixed" claim built on unread code or unrun tests is worse than none.
- MUST NOT report the feedback as answered having read only the threads. The bodies are the larger channel by an order of magnitude, and a clean review leaves no review object at all — a run that reads threads alone reports a PR as done with most of its findings untouched.

## Dependencies

- Authenticated `gh` CLI (repo + PR scope) — PR resolution and the GraphQL reply/resolve calls.
- `git` — commit and push.
- `python3` *(optional)* — compact per-thread summary formatting in Step 2.

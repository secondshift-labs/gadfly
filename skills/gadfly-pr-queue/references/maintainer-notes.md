# gadfly-pr-queue maintainer notes

For whoever changes this skill, not for the model executing it — SKILL.md is loaded on every trigger and carries only what the executor needs; this file carries the contract, the semantics, and the rationale. Nothing here changes what the executor prints.

## JSON contract

`internal/queue/classify.go`, in the gadfly binary's source, emits a stable shape. Other tooling reads these keys by name, so **treat a rename as a breaking change**:

```json
{
  "generated_at": "2026-08-28T15:30:00Z",
  "viewer": "octo-viewer",
  "orgs": ["acme", "acme-internal"],
  "reviews": [{
    "repo": "acme-internal/alpha-platform",
    "number": 730, "title": "...", "url": "...", "author": "octo-author",
    "bucket": "changed_since_review", "assignment": "direct",
    "my_last_review": { "state": "COMMENTED", "at": "2026-08-27T15:56:04Z" },
    "my_last_decision": { "state": "APPROVED", "at": "2026-08-26T11:02:00Z" },
    "head_committed_at": "2026-08-28T14:37:18Z",
    "size": { "additions": 1522, "deletions": 94, "files": 25 },
    "commits_since_review": [
      { "sha": "...", "date": "...", "author": "...", "subject": "...", "is_merge": false }
    ],
    "non_merge_count": 1,
    "needs_model_pass": false
  }],
  "mine": [{
    "repo": "...", "number": 35, "url": "...", "title": "...", "stale_days": 4,
    "is_draft": false,
    "signals": {
      "ready_to_merge": true, "ci_failing": false, "has_conflicts": false,
      "reviews_since_last_push": 0, "unresolved_threads": 0,
      "changes_requested_standing": false, "unresponsive_reviewers": []
    }
  }]
}
```

`reviews` is present only for `gadfly queue requested` and `all`, `mine` only for `mine` and `all`. The command's word for the first section is `requested`, and its key here stays `reviews`. `--format json` prints this shape, and it is deliberately excluded from `allowed-tools` in SKILL.md so the executor cannot hand-format the queue; it exists for other tooling.

There is no `review_anchor` field: the anchor is a pure function of `my_last_decision` and `my_last_review`, and `report.go` derives it (`anchorOf`). It used to be a contract field and drifted out of sync with the two fields it restates — a derived fact MUST NOT travel next to its inputs.

## Reading the `reviews` section

`bucket` is first-match-wins:

| Bucket | What it means | What to do |
|---|---|---|
| `never_reviewed` | you have never submitted a review here | read it |
| `changed_since_review` | commits landed after your last review | check `commits_since_review` |
| `blocked_on_author` | your `CHANGES_REQUESTED` still stands and nothing has been pushed since it | nothing — it is their turn |
| `clear` | reviewed, nothing new | nothing |
| `team_only` | requested from a team you are in, never from you directly | your call, lowest priority |

A standing review decision is **not** the same as your last look. GitHub creates a `COMMENTED` review every time you reply in a thread, and a `COMMENTED` does not clear a `CHANGES_REQUESTED` — only an `APPROVED` from the same reviewer, or a dismissal, does. So two fields, answering different questions:

| Field | Question | States |
|---|---|---|
| `my_last_review` | did I **look** at this at all | any state, `COMMENTED` included; `null` only if you never reviewed |
| `my_last_decision` | does my verdict still **stand** | `APPROVED` or `CHANGES_REQUESTED` only; `null` when you never reviewed, or only ever commented |

Only `my_last_review` decides `never_reviewed`, so a PR you left comment-only feedback on never appears under a heading that means "I have not looked at this". Everything about whether the **code** moved — `blocked_on_author`, `changed_since_review`, `commits_since_review` and `needs_model_pass` — anchors on `my_last_decision`, falling back to when the PR opened if you never submitted one.

Both halves come from live wrong answers. Anchoring the block on `my_last_review` disagreed with GitHub's own `reviewDecision`, because GitHub creates a `COMMENTED` review on every thread reply and a reply does not lift a `CHANGES_REQUESTED`. Anchoring `changed_since_review` there was worse: a push followed by any reply fell to `clear`, which the report drops entirely, so the PR left the queue rather than being misdescribed in it. The rendered status names the anchor it used, so a count measured from the PR opening never claims to be measured from a review.

`assignment` is orthogonal to `bucket`, and it says who put the PR in front of you:

| `assignment` | Meaning |
|---|---|
| `direct` | a `REVIEW_REQUESTED_EVENT` names you, or a pending request does — this is an ask |
| `team` | only a team you are in was asked; always `bucket: team_only` |
| `none` | nobody asked you, but you have reviewed or commented here before |

Where each of those lands in the output is decided by `internal/queue/report.go`, not by the executor.

## The model pass rule

`needs_model_pass` is computed in one place, `classify.go`: the bucket is `changed_since_review`, and either more than three non-merge commits since the anchor or a standing `CHANGES_REQUESTED` from the viewer (read from `my_last_decision`, so a later reply of your own does not switch it off). The bucket gate lives in the classifier, not the renderer, so the contract never ships a flagged entry with no diff to read — `blocked_on_author` carries the same standing block but nothing pushed since it.

A `team_only` row **never** draws a marker, even carrying commits the viewer has not read. Nobody asked; the row shows its own history so the viewer can decide, and spending a diff read there inverts the section's stated lowest priority. That is deliberate — do not re-raise it.

A PR whose only new commit is a main merge comes back `non_merge_count: 0`, `needs_model_pass: false`; there is nothing there to read.

## Reading the `mine` section

Sorted by what most changes your next action: `ready_to_merge`, then a non-empty `unresponsive_reviewers`, then `changes_requested_standing` / `ci_failing` / `has_conflicts`, then the rest.

- `ready_to_merge` — approved, green, and mergeable. Merge it.
- `unresponsive_reviewers` — pending reviewers with no submitted review, requested 3 or more days ago, each with `{reviewer, requested_at, days}`. `reviewer` is a user login or `team/<slug>` — teams are chased like people. Nag or swap them.
- `changes_requested_standing` — someone's latest *decisive* review is `CHANGES_REQUESTED`. Computed per author, so a later approval from a different person cannot mask it, and over decisive states only, so the blocker's own `COMMENTED` reply cannot either.
- `reviews_since_last_push` — reviews that landed after your head commit. Someone is waiting on you.
- `unresolved_threads`, `ci_failing`, `has_conflicts`, `stale_days` — as named.

`mergeable: UNKNOWN` (GitHub still computing) never reads as mergeable, and a PR with no checks configured never reads as failing.

**Your own drafts are included here and marked `draft`.** The `reviews` search excludes drafts — nobody asks you to review one — but a stale draft with red CI is your work to finish, and hiding it is how it stays hidden.

A blocking signal outranks a silent reviewer in the rendered status: a conflicted, red, changes-requested PR says so, and the unresponsive reviewer follows as an extra rather than replacing it.

## The next complexity cliff

`statusFor` in `report.go` branches per bucket, and each branch is a true statement about a genuinely different n=0 meaning — that is why it stays. It is also the named cliff: one more bucket-specific string and the status vocabulary becomes an open template family. Before adding one, ask whether the section heading already says it.

## Known and deferred

Real, reported, and left alone on purpose. Each needs input this org does not currently produce, so none has yet produced a wrong answer:

- **The PR search reads only the first 100 results.** `issueCount` is selected and the script **dies** above that rather than reporting a partial queue — measured queue: 23. The cursor loop is not written.
- **`reviews` and `reviewThreads` read the newest 100.** Past that your own oldest reviews fall outside the window. Measured ceiling among open PRs in these orgs: 54 reviews.
- **`Date.parse(head_committed_at || 0)`** coerces to `"0"` and resolves to 2000-01-01 rather than `NaN`, so a PR with no commits at all sorts as 26 years old.
- **`assignment: direct` is permanent.** Only `REVIEW_REQUESTED_EVENT` is selected; a withdrawn request still reads as an ask.

## Gotchas

Every gotcha the code encodes — the OR-split search, pending-only `reviewRequests`, null-login Bots, thread-reply `COMMENTED` reviews, title neutralization, the batched detail fetch — lives as a comment at the exact code that handles it, in `internal/queue/search.go`, `classify.go` and `report.go`. Do not "fix" one by hand without reading the comment that says which wrong answer it produced.

The skill calls `gadfly queue`. The script in this skill's `scripts` folder, with its two modules, is what the skill called before. Nothing starts it now, because the batch skill's sweep reads the queue from `gadfly queue` too. It stays until the batch scripts become Go. `internal/queue/testdata` holds what that script printed for a fixed queue, and a test requires the same bytes from the Go code, so the two cannot drift apart while both exist.

# Reconciling a head, or a PR state, that moved mid-run

Read this four times: at Step 3.6 right after capture, at Step 8 as soon as the reviewers return, again at Step 8 immediately before Step 10 reports into loupe, and again at Step 10.9, before the hand-off opens a pane or prints a command. A long review outlives a quick `git push`.

## The check

Loupe pins the head it captured, and every location Step 10 reports MUST sit in that capture's diff. Findings anchored to a later head land on shifted lines, and loupe's footer would claim a commit nobody read. Run this as soon as the reviewers return, not only before reporting — an orchestrator holding a stale `$CUR` through Step 8 re-derives everything against the wrong commit (measured: all four reviewers silently checked out a newer head while the orchestrator kept the old one):

```bash
read -r NOW STATE CI <<<"$(gh pr view "$PR_REF" --json headRefOid,state,statusCheckRollup --jq '"\(.headRefOid[0:7]) \(.state) \([.statusCheckRollup[] | (.conclusion // .state // "") | if . == "" then "PENDING" else . end] | group_by(.) | map("\(.[0])=\(length)") | join(","))"')"
# A failed lookup leaves all three empty. Treat that as unchanged and say so, rather
# than acting on a move or a closure nobody observed.
[ -n "$STATE" ] || { echo "gh pr view failed — head and state unread, holding the captured head"; NOW="$CUR"; STATE=OPEN; }
[ "$NOW" = "$CUR" ] || echo "head moved: captured $CUR, now $NOW"
[ "$STATE" = OPEN ] || echo "PR is $STATE — see the closed-PR branch below"
echo "checks now: ${CI:-none}"
```

**The Step 10.9 read is the one that governs an action taken in the world.** A pane is a request for a human's attention, and opening one against a PR that merged spends it on nothing; the `approve` recommendation's `state == OPEN` test MUST reason from this read rather than Step 8's. Run it before composing the hand-off message, before `loupe handoff`, and before printing any command. **At 10.9 this read governs the recommendation, the pane and a Coverage note, and nothing else** — the draft is already written, so the capture branches below MUST NOT re-open it. The one write it MAY cause is summary.md's verdict-only call, which lowers the draft's `verdict` to `comment` from `approve` or from a stored `request-changes`. A head that moved after Step 10 is reported, not recaptured.

**The post-capture read is the cheap one, so it MUST NOT be skipped.** Run it right after Step 3.6 binds `$CUR`, before Step 4 spends anything. Capture refuses a PR that is not open, but nothing stops a merge a second later. Measured on one PR: the author merged 15 seconds after capture, the full review still ran, and the run learned of the merge only at Step 10.9. When `$STATE` is not `OPEN` here, say so before the fan-out. An attended run asks through `AskUserQuestion` whether to review a PR that no longer gates anything. An unattended run continues and takes the closed-PR branch below. A head that moved at this point settles by the moved-head branches below, with nothing reviewed yet to drop.

**Compare the checks line against every CI claim in Coverage.** A push that changes no finding can still flip CI: measured, a base-merge push took Jenkins from "This commit cannot be built" to green, and the review would have shipped asserting a red CI.

**Re-read the PR description at the same moment** (`gh pr view "$PR_REF" --json body`) — a description rewritten mid-run is intent that moved, exactly as a moved head is code that moved. Drop or re-anchor whatever the new body settles.

**Re-fetch the peer review threads at the same moment, too.** Step 5's fetch is a snapshot, and a run carrying it through Steps 8–10 is reading the PR as it was before the push. An author who pushes usually *replies* as they push, saying which feedback each commit answered — so a moving head is exactly when that snapshot goes stale:

```bash
gh api "repos/$PR_REPO/pulls/$PR_NUM/comments" --jq ".[] | select(.user.login != \"$ME\") | {user: .user.login, path, line, in_reply_to_id, created_at, body}"
gh api "repos/$PR_REPO/pulls/$PR_NUM/reviews"  --jq ".[] | select(.user.login != \"$ME\") | {user: .user.login, state, submitted_at, body}"
```

Measured on PR 134: the author replied on the exact line a finding anchored to, naming the cross-repo PR that explained the value, an hour before the review posted — and the finding asserted the PR recorded nothing about it. Re-checking left the severity standing but not the claim, and it read as though the author had never engaged. **A finding MUST NOT assert what a PR does or does not say without a thread read taken after the last push.**

## If the head moved

Fetch the PR ref and read the delta (`git diff $CUR..FETCH_HEAD`). Loupe MUST NOT remap a finding onto a new head, so a move is settled by choosing which capture the findings go into.

**Restack fast path — check for an identical twin before reading any delta.** A stack restack or rebase can move the head and the base without changing what the PR changes. Measured: a restack moved one PR's head mid-run to a byte-identical tree. Compare the trees and the patch series in one pass:

```bash
OLD="$HEAD_FULL"
OLD_BASE=$(loupe show --run "$RUN" --json | jq -r '.target.mergeBaseSha')
read -r NEW_BASE NEW <<<"$(gh pr view "$PR_REF" --json baseRefOid,headRefOid --jq '"\(.baseRefOid) \(.headRefOid)"')"
git fetch -q origin "pull/$PR_NUM/head" "$NEW_BASE"
T_OLD=$(git rev-parse "${OLD:?}^{tree}") && T_NEW=$(git rev-parse "${NEW:?}^{tree}") && [ "$T_OLD" = "$T_NEW" ] && echo "same tree"
RD=$(git range-diff "${OLD_BASE:?}..${OLD:?}" "$(git merge-base "${NEW_BASE:?}" "${NEW:?}")..$NEW") || RD=failed
[ -n "$RD" ] && ! printf '%s\n' "$RD" | grep -qEv '^ *[0-9]+: +[0-9a-f]+ = ' && echo "range-diff identical"
```

- **`same tree`** → the new head is an identical twin. Treat it as unchanged: capture again (Step 3.6, a new round), carry every finding with its anchor as is, and record the restack in Coverage.
- **`range-diff identical` without `same tree`** → the patches are the same and only the base moved. Capture again and keep every finding, but re-check the anchors in files the base delta also touched.
- **Anything else** → the PR's own changes moved. Take the branches below.

First learn whether the captured commit is still in the PR's history. `loupe publish` sends a review into the captured run at the captured commit when the head only gained commits on top of it, showing the human those commits and the findings on files they changed. It refuses `head-moved` when the captured commit left the history (a force-push or rebase), and for `approve` at any moved head. Compare with both sides qualified by the head repository, because GitHub answers a bare fork sha with 404:

```bash
read -r HEAD_OWNER HEAD_REPO NOW_FULL <<<"$(gh pr view "$PR_REF" --json headRepositoryOwner,headRepository,headRefOid --jq '"\(.headRepositoryOwner.login) \(.headRepository.name) \(.headRefOid)"')"
gh api "repos/$PR_REPO/compare/$HEAD_OWNER:$HEAD_REPO:$HEAD_FULL...$HEAD_OWNER:$HEAD_REPO:$NOW_FULL" --jq .status
```

`ahead` means the captured run can still publish. Any other status, or a 404, means it cannot.

- **Not `ahead`: the captured commit left the history** → the captured run cannot publish. Read the delta, drop findings the new commits fix, capture again (Step 3.6, a new round) and re-check every surviving anchor as in the touched-files branch below.
- **The move is base merges only, touching nothing under review** → there is nothing to reconcile. Report into the captured run; the tree you reviewed is still the tree the findings describe. Record it in Coverage as a base merge.
- **Delta touches none of your findings' files** → report into the captured run. Publish pins the review to `$CUR` and lists the new commits for the human; every anchor still describes the code. Say at Step 10.9 that newer commits landed unreviewed.
- **Delta touches those files** → read it, and drop findings the new commits fix. Capture again (a new round), then **re-check every surviving finding's anchor against the new round's diff, one at a time.** This is a required step, not a tidy-up: measured, one citation had shifted 11 lines and would have landed on unrelated code. Reporting into the captured run instead is not refused, but an inline comment on a line the new commits changed then shows beside the new code, and GitHub does not mark it outdated.
- **Delta too large to re-read credibly** → report into the captured run, and say in Coverage and at Step 10.9 that newer commits landed unreviewed. Step 3.5's gate then correctly re-reviews the newer head next run.

Rebind `$RUN`, `$HEAD_FULL`, `$CUR` and `$BASE_FULL` from the new result whenever a branch captures again, and say at Step 10.9 which round is live; the old one stays on disk. Then rerun Step 6's routing on the new pair, and replace the Coverage line and the risk file with its output: the old ones describe the old capture. At any moved head, Step 10 MUST NOT send `approve` as the `verdict`, and Step 10.9 MUST NOT recommend it.

**What licenses a new capture is having read the delta**, which both capturing branches do. The three captured-run branches keep the head you reviewed: one because nothing was worth reading, one because the delta missed every finding, one because there was too much. MUST NOT report into a run whose head you did not read.

## If the PR closed or merged mid-run

A closed PR changes the recommendation, not the findings. With no merge left to gate, a "Changes needed" headline and blocking inline threads are the wrong shape. When `$STATE` is not `OPEN`, reframe rather than abort — the findings are still true and still worth reading.

- **Cap every survivor at non-blocking** before Step 10 reports it.
- **Send `comment` as Step 10's `verdict`, and recommend `--action comment --inline none`** at Step 10.9. Loupe's capture refuses a PR that is not open; whether its publish accepts one that closed after capture is loupe's decision, so say that the command may refuse.
- **Say which happened, not "merged".** `$STATE` is `MERGED` or `CLOSED`, and a PR the author closed unmerged gets a summary claiming a merge that never occurred. Name the one that matches, and in both cases say that nothing here gated anything.

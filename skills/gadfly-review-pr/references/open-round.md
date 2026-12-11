# Routing the newest local round

Read this at SKILL.md Step 3.5, after the published-review check. An unpublished round on this PR may be a draft the user is partway through, one waiting on an answer, or one a run never finished; this file decides which before a reviewer is spent.

## The read

`loupe list` carries no head, so find the newest round there and read the rest from one `show`:

```bash
NEWEST=$(loupe list --json | jq -r --arg p "$(printf '%s#%s@' "$PR_REPO" "$PR_NUM" | tr 'A-Z' 'a-z')" \
  '[.runs[] | select(.ref | ascii_downcase | startswith($p))] | sort_by(.round) | last // empty | "\(.ref)\t\(.state)"')
RUN=${NEWEST%%$'\t'*}; STATE=${NEWEST#*$'\t'}
# A note needs an answer while it is open with no reply; `open` alone also matches a note already answered.
[ -n "$RUN" ] && IFS=$'\t' read -r RUN_HEAD RUN_BASE SUMMARY_SET FINDINGS INCLUDED AWAITING <<<"$(loupe show --run "$RUN" --json | jq -r '
  [.target.headSha, .target.baseSha, (.summary != ""), (.findings | length), ([.findings[] | select(.included)] | length),
   (([.notes[] | select(.status == "open") | .id] - [.replies[].noteId]) | join(","))] | @tsv')"
```

No round, or an empty `$RUN_HEAD`, continues to Step 3.6.

## The routes

"Same head" is `$RUN_HEAD` equal to `$HEAD_FULL`; "older head" is any other value. The first matching row wins.

| round | route |
|---|---|
| same head, `$STATE` `published` | Skip with Step 3.5's report. `--force` continues to Step 3.6, where capture starts a new round. |
| same head, `$SUMMARY_SET` false, `$FINDINGS` 0 | The run died before reporting. Bind `HEAD_FULL=$RUN_HEAD`, `CUR=${HEAD_FULL:0:7}` and `BASE_FULL=$RUN_BASE`, as Step 3.6 does, and continue at Step 4. |
| same head, `$SUMMARY_SET` false, findings present | The run died partway through Step 10. MUST NOT re-run the fan-out. Bind as above. Run Step 6's stat and routing to write Step 6's `…-risk.json` for `$CUR` again, even when the scratchpad holds it, because a gadfly updated since the run died can give another tier. Skip this when the resolve command printed `risk.verdict: off`. Step 10 sends the file. A rebuilt file holds only the script's verdict, so judge routing.md's risk raise again against the captured commits and write any raise into it, as summary.md says. Then write the summary per summary.md from the draft's findings, run Step 10's `summary` with `--expect-findings "$INCLUDED"` and `verdict` `comment`, because the judgment block died with the run, then Steps 10.5 and 10.9. Say at the hand-off that withdrawals may be incomplete. |
| same head, `$AWAITING` non-empty | SKILL.md's Answer mode on `$RUN`, running no reviewer. |
| same head, summary set, nothing awaiting | The draft waits on the human. Bind `RUN`, `HEAD_FULL` and `CUR` from the read, capture nothing, run no reviewer, and hand off again at Step 10.9. |
| older head, `$AWAITING` non-empty | Run the older-head compare below. `ahead` → Answer mode on `$RUN`: `publish` still sends that round at its captured commit. Any other status, or a 404 → say those notes can no longer publish, name the ref, and continue to Step 3.6. |
| older head, `$STATE` `published` | Run head-reconcile.md's restack fast path with `OLD` set to `$RUN_HEAD`, and `NEW` set to `$HEAD_FULL`. Keep the `gh` read, but only for `NEW_BASE`. `same tree` or `range-diff identical` → skip with Step 3.5's report, naming the restack. `--force` continues to Step 3.6. Anything else falls to the next row. |
| older head, nothing awaiting | Continue to Step 3.6, where capture starts a new round. |

The older-head compare is the one in [head-reconcile.md](head-reconcile.md) ("If the head moved"), with the round's head as the captured commit. MUST NOT run that file's snippet as written: here `$HEAD_FULL` is the PR's current head, so it would compare the current head with itself and answer `identical`.

```bash
read -r HEAD_OWNER HEAD_REPO <<<"$(gh pr view "$PR_REF" --json headRepositoryOwner,headRepository --jq '"\(.headRepositoryOwner.login) \(.headRepository.name)"')"
gh api "repos/$PR_REPO/compare/$HEAD_OWNER:$HEAD_REPO:$RUN_HEAD...$HEAD_OWNER:$HEAD_REPO:$HEAD_FULL" --jq .status
```

`--force` cannot help at an unpublished same-head round: capture refuses `same-head` until that round is published. Say so and name the ref. Capture refusing `same-head` is also the backstop for a round this read missed.

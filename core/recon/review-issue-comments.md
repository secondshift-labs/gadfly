---
skills: [gadfly-review-pr]
when: "the PR has top-level issue comments from other accounts"
worked-by: orchestrator
---

# Top-level issue comments that are really reviews → fetch them too

Step 5 fetches reviews and inline comments. A full independent review posted as a plain issue comment is neither, and gets missed. Measured: a PR carried a 6-Major/12-Minor review from a non-bot account as an issue comment, and the 13 commits under review were almost entirely responses to it — without it the round would have re-reported fixed work as new findings.

```bash
gh api "repos/$PR_REPO/issues/$PR_NUM/comments" --jq ".[] | select(.user.login != \"$ME\") | {user: .user.login, body}"
```

Read them for review *content*, not authorship: a long comment enumerating findings by severity is a review whatever surface it arrived on. It enters the brief the same way the others do — as claims to check, never as findings to inherit.

**Bot comments count, and a bot edits in place.** A sticky comment's body changes under the same id, so re-read it every round rather than trusting a body read earlier. Measured: one `github-actions[bot]` sticky carried four follow-up reviews; two of a round's candidate findings were already raised there.

**A CI summary comment points at the result; it is not the result.** Where one summarizes a report (accessibility, coverage, visual diff), download the artifact behind it (`gh run download <run-id> -n <artifact>`) and read that. Measured: a round concluded from the comment alone that all 7 new accessibility violations were pre-existing; the shard artifacts showed the color-contrast half was new and named the failing nodes.

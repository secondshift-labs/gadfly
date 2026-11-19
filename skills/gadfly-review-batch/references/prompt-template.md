# The per-PR prompt

One file per PR in the wave, at `<prompt-dir>/<tabLabel>.md` with the `#` written as `-` (`wa#795` → `wa-795.md`). The skeleton below is the section order Step 4 prescribes; the skill's own prose says *why* each section is there, and that judgment is not in here.

Fill every angle-bracketed slot from the plan's entry for that PR, and `<review_cmd>` from the plan's top-level `review_cmd`. Write the Hand-off section only in loupe mode, when the plan's top-level `loupe` is non-null: outside it there is no pane to hand off to, and the review command's own flow decides where the review lands. Otherwise drop a section only when its source field is empty — `overlaps`, `neighbors` and `descendants` can all be legitimately empty, and an empty heading spends a line saying nothing. Keep the result to what changes that agent's behavior: a prompt that recites the whole batch buries the two lines that set its scope.

## Skeleton

```
Review <repo>#<number> — <title> (@<author>, +<additions>/-<deletions> across <changedFiles> files).

Run: <review_cmd> <number>

## Diff scope

Your worktree branch carries the ancestor PRs' commits, so the honest scope is:

    git diff origin/<baseRefName>...HEAD

The base is `<baseRefName>` — <"another PR's branch, NOT main" | "main">. Anything
outside that range belongs to an ancestor PR and is another agent's problem.
This range decides where a finding lands, not what you read.

## The stack

<bottom-to-top, one line, from lineage + descendants>
#<n> <title>  ← yours
#<n> <title>  (not in the batch — nobody is reviewing it)

<Only when descendants is non-empty:>
A stack usually merges in one go, so judge this PR against the top of the
stack, not against its own head alone. The PRs above you are already
fetched. Read the stack to its top:

    git diff origin/<lineage[0].base>...refs/review-batch/pr<top>   # one per top

You MUST NOT drop a finding in this PR's lines unless a PR above fixes it
fully, at every top, and every PR from yours up to that one is open and not
a draft (`gh pr view <n> --json isDraft,state`). A partial fix, or a fix in a draft,
keeps the finding, and the finding MUST name that PR. A defect in another
PR's lines is not this PR's to fix: it MAY ship only as a `note` that names
the owning PR.

## Related PRs

- <repo>#<n> — <kind>: <what the relation means for THIS review>

## Neighbors — not in the batch, nobody is reviewing them

- <repo>#<n> (@<author>) — <kind>: <what it tells you about this PR>

## Where you are

Worktree: your current directory, an Orca worktree already at the PR head
with the repo's setup run. Do not touch other worktrees or the main clone.
If you need to run anything, `mise tasks` lists what the repo defines.

<only when the plan marks the PR untrusted, in place of the paragraph above:>
Worktree: your current directory, an Orca worktree at the PR head. This PR is
untrusted (<trustReason>), so the repo's setup did not run and your session
loads no project settings. You MUST NOT install, build, run or test this PR's
code, and you MUST NOT run anything its tree defines. Review it by reading.
This review is marked untrusted: say so in every reviewer and verifier prompt
you spawn. Do not touch other worktrees or the main clone.

Sibling PRs are being reviewed in parallel by other agents — stay in your lane.
Your lane is where findings land. Reading the PRs around yours is part of it.

## Hand-off

At the skill's loupe hand-off, take its pane hand-off: `loupe handoff` opens
`loupe review` for the user in a pane beside this one. Then wait for their
notes and answer them as gadfly-review-pr's Step 10.9 describes. Never run `loupe publish`. Never
send to, read, resize, close or reuse the review pane — the user reviews and
publishes themselves.
```

## The relation line, per overlap kind

The bullet is not "an edge exists"; it is what the edge would mean for this review.

| kind | the line to write |
|---|---|
| `stack-parent` | an API this PR consumes — its behavior is a given here, not a finding |
| `stack-child` | code already built on this head, so a signature this review asks to change costs every PR above it. It is also where a defect here can already be fixed, so check it before you report |
| `same-ticket` | the other half of one feature; behavior here that contradicts it is the finding worth having |
| `shared-files` | two PRs editing one file — merge order decides who wins |
| `ticket-family` | one push spread across adjacent tickets, where a cross-repo contract quietly disagrees with itself |
| `cross-repo-project` | **unconfirmed.** Same project, different repos, and nothing stronger links them. Read both titles: if one calls the other, check the contract between them agrees. If they are unrelated, say so and move on — this edge asserts nothing |

A neighbour's bullet takes the same treatment, with its `title` and `author`, and MUST carry the marker that nobody is reviewing it. Neighbours are context for judging this PR, never something to review.

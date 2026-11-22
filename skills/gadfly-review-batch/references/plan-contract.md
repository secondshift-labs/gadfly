# The plan contract

What `gadfly batch plan` writes, and what each field is for. Read this when a plan looks wrong or when changing the code that writes it; a run that only needs to launch agents does not need it.

## Top level

| field | meaning |
|---|---|
| `batch_id` | six hex of the sorted refs, e.g. `b3f2a1`. Two batches that differ at all differ in their refs, so the refs alone separate them — and a re-plan of one batch reaches the same id, which is what keeps its `launched` array. |
| `plan_path` | `/tmp/review-batch-plan-<batch_id>.json` — where `plan` wrote this file. `plan` writes it and prints the path on stdout; nothing redirects, because a hash of the refs cannot be guessed beforehand. `launch` and `wait` refuse a file whose `plan_path` is not the path they were handed, which is what stops wave 2 of one batch launching against another's plan. |
| `force` | whether `--force` was passed, so a launch is self-describing about why an already-reviewed head is in `launch`. |
| `viewer` | the authenticated GitHub login. Open-run collisions come from the local loupe store, which holds only your runs. Without loupe, it is the login whose GitHub reviews count for the skip. |
| `review_cmd` | the slash command each agent runs, from `--review-cmd`, else the setting `batch.reviewCommand`, which `REVIEW_BATCH_REVIEW_CMD` still feeds and whose built-in value is `/gadfly:gadfly-review-pr`. The prompt's `Run:` line takes it. |
| `loupe` | the loupe version on `PATH` in loupe mode, else `null`. Loupe mode needs loupe installed and `review_cmd` in the setting `batch.loupeCommands`. Null switches the skip checks to GitHub and the review worktree, drops the prompt's Hand-off section, and makes `wait` settle on the pane alone. |
| `max_concurrent` | the wave size. |
| `waves` | how many waves the batch takes. |
| `launch` | PRs to review, in launch order. |
| `skipped` | PRs dropped, each with a `skipReason`. |
| `ticket_projects` | the project keys treated as real tickets, learned from how open PRs in these repos name their branches, plus anything in `REVIEW_BATCH_TICKET_PROJECTS`. |
| `open_prs` | every open PR per repo, as fetched. Kept so a lineage can be checked without a second round trip. |
| `neighbor_repos` | repos added by `--neighbors` — fetched for ticket edges only, never cloned and never launched. |

## Per PR in `launch`

Identity and size come straight from `gh pr view`: `ref`, `repo`, `repoRoot`, `number`, `url`, `title`, `author`, `headRefName`, `baseRefName`, `headSha`, `additions`, `deletions`, `changedFiles`.

`trusted` and `trustReason` come from GitHub's REST pull (`gh api repos/<repo>/pulls/<n>`). A PR is trusted only when its head is in the base repository and its author is an `OWNER`, `MEMBER` or `COLLABORATOR`. Otherwise `trusted` is `false`, and `trustReason` is `fork`, `outside author (<association>)` or `unknown`.

| field | meaning |
|---|---|
| `tickets` | keys parsed from the title *and* the branch name, because either alone misses cases. |
| `lineage` | the chain of open PRs from the bottom of the stack up to this one, `{number, head, base}` each. Longer than the batch whenever unrequested PRs sit in the middle. |
| `descendants` | the open PRs stacked on top of this one, transitively, `{number, head, base}` each, breadth-first. Empty for the top of a stack. Independent of the batch, so a one-PR plan still carries it. |
| `overlaps` | edges to other PRs **in this batch** (see kinds below). |
| `neighbors` | `same-ticket` and `ticket-family` edges to open PRs **outside** the batch, `{kind, ref, title, author, tickets\|pairs}` each. Independent of batch size, so a one-PR plan still carries them — which is the point: `overlaps` is empty there. Free, because `plan` already fetches every open PR per repo for the lineage. A skipped PR is never a neighbour: an agent or a draft already exists on it. `shared-files` is absent by design — it needs a changed-file list per neighbour, which is one GitHub call each. |
| `repoId` | the Orca repo id of `repoRoot`. `plan` dies when Orca does not track the clone. |
| `worktreeName`, `worktree` | `review-<initials>-<n>`, the name Orca creates the worktree under; the path is Orca's workspace directory plus that name, on Orca's branch `<gitUsername>/<name>`. `worktree` is the path of the one an earlier round left, else `null` until `launch` creates it. |
| `tabLabel` | `<initials>#<number>`, e.g. `wa#795`. It titles the agent's terminal and the Orca card (`wa#795 review`), where two bare `#37`s would read alike. Nothing resolves a card by label, so this is for the reader. The one thing that reads it as a key is the prompt filename below. |
| `wave` | which wave it launches in. |
| `liveTab`, `openRun` | always `null` here; a non-null value is what moved the PR to `skipped`. |
| `publishedRun` | `{ref}` when a published loupe round exists at this exact head. Normally that moved the PR to `skipped`; under `--force` it stays in `launch` with the field set, which is the record of what was overridden. |
| `githubReview` | present only when `loupe` is null: `{id, state}` of the viewer's newest `APPROVED` or `CHANGES_REQUESTED` GitHub review at this exact head, else `null`. Under `--force` it stays in `launch` with the field set, like `publishedRun`. |
| `worktreeAtHead` | present only when `loupe` is null: whether this PR's review worktree already exists with `HEAD` at this exact head. Under `--force` it stays in `launch` set to `true`. |
| `answerRun` | `{ref}` when the PR's newest loupe round is unpublished, at an older head, and holds notes still owed an answer; otherwise `null`. The agent answers in that round, capturing nothing, when its head compare reads `ahead`, so `wait` credits it as the agent's round when nothing was captured since launch. |

The PR's changed-file list is used to compute `shared-files` and then dropped — a 49-file PR would push the plan past what is worth reading, and the intersection is the part that carries information.

## Overlap kinds

| kind | how it is found | why it matters to a reviewer |
|---|---|---|
| `stack-parent` / `stack-child` | same repo, one PR's `baseRefName` **is** the other's `headRefName`. An identity, not a guess. | the parent is an API this PR consumes; the child is code already built on what lands here. |
| `same-ticket` | intersecting ticket keys, across repos too. Keys are gated on `ticket_projects`, because `KEY-nnn` is also the shape of `UTF-8`, `SHA-256` and `RFC-2119` — ungated, two PRs that merely cite the same standard got a shared-ticket edge. | the same feature split in two. Behavior in one that contradicts the other is the finding worth having. |
| `ticket-family` | same project prefix, numbers within 4, different keys. | one push spread across adjacent tickets — `ABC-518/519/520` was one toast migration across two repos, with no shared key and no stack edge. Nothing else here would have caught it. |
| `shared-files` | same repo, intersecting changed-file paths. | two PRs editing one file: merge order decides who wins. |
| `cross-repo-project` | same project prefix, **different repos**, any ticket distance — emitted last, and only where no stronger edge already links the pair. | a **candidate**, not a claim. wa#865 (ABC-439) called mc#37 (ABC-340): two halves of one feature 99 ticket numbers apart, which `ticket-family` cannot reach and widening its window would drown. The reviewer is asked to check for a contract disagreement and told the link is unconfirmed. |

`shared-files` is same-repo only, and is computed from each PR's own delta (GitHub computes `pulls/N/files` against that PR's base), so an intersection means both PRs really edit the file — it is not an artifact of one containing the other's commits.

## Policies that override what was asked

**Waves go bottom-of-stack first.** The reviews are independent, so this is not a dependency order — it is the order the reviews are worth *reading* in, because a fundamental problem in the base PR decides whether the ones above it matter at all.

## Skip reasons

A PR is dropped, never launched, when any of these holds. Live work outranks finished work, so the order is: live agent, then draft, then published.

- **An agent is in a live terminal of the review's Orca worktree** — read from `orca worktree ps`, matched on repo id and `worktreeName`. Reported whether the agent is `working` or `done`: a done agent holds a finished review nobody has read, and a second agent in that worktree would fight it over the git index. A worktree with only plain shells, or with every terminal closed, is not a collision.
- **A published loupe round of the PR exists at its current head** — `already reviewed at this head — loupe run <ref>`. The review already ran and already reached the user, so relaunching spends a worktree, a tab and a full session to rediscover it. Publishing is terminal, so unlike the draft case there is no summary or notes test. An unpublished round at that same head holds this skip off, because that round is work `gadfly-review-pr` resumes and skipping on what was published before it would drop the draft silently. **`--force` suppresses this skip and no other**: a live tab means two agents fighting over one git index, and an unpublished draft means losing work, so neither is overridable.
- **Without loupe, the viewer already approved or requested changes at the PR's current head** — `already reviewed at this head on GitHub — review <id> (<state>)`. `COMMENTED` does not count, because GitHub files every thread reply as one, and neither does `PENDING`.
- **Without loupe, the PR's review worktree already sits at its current head** — `already launched in worktree <worktreeName> at this head — check its terminal, --force relaunches`. `launch` moves the worktree to the PR head before the agent starts, and a review command that posts nothing leaves no other record. So the skip proves a launch, not a finished review: an agent that never started or gave up is skipped too. Check the worktree's terminal, then pass `--force` to relaunch, as for the published case. There is no draft or answer-round check without loupe.
- **A finished loupe draft of the PR exists at its current head**: unpublished, with a summary set and no note awaiting an answer (open with no reply). That is a review already written, waiting on `loupe review`, so the reason line reads `draft ready for review — run loupe review <ref>`. An unpublished round at the head that has no summary, or holds an unanswered note, launches: `gadfly-review-pr` resumes it. A run at an older head does not block: the new agent's capture starts the next round.

## Launching from the plan

`gadfly batch launch <plan-path> --wave N --prompt-dir <dir>` reads each `launch` entry in that wave and launches it from the fields above. It records each launch in a `launched` array in the same file: the terminal's handle, the pane's key, the worktree and the time, with the PR's `head_sha`, the plan's `review_cmd` and `untrusted` added. Where `descendants` is non-empty, it also fetches each descendant's head and the stack's bottom base, `lineage[0].base`, which is the stack the agent judges this PR against. `wait` reads that array and nothing else. A PR is skipped as already launched while its newest launch on record, in this plan or in any other plan file of yours, can still be at work: for fifteen minutes after it, for as long as its terminal is open, and for as long as an agent is in the review's worktree. That holds whatever head and command that launch had, because the review's worktree belongs to the PR and a second terminal would share it. A terminal that is gone relaunches the PR. The new record replaces the old one, so `wait` never watches a superseded terminal. Where a record matches the PR's ref, head and command, the new launch is a later launch of that head, and its record carries `attempt` with its number. A launch after a push or for another command is the first of its head. One that failed carries `failed` with the reason and has no terminal, so `wait` passes it over. The sweep reads that number: it has a review launched twice at one head, and no more.

- Prompt files are `<tabLabel>.md` under `--prompt-dir`, the `#` written as `-` (`wa-795.md`). Keyed on the PR number alone, two repos' `#37` in one wave would read one file and the second agent would launch with the first PR's instructions — the same collision `tabLabel` itself exists to prevent.
- A missing prompt file kills the wave **before** anything opens: half a wave launched is worse than none, because a tab that started is real spend and there is no undo.
- The plan is rewritten after each launch, not once at the end, so a failure on the next PR still leaves `wait` able to see the ones that started.
- A re-plan of the same batch overwrites this file but carries its `launched` array forward, so the ref-skip above survives. A ref that is no longer in the plan stays in `launched` and is simply never looked up.
- A first launch of a head that fails prints `review-batch: launch failed for <ref> — <why>` and exits non-zero at once, with no record of it. Nothing is rolled back. A re-run passes over each ref whose launch is on record and can still be at work, so the wave can be resumed rather than relaunched. A second or later launch of a head that fails prints `<ref>: the launch failed — <why>` on stdout and is recorded with `failed`. The rest of the wave still launches, and `launch` exits non-zero at its end.
- `--dry-run` prints what each launch would do and creates nothing, not even a `launched` entry.
- The path is checked against the plan's own `plan_path` before anything opens. A mismatch dies naming both, because the failure it prevents — launching wave 2 of one batch against another batch's file — opens tabs on the wrong PRs and looks like a successful launch. A plan with no `plan_path` is refused the same way: it predates the field.
- Prompt files go under `--prompt-dir`; [prompt-template.md](prompt-template.md) holds the skeleton they are filled from.

# Reviewer worktrees — checkout, isolation, and what the tree does not carry

Read this at Step 7, before spawning reviewers, on any run whose reviewers take `isolation: worktree` or a manual scratch tree. Step 10.5 removes the trees this creates; the removal rules live in [worktree-cleanup.md](worktree-cleanup.md).

## Check out the PR head

The reviewer MUST read the *post-change* tree, not the base. Each reviewer runs with `isolation: worktree`, and that worktree starts at base — so a file-state claim ("no test for X", "no guard here", "symbol Y is undefined") is judged against code the PR has not applied yet, and posts as a false positive. Every reviewer's and verifier's first action in its worktree MUST be:

```bash
[ "$(git rev-parse --show-toplevel)" != "${INVOKING_TOP:?}" ] \
  || { echo "in the invoking checkout — isolation did not bind; stopping before checkout"; exit 1; }
git fetch origin "pull/$PR_NUM/head"          # works for fork and same-repo PRs alike
git checkout --detach "${HEAD_FULL:?}"        # the captured sha from the prompt, never FETCH_HEAD
```

**Check out the captured sha, never `FETCH_HEAD`.** Every fetch in the clone rewrites that one file, so a concurrent session's fetch between two calls repoints it. Measured: on one run `FETCH_HEAD` named an unrelated branch head twice. A head that has moved since capture fails this checkout loudly, which is the [head-reconcile.md](head-reconcile.md) case.

**The first line is the only check that runs before the damage.** When `isolation: worktree` does not bind, the reviewer starts in the shared clone, and its checkout moves the user off their branch. Measured: neither reviewer on one run got a tree, and one detached the invoking checkout before falling back to `/tmp`. `$INVOKING_TOP` is the orchestrator's own `git rev-parse --show-toplevel`, passed into every prompt, so the guard holds when the invoking checkout is itself a worktree.

**`--detach`, and MUST NOT use `gh pr checkout`.** That creates or switches to a *local branch*, and git refuses one branch in two worktrees — so it fails whenever the PR's branch is already checked out somewhere, the normal state on your own PR and for every reviewer after the first in a fan-out (measured: 8 of 8 spawns failed). Every reviewer prompt carries the full head SHA (`$HEAD_FULL`) for that checkout, so a reviewer that still cannot get a tree reads files through the API (`gh api repos/<owner>/<repo>/contents/<path>?ref=<head-sha> --jq '.content' | base64 -d`) rather than off the base tree. A shell read by sha MUST brace the variable, `git show "${HEAD_FULL}:<path>"`: zsh reads `$HEAD_FULL:s…` as a history modifier and mangles the path.

**An untrusted review checks out with hooks off.** A review is *marked untrusted* when the prompt that started the session says the PR is untrusted, as a gadfly-review-batch prompt does for a fork or an outside author. A hook path in the clone's config can run the PR's tracked scripts at checkout. So on such a review, every checkout and `git worktree add` in this file MUST run as `git -c core.hooksPath=/dev/null …`, and every reviewer and verifier prompt MUST carry the mark.

## The tree survives the run, so snapshot before spawning

`isolation: worktree` reclaims a worktree only when *unchanged*, and the checkout above moves `HEAD`. Nothing else collects them — measured on two real clones: **60 leaked trees holding 41 GB**. Removal is Step 10.5, after reporting, but its precondition MUST run before the spawns:

```bash
SID="${CLAUDE_CODE_SESSION_ID:-${SID:?no session id — outside Claude Code, generate one with uuidgen once and substitute it}}"
SNAP="${TMPDIR:-/tmp}/gadfly-review-pr-$PR_NUM-$CUR-${SID%%-*}"   # $CUR is Step 3.6's short captured head sha
git worktree list --porcelain | awk '/^worktree /{print $2}' | sort > "$SNAP-wt-before"
```

**Every scratch path here MUST carry `$SNAP`.** A fixed name (`${TMPDIR:-/tmp}/wt-before`) is session-global, so two gadfly runs sharing a `TMPDIR` overwrite each other's baselines and neither notices. Measured three times: one run read back a `head-before` it never wrote and asserted a ref move that never happened; another wrote a 1-entry snapshot and read back 3, surfacing 7 trees belonging to agents it never spawned. PR and head alone do not separate two sessions reviewing the same PR at the same head, so `$SNAP` also carries the session id. Measured: another session appended its agent id to this run's spawn log, and the narrowing selected its live tree. A worktree lock saved it. This is the `gadfly-review-pr-<pr>-<headsha7>-<purpose>` convention Step 10 uses for its loupe input files.

**Only the orchestrator takes these snapshots.** A reviewer handed this file runs its instructions inside its own worktree and clobbers the baseline the orchestrator is about to diff against. Reviewer prompts MUST carry the checkout and diff-scope rules below and MUST NOT carry this section.

Step 10.5 diffs that snapshot against a second one taken afterwards. Taken late it captures the fan-out's own worktrees, both snapshots match, and the cleanup silently reports nothing to remove. MUST NOT substitute the agents' reported paths; Step 10.5 explains why they under-report.

**Log each spawn's tree as it happens.** Step 10.5 has to narrow the snapshot diff to this run's own spawns, and by then the spawn results are many turns back:

```bash
echo "<worktree-path-or-agent-id>" >> "$SNAP-spawned"   # once per spawn, at spawn time
```

Left to memory this does not survive the gap. Measured: a run reproduced the documented 8-surfaced-for-4-created case exactly, then removed all eight and destroyed a concurrent session's review.

**Each line MUST be one bare path or agent id — no label, no spawn name.** Step 10.5 narrows with `grep -Ff`, which takes each whole line as the pattern, so `<id> <lens>` or `reviewer-security` matches no tree path. Measured three times: the narrowing selected nothing and the cleanup reported success.

**Then confirm the trees exist.** Right after the spawns, re-list worktrees and diff against `$SNAP-wt-before`. Fewer new trees than `isolation: worktree` spawns means isolation did not bind: stop those agents and switch to manual isolation mode below, rather than learn it from the head-and-ref guard afterward.

**Zero new trees is ambiguous until a reviewer has spoken**, because the diff races each agent's first action. Re-run it until the count matches or a reviewer reports its tree path. A tree that never arrives is not slowness: `isolation: worktree` bound to the session's *launch* repo, so the reviewer is checking out a different project entirely and this clone will never show one. Measured: a run whose cwd matched the PR's repo only because the session had `cd`'d there handed its reviewer a worktree of the orchestrator's own config repo. Switch any agent still to spawn to manual, and record the path of a scratch clone a reviewer made for itself — the snapshot never saw it, so Step 10.5 collects everything except that.

## No installed dependencies, and the reviewer MUST be told so

The worktree holds tracked files and nothing else — no `node_modules`, `vendor/`, `.venv`, `target/`, no generated clients or build output. Commands still *appear* to work: a test runner collects zero tests and exits clean, a typecheck emits phantom errors from unresolved imports.

**Scope that claim to installed dependencies, and MUST NOT widen it to "you cannot run anything."** The worktree inherits the session's environment — interpreters and CLIs on `PATH`, an authenticated `gh` — so a repo whose code has no install step is *fully* runnable in a bare worktree. Say what is missing (the repo's dependency tree), not what cannot be done.

**A review marked untrusted executes nothing from the PR tree.** No test, script, build step or hook runs there, with or without dependencies. Every reviewer and verifier prompt MUST carry this ban, and it overrides any instruction to run a check. Each claim that needs execution takes the second route below.

Installing is **not** the default: most reviews never need to execute, and it costs minutes and disk per worktree times every reviewer. Every reviewer prompt MUST state which dependencies are absent, and any claim resting on running something whose dependencies are missing MUST take one of two routes:

- **Provision, then prove it.** Never on a review marked untrusted: that review MUST NOT run the repo's setup task, install from the PR tree, or run the toolchain probe below, so it takes the second route. Install with the repo's own setup task (`mise run setup`, `pnpm install`, whatever its manifest defines), then run one real command whose output shows the environment works. An install that exits 0 and a suite that collects zero tests is not a working environment.
- **Or don't run it, and say so.** Cap the finding at `likely` or `unverified`, name the command you would have run, and record the gap in Coverage. MUST NOT report `confirmed` on a claim resting on a command that never ran.

A loop that verifies its own work provisions once, up front, rather than paying per reviewer.

**A long-lived environment is not automatically this commit.** Before trusting any command run against one — a running container, a dev server, a compose stack — confirm it is serving the commit under review. A bind-mount or checkout naming a different tree makes every result from it evidence about other code. Measured while reviewing PR 865: `docker inspect bi-app-1` showed the bi containers bind-mounting `…/platform-v2/services/apps/bi`, the **main clone**, so a suite run in them would have tested the reviewer's worktree not at all. Where it does not match, say so and fall back to reading; a stated gap costs a line, a wrong test result costs the finding.

**Probe the toolchain once, in the orchestrator, and pass the working invocation into every prompt** — each reviewer rediscovering it is the same tax paid N times (measured: all seven agents in one fan-out found the same stale `GOROOT`). Run the repo's build or test entrypoint once, and hand each reviewer the invocation that worked, or the one-line reason none did. **Where no invocation worked, or any finding rests on running something, that result is a required Coverage line** — the invocation, or the reason none worked. A probe that simply worked is not a gap and MUST NOT spend one of summary.md's eight lines. Measured on PR 865: no probe ran, and three of four lenses independently rediscovered the same blocker.

## Never move refs in the invoking checkout

**MUST NOT run `git checkout`, `git switch`, or any ref-moving command in the invoking repo checkout.** Every reviewer works inside its own worktree and nowhere else. Saying so in the prompt has proved insufficient — measured: one of four reviewers ran its checkout in the shared main tree and moved the user off their branch mid-run. So assert it; capture the main tree's position alongside the `wt-before` snapshot:

```bash
git rev-parse HEAD > "$SNAP-head-before"
git symbolic-ref -q HEAD > "$SNAP-ref-before" || echo "(detached)" > "$SNAP-ref-before"
git status --porcelain > "$SNAP-status-before"
```

Compare all three after the fan-out returns. **The ref decides what a moved head means.**

- **Ref changed** — the checkout was relocated. Restore it with `git switch "$(sed 's#^refs/heads/##' "$SNAP-ref-before")"`, or `git checkout --detach "$(cat "$SNAP-head-before")"` when it was `(detached)`, and say so. The short name matters: `git checkout refs/heads/x` detaches instead of switching.
- **Ref unchanged on a branch, head moved** — someone committed or rebased on that branch, usually a concurrent session. MUST NOT restore it; report it. Measured: a commit and a rebase from another session's ticket landed mid-run, and a restore would have undone them.

**The third file is there because the other two cannot see a file being added.** A ref comparison passes unchanged while the clone gets dirtier: measured, a browser step called with a *relative* filename wrote a PNG into the repo root plus a `.playwright-mcp` directory, which the head-and-ref guard reported as clean and Step 10.5 did not touch, since it removes worktrees only. Any step that writes an artifact — a screenshot, a rasterized asset, a downloaded reference — MUST write it into the session scratchpad, never a relative path that resolves into the repo. New entries in `status-before`'s diff are that rule failing; report them rather than committing or deleting anything. `$SNAP`, for the reason above: measured, a concurrent gadfly run in another clone overwrote both files, and the comparison reported this checkout sitting on that clone's branch — a move that never happened.

## Diff scope — GitHub's file list, never a local ref

The authoritative change set is the PR's, computed by GitHub as merge-base..head. The worktree's local `main`/base MAY be behind the real base, so a reviewer-computed `git diff main...HEAD` sweeps in files that are not in the PR and misattributes any finding on them. The reviewer MUST scope strictly to the PR's own file list (from Step 6, passed into the prompt), and if it needs the patch itself it MUST use `gh pr diff "$PR_REF"`, or `git diff origin/<base>...HEAD` after `git fetch origin <base>`.

**The orchestrator's brief follows the same rule.** Any base context it hands a reviewer — the pre-patch revision, what `main` already contains — MUST come from `git merge-base origin/<base> $CUR` after that fetch, never the local base branch, and MUST name any divergence between local and remote. Measured twice: a base taken from a local tip made a PR appear to delete functions it never touched, and a local `main` carrying an unpushed commit told three lenses a migration had already landed.

## Manual isolation mode (when Step 3 set `manual`)

Default is `isolation: worktree`, used by Step 7 reviewers and Step 8's verifier panel. When Step 3 set the mode to `manual`, those spawns fail — create one scratch worktree per agent yourself, from the clone, and hand each agent its path:

```bash
git fetch origin "pull/$PR_NUM/head"
git worktree add --detach "${TMPDIR:-/tmp}/gadfly-review-pr-$PR_NUM-<lens>" "${HEAD_FULL:?}"   # one per reviewer AND per verifier
```

`--detach` lets multiple worktrees sit at the same head. Spawn every otherwise-worktree-isolated agent (Step 7 reviewers, Step 8 verifiers) WITHOUT `isolation: worktree`, opening each prompt with: "Work entirely inside `<path>`, already checked out at the PR head — cd there first and treat it as the post-change tree." Skip the in-worktree checkout above. **Step 10.5** removes these along with the isolation-created ones.

## In-place mode (the invoking checkout is a dedicated review worktree)

When the invoking checkout is a linked worktree made for reviewing this PR — an Orca review worktree, never the user's working clone — and it already sits at the PR head, read-only reviewers MAY run in it instead of in trees of their own. A per-reviewer tree adds nothing there, and it lacks the installed dependencies the invoking tree already has. Measured: one run put 4 agents in place, created zero trees, and left the checkout unchanged. Confirm all three before spawning:

```bash
[ "$(git rev-parse --absolute-git-dir)" != "$(git rev-parse --path-format=absolute --git-common-dir)" ] \
  || { echo "not a linked worktree — use a worktree mode"; exit 1; }
[ "$(git rev-parse HEAD)" = "${HEAD_FULL:?}" ] || { echo "not at the PR head — use a worktree mode"; exit 1; }
[ -z "$(git status --porcelain)" ] || { echo "checkout is dirty — use a worktree mode"; exit 1; }
```

Then take the head, ref and status snapshots from "Never move refs" and compare them after the fan-out, as on any run. Here they are the only guard, so any change in them is a finding against a reviewer. Spawn the agents WITHOUT `isolation: worktree` and skip the in-worktree checkout above, whose first line refuses this checkout by design. Tell each agent to treat the current checkout as the post-change tree and to write nothing in it. An agent that applies a diff, builds, or installs MUST NOT run in place: give it a tree per manual isolation mode. Step 10.5 then has no trees of its own to remove. Skip its removal half and still run its branch sweep.

# Removing the worktrees a run created

Read this at Step 10.5, after reporting into loupe, on any run whose reviewers or verifiers took `isolation: worktree` or a manual scratch tree.

The reviewer and verifier worktrees survive the run and nothing else collects them: `isolation: worktree` reclaims a tree only when it is *unchanged*, and Step 7's first instruction moves `HEAD` — `git checkout --detach` does that just as `gh pr checkout` did, so replacing the command did not remove the leak. Left alone they accumulate: **60 leaked trees holding 41 GB** across two clones.

**Do not rely on the agents to tell you where they were.** Only some spawn results carry a `worktreePath`, so a list assembled from agent reports silently misses the rest — measured at 2 of N on one run. Snapshot before the fan-out and diff after, which is exact regardless of what any agent reported:

`$SNAP-wt-before` and `$SNAP-spawned` were both written back in **Step 7** — the snapshot before the spawns, or both describe the same tree list, and the spawn log as each spawn happened. `$SNAP` is that step's run-scoped prefix (`${TMPDIR:-/tmp}/gadfly-review-pr-$PR_NUM-$CUR-${SID%%-*}`, with `$SID` derived as that step does), and re-derive it here: a fixed name is shared by every concurrent run and reading one back gives you another run's trees.

Take the second snapshot now, diff, and **narrow to this run in the same pipeline**:

```bash
git worktree list --porcelain | awk '/^worktree /{print $2}' | sort > "$SNAP-wt-after"
[ -s "$SNAP-spawned" ] || { echo "no spawn log for this run — removing nothing"; exit 1; }
while read -r p; do
  [ -n "$p" ] || continue
  case "$p" in /*) realpath "$p" 2>/dev/null || printf '%s\n' "$p" ;; *) printf '%s\n' "$p" ;; esac
done < "$SNAP-spawned" > "$SNAP-spawned-real"
[ -s "$SNAP-spawned-real" ] || { echo "spawn log holds no usable entry — removing nothing"; exit 1; }
comm -13 "$SNAP-wt-before" "$SNAP-wt-after" | grep -Ff "$SNAP-spawned-real" > "$SNAP-mine"
[ -s "$SNAP-mine" ] || { echo "spawn log has $(wc -l < "$SNAP-spawned") entries and matched no new tree — removing nothing"; exit 1; }
```

**Those `-s` guards are load-bearing, not defensive dressing.** `grep -Ff` matches every input line when its pattern file is empty (the Bash tool's `grep`) or holds a blank line (`/usr/bin/grep`), measured on macOS. A log written with an unset variable is all blank lines, so both the raw and the filtered log are checked: without them a run would select the entire diff — the exact whole-diff removal this narrowing exists to stop, arriving through the step meant to prevent it. Same family as the `|| echo 0` trap below: a check whose failure mode is *permits everything*.

**The last guard catches the opposite direction.** A log that matches nothing selects zero trees, exits 0, and reads exactly like a clean run: measured at 9 spawned, 9 in the diff, 0 narrowed. A labeled line (`<id> <lens>`) or a spawn name matches no path, and neither does `/var/...` against git's `/private/var/...` — which is why the log goes through `realpath` first.

**The snapshot bounds the set; this run's own spawns narrow it — and the narrowing MUST be a file, not a memory.** `comm -13` defines its result from a time window, so a tree created by concurrent activity inside that window lands in the diff without belonging to this run — measured: 8 trees surfaced for a run that created 4. That is why the removal loop below reads `$SNAP-mine` and never the raw `comm` output. Prose alone did not hold it: a later run reproduced the 8-for-4 case exactly, iterated the whole diff, and **destroyed a concurrent session's review**. The diff is a path list ready to loop over while the spawn ids sit many turns back in tool results, so the correct version takes work the wrong version does not — which is why Step 7 writes the log as it goes. MUST leave alone any tree in the diff that `$SNAP-spawned` does not claim.

`${TMPDIR:-/tmp}`, not bare `$TMPDIR`: the variable is set on macOS and routinely unset in Linux containers and under cron, where `"$TMPDIR/wt-after"` resolves to `/wt-after` — permission-denied for a normal user, and a write at the filesystem root for the root user a containerised run often is.

**Removing the tree leaves the branch, and the branch half is the half that gets skipped.** `git worktree remove` deletes the directory and its administrative entry and nothing else, so every `isolation: worktree` spawn leaves a `worktree-agent-*` ref behind for as long as the clone lives — invisible to `git worktree list`, which is why a cleanup reading only that list reports itself complete. Measured at 26, 50, 130 and 135 stale refs in four clones; one run removed nine trees and deleted zero branches. It gets skipped because it reads as an appendix, so it is not one — both halves are below, in the order they run, and **Step 10.9 MUST report a count for each**. A step nobody sees a number for is a step nobody can tell was skipped.

```bash
while read -r tree; do
  # raise the Bash timeout; see below
  git worktree remove --force "$tree" </dev/null   # never let git read the loop's stdin
  [ ! -e "$tree" ] || echo "survived: $tree"
done < "$SNAP-mine"
git worktree prune
```

**The loop variable MUST NOT be `path`.** zsh ties `path` to `PATH`, so `read -r path` empties the command search path and every `git` after it is `command not found`. Measured: all 4 removals failed and `git worktree prune` died that way, then all succeeded outside the loop. Bash has no such tie, which is why the break looks intermittent. Every `git` inside a `while read` loop also takes `</dev/null`, so it cannot consume the list the loop reads. **And an exit 0 is not a removal:** two runs reported every tree removed while the directories survived to the next call. Step 10.9 MUST report survivors beside the removed count.

MUST remove only this run's trees; a clone holds worktrees from other work and a blanket sweep takes those too. MUST NOT unlock a locked one — `--force` does not override a lock, and the reason names the pid of the agent still holding it. Say in the report which were skipped and why; a bare removal failure reads as a broken cleanup rather than a working one.

**The branches, unlike the trees, are swept across the whole namespace.** `refs/heads/worktree-agent-*` belongs to the harness and to nothing a person made, and the guard below deletes a ref only when every commit on it is reachable from some other ref — so it cannot lose work, whichever run left it. That is what makes a sweep right here and wrong one paragraph up: removing a live tree destroys a concurrent session's checkout, while deleting a fully-reachable ref costs nobody anything, and narrowing the sweep to this run is what let 135 of them accumulate. The one exception is a branch whose agent tree is still live. Step 7 detaches every agent tree, so `-d` sees no checkout and its protection never fires. Measured: a sweep deleted two concurrent sessions' refs that way. So the loop skips any branch whose `agent-<id>` still names a tree in `git worktree list`.

```bash
git worktree list --porcelain | awk '/^worktree /{n=split($2,a,"/"); print a[n]}' > "$SNAP-wt-live"
git for-each-ref --format='%(refname:short)' 'refs/heads/worktree-agent-*' > "$SNAP-branches"
deleted=0 forced=0 unique=0 live=0 checked=0 other=0 absent=0
while IFS= read -r b; do
  [ -n "$b" ] || continue
  if grep -qxF "${b#worktree-}" "$SNAP-wt-live"; then
    live=$((live+1)); echo "kept $b — its agent tree is still live"; continue
  fi
  n=$(git for-each-ref --format='^%(refname)' refs/heads refs/remotes </dev/null \
        | grep -vxF "^refs/heads/$b" | git rev-list --count "$b" --stdin)
  if [ "$n" != 0 ]; then
    unique=$((unique+1)); echo "kept $b — ${n:-uncounted} unique commits"; continue
  fi
  if git branch -d "$b" </dev/null >/dev/null 2>"$SNAP-branch-err"; then
    deleted=$((deleted+1)); echo "deleted $b"
  elif grep -qE 'checked out at|used by worktree at' "$SNAP-branch-err"; then
    checked=$((checked+1)); echo "kept $b — checked out in a worktree"
  elif grep -q 'not fully merged' "$SNAP-branch-err" && git update-ref -d "refs/heads/$b" </dev/null; then
    deleted=$((deleted+1)) forced=$((forced+1)); echo "deleted $b — reachable elsewhere, past a 'not fully merged' refusal"
  else
    other=$((other+1)); echo "kept $b — $(head -n 1 "$SNAP-branch-err")"
  fi
done < "$SNAP-branches"
while IFS= read -r s; do
  case $s in
    */agent-*) id=${s##*/} ;;
    */*) continue ;;   # a manual scratch tree, which never had a branch
    "") continue ;;
    *) id=agent-${s#agent-} ;;
  esac
  grep -qxF "worktree-$id" "$SNAP-branches" || absent=$((absent+1))
done < "$SNAP-spawned"
echo "branches: $deleted deleted ($forced past 'not fully merged'), $absent already absent; kept $unique with unique commits, $checked checked out, $live with a live agent tree, $other other"
```

**Step 10.9 MUST report the loop's summary line whole.** That line is what shows the guard ran. `N deleted / 0 kept` is the normal result: Step 7 detaches every agent tree, so no agent branch is checked out, and a clone with no unique agent commits keeps nothing. "Already absent" is normal too, because the harness often deletes a spawn's branch itself. Measured: one run found none of its six refs left to sweep. The failure signature is a missing summary line. Measured: a run reported 5 trees removed and 6 branches deleted with no kept count, having replaced this whole block with a `-D` on a name match. The refs were orphans and nothing was lost, which is exactly why the number alone looked correct.

**The count is the decision, not `git branch -d`, and that is why the refs pile up.** `-d` refuses unless the branch is merged into the *current* `HEAD`, while a reviewer branch is created at the PR head or `origin/<base>` — so from a session sitting on a feature branch, or in a clone whose local `main` is a few commits stale, it refuses **every** branch as "not fully merged" over ordinary upstream commits by other authors. Measured 4/4, 5/5 and 6/6 refused across four runs, on branches holding nothing. Read as *something committed here* — the rare case — it stops the sweep dead; that reading is what left 135 refs in one clone.

The count asks the question `-d` is reaching for, against every other ref in the clone rather than one branch tip. So at `n = 0` a refusal from `-d` is about `-d`'s narrower test, not about the branch. The loop splits the two refusals that reach it there, and they MUST NOT be treated alike:

- **"not fully merged"** — the stale-base case above. `git update-ref -d` is warranted, because the count already established what `-d` could not see.
- **"checked out at"** (newer git: "used by worktree at") — a live worktree, possibly a concurrent session's. `-d` is protecting it, so the loop keeps it. MUST NOT write `-d || update-ref -d`, which bypasses that protection.

MUST NOT reach for `-D`, which asks nothing and cannot tell those two apart either.

**A pre-check that cannot run MUST refuse, not pass.** The trap is the fallback: `2>/dev/null || echo 0` on a count yields `0 unique commits` and reads as *safe to delete* for every branch at once. Measured: a check written that way reported 26 branches safe on a command that never ran. The form above fails the other way by construction. An empty ref list leaves nothing to subtract, so the count becomes the branch's whole history and the guard refuses. A failed count is empty, not `0`, and the loop keeps the branch. Keep that property in anything replacing it, and MUST NOT bolt an `|| echo 0` onto it.

**Keep the loop's shape, because each piece fixes a measured break.** zsh does not word-split an unquoted `$(...)`. A `for b in $(...)` loop therefore ran zero times and reported 0 deleted / 0 kept, and `--not $(...)` handed `rev-list` the whole ref list as one argument. `--not` also does not apply to revs read by `--stdin`, so each ref on stdin carries its own `^`.

**Dirty is expected here, not a reason to keep the tree.** A reviewer worktree is dirty by construction — it has the PR head checked out, and several apply a diff or build scratch copies. Refusing to remove a dirty tree therefore refuses to remove almost all of them, which is the leak this step exists to close. Remove it when the only changes are ones this run caused; keep it, and say so, only when it holds work you cannot account for.

**Give the removal room to finish.** On a large repo `git worktree remove --force` can exceed the Bash tool's default 2-minute timeout, and a kill mid-`rm` leaves a directory with no `.git`, which then fails every later validation and cannot be removed the normal way. Raise the timeout for this call rather than discovering that afterwards; `git worktree prune` afterwards clears the administrative entry for anything already gone.

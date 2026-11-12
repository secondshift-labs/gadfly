'use strict';

const { createHash } = require('node:crypto');
const { realpathSync } = require('node:fs');
const { basename, dirname, join, resolve } = require('node:path');

// Kept away from the GitHub half so it can be tested without a network.

// Every review is its own Orca card, and two repos' bare `#37` would be the
// same card title to the person reading the board. Nothing looks a card up by
// this label, so it is for the human. What IS a key is the prompt filename.
function tabLabelFor(repo, number, overrides = {}) {
  return `${repoAbbrev(repo, overrides)}#${number}`;
}

// Initials of the hyphen-separated segments: `api-platform` is `ap`. Two repos
// whose initials agree would share a label, so one of them takes a label from
// the overlay's `batch/abbrev.json`. The label MUST NOT depend on which PRs are
// in the batch, or a repo's label moves from run to run.
function repoAbbrev(repo, overrides = {}) {
  const name = repoName(repo);
  return Object.hasOwn(overrides, name) ? overrides[name] : initials(name);
}

function repoName(repo) {
  return repo.split('/').filter(Boolean).pop().replace(/^\./, '').toLowerCase();
}

function initials(name) {
  const parts = name.split('-').filter(Boolean);
  if (parts.length > 1) return parts.map((part) => part[0]).join('');
  return name.slice(0, 3);
}

// Orca owns the checkout: its path is Orca's workspace directory plus this
// name, and its branch is Orca's `<gitUsername>/<name>`. The name is the only
// part we choose, so it is what finds a worktree left from an earlier round.
function worktreeNameFor(repo, number, overrides = {}) {
  return `review-${repoAbbrev(repo, overrides)}-${number}`;
}

// The Orca worktree from an earlier round of this PR, out of `worktree ps`.
function findWorktree(worktrees, repoId, name) {
  return worktrees.find((w) => w.repoId === repoId && basename(w.path ?? '') === name) ?? null;
}

// A label in the overlay's table can be added or changed between rounds, and a
// worktree under the old label may still hold a live agent. Matching any label
// for this repo and PR keeps a plan from starting a second agent beside it.
function findReviewWorktree(worktrees, repoId, number, name) {
  const anyLabel = new RegExp(`^review-[^-/]+-${number}$`);
  const matches = worktrees.filter((w) => w.repoId === repoId && anyLabel.test(basename(w.path ?? '')));
  return matches.find((w) => findLiveTab(w))
    ?? findWorktree(matches, repoId, name) ?? matches[0] ?? null;
}

// An agent in a live terminal of the planned worktree is a review someone
// started, busy or finished and unread. A second agent there would fight it over
// the index, so the PR is dropped either way. Agent history in a worktree with
// no live terminal is not a collision.
function findLiveTab(worktree) {
  if (!worktree || !(worktree.liveTerminalCount > 0)) return null;
  const agent = (worktree.agents ?? [])[0];
  return agent ? { pane_id: agent.paneKey, agent_status: agent.state ?? 'unknown' } : null;
}

// What routing a loupe round needs from one `show`: its head, its summary, and
// the notes still owed an answer. `open` alone is not owed one — a note already
// replied to is waiting on the user, not on an agent.
function roundFacts(show) {
  if (!show) return null;
  const answered = new Set((show.replies ?? []).map((r) => r.noteId));
  return {
    headSha: show.target?.headSha ?? null,
    summary: show.summary ?? '',
    awaiting: (show.notes ?? []).filter((n) => n.status === 'open' && !answered.has(n.id)).map((n) => n.id),
  };
}

// A summary is the last thing a review run writes, so a round without one never
// finished reporting.
function isFinished(facts) {
  return Boolean(facts?.summary) && facts.awaiting.length === 0;
}

// Only a finished draft at the PR's head collides: only the user can take it further.
// A round that died before its summary, or holds a note nobody answered, is work
// gadfly-review-pr resumes. `factsByRef` is read per candidate by the caller
// because `loupe list` carries no head, summary or notes.
function runCollision(runs, repo, number, factsByRef, headSha) {
  const prefix = `${repo}#${number}@`.toLowerCase();
  const newest = runs
    .filter((r) => r.ref?.toLowerCase().startsWith(prefix) && r.state !== 'published')
    .filter((r) => headSha && factsByRef[r.ref]?.headSha === headSha)
    .sort((a, b) => (b.round ?? 0) - (a.round ?? 0))[0];
  return newest && isFinished(factsByRef[newest.ref]) ? { ref: newest.ref } : null;
}

// A published round at this head is a review that already ran and already
// reached the user, so a fresh agent rediscovers it at the cost of a worktree, a tab
// and a session. Publishing is terminal — a published round cannot be
// half-written — so unlike `runCollision` there is no `isFinished` test.
function publishedCollision(runs, repo, number, factsByRef, headSha) {
  const prefix = `${repo}#${number}@`.toLowerCase();
  const mine = runs.filter((r) => r.ref?.toLowerCase().startsWith(prefix));
  const atHead = (r) => Boolean(headSha) && factsByRef[r.ref]?.headSha === headSha;
  // An unpublished round at this head is work `gadfly-review-pr` resumes, and it
  // outranks whatever was published before it: `runCollision` has already taken
  // the finished ones, so what reaches here died mid-report. Skipping on the
  // published round would drop that draft silently.
  if (mine.some((r) => r.state !== 'published' && atHead(r))) return null;
  const newest = mine
    .filter((r) => r.state === 'published')
    .sort((a, b) => (b.round ?? 0) - (a.round ?? 0))[0];
  return newest && atHead(newest) ? { ref: newest.ref } : null;
}

// gadfly-review-pr routes on the PR's newest round. Unpublished, at an older
// head and owed an answer, it is answered in place when the head compare reads
// `ahead`, and nothing new is captured, so `wait` needs this ref to credit it.
// The compare is the agent's to run; this only marks the round it may use.
function answerRound(runs, repo, number, factsByRef, headSha) {
  const prefix = `${repo}#${number}@`.toLowerCase();
  const newest = runs
    .filter((r) => r.ref?.toLowerCase().startsWith(prefix))
    .sort((a, b) => (b.round ?? 0) - (a.round ?? 0))[0];
  const facts = newest?.state === 'published' ? null : factsByRef[newest?.ref];
  return headSha && facts?.headSha && facts.headSha !== headSha && facts.awaiting.length ? { ref: newest.ref } : null;
}

// Without loupe, GitHub is the only record of a review that already ran. Only
// a decision counts, as in pr-queue: GitHub files every thread reply as a
// COMMENTED review, and a PENDING one has not reached the author.
const DECISIONS = ['APPROVED', 'CHANGES_REQUESTED'];
function githubReviewAtHead(reviews, login, headSha) {
  if (!login || !headSha) return null;
  const hit = reviews
    .filter((r) => r.login?.toLowerCase() === login.toLowerCase() && r.commit === headSha && DECISIONS.includes(r.state))
    .sort((a, b) => String(b.submittedAt ?? '').localeCompare(String(a.submittedAt ?? '')))[0];
  return hit ? { id: hit.id, state: hit.state } : null;
}

// Each batch needs its own plan file, or a second batch planned mid-launch
// overwrites the first's and wave 2 opens tabs on the wrong PRs. The id is the
// refs alone, so a re-plan of one batch reaches the same file and keeps the
// `launched` array that stops a second tab opening on a PR already under review.
function batchId(refs) {
  return createHash('sha1').update([...refs].sort().join(' ')).digest('hex').slice(0, 6);
}

function planPathFor(id) {
  return `/tmp/review-batch-plan-${id}.json`;
}

// `/tmp` is a symlink to `/private/tmp` on macOS and agent scratchpads are
// spelled the long way, so comparing the strings accuses the caller of a
// cross-batch launch over one file spelled two ways. The directory is resolved
// rather than the file, so a `plan_path` nothing has written yet normalizes.
function samePath(a, b) {
  const real = (p) => {
    try {
      return join(realpathSync(dirname(p)), basename(p));
    } catch {
      return resolve(p);
    }
  };
  return real(a) === real(b);
}

// `launch` and `wait` are handed the path as an argument, so nothing else
// notices when that argument names a different batch's plan than the wave
// belongs to. Returns the refusal text, or null when the two agree.
function planPathMismatch(argvPath, planPath) {
  if (!planPath) {
    return `${argvPath} carries no plan_path — it was written by an older review-batch, so re-run \`review-batch plan\` and use the path it names`;
  }
  if (samePath(argvPath, planPath)) return null;
  return `${argvPath} holds a plan whose own plan_path is ${planPath} — one batch's wave MUST NOT be launched against another batch's plan`;
}

// A push or a different review command makes an earlier launch history, not a
// live review. A record with no head_sha or review_cmd predates those fields and
// still counts, so an old plan never opens a second tab.
function launchedFor(launched, pr, reviewCmd) {
  return (launched ?? []).find((l) => l.ref === pr.ref
    && (l.head_sha ?? pr.headSha) === pr.headSha
    && (l.review_cmd ?? reviewCmd) === reviewCmd) ?? null;
}

// The PRs stacked above this one, and the stack's bottom base, for launch-tab
// to fetch: the agent judges this PR against the stack's top, and a fetch from
// its own terminal would stop on a permission prompt.
function stackArgs(pr) {
  const above = pr.descendants ?? [];
  if (!above.length) return [];
  const bottom = pr.lineage?.[0]?.base;
  return [
    ...above.flatMap((d) => ['--stack-pr', String(d.number)]),
    ...(bottom ? ['--stack-base', bottom] : []),
  ];
}

module.exports = {
  repoAbbrev,
  tabLabelFor,
  worktreeNameFor,
  findWorktree,
  findReviewWorktree,
  findLiveTab,
  roundFacts,
  isFinished,
  runCollision,
  publishedCollision,
  answerRound,
  githubReviewAtHead,
  batchId,
  planPathFor,
  planPathMismatch,
  launchedFor,
  stackArgs,
};

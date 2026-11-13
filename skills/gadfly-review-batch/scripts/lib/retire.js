'use strict';

// Pure: what the sweep closes or removes once a review is finished. A finished
// review's tab is closed while its PR is open, so a follow-up round still finds
// the worktree. The worktree, its branch and its private ref go once the PR is
// merged or closed.

const { keepReason } = require('./cleanup.js');

// The PR number in a `review-<abbrev>-<n>` worktree name, which `worktreeNameFor`
// builds. Within one repo the number is the PR. A label from repo initials can
// hold `.` or `_`, so this accepts any label the plan lookup in placement.js
// accepts, or a review with such a label is never swept or retired.
function prOfReviewName(name) {
  const m = /^review-[^-/]+-(\d+)$/.exec(name ?? '');
  return m ? Number(m[1]) : null;
}

// `none` when loupe holds no round of this PR, `unpublished` when any round is
// in a state other than published, else `published`. A PR run's ref is
// `owner/repo#N@round`.
function loupeState(runs, repo, number) {
  const prefix = `${repo.toLowerCase()}#${number}@`;
  const mine = (runs ?? []).filter((r) => (r?.ref ?? '').toLowerCase().startsWith(prefix));
  if (!mine.length) return 'none';
  return mine.every((r) => r.state === 'published') ? 'published' : 'unpublished';
}

// Why an agent's tab stays open, or null to close it. A tab is finished only
// when every round of its PR is published and the agent has rested an hour.
function tabKeepReason({ agent, loupe, nowMs, minIdleMs }) {
  if (agent.interrupted === true) return 'the turn was interrupted';
  if (agent.state === 'working') return 'the agent is working';
  if (agent.state === 'waiting') return 'the agent is waiting on you';
  if (agent.state === 'blocked') return 'the agent is blocked on a prompt';
  if (agent.state !== 'done' && agent.state !== 'idle') return `the agent is in an unknown state '${agent.state}'`;
  if (loupe === 'unpublished') return 'an unpublished loupe round';
  if (loupe !== 'published') return 'no loupe round for this PR';
  if (!Number.isFinite(agent.stateStartedAt)) return 'Orca gives no time the agent came to rest';
  const rested = nowMs - agent.stateStartedAt;
  if (rested < minIdleMs) return `at rest for ${Math.round(rested / 60000)}m`;
  return null;
}

// Why a merged or closed PR's review worktree stays, or null to remove it.
// `facts` are `treeFacts` for the worktree. Its commits are judged by
// `branchKeepReason` before the branch goes, so reachability is not a reason here.
function retireKeepReason({ prState, loupe, agents, facts, nowMs, minIdleMs }) {
  if (prState === 'OPEN') return 'the PR is open';
  if (prState !== 'MERGED' && prState !== 'CLOSED') return 'the PR is in an unknown state';
  if (loupe === 'unpublished') return 'an unpublished loupe round';
  for (const a of agents ?? []) {
    if (a.interrupted === true) return 'an agent in it was interrupted';
    if (a.state !== 'done' && a.state !== 'idle') return `an agent in it is ${a.state}`;
  }
  return keepReason({ ...facts, reachable: true }, { nowMs, minIdleMs, reviewWorking: null });
}

// Why a retired review's branch stays, or null to delete it. `onPrRef` means its
// tip is the fetched PR head or an ancestor of it, which GitHub keeps under
// `refs/pull/N/head`. `onOtherRef` means another local ref contains it.
function branchKeepReason({ onPrRef, onOtherRef }) {
  if (onPrRef || onOtherRef) return null;
  return 'it holds commits found on no other ref, so deleting it would lose them';
}

module.exports = { prOfReviewName, loupeState, tabKeepReason, retireKeepReason, branchKeepReason };

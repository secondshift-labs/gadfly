'use strict';

const { basename } = require('node:path');

// Pure: `review-batch sweep` feeds it `git worktree list --porcelain` and the
// facts it gathered per tree, and gets back which leftover subagent trees go.

function parsePorcelain(text) {
  const trees = [];
  let cur = null;
  for (const line of String(text ?? '').split('\n')) {
    if (line.startsWith('worktree ')) {
      cur = { path: line.slice('worktree '.length), head: null, branch: null, detached: false, locked: false, prunable: false };
      trees.push(cur);
    } else if (!cur) {
      continue;
    } else if (line.startsWith('HEAD ')) cur.head = line.slice(5);
    else if (line.startsWith('branch ')) cur.branch = line.slice(7);
    else if (line === 'detached') cur.detached = true;
    else if (line === 'locked' || line.startsWith('locked ')) cur.locked = true;
    else if (line === 'prunable' || line.startsWith('prunable ')) cur.prunable = true;
  }
  return trees;
}

// gadfly-review-pr's reviewers and verifiers take `isolation: worktree`, which
// names a tree `agent-<hex>` under the clone or `<repo>-agent-<hex>` beside it.
function isSubagentTree(path, repoName) {
  const name = basename(path);
  const lower = name.toLowerCase();
  const prefix = `${repoName.toLowerCase()}-`;
  return /^agent-[0-9a-f]+$/.test(lower.startsWith(prefix) ? lower.slice(prefix.length) : lower);
}

// The leftover subagent trees of one clone. The first porcelain entry is the
// main worktree, which is never one. A locked tree names the pid still holding
// it, and `--force` does not override a lock, so it is kept and said so.
function subagentTrees(trees, repoName) {
  return trees
    .slice(1)
    .filter((t) => t.detached && !t.branch && !t.prunable && !basename(t.path).startsWith('review-') && isSubagentTree(t.path, repoName));
}

// A review agent waiting on an answer or blocked on a prompt is still mid-review,
// and its reviewers' trees are still in use, as a working agent's are.
const agentBusy = (agent) => ['working', 'waiting', 'blocked'].includes(agent?.state);

// Why a candidate tree stays, or null when every guard passed. Every fact is
// gathered by the caller; one it could not gather arrives as an `error` and
// keeps the tree, because a check that cannot run MUST refuse, not pass.
function keepReason(f, { nowMs, minIdleMs, reviewWorking }) {
  if (f.error) return `could not check it: ${f.error}`;
  if (f.locked) return 'locked';
  if (f.dirty) return 'uncommitted changes';
  if (!f.reachable) return 'HEAD is on no other ref, so removing it would lose a commit';
  if (f.inUse) return `a process has its cwd inside it (pid ${f.inUse})`;
  if (reviewWorking) return `a review agent is working in this repo (${reviewWorking})`;
  if (nowMs - f.mtimeMs < minIdleMs) return `modified ${Math.round((nowMs - f.mtimeMs) / 60000)}m ago`;
  return null;
}

// The pid of a process whose cwd is `dir` or below it, or null, from
// `lsof -a -d cwd -Fn` output: a `p<pid>` line, then its `n<path>` line.
function cwdHolder(lsofOut, dir) {
  let pid = null;
  for (const line of String(lsofOut ?? '').split('\n')) {
    if (line.startsWith('p')) pid = line.slice(1);
    else if (line.startsWith('n')) {
      const p = line.slice(1);
      if (p === dir || p.startsWith(`${dir}/`)) return pid;
    }
  }
  return null;
}

module.exports = { parsePorcelain, subagentTrees, keepReason, cwdHolder, agentBusy };

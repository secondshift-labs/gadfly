'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { parsePorcelain, subagentTrees, keepReason, cwdHolder } = require('./cleanup.js');

const porcelain = [
  'worktree /home/me/projects/platform-v2',
  'HEAD 1111111111111111111111111111111111111111',
  'branch refs/heads/main',
  '',
  'worktree /home/me/projects/platform-v2/.claude/worktrees/agent-a3f9c1',
  'HEAD 2222222222222222222222222222222222222222',
  'detached',
  '',
  'worktree /home/me/worktrees/platform-v2-agent-0b7e',
  'HEAD 3333333333333333333333333333333333333333',
  'detached',
  'locked claude agent agent-0b7e (pid 4242)',
  '',
  'worktree /home/me/orca/workspaces/platform-v2/review-ap-1084',
  'HEAD 4444444444444444444444444444444444444444',
  'branch refs/heads/review-ap-1084',
  '',
  'worktree /home/me/orca/workspaces/platform-v2/review-ap-1090',
  'HEAD 5555555555555555555555555555555555555555',
  'detached',
  '',
  'worktree /home/me/projects/platform-v2/.claude/worktrees/agent-feature',
  'HEAD 6666666666666666666666666666666666666666',
  'detached',
  '',
  'worktree /home/me/projects/platform-v2/.claude/worktrees/agent-77aa',
  'HEAD 7777777777777777777777777777777777777777',
  'branch refs/heads/worktree-agent-77aa',
  '',
  'worktree /home/me/projects/platform-v2/.claude/worktrees/agent-88bb',
  'HEAD 8888888888888888888888888888888888888888',
  'detached',
  'prunable gitdir file points to non-existent location',
  '',
].join('\n');

test('parsePorcelain reads detached, branch, locked and prunable', () => {
  const trees = parsePorcelain(porcelain);
  assert.strictEqual(trees.length, 8);
  assert.deepStrictEqual(trees[1], {
    path: '/home/me/projects/platform-v2/.claude/worktrees/agent-a3f9c1',
    head: '2222222222222222222222222222222222222222',
    branch: null,
    detached: true,
    locked: false,
    prunable: false,
  });
  assert.strictEqual(trees[2].locked, true);
  assert.strictEqual(trees[7].prunable, true);
});

test('only detached agent-<hex> and <repo>-agent-<hex> trees are candidates', () => {
  const got = subagentTrees(parsePorcelain(porcelain), 'platform-v2').map((t) => t.path);
  assert.deepStrictEqual(got, [
    '/home/me/projects/platform-v2/.claude/worktrees/agent-a3f9c1',
    '/home/me/worktrees/platform-v2-agent-0b7e',
  ]);
});

test('the main worktree is never a candidate, even when it is detached and named like one', () => {
  const trees = parsePorcelain('worktree /x/agent-abc\nHEAD 1\ndetached\n');
  assert.deepStrictEqual(subagentTrees(trees, 'x'), []);
});

const clean = { locked: false, dirty: false, reachable: true, inUse: null, mtimeMs: 0 };
const ctx = { nowMs: 2 * 3600_000, minIdleMs: 3600_000, reviewWorking: null };

test('a clean, reachable, unused, idle tree goes', () => {
  assert.strictEqual(keepReason(clean, ctx), null);
});

test('each guard keeps the tree and says why', () => {
  assert.match(keepReason({ ...clean, error: 'git status failed' }, ctx), /could not check it: git status failed/);
  assert.strictEqual(keepReason({ ...clean, locked: true }, ctx), 'locked');
  assert.strictEqual(keepReason({ ...clean, dirty: true }, ctx), 'uncommitted changes');
  assert.match(keepReason({ ...clean, reachable: false }, ctx), /lose a commit/);
  assert.match(keepReason({ ...clean, inUse: '991' }, ctx), /pid 991/);
  assert.match(keepReason(clean, { ...ctx, reviewWorking: 'ap#1084 review' }), /review agent is working/);
  assert.strictEqual(keepReason({ ...clean, mtimeMs: ctx.nowMs - 20 * 60000 }, ctx), 'modified 20m ago');
});

test('cwdHolder matches the tree and below it, not a sibling with the same prefix', () => {
  const lsof = ['p100', 'fcwd', 'n/home/me/wt/agent-ab12/src', 'p200', 'fcwd', 'n/home/me/wt/agent-ab123'].join('\n');
  assert.strictEqual(cwdHolder(lsof, '/home/me/wt/agent-ab12'), '100');
  assert.strictEqual(cwdHolder(lsof, '/home/me/wt/agent-ab1'), null);
  assert.strictEqual(cwdHolder(lsof, '/home/me/wt/agent-ab123'), '200');
});

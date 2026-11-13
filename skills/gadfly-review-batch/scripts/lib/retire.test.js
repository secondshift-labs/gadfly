'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { prOfReviewName, loupeState, tabKeepReason, retireKeepReason, branchKeepReason } = require('./retire.js');
const { worktreeNameFor } = require('./placement.js');

const HOUR = 3600_000;
const nowMs = 10 * HOUR;
const ctx = { nowMs, minIdleMs: HOUR };

test('prOfReviewName reads the PR number of a review worktree name only', () => {
  assert.strictEqual(prOfReviewName('review-wa-795'), 795);
  assert.strictEqual(prOfReviewName('review-lw-12'), 12);
  assert.strictEqual(prOfReviewName('review-wa-795-old'), null);
  assert.strictEqual(prOfReviewName('feat-review-wa-795'), null);
  assert.strictEqual(prOfReviewName('review-on-push'), null);
  assert.strictEqual(prOfReviewName('agent-a3f9c1'), null);
});

test('prOfReviewName reads every label the plan lookup accepts', () => {
  assert.strictEqual(prOfReviewName('review-ui_-7'), 7);
  assert.strictEqual(prOfReviewName('review-web.app-12'), 12);
  assert.strictEqual(prOfReviewName('review-a/b-7'), null);
  assert.strictEqual(prOfReviewName('review--7'), null);
  assert.strictEqual(prOfReviewName('review-x-7a'), null);
  for (const repo of ['acme/ui_kit', 'acme/a.b', 'acme/web-app', 'acme/.github']) {
    assert.strictEqual(prOfReviewName(worktreeNameFor(repo, 41)), 41, repo);
  }
});

test('loupeState reads only this PR\'s runs, by round', () => {
  const runs = [
    { ref: 'secondshift-labs/loupe#93@1', state: 'published' },
    { ref: 'secondshift-labs/loupe#93@2', state: 'published' },
    { ref: 'secondshift-labs/loupe#94@1', state: 'ready' },
    { ref: 'secondshift-labs/loupe:local#93', state: 'returned' },
    { ref: 'secondshift-labs/loupe#930@1', state: 'ready' },
    { ref: 'other/loupe#93@1', state: 'ready' },
  ];
  assert.strictEqual(loupeState(runs, 'secondshift-labs/loupe', 93), 'published');
  assert.strictEqual(loupeState(runs, 'SecondShift-Labs/Loupe', 93), 'published');
  assert.strictEqual(loupeState(runs, 'secondshift-labs/loupe', 94), 'unpublished');
  assert.strictEqual(loupeState(runs, 'secondshift-labs/loupe', 95), 'none');
  assert.strictEqual(loupeState([...runs, { ref: 'secondshift-labs/loupe#93@3', state: 'captured' }], 'secondshift-labs/loupe', 93), 'unpublished');
  assert.strictEqual(loupeState(null, 'secondshift-labs/loupe', 93), 'none');
});

const rested = { state: 'done', interrupted: false, stateStartedAt: nowMs - 2 * HOUR };

test('a published review\'s agent, at rest for an hour, has its tab closed', () => {
  assert.strictEqual(tabKeepReason({ agent: rested, loupe: 'published', ...ctx }), null);
  assert.strictEqual(tabKeepReason({ agent: { ...rested, state: 'idle' }, loupe: 'published', ...ctx }), null);
});

test('each tab guard keeps the tab and says why', () => {
  const keep = (agent, loupe = 'published') => tabKeepReason({ agent: { ...rested, ...agent }, loupe, ...ctx });
  assert.strictEqual(keep({ state: 'working' }), 'the agent is working');
  assert.strictEqual(keep({ state: 'waiting' }), 'the agent is waiting on you');
  assert.strictEqual(keep({ state: 'blocked' }), 'the agent is blocked on a prompt');
  assert.strictEqual(keep({ interrupted: true }), 'the turn was interrupted');
  assert.strictEqual(keep({ state: 'monitoring' }), "the agent is in an unknown state 'monitoring'");
  assert.strictEqual(keep({ stateStartedAt: nowMs - 12 * 60000 }), 'at rest for 12m');
  assert.strictEqual(keep({ stateStartedAt: undefined }), 'Orca gives no time the agent came to rest');
  assert.strictEqual(keep({}, 'unpublished'), 'an unpublished loupe round');
  assert.strictEqual(keep({}, 'none'), 'no loupe round for this PR');
});

const cleanTree = { locked: false, dirty: false, reachable: true, inUse: null, mtimeMs: nowMs - 2 * HOUR };

test('a merged or closed PR\'s clean, quiet review is retired', () => {
  for (const prState of ['MERGED', 'CLOSED']) {
    assert.strictEqual(retireKeepReason({ prState, loupe: 'published', agents: [rested], facts: cleanTree, ...ctx }), null);
  }
  assert.strictEqual(retireKeepReason({ prState: 'MERGED', loupe: 'none', agents: [], facts: cleanTree, ...ctx }), null);
});

test('each retire guard keeps the review and says why', () => {
  const keep = (over) => retireKeepReason({ prState: 'MERGED', loupe: 'published', agents: [rested], facts: cleanTree, ...ctx, ...over });
  assert.strictEqual(keep({ prState: 'OPEN' }), 'the PR is open');
  assert.strictEqual(keep({ prState: undefined }), 'the PR is in an unknown state');
  assert.strictEqual(keep({ loupe: 'unpublished' }), 'an unpublished loupe round');
  assert.strictEqual(keep({ agents: [rested, { ...rested, state: 'working' }] }), 'an agent in it is working');
  assert.strictEqual(keep({ agents: [{ ...rested, state: 'waiting' }] }), 'an agent in it is waiting');
  assert.strictEqual(keep({ agents: [{ ...rested, interrupted: true }] }), 'an agent in it was interrupted');
  assert.strictEqual(keep({ agents: [{ ...rested, state: 'monitoring' }] }), 'an agent in it is monitoring');
  assert.strictEqual(keep({ facts: { ...cleanTree, dirty: true } }), 'uncommitted changes');
  assert.match(keep({ facts: { ...cleanTree, inUse: '42' } }), /pid 42/);
  assert.strictEqual(keep({ facts: { ...cleanTree, mtimeMs: nowMs - 5 * 60000 } }), 'modified 5m ago');
  assert.match(keep({ facts: { error: 'git status failed' } }), /could not check it/);
});

test('a review branch goes only when its commits are kept elsewhere', () => {
  assert.strictEqual(branchKeepReason({ onPrRef: true, onOtherRef: false }), null);
  assert.strictEqual(branchKeepReason({ onPrRef: false, onOtherRef: true }), null);
  assert.match(branchKeepReason({ onPrRef: false, onOtherRef: false }), /commits found on no other ref/);
});

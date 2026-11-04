'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { cloneRoots, prQueueBin } = require('./env.js');

// A repoRootFrom that always returns null, so cwd is used directly.
const noCwd = () => null;
// A repoRootFrom that returns a fixed root path.
const withRoot = (root) => () => root;

test('GADFLY_CLONE_ROOT wins over REVIEW_BATCH_CLONE_ROOT', () => {
  const env = { GADFLY_CLONE_ROOT: '/a', REVIEW_BATCH_CLONE_ROOT: '/b' };
  const roots = cloneRoots({ env, cwd: '/cwd', repoRootFrom: noCwd });
  assert.ok(roots.includes('/a'), 'GADFLY_CLONE_ROOT entry is present');
  assert.ok(!roots.includes('/b'), 'REVIEW_BATCH_CLONE_ROOT entry is absent when GADFLY_CLONE_ROOT is set');
});

test('REVIEW_BATCH_CLONE_ROOT is used when GADFLY_CLONE_ROOT is unset', () => {
  const env = { REVIEW_BATCH_CLONE_ROOT: '/fallback' };
  const roots = cloneRoots({ env, cwd: '/cwd', repoRootFrom: noCwd });
  assert.ok(roots.includes('/fallback'));
});

test('a colon-separated list splits into multiple roots', () => {
  const env = { GADFLY_CLONE_ROOT: '/x:/y:/z' };
  const roots = cloneRoots({ env, cwd: '/cwd', repoRootFrom: noCwd });
  assert.ok(roots.includes('/x'));
  assert.ok(roots.includes('/y'));
  assert.ok(roots.includes('/z'));
});

test('cwd is added when neither env var is set and repoRootFrom returns null', () => {
  const roots = cloneRoots({ env: {}, cwd: '/cwd', repoRootFrom: noCwd });
  assert.deepEqual(roots, ['/cwd']);
});

test('the parent of the git root and the root itself are added when repoRootFrom returns a path', () => {
  const roots = cloneRoots({ env: {}, cwd: '/cwd', repoRootFrom: withRoot('/home/me/projects/platform-v2') });
  assert.ok(roots.includes('/home/me/projects'), 'parent of repo root');
  assert.ok(roots.includes('/home/me/projects/platform-v2'), 'repo root itself');
  assert.ok(!roots.includes('/cwd'), 'raw cwd is not added when a git root is found');
});

test('prQueueBin returns PR_QUEUE_BIN when set', () => {
  assert.equal(prQueueBin({ PR_QUEUE_BIN: '/usr/local/bin/pr-queue' }), '/usr/local/bin/pr-queue');
});

test('prQueueBin throws with the expected message when PR_QUEUE_BIN is unset', () => {
  assert.throws(
    () => prQueueBin({}),
    (e) => e instanceof Error && e.message === 'pr-queue not found: set PR_QUEUE_BIN to the pr-queue script',
  );
});

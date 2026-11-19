'use strict';

const { test, after } = require('node:test');
const assert = require('node:assert');
const { mkdtempSync, mkdirSync, writeFileSync, rmSync } = require('node:fs');
const { join } = require('node:path');
const { tmpdir } = require('node:os');
const { cloneRoots, prQueueBin, abbrevOverrides } = require('./env.js');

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

const made = [];
after(() => { for (const d of made) rmSync(d, { recursive: true, force: true }); });

function overlayWith(text) {
  const dir = mkdtempSync(join(tmpdir(), 'overlay-'));
  made.push(dir);
  if (text !== undefined) {
    mkdirSync(join(dir, 'batch'));
    writeFileSync(join(dir, 'batch', 'abbrev.json'), text);
  }
  return dir;
}

test('no overlay, or an overlay without batch/abbrev.json, gives an empty label table', () => {
  assert.deepEqual(abbrevOverrides({}), {});
  assert.deepEqual(abbrevOverrides({ GADFLY_OVERLAY: overlayWith() }), {});
});

test('the overlay\'s batch/abbrev.json maps a repo name to its label', () => {
  const overlay = overlayWith('{ "widget-api": "wap", "Web-App": "wbp" }\n');
  assert.deepEqual(abbrevOverrides({ GADFLY_OVERLAY: overlay }), { 'widget-api': 'wap', 'web-app': 'wbp' });
});

test('a malformed batch/abbrev.json fails and names its path, never falling back to initials', () => {
  for (const text of ['{ not json', '["wap"]', 'null', '{ "widget-api": 3 }', '{ "widget-api": "" }', '{ "widget-api": "w-a" }']) {
    const overlay = overlayWith(text);
    assert.throws(() => abbrevOverrides({ GADFLY_OVERLAY: overlay }), (e) => e.message.includes(join(overlay, 'batch', 'abbrev.json')), text);
  }
});

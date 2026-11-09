'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { closeStep, closeArgs } = require('./closer.js');

const P = '/gadfly-review-batch sweep';
const step = (agent, extra = {}) => closeStep({ agent, startPrompt: P, settledAt: null, now: 1000, graceMs: 60, ...extra });

test('a working pane waits until it first rests', () => {
  assert.deepStrictEqual(step({ state: 'working', prompt: P }), { action: 'wait', settledAt: null });
});

test('working again after a rest aborts, even on the same prompt', () => {
  const r = step({ state: 'working', prompt: P }, { settledAt: 990 });
  assert.strictEqual(r.action, 'abort');
  assert.match(r.why, /working again/);
});

test('a pane at rest waits out the grace, then closes', () => {
  assert.deepStrictEqual(step({ state: 'done', prompt: P }), { action: 'wait', settledAt: 1000 });
  assert.deepStrictEqual(step({ state: 'done', prompt: P }, { settledAt: 950 }), { action: 'wait', settledAt: 950 });
  assert.deepStrictEqual(step({ state: 'done', prompt: P }, { settledAt: 940 }), { action: 'close' });
});

test('a new message aborts, even at rest past the grace', () => {
  const r = step({ state: 'done', prompt: 'thanks, now also do X' }, { settledAt: 0 });
  assert.strictEqual(r.action, 'abort');
  assert.match(r.why, /new message/);
});

test('a pane waiting on the user aborts', () => {
  for (const state of ['waiting', 'blocked']) assert.strictEqual(step({ state, prompt: P }).action, 'abort');
});

test('an interrupted, missing or unknown pane aborts', () => {
  assert.strictEqual(step({ state: 'done', prompt: P, interrupted: true }).action, 'abort');
  assert.strictEqual(step(null).action, 'abort');
  assert.match(step({ state: 'zombie', prompt: P }).why, /unknown state 'zombie'/);
});

test('the whole tab closes only when this pane is its last live one', () => {
  const base = ['terminal', 'close', '--terminal', 't1'];
  const row = (handle, tabId, extra = {}) => ({ handle, tabId, orphaned: false, ...extra });
  assert.deepStrictEqual(closeArgs([row('t1', 'A'), row('t2', 'B')], 't1', 'A'), [...base, '--tab']);
  assert.deepStrictEqual(closeArgs([row('t1', 'A'), row('t2', 'A')], 't1', 'A'), base);
  assert.deepStrictEqual(closeArgs([row('t1', 'A'), row('t2', 'A', { orphaned: true })], 't1', 'A'), [...base, '--tab']);
  assert.deepStrictEqual(closeArgs([row('t1', 'A')], 't1', undefined), base);
});

test('a list missing this pane, or truncated, closes only the pane', () => {
  const base = ['terminal', 'close', '--terminal', 't1'];
  assert.deepStrictEqual(closeArgs([{ handle: 't9', tabId: 'B', orphaned: false }], 't1', 'A'), base);
  assert.deepStrictEqual(closeArgs([{ handle: 't1', tabId: 'A', orphaned: false }], 't1', 'A', true), base);
});

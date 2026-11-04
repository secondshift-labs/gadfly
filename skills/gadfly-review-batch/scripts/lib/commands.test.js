'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');

function load(env) {
  const saved = process.env.REVIEW_BATCH_LOUPE_CMDS;
  if (env === undefined) delete process.env.REVIEW_BATCH_LOUPE_CMDS;
  else process.env.REVIEW_BATCH_LOUPE_CMDS = env;
  const path = require.resolve('./commands.js');
  delete require.cache[path];
  try {
    return require('./commands.js');
  } finally {
    if (saved === undefined) delete process.env.REVIEW_BATCH_LOUPE_CMDS;
    else process.env.REVIEW_BATCH_LOUPE_CMDS = saved;
  }
}

test('the default review command is the namespaced gadfly PR skill', () => {
  assert.equal(load(undefined).DEFAULT_REVIEW_CMD, '/gadfly:gadfly-review-pr');
});

test('the loupe default matches both the plugin name and the bare name', () => {
  assert.deepEqual(load(undefined).LOUPE_REVIEW_CMDS, ['/gadfly:gadfly-review-pr', '/gadfly-review-pr']);
});

test('REVIEW_BATCH_LOUPE_CMDS replaces the loupe list', () => {
  assert.deepEqual(load(' /a , /b ,').LOUPE_REVIEW_CMDS, ['/a', '/b']);
  assert.deepEqual(load('').LOUPE_REVIEW_CMDS, []);
});

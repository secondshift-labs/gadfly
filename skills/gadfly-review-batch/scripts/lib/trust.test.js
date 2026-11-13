'use strict';

const test = require('node:test');
const assert = require('node:assert');
const { prTrust, trustArgs } = require('./trust');

// The parts of GitHub's `GET /repos/{owner}/{repo}/pulls/{n}` that trust reads.
const pull = (association, headRepo = 'acme/widget', baseRepo = 'acme/widget') => ({
  author_association: association,
  head: { repo: headRepo === null ? null : { full_name: headRepo } },
  base: { repo: { full_name: baseRepo } },
});

test('a same-repo PR from an owner, member or collaborator is trusted', () => {
  for (const a of ['OWNER', 'MEMBER', 'COLLABORATOR']) {
    assert.deepStrictEqual(prTrust(pull(a)), { trusted: true, reason: null }, a);
  }
});

test('a PR from a fork is untrusted, whoever wrote it', () => {
  assert.deepStrictEqual(prTrust(pull('MEMBER', 'someone/widget')), { trusted: false, reason: 'fork' });
});

test('a PR whose fork was deleted is untrusted', () => {
  assert.deepStrictEqual(prTrust(pull('OWNER', null)), { trusted: false, reason: 'fork' });
});

test('an outside author is untrusted on a same-repo branch too', () => {
  for (const a of ['CONTRIBUTOR', 'FIRST_TIME_CONTRIBUTOR', 'FIRST_TIMER', 'NONE']) {
    assert.deepStrictEqual(prTrust(pull(a)), { trusted: false, reason: `outside author (${a})` }, a);
  }
});

test('an answer trust cannot read is untrusted', () => {
  assert.deepStrictEqual(prTrust(null), { trusted: false, reason: 'unknown' });
  assert.deepStrictEqual(prTrust({}), { trusted: false, reason: 'fork' });
});

test('repo names compare without case', () => {
  assert.strictEqual(prTrust(pull('MEMBER', 'Acme/Widget')).trusted, true);
});

test('only a PR the plan marks trusted launches without --untrusted', () => {
  assert.deepStrictEqual(trustArgs({ trusted: true }), []);
  assert.deepStrictEqual(trustArgs({ trusted: false }), ['--untrusted']);
  assert.deepStrictEqual(trustArgs({}), ['--untrusted'], 'a plan written before trust existed fails closed');
});

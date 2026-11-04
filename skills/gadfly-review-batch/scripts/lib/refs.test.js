'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { parseRef, originSlug, ownerFromClones } = require('./refs.js');

const CWD = 'acme/platform-v2';

test('a repo name ending in a digit is not a PR number', () => {
  // A regex like `/^([^/\s]+)\/([^#\s]+)#?(\d+)$/` backtracks the trailing
  // digit out of the repo name, making this PR 2 of `acme/platform-v` — a
  // repo that does not exist.
  assert.ok(parseRef('acme/platform-v2', CWD).error);
  assert.deepEqual(parseRef('acme/platform-v2#7', CWD), { repo: 'acme/platform-v2', number: 7 });
});

test('a path that looks like a URL but is not does not silently parse', () => {
  // Without the anchored URL form, `owner/repo/pull/12` parses as PR 2 of
  // `owner/repo/pull/1`.
  assert.ok(parseRef('owner/repo/pull/12', CWD).error);
});

test('the qualified forms need their #', () => {
  assert.deepEqual(parseRef('o/r#12', CWD), { repo: 'o/r', number: 12 });
  assert.deepEqual(parseRef('design-system#271', CWD), { repo: 'acme/design-system', number: 271 });
  assert.ok(parseRef('o/r12', CWD).error);
});

test('bare numbers mean the repo you are standing in', () => {
  assert.deepEqual(parseRef('803', CWD), { repo: CWD, number: 803 });
  assert.deepEqual(parseRef('#803', CWD), { repo: CWD, number: 803 });
  // Outside a clone there is nothing to resolve against, and guessing would
  // review a stranger's PR number in whatever repo sorted first.
  assert.ok(parseRef('803', null).error);
  assert.ok(parseRef('design-system#271', null).error);
});

test('PR URLs parse, with or without scheme and trailing junk', () => {
  for (const raw of [
    'https://github.com/o/r/pull/42',
    'github.com/o/r/pull/42',
    'https://github.com/o/r/pull/42/files',
    'https://github.com/o/r/pull/42#discussion_r1',
  ]) {
    assert.deepEqual(parseRef(raw, null), { repo: 'o/r', number: 42 }, raw);
  }
});

test('garbage is rejected rather than coerced', () => {
  for (const raw of ['', 'not a ref', 'o/r#', '#', 'o//r#1']) {
    assert.ok(parseRef(raw, CWD).error, JSON.stringify(raw));
  }
});

test('origin slug reads every remote spelling', () => {
  for (const url of [
    'git@github.com:acme/tools.git',
    'https://github.com/acme/tools.git',
    'https://github.com/acme/tools',
    'ssh://git@github.com/acme/tools.git\n',
  ]) {
    assert.equal(originSlug(url), 'acme/tools', url);
  }
  assert.equal(originSlug(null), null);
});

test('a fork is not the repo it forked', () => {
  // A suffix test like `endsWith('acme/tools')` accepts this and reviews the
  // fork.
  assert.notEqual(originSlug('git@github.com:fork-acme/tools.git'), 'acme/tools');
  assert.equal(originSlug('git@github.com:fork-acme/tools.git'), 'fork-acme/tools');
});

test('a bare repo#N resolves from a clone when the cwd is not one', () => {
  // The batch is launched from the directory that HOLDS the clones, which is
  // not itself a clone — `gh repo view` answers nothing there, so without the
  // clone search every `repo#N` is refused.
  const resolve = (name) => (name === 'api-platform' ? 'acme/api-platform' : null);
  assert.deepEqual(parseRef('api-platform#865', null, resolve), {
    repo: 'acme/api-platform',
    number: 865,
  });
  assert.ok(parseRef('no-such-repo#1', null, resolve).error);
});

test('the cwd still wins over the clone search', () => {
  // Inside a clone the owner is already known, and the search is filesystem
  // work for an answer that is in hand.
  let called = 0;
  const resolve = () => { called += 1; return 'someone-else/design-system'; };
  assert.deepEqual(parseRef('design-system#271', CWD, resolve), {
    repo: 'acme/design-system',
    number: 271,
  });
  assert.equal(called, 0);
});

test('two clones of one name under different owners are refused, not guessed', () => {
  assert.equal(ownerFromClones([{ slug: 'acme/tools' }, { slug: 'other/tools' }]), null);
  assert.equal(ownerFromClones([{ slug: 'acme/tools' }, { slug: 'acme/tools' }]), 'acme/tools');
  assert.equal(ownerFromClones([{ slug: null }]), null);
  assert.equal(ownerFromClones([]), null);
});

const { clonesOf, clonesNamed } = require('./refs.js');

test('clonesOf finds a clone two levels down by its origin, not its path', () => {
  const orca = [
    { dir: '/home/me/projects/api-platform', slug: 'acme/api-platform' },
    { dir: '/home/me/projects', slug: null },
    { dir: '/home/me/forks/api-platform', slug: 'fork-acme/api-platform' },
  ];
  assert.deepStrictEqual(clonesOf(orca, 'acme/api-platform'), ['/home/me/projects/api-platform']);
  assert.deepStrictEqual(clonesOf(orca, 'acme/core-platform'), []);
  assert.deepStrictEqual(clonesNamed(orca, 'api-platform').map((c) => c.slug), [
    'acme/api-platform',
    'fork-acme/api-platform',
  ]);
});

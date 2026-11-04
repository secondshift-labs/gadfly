'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { mkdtempSync, symlinkSync, rmSync, unlinkSync } = require('node:fs');
const { join } = require('node:path');
const { tmpdir } = require('node:os');
const {
  repoAbbrev,
  tabLabelFor,
  worktreeNameFor,
  findWorktree,
  findLiveTab,
  roundFacts,
  runCollision,
  publishedCollision,
  answerRound,
  githubReviewAtHead,
  batchId,
  planPathFor,
  planPathMismatch,
  launchedFor,
} = require('./placement.js');

test('the tab label carries the repo, so two repos\' #37 stay apart on the board', () => {
  assert.equal(tabLabelFor('acme/design-system', 268), 'ds#268');
  assert.equal(tabLabelFor('acme/api-platform', '795'), 'ap#795');
});

test('no two repos in a typical batch abbreviate alike', () => {
  // The pooled workspace rests on this: one tab strip holds every repo's
  // reviews, so two repos whose initials agree produce one label for two PRs
  // and nothing detects it. The invariant is that the live set stays
  // collision-free, which fails the day a colliding repo lands.
  const repos = [
    'api-platform', 'claude-review-benchmark', 'core-platform', 'data-platform',
    'design-system', 'employee-platform', 'github-actions-library', 'infra-platform',
    'loupe-probe', 'micro-backend-abigail-connect', 'micro-backend-creator-discovery',
    'test-platform', 'acme-marketplace', 'knowledge-kit',
    'open-design', 'shared-tools',
  ];
  const seen = new Map();
  for (const name of repos) {
    const abbrev = repoAbbrev(`acme/${name}`);
    assert.ok(!seen.has(abbrev), `${name} and ${seen.get(abbrev)} both abbreviate to '${abbrev}'`);
    seen.set(abbrev, name);
  }
});

test('the repo abbreviation is the segment initials, and does not depend on the batch', () => {
  assert.equal(repoAbbrev('acme/core-platform'), 'cp');
  assert.equal(repoAbbrev('acme/micro-backend-abigail-connect'), 'mbac');
  // A single-segment name has no initials to take, so it keeps a stable stem.
  assert.equal(repoAbbrev('acme/loupe'), 'lou');
  // A dotted clone agrees with what the worktree path strips.
  assert.equal(repoAbbrev('/home/e/.dotfiles'), 'dot');
});

test('the worktree name carries the repo, so two repos\' #37 get two worktrees', () => {
  assert.equal(worktreeNameFor('acme/design-system', 271), 'review-ds-271');
  assert.equal(worktreeNameFor('acme/api-platform', 271), 'review-ap-271');
});

test('an earlier round\'s worktree is found by repo and name, not by name alone', () => {
  const wts = [
    { repoId: 'r1', path: '/o/ws/ap/review-ap-9' },
    { repoId: 'r2', path: '/o/ws/other/review-ap-9' },
  ];
  assert.equal(findWorktree(wts, 'r2', 'review-ap-9').path, '/o/ws/other/review-ap-9');
  assert.equal(findWorktree(wts, 'r1', 'review-ap-10'), null);
});

test('an agent in a live worktree is a collision whether or not it is busy', () => {
  const busy = { liveTerminalCount: 1, agents: [{ paneKey: 't1:l1', state: 'working' }] };
  assert.deepEqual(findLiveTab(busy), { pane_id: 't1:l1', agent_status: 'working' });
  // A done agent holds a finished review nobody has read yet — still a hit.
  const done = { liveTerminalCount: 1, agents: [{ paneKey: 't2:l2', state: 'done' }] };
  assert.deepEqual(findLiveTab(done), { pane_id: 't2:l2', agent_status: 'done' });
  // Plain shells, or agent history with every terminal closed, are not.
  assert.equal(findLiveTab({ liveTerminalCount: 2, agents: [] }), null);
  assert.equal(findLiveTab({ liveTerminalCount: 0, agents: [{ paneKey: 't3:l3', state: 'done' }] }), null);
  assert.equal(findLiveTab(null), null);
});

const show = ({ head, summary = '', notes = [], replies = [] }) => ({ target: { headSha: head }, summary, notes, replies });

test('round facts count a note as awaiting only while it is open and unanswered', () => {
  const facts = roundFacts(show({
    head: 'abc',
    summary: 'S',
    notes: [{ id: 'n-1', status: 'open' }, { id: 'n-2', status: 'open' }, { id: 'n-3', status: 'resolved' }],
    replies: [{ id: 'r-1', noteId: 'n-1' }],
  }));
  assert.deepEqual(facts, { headSha: 'abc', summary: 'S', awaiting: ['n-2'] });
  assert.equal(roundFacts(null), null);
});

test('only a finished loupe draft at the PR head is a collision', () => {
  const head = 'abc123';
  const runs = [
    { ref: 'o/r#7@1', round: 1, state: 'published' },
    { ref: 'o/r#7@2', round: 2, state: 'captured' },
    { ref: 'o/r#8@1', round: 1, state: 'ready' },
  ];
  const finished = roundFacts(show({ head, summary: 'Summary' }));
  const at = (facts) => ({ 'o/r#7@1': finished, 'o/r#7@2': facts, 'o/r#8@1': finished });

  assert.deepEqual(runCollision(runs, 'o/r', 7, at(finished), head), { ref: 'o/r#7@2' }, 'finished: skip');
  assert.equal(runCollision(runs, 'o/r', 7, at(roundFacts(show({ head }))), head), null, 'died before reporting: launch');
  assert.equal(runCollision(runs, 'o/r', 7, at({ ...roundFacts(show({ head })), findings: 3 }), head), null, 'died mid-report: launch');
  assert.equal(
    runCollision(runs, 'o/r', 7, at(roundFacts(show({ head, summary: 'Summary', notes: [{ id: 'n-1', status: 'open' }] }))), head),
    null,
    'a note awaiting an answer: launch',
  );
  assert.equal(runCollision(runs, 'o/r', 7, at({ ...finished, headSha: 'old' }), head), null, 'a round at an older head is not a collision');
  assert.equal(runCollision(runs.slice(0, 1), 'o/r', 7, at(finished), head), null, 'a published round is not a collision');
  assert.equal(runCollision(runs, 'o/r', 9, at(finished), head), null, 'another PR');
  assert.equal(runCollision(runs, 'o/r', 7, {}, head), null, 'no show read for the round');
});

test('a published round at the head is a review that already ran', () => {
  const head = 'abc123';
  const runs = [
    { ref: 'o/r#7@1', round: 1, state: 'published' },
    { ref: 'o/r#7@2', round: 2, state: 'published' },
    { ref: 'o/r#8@1', round: 1, state: 'published' },
  ];
  const atHead = roundFacts(show({ head, summary: 'Summary' }));
  const stale = roundFacts(show({ head: 'old', summary: 'Summary' }));

  assert.deepEqual(
    publishedCollision(runs, 'o/r', 7, { 'o/r#7@2': atHead }, head),
    { ref: 'o/r#7@2' },
    'the newest published round is at the head: skip',
  );
  // Publishing is terminal, so a published round never needs the finished test
  // `runCollision` applies — no summary still means the review reached the user.
  assert.deepEqual(
    publishedCollision(runs, 'o/r', 7, { 'o/r#7@2': roundFacts(show({ head })) }, head),
    { ref: 'o/r#7@2' },
    'no summary on a published round: still a skip',
  );
  assert.equal(publishedCollision(runs, 'o/r', 7, { 'o/r#7@2': stale }, head), null, 'published at an older head: the PR moved on, launch');
  // A draft at the same head is a review that died mid-report, and
  // `gadfly-review-pr` resumes it. Skipping on the round published before it
  // would drop that work with no way back — so the published round stands down.
  const withDraft = [{ ref: 'o/r#7@1', round: 1, state: 'published' }, { ref: 'o/r#7@2', round: 2, state: 'captured' }];
  assert.equal(
    publishedCollision(withDraft, 'o/r', 7, { 'o/r#7@1': atHead, 'o/r#7@2': roundFacts(show({ head })) }, head),
    null,
    'a resumable draft at the head outranks anything published before it',
  );
  // A draft left at an OLDER head is not resumable work at this head, so the
  // published round still decides.
  assert.deepEqual(
    publishedCollision(withDraft, 'o/r', 7, { 'o/r#7@1': atHead, 'o/r#7@2': stale }, head),
    { ref: 'o/r#7@1' },
    'a draft at an older head does not hold off the published skip',
  );
  assert.equal(publishedCollision([], 'o/r', 7, {}, head), null, 'no published round at all: launch');
  assert.equal(publishedCollision(runs, 'o/r', 9, { 'o/r#7@2': atHead }, head), null, 'another PR');
  assert.equal(publishedCollision(runs, 'o/r', 7, { 'o/r#7@2': atHead }, null), null, 'no head to compare against');
});

test('the batch id is stable for the same refs and separates two batches', () => {
  // Order of the refs on the command line must not change the id — the same
  // batch re-planned has to reach the same file.
  assert.equal(batchId(['o/r#2', 'o/r#1']), batchId(['o/r#1', 'o/r#2']));
  assert.match(batchId(['o/r#1']), /^[0-9a-f]{6}$/);
  assert.notEqual(batchId(['o/r#1']), batchId(['o/r#3']), 'different batches, different files');
  assert.equal(planPathFor('b3f2a1'), '/tmp/review-batch-plan-b3f2a1.json');
});

test('a re-plan of one batch reaches the same file, whenever it runs', (t) => {
  // The hazard a clock would reintroduce: re-planning after trimming a skip is
  // routine, and a new path there strands the old file's `launched` array —
  // which is where the guard against opening a second tab on a running PR lives.
  t.mock.timers.enable({ apis: ['Date'], now: new Date(2026, 0, 1, 14, 30) });
  const first = batchId(['o/r#1', 'o/r#2']);
  t.mock.timers.tick(60 * 60 * 1000);
  assert.equal(batchId(['o/r#1', 'o/r#2']), first);
});

test('a wave is refused against another batch\'s plan, naming both paths', () => {
  assert.equal(planPathMismatch('/tmp/review-batch-plan-aaa-1430.json', '/tmp/review-batch-plan-aaa-1430.json'), null);
  // Spelling the same file two ways is not a mismatch; the batches are.
  assert.equal(planPathMismatch('/tmp/../tmp/x.json', '/tmp/x.json'), null);
  // macOS spells one file two ways: `/tmp` is a symlink to `/private/tmp`, and
  // agent scratchpads use the long form. Accusing that of a cross-batch launch
  // would refuse a correct command. Built here rather than read from `/private`
  // so the case holds on Linux too.
  const real = mkdtempSync(join(tmpdir(), 'plan-real-'));
  const link = `${real}-link`;
  symlinkSync(real, link);
  try {
    assert.equal(planPathMismatch(join(link, 'x.json'), join(real, 'x.json')), null, 'a symlinked prefix is the same file, not another batch');
  } finally {
    unlinkSync(link);
    rmSync(real, { recursive: true });
  }

  const both = planPathMismatch('/tmp/review-batch-plan-aaa-1430.json', '/tmp/review-batch-plan-bbb-1431.json');
  assert.match(both, /aaa-1430/);
  assert.match(both, /bbb-1431/, 'the refusal names the plan it actually read, not just the path asked for');

  assert.match(planPathMismatch('/tmp/old.json', undefined), /older review-batch/, 'a plan from before this field is refused, not trusted');
});

test('only the newest round, unpublished, at an older head and owed an answer is one to answer in', () => {
  const head = 'abc123';
  const runs = [
    { ref: 'o/r#7@1', round: 1, state: 'published' },
    { ref: 'o/r#7@2', round: 2, state: 'ready' },
  ];
  const awaiting = roundFacts(show({ head: 'old', summary: 'Summary', notes: [{ id: 'n-1', status: 'open' }] }));
  const at = (facts) => ({ 'o/r#7@2': facts });

  assert.deepEqual(answerRound(runs, 'o/r', 7, at(awaiting), head), { ref: 'o/r#7@2' }, 'older head, a note awaiting');
  assert.equal(answerRound(runs, 'o/r', 7, at({ ...awaiting, headSha: head }), head), null, 'at the head: runCollision and the fresh round decide');
  assert.equal(answerRound(runs, 'o/r', 7, at({ ...awaiting, awaiting: [] }), head), null, 'nothing awaiting: the agent captures');
  assert.equal(answerRound([...runs, { ref: 'o/r#7@3', round: 3, state: 'published' }], 'o/r', 7, at(awaiting), head), null, 'the newest round is published');
  assert.equal(answerRound(runs, 'o/r', 9, at(awaiting), head), null, 'another PR');
  assert.equal(answerRound(runs, 'o/r', 7, {}, head), null, 'no show read for the round');
});

test('without loupe, only the viewer\'s own review decision at the head skips the PR', () => {
  const head = 'abc123';
  const reviews = [
    { id: 1, login: 'Alice', commit: 'old', state: 'APPROVED', submittedAt: '2026-09-01T00:00:00Z' },
    { id: 2, login: 'someone', commit: head, state: 'APPROVED', submittedAt: '2026-09-02T00:00:00Z' },
    { id: 3, login: 'alice', commit: head, state: 'PENDING', submittedAt: null },
    { id: 4, login: 'alice', commit: head, state: 'COMMENTED', submittedAt: '2026-09-03T00:00:00Z' },
  ];
  assert.equal(githubReviewAtHead(reviews, 'alice', head), null, 'older head, another reviewer, a pending draft, or a thread reply');
  const submitted = [
    ...reviews,
    { id: 5, login: 'ALICE', commit: head, state: 'CHANGES_REQUESTED', submittedAt: '2026-09-04T00:00:00Z' },
    { id: 6, login: 'alice', commit: head, state: 'COMMENTED', submittedAt: '2026-09-05T00:00:00Z' },
  ];
  assert.deepEqual(githubReviewAtHead(submitted, 'alice', head), { id: 5, state: 'CHANGES_REQUESTED' }, 'the newest one, login case-insensitive');
  assert.equal(githubReviewAtHead(submitted, 'alice', null), null, 'no head to compare');
  assert.equal(githubReviewAtHead(submitted, null, head), null, 'no viewer');
});

test('a launch record blocks a relaunch only at the same head and command', () => {
  const pr = { ref: 'o/r#7', headSha: 'new' };
  const at = (head_sha, review_cmd) => [{ ref: 'o/r#7', head_sha, review_cmd }];
  assert.ok(launchedFor(at('new', '/code-review'), pr, '/code-review'), 'same head and command: skip');
  assert.equal(launchedFor(at('old', '/code-review'), pr, '/code-review'), null, 'pushed since: relaunch');
  assert.equal(launchedFor(at('new', '/code-review'), pr, '/other-review'), null, 'other command: relaunch');
  assert.ok(launchedFor([{ ref: 'o/r#7' }], pr, '/code-review'), 'legacy record without fields still blocks');
  assert.equal(launchedFor([{ ref: 'o/r#8', head_sha: 'new' }], pr, '/code-review'), null, 'other PR');
  assert.equal(launchedFor(undefined, pr, '/code-review'), null, 'no records');
});

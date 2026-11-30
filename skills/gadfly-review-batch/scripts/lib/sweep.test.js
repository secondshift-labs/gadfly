'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { queueRefs, classifySweep, renderSweep } = require('./sweep.js');

const O = 'acme';
const review = (repo, number, bucket, extra = {}) => ({
  repo: `${O}/${repo}`,
  number,
  bucket,
  title: `title ${number}`,
  url: `https://github.com/${O}/${repo}/pull/${number}`,
  author: 'someone',
  size: { additions: 10, deletions: 2, files: 1 },
  ...extra,
});
const entry = (repo, number, extra = {}) => ({ ref: `${O}/${repo}#${number}`, openRun: null, ...extra });

test('queueRefs spells each entry as owner/repo#n', () => {
  assert.deepStrictEqual(queueRefs([review('wa', 1, 'never_reviewed')]), [`${O}/wa#1`]);
});

test('an unread draft aborts: nothing auto-launches, even a never-reviewed PR', () => {
  const reviews = [review('wa', 1, 'never_reviewed'), review('uk', 2, 'team_only')];
  const plan = {
    launch: [entry('wa', 1)],
    skipped: [entry('uk', 2, { openRun: { ref: `${O}/uk#2@1` }, skipReason: 'live agent x (done) in /w' })],
  };
  const r = classifySweep(reviews, plan, 4);
  assert.strictEqual(r.unread.length, 1);
  assert.deepStrictEqual(r.auto, []);
  assert.deepStrictEqual(r.rest.map((x) => x.number), [1]);
  assert.deepStrictEqual(r.skipped, []);
});

test('a draft on a PR the owner already cleared does not abort', () => {
  const reviews = [review('wa', 1, 'never_reviewed'), review('uk', 2, 'clear')];
  const cleared = entry('uk', 2, { openRun: { ref: `${O}/uk#2@1` }, skipReason: 'draft ready for review — run loupe review x' });
  const plan = { launch: [entry('wa', 1)], skipped: [cleared] };
  const r = classifySweep(reviews, plan, 4);
  assert.deepStrictEqual(r.unread, []);
  assert.deepStrictEqual(r.auto.map((x) => x.number), [1]);
  assert.deepStrictEqual(r.skipped, [cleared]);
});

test('a live agent with no finished draft does not abort', () => {
  const reviews = [review('wa', 1, 'never_reviewed'), review('uk', 2, 'team_only')];
  const plan = { launch: [entry('wa', 1)], skipped: [entry('uk', 2, { skipReason: 'live agent x (working) in /w' })] };
  const r = classifySweep(reviews, plan, 4);
  assert.deepStrictEqual(r.unread, []);
  assert.deepStrictEqual(r.auto.map((x) => x.number), [1]);
  assert.strictEqual(r.skipped.length, 1);
});

test('never-reviewed and changed PRs auto-launch, capped at max, in queue order', () => {
  const reviews = [
    review('wa', 5, 'never_reviewed'),
    review('wa', 3, 'changed_since_review', { assignment: 'direct', non_merge_count: 2 }),
    review('wa', 1, 'never_reviewed'),
    review('wa', 9, 'never_reviewed'),
    review('wa', 7, 'never_reviewed'),
  ];
  // Plan order differs from queue order on purpose, and wa#7 was skipped.
  const plan = {
    launch: [entry('wa', 1), entry('wa', 3), entry('wa', 5), entry('wa', 9)],
    skipped: [entry('wa', 7, { skipReason: 'already reviewed at this head — loupe run x' })],
  };
  const r = classifySweep(reviews, plan, 3);
  assert.deepStrictEqual(r.auto.map((x) => x.number), [5, 3, 1]);
  assert.deepStrictEqual(r.rest.map((x) => x.number), [9]);
});

test('team-only, blocked, clear, unrequested and merge-only changed PRs never auto-launch', () => {
  const reviews = [
    review('wa', 1, 'team_only', { assignment: 'team' }),
    review('wa', 2, 'blocked_on_author', { assignment: 'direct' }),
    review('wa', 3, 'changed_since_review', { assignment: 'direct', non_merge_count: 1 }),
    review('wa', 4, 'changed_since_review', { assignment: 'none', non_merge_count: 1 }),
    review('wa', 5, 'clear', { assignment: 'direct' }),
    review('wa', 6, 'changed_since_review', { assignment: 'direct', non_merge_count: 0 }),
  ];
  const plan = { launch: reviews.map((x) => entry('wa', x.number)), skipped: [] };
  const r = classifySweep(reviews, plan, 4);
  assert.deepStrictEqual(r.auto.map((x) => x.number), [3]);
  assert.deepStrictEqual(r.rest.map((x) => x.number), [1, 2, 4, 5, 6]);
});

test('refs match across case', () => {
  const reviews = [review('WA', 1, 'never_reviewed')];
  const r = classifySweep(reviews, { launch: [entry('wa', 1)], skipped: [] }, 4);
  assert.strictEqual(r.auto.length, 1);
});

test('the abort report lists each unread draft with its loupe command and stops', () => {
  const reviews = [review('uk', 2, 'team_only'), review('wa', 1, 'never_reviewed')];
  const result = {
    unread: [entry('uk', 2, { openRun: { ref: `${O}/uk#2@1` } })],
    auto: [],
    rest: [reviews[1]],
    skipped: [],
  };
  assert.strictEqual(
    renderSweep(result, { reviews }),
    [
      '## Unread reviews (1) — nothing launched',
      '',
      `- [**uk#2**](https://github.com/${O}/uk/pull/2) — title 2`,
      '  someone · +10/−2, 1 file',
      `  \`loupe review ${O}/uk#2@1\``,
      '',
      '1 other PR is launchable. Read these first, then sweep again.',
      '',
    ].join('\n'),
  );
});

test('the launch report takes the launch list from the auto plan and names it last', () => {
  const reviews = [review('wa', 1, 'never_reviewed'), review('wa', 2, 'never_reviewed'), review('uk', 3, 'team_only', { size: null })];
  const result = { unread: [], auto: reviews.slice(0, 2), rest: [reviews[2]], skipped: [entry('wa', 4, { skipReason: 'r4' })] };
  const out = renderSweep(result, {
    reviews,
    launched: [entry('wa', 1)],
    lateSkips: [entry('wa', 2, { skipReason: 'live agent y (working) in /w' })],
    autoPlan: '/tmp/review-batch-plan-abc.json',
  });
  assert.strictEqual(
    out,
    [
      '## Launching (1)',
      '',
      `- [**wa#1**](https://github.com/${O}/wa/pull/1) — title 1`,
      '  someone · +10/−2, 1 file',
      '',
      '## Your pick (1)',
      '',
      `- [**uk#3**](https://github.com/${O}/uk/pull/3) — title 3`,
      '  someone · `team only`',
      '',
      '## Skipped (2)',
      '',
      '- wa#4 — r4',
      '- wa#2 — live agent y (working) in /w',
      '',
      'auto plan: /tmp/review-batch-plan-abc.json',
      '',
    ].join('\n'),
  );
});

test('nothing launchable says so and prints no plan line', () => {
  const out = renderSweep({ unread: [], auto: [], rest: [], skipped: [] }, { reviews: [] });
  assert.strictEqual(out, '## Your pick (0)\n\nNothing else is launchable.\n');
});

test('a plan entry missing from the queue fails loudly', () => {
  const result = { unread: [], auto: [], rest: [], skipped: [] };
  assert.throws(() => renderSweep(result, { reviews: [], launched: [entry('wa', 1)] }), /in the plan but not in the queue/);
});

const { queueSnapshot, leftQueue, renderLeft, renderNudges, renderCleanup, renderTabCloses, renderRetired } = require('./sweep.js');

test('a first sweep has no previous queue, so nothing left it', () => {
  assert.strictEqual(leftQueue(null, [review('wa', 1, 'never_reviewed')]), null);
  assert.strictEqual(renderLeft(null), null);
});

test('leftQueue lists refs from the last queue missing from this one, case-blind', () => {
  const before = queueSnapshot([review('wa', 1, 'never_reviewed'), review('ot', 1087, 'team_only'), review('uk', 2, 'never_reviewed')]);
  assert.deepStrictEqual(before[1], { ref: `${O}/ot#1087`, title: 'title 1087' });
  const now = [review('WA', 1, 'never_reviewed'), review('uk', 2, 'never_reviewed')];
  assert.deepStrictEqual(leftQueue(before, now), [{ ref: `${O}/ot#1087`, title: 'title 1087' }]);
  assert.strictEqual(renderLeft(leftQueue(before, now)), '## Left the queue since the last sweep (1)\n\n- ot#1087 — title 1087');
  assert.strictEqual(renderLeft(leftQueue(before, before.map((p) => ({ repo: p.ref.split('#')[0], number: Number(p.ref.split('#')[1]) })))), null);
});

test('housekeeping sections print before the auto plan line', () => {
  const reviews = [review('wa', 1, 'never_reviewed')];
  const r = classifySweep(reviews, { launch: [entry('wa', 1)], skipped: [] }, 4);
  const out = renderSweep(r, { reviews, launched: [entry('wa', 1)], autoPlan: '/tmp/p.json', sections: ['## Left the queue since the last sweep (1)\n\n- ot#9 — gone'] });
  assert.match(out, /## Left the queue since the last sweep \(1\)\n\n- ot#9 — gone\n\nauto plan: \/tmp\/p.json\n$/);
});

test('housekeeping sections still print when an unread draft stops the sweep', () => {
  const reviews = [review('uk', 2, 'team_only')];
  const plan = { launch: [], skipped: [entry('uk', 2, { openRun: { ref: `${O}/uk#2@1` } })] };
  const out = renderSweep(classifySweep(reviews, plan, 4), { reviews, sections: ['## Held for a session limit (1)\n\n- wa#1 — held until x (t)'] });
  assert.match(out, /sweep again\.\n\n## Held for a session limit \(1\)/);
});

test('renderNudges names what was sent and what is held', () => {
  const out = renderNudges({
    nudged: [{ ref: `${O}/wa#1084`, terminal: 'term_1', why: 'stopped on an API error', text: '/gadfly-review-pr 1084' }, { ref: `${O}/wa#7`, terminal: 'term_2', error: 'terminal gone' }],
    held: [{ ref: `${O}/mc#37`, terminal: 'term_3', until: '2026-10-19 15:00' }],
  });
  assert.strictEqual(out, [
    '## Nudged (2)',
    '',
    '- wa#1084 — stopped on an API error; sent `/gadfly-review-pr 1084` to term_1',
    '- wa#7 — nudge FAILED in term_2: terminal gone',
    '',
    '## Held for a session limit (1)',
    '',
    '- mc#37 — held until 2026-10-19 15:00 (term_3)',
  ].join('\n'));
  assert.strictEqual(renderNudges({}), null);
});

test('renderCleanup reports removed, kept with reasons, and failures', () => {
  const out = renderCleanup({ removed: ['/c/.claude/worktrees/agent-1'], kept: [{ path: '/c/.claude/worktrees/agent-2', reason: 'uncommitted changes' }], failed: [{ path: '/w/c-agent-3', error: 'survived removal' }] }, true);
  assert.strictEqual(out, [
    '## Cleaned up subagent worktrees — 1 would be removed, 1 kept, 1 failed',
    '',
    '- would remove /c/.claude/worktrees/agent-1',
    '- kept /c/.claude/worktrees/agent-2 — uncommitted changes',
    '- FAILED /w/c-agent-3 — survived removal',
  ].join('\n'));
  assert.strictEqual(renderCleanup({}), null);
});

test('renderTabCloses reports closed tabs, kept ones with reasons, and failures', () => {
  const out = renderTabCloses({
    done: [{ what: 'lp#93 review tab (term_1)' }],
    kept: [{ what: 'lp#94 review tab (term_2)', reason: 'an unpublished loupe round' }],
    failed: [{ what: 'lp#95 review tab (term_3)', error: 'orca terminal close failed' }],
  });
  assert.strictEqual(out, [
    '## Closed finished review tabs — 1 closed, 1 kept, 1 failed',
    '',
    '- closed lp#93 review tab (term_1)',
    '- kept lp#94 review tab (term_2) — an unpublished loupe round',
    '- FAILED lp#95 review tab (term_3) — orca terminal close failed',
  ].join('\n'));
  assert.strictEqual(renderTabCloses({}), null);
});

test('renderRetired says what a dry run would remove', () => {
  const out = renderRetired({ done: [{ what: 'branch erik/review-lp-93' }, { what: 'ref refs/review-batch/pr93' }], kept: [] }, true);
  assert.strictEqual(out, [
    '## Retired merged or closed reviews — 2 would be removed, 0 kept',
    '',
    '- would remove branch erik/review-lp-93',
    '- would remove ref refs/review-batch/pr93',
  ].join('\n'));
  assert.strictEqual(renderRetired({ done: [], kept: [], failed: [] }), null);
});

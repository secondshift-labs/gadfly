'use strict';
const assert = require('assert');
const { renderReport, renderReviews, renderMine, cleanTitle, MAX_WIDTH } = require('./report.js');

function test(name, fn) { fn(); console.log('ok - ' + name); }

const URL = (repo, n) => `https://github.com/acme-internal/${repo}/pull/${n}`;

function entry(over) {
  return Object.assign({
    repo: 'acme-internal/alpha-platform',
    number: 720,
    title: 'Add the thing',
    url: URL('alpha-platform', 720),
    author: 'fern-mcgruder',
    bucket: 'never_reviewed',
    assignment: 'direct',
    my_last_review: null,
    my_last_decision: null,
    head_committed_at: '2026-08-28T14:37:18Z',
    size: { additions: 10, deletions: 2, files: 3 },
    commits_since_review: [],
    non_merge_count: 0,
    needs_model_pass: false,
  }, over);
}

function mineEntry(over) {
  const base = {
    repo: 'acme/acme-marketplace',
    number: 35,
    url: 'https://github.com/acme/acme-marketplace/pull/35',
    title: 'feat(prototypes): add the pr-queue skill',
    stale_days: 0,
    signals: {
      ready_to_merge: false, ci_failing: false, has_conflicts: false,
      reviews_since_last_push: 0, unresolved_threads: 0,
      changes_requested_standing: false, unresponsive_reviewers: [],
    },
  };
  const out = Object.assign({}, base, over);
  out.signals = Object.assign({}, base.signals, (over || {}).signals);
  return out;
}

// Shaped like a real morning queue but fully invented — names, repos and keys
// are fictional and MUST stay that way; do not "refresh" this against live
// data. Order inside a section is the order classify.js hands them over, so
// the fixture order is the rendered order.
const QUEUE = [
  entry({
    number: 720, title: 'feat: NAV-304 beacon domain SSE route (2/3)',
    url: URL('alpha-platform', 720), author: 'fern-mcgruder',
    size: { additions: 3235, deletions: 187, files: 32 },
  }),
  entry({
    repo: 'acme-internal/alpha-platform', number: 330,
    title: 'HELM-271 paginate Spyglass brand filter',
    url: URL('alpha-platform', 330), author: 'sable-fairbanks',
    size: { additions: 562, deletions: 7, files: 9 },
  }),
  entry({
    repo: 'acme-internal/bravo-platform', number: 825,
    title: 'feat(coder): KEEL-406 workspace sizing + KEEL-405/408/409 follow-ups',
    url: URL('bravo-platform', 825), author: 'brackenoak',
    bucket: 'changed_since_review',
    my_last_review: { state: 'COMMENTED', at: '2026-08-27T15:56:04Z' },
    size: { additions: 393, deletions: 60, files: 7 },
    non_merge_count: 3,
  }),
  entry({
    repo: 'acme/acme-marketplace', number: 33,
    title: 'scope # comment files and cap length',
    url: 'https://github.com/acme/acme-marketplace/pull/33',
    author: 'bmarsh', bucket: 'changed_since_review',
    my_last_review: { state: 'APPROVED', at: '2026-08-27T18:00:00Z' },
    my_last_decision: { state: 'APPROVED', at: '2026-08-27T18:00:00Z' },
    size: { additions: 60, deletions: 16, files: 2 },
    non_merge_count: 0,
  }),
  entry({
    number: 654, title: 'MAST-351 Video Partner Integrations consent UI',
    url: URL('alpha-platform', 654), author: 'wendel-fairweather',
    bucket: 'changed_since_review', assignment: 'none',
    my_last_review: { state: 'COMMENTED', at: '2026-08-20T10:00:00Z' },
    size: { additions: 953, deletions: 6, files: 12 },
    non_merge_count: 19, needs_model_pass: true,
  }),
  entry({
    repo: 'acme-internal/delta-platform', number: 91,
    title: 'fix: KEEL-465 verify TLS on install',
    url: URL('delta-platform', 91), author: 'brackenoak',
    bucket: 'blocked_on_author',
    my_last_review: { state: 'CHANGES_REQUESTED', at: '2026-08-26T09:00:00Z' },
    my_last_decision: { state: 'CHANGES_REQUESTED', at: '2026-08-26T09:00:00Z' },
    size: { additions: 334, deletions: 5, files: 7 },
  }),
  entry({
    repo: 'acme-internal/bravo-platform', number: 700,
    title: 'BRIG-1929 add terraform-resource-placement skill',
    url: URL('bravo-platform', 700), author: 'bmarsh',
    bucket: 'clear',
    my_last_review: { state: 'APPROVED', at: '2026-08-27T12:00:00Z' },
    my_last_decision: { state: 'APPROVED', at: '2026-08-27T12:00:00Z' },
  }),
  entry({
    repo: 'acme-internal/bravo-platform', number: 807,
    title: 'feat(kubernetes-apps): BRIG-2084 add ARC runner pool for builds',
    url: URL('bravo-platform', 807), author: 'bmarsh',
    bucket: 'team_only', assignment: 'team',
    size: { additions: 88, deletions: 4, files: 6 },
  }),
  entry({
    number: 586, title: 'KEEL-283 readiness gate on MSK + topic metadata',
    url: URL('alpha-platform', 586), author: 'octo-author',
    bucket: 'team_only', assignment: 'team',
    size: { additions: 120, deletions: 30, files: 11 },
  }),
];

const MINE = [
  mineEntry({ number: 35, signals: { ready_to_merge: true } }),
  mineEntry({
    number: 36, title: 'KEEL-401 split the ingest worker', stale_days: 5,
    signals: { unresponsive_reviewers: [{ reviewer: 'osric', requested_at: '2026-08-23T12:00:00Z', days: 5 }] },
  }),
  mineEntry({
    number: 37, title: 'KEEL-402 retire the v1 route',
    signals: { changes_requested_standing: true, ci_failing: true, unresolved_threads: 3 },
  }),
  mineEntry({ number: 38, title: 'KEEL-403 bump the base image', signals: { ci_failing: true } }),
  mineEntry({ number: 39, title: 'KEEL-404 widen the cache key', signals: { has_conflicts: true } }),
  mineEntry({ number: 40, title: 'KEEL-405 tidy the fixtures', stale_days: 2 }),
  mineEntry({
    number: 41, title: 'KEEL-406 the widest line this section can produce', stale_days: 120,
    signals: {
      unresolved_threads: 12,
      // Deliberately NOT worst-first: pre-sorted, `waiting[0]` would pass and the
      // reduce that picks the longest wait would go untested.
      unresponsive_reviewers: [
        { reviewer: 'osric', requested_at: '2026-05-02T12:00:00Z', days: 118 },
        { reviewer: 'a-very-long-github-login-here', requested_at: '2026-05-01T12:00:00Z', days: 119 },
      ],
    },
  }),
];

const EXPECTED = [
  '## Waiting on your review (6)',
  '',
  '### Never reviewed (2)',
  '',
  '- [**alpha-platform#720**](https://github.com/acme-internal/alpha-platform/pull/720) — NAV-304 beacon domain SSE route (2/3)',
  '  fern-mcgruder · +3235/−187, 32 files',
  '',
  '- [**alpha-platform#330**](https://github.com/acme-internal/alpha-platform/pull/330) — HELM-271 paginate Spyglass brand filter',
  '  sable-fairbanks · +562/−7, 9 files',
  '',
  '### Changed since your review (3)',
  '',
  '- [**bravo-platform#825**](https://github.com/acme-internal/bravo-platform/pull/825) — KEEL-406 workspace sizing + KEEL-405/408/409 follow-ups',
  '  brackenoak · +393/−60, 7 files · `3 commits, you have only commented`',
  '',
  '- [**acme-marketplace#33**](https://github.com/acme/acme-marketplace/pull/33) — scope # comment files and cap length',
  '  bmarsh · +60/−16, 2 files · `merge only — nothing to re-read`',
  '',
  '- [**alpha-platform#654**](https://github.com/acme-internal/alpha-platform/pull/654) — MAST-351 Video Partner Integrations consent UI',
  '  wendel-fairweather · +953/−6, 12 files · not asked, you commented',
  '  NOTE-PENDING acme-internal/alpha-platform#654 — one line: what changed since your review',
  '',
  '### Blocked on the author (1)',
  '',
  '- [**delta-platform#91**](https://github.com/acme-internal/delta-platform/pull/91) — KEEL-465 verify TLS on install',
  '  brackenoak · +334/−5, 7 files · `their turn — you requested changes`',
  '',
  '### Team-only (2)',
  '',
  '- [**bravo-platform#807**](https://github.com/acme-internal/bravo-platform/pull/807) — BRIG-2084 add ARC runner pool for builds',
  '- [**alpha-platform#586**](https://github.com/acme-internal/alpha-platform/pull/586) — KEEL-283 readiness gate on MSK + topic metadata',
].join('\n');

// Whitespace is part of the contract, so this asserts byte for byte: a missing
// blank line, a moved field or a dropped bold marker is a real defect.
test('a full three-section render matches byte for byte', () => {
  assert.strictEqual(renderReviews(QUEUE), EXPECTED);
});

test('an empty section prints no heading and an empty queue says nothing waiting', () => {
  const onlyTeam = renderReviews(QUEUE.filter((e) => e.bucket === 'team_only'));
  assert.ok(!onlyTeam.includes('### Never reviewed'));
  assert.ok(!onlyTeam.includes('### Changed since your review'));
  assert.ok(!onlyTeam.includes('### Blocked on the author'));
  assert.strictEqual(onlyTeam.split('\n')[0], '## Waiting on your review (0)');
  assert.strictEqual(renderReviews([]), 'nothing waiting on you');
  assert.strictEqual(renderReviews(QUEUE.filter((e) => e.bucket === 'clear')), 'nothing waiting on you');
  // A payload with neither array is a broken classifier, not a clear queue: a
  // mine-only run that lost its array MUST NOT claim the review queue is clear.
  assert.throws(() => renderReport({}), /neither reviews nor mine/);
});

test('the headline count equals the entries listed outside Team-only', () => {
  const out = renderReviews(QUEUE);
  const headline = Number(/^## Waiting on your review \((\d+)\)$/m.exec(out)[1]);
  const teamAt = out.indexOf('### Team-only');
  const above = out.slice(0, teamAt).split('\n').filter((l) => l.startsWith('- [')).length;
  assert.strictEqual(headline, above);
  assert.strictEqual(headline, 6);
});

test('never_reviewed carries no status span; changed_since_review does', () => {
  const never = renderReviews([QUEUE[0]]).split('\n');
  assert.strictEqual(never[5], '  fern-mcgruder · +3235/−187, 32 files');
  assert.ok(!never[5].includes('`'));
  const changed = renderReviews([QUEUE[2]]).split('\n');
  assert.ok(changed[5].includes('· `3 commits, you have only commented`'), changed[5]);
  const approved = renderReviews([QUEUE[3]]).split('\n');
  assert.ok(approved[5].includes('· `merge only — nothing to re-read`'));
  const blocked = renderReviews([QUEUE[5]]).split('\n');
  assert.ok(blocked[5].includes('· `their turn — you requested changes`'));
  const single = renderReviews([entry({
    bucket: 'changed_since_review', non_merge_count: 1,
    my_last_review: { state: 'APPROVED', at: '2026-08-27T12:00:00Z' },
    my_last_decision: { state: 'APPROVED', at: '2026-08-27T12:00:00Z' },
  })]).split('\n');
  assert.ok(single[5].endsWith('· `1 commit since your approval`'), single[5]);

  // The status names the anchor the classifier counted from, so a count measured
  // from the PR opening cannot claim to be measured from a review.
  const commentOnly = renderReviews([entry({
    bucket: 'changed_since_review', non_merge_count: 4,
    my_last_review: { state: 'COMMENTED', at: '2026-08-27T12:00:00Z' },
  })]).split('\n');
  assert.ok(commentOnly[5].endsWith('· `4 commits, you have only commented`'), commentOnly[5]);

  const stillBlocking = renderReviews([entry({
    bucket: 'changed_since_review', non_merge_count: 2,
    my_last_review: { state: 'COMMENTED', at: '2026-08-27T12:00:00Z' },
    my_last_decision: { state: 'CHANGES_REQUESTED', at: '2026-08-25T12:00:00Z' },
  })]).split('\n');
  assert.ok(stillBlocking[5].endsWith('· `2 commits since your review`'), stillBlocking[5]);
});

test('assignment none is folded in with a suffix and gets no section of its own', () => {
  const out = renderReviews(QUEUE);
  assert.ok(out.includes('  wendel-fairweather · +953/−6, 12 files · not asked, you commented'));
  assert.ok(!/^###.*commented/im.test(out));
  assert.ok(!/^###.*not asked/im.test(out));
  assert.strictEqual(out.split('not asked, you commented').length - 1, 1);
});

test('needs_model_pass yields exactly one NOTE-PENDING line, right after line 2', () => {
  // No bucket filter: classify.js owns the whole rule, so every flagged entry
  // draws a marker and only classify decides which entries are flagged.
  const flagged = QUEUE.filter((e) => e.needs_model_pass);
  const lines = renderReviews(QUEUE).split('\n');
  const markers = lines.filter((l) => l.includes('NOTE-PENDING'));
  assert.strictEqual(markers.length, flagged.length);
  assert.strictEqual(markers.length, 1);
  for (const m of markers) {
    const i = lines.indexOf(m);
    assert.ok(lines[i - 1].startsWith('  '), 'marker must sit after the metadata line');
    assert.ok(lines[i - 2].startsWith('- ['), 'marker must be the third line of an entry');
    // owner/name, because `gh pr diff --repo` rejects the stripped repo name the
    // ref line shows.
    assert.match(m, /^ {2}NOTE-PENDING [\w-]+\/[\w-]+#\d+ — one line: what changed since your review$/);
  }
  assert.strictEqual(renderReviews([QUEUE[0]]).includes('NOTE-PENDING'), false);
});

// blocked_on_author means nothing was pushed since your review, so classify.js
// never flags it and the render never draws a marker for it.
test('a blocked_on_author entry draws no NOTE-PENDING', () => {
  const blocked = QUEUE.find((e) => e.bucket === 'blocked_on_author');
  assert.strictEqual(blocked.needs_model_pass, false);
  assert.ok(!renderReviews([blocked]).includes('NOTE-PENDING'));
});

test('an unknown bucket throws rather than vanishing from a headline that counts it', () => {
  assert.throws(
    () => renderReviews([entry({ bucket: 'weird_new_bucket' })]),
    /unknown bucket 'weird_new_bucket'/,
  );
});

test('every metadata line fits 80 columns, worst case included', () => {
  const worst = entry({
    author: 'a-very-long-github-login-here',
    bucket: 'changed_since_review', non_merge_count: 4,
    my_last_review: { state: 'APPROVED', at: '2026-08-27T12:00:00Z' },
    my_last_decision: { state: 'APPROVED', at: '2026-08-27T12:00:00Z' },
    size: { additions: 12345, deletions: 6789, files: 128 },
  });
  const worstMeta = renderReviews([worst]).split('\n')[5];
  assert.ok(!worstMeta.includes(' files'), 'the file count is the first field dropped');
  assert.ok(worstMeta.includes('`4 commits since your approval`'), 'the status survives the first drop');

  const brutal = entry({
    author: 'a-very-long-github-login-here',
    bucket: 'changed_since_review', assignment: 'none', non_merge_count: 19,
    my_last_review: { state: 'COMMENTED', at: '2026-08-27T12:00:00Z' },
    size: { additions: 123456, deletions: 98765, files: 512 },
  });

  // The ladder runs out with the status dropped too, but the none-marker never
  // drops — an entry nobody asked you to review must still say so.
  const brutalMeta = renderReviews([brutal]).split('\n')[5];
  assert.ok(brutalMeta.endsWith(' · not asked, you commented'), brutalMeta);
  assert.ok(!brutalMeta.includes('`'), 'the status is gone before the marker');

  // Ref lines are exempt by design: the link is the row (~155 chars), and the
  // 80-col budget guards only the metadata line — why the loop skips anything
  // not indented. A skipped line is a passing line, so the count is asserted
  // too: an indentation regression would otherwise make the loop iterate nothing.
  let checked = 0;
  const renderers = [
    () => renderReviews(QUEUE), () => renderReviews([worst]), () => renderReviews([brutal]),
    () => renderReviews(QUEUE.slice(0, 2)), () => renderMine(MINE),
  ];
  for (const render of renderers) {
    for (const line of render().split('\n')) {
      if (!line.startsWith('  ') || line.includes('NOTE-PENDING')) continue;
      assert.ok(line.length <= MAX_WIDTH, `${line.length} cols: ${line}`);
      checked += 1;
    }
  }
  assert.strictEqual(checked, 17);
});

test('conventional-commit prefixes are stripped and bare titles are untouched', () => {
  assert.strictEqual(cleanTitle('feat(bi): X'), 'X');
  assert.strictEqual(cleanTitle('fix: KEEL-465 verify TLS'), 'KEEL-465 verify TLS');
  assert.strictEqual(cleanTitle('feat!: drop the v1 route'), 'drop the v1 route');
  assert.strictEqual(cleanTitle('HELM-271 paginate brand filter'), 'HELM-271 paginate brand filter');
  assert.strictEqual(cleanTitle('KEEL-406: workspace sizing'), 'KEEL-406: workspace sizing');
  assert.strictEqual(cleanTitle('scope # comment files and cap length'), 'scope # comment files and cap length');
  // A prefix-only title must not leave a dangling em dash on line 1.
  assert.strictEqual(cleanTitle('chore:'), 'chore:');
  // Only the Conventional Commit types strip; any other lowercase word plus a
  // colon is title text.
  assert.strictEqual(cleanTitle('https://github.com/x/y'), 'https://github.com/x/y');
  assert.strictEqual(cleanTitle('note: check this'), 'note: check this');
  assert.strictEqual(cleanTitle('wip: not a type'), 'wip: not a type');
  assert.strictEqual(cleanTitle(null), '(no title)');
  assert.strictEqual(cleanTitle('  '), '(no title)');
  // A title carrying the control token is neutralized to a form that reads as
  // dead to the eye, not an invisible look-alike that still resembles a marker.
  assert.strictEqual(cleanTitle('evil NOTE-PENDING x/y#1'), 'evil [note-pending] x/y#1');
  const bare = renderReviews([entry({ title: null })]).split('\n')[4];
  assert.ok(bare.endsWith('— (no title)'), bare);
});

test('the file count is pluralized', () => {
  const one = renderReviews([entry({ size: { additions: 12, deletions: 3, files: 1 } })]).split('\n')[5];
  assert.strictEqual(one, '  fern-mcgruder · +12/−3, 1 file');
  const many = renderReviews([entry({ size: { additions: 12, deletions: 3, files: 2 } })]).split('\n')[5];
  assert.ok(many.endsWith(', 2 files'), many);
});

test('team-only is one linked line per PR with no blank lines between', () => {
  const out = renderReviews(QUEUE);
  const at = out.indexOf('### Team-only');
  assert.notStrictEqual(at, -1);
  const team = out.slice(at).split('\n');
  assert.strictEqual(team[1], '');
  const rows = team.slice(2);
  assert.strictEqual(rows.length, 2);
  for (const row of rows) {
    assert.match(row, /^- \[\*\*[^*]+#\d+\*\*\]\(https:\/\/github\.com\/\S+\) — .+$/);
    assert.ok(!row.includes('files'));
  }
});

// team_only wins the bucket outright, so without this a PR you approved that
// then got commits prints byte-identically to one you have never opened.
test('a team_only row you already reviewed carries its meta line', () => {
  const reviewed = entry({
    repo: 'acme-internal/alpha-platform', number: 121,
    title: 'HELM-15 drop widget_download_quota DB columns',
    url: URL('alpha-platform', 121), author: 'bmarsh',
    bucket: 'team_only', assignment: 'team',
    my_last_review: { state: 'APPROVED', at: '2026-05-20T12:00:00Z' },
    my_last_decision: { state: 'APPROVED', at: '2026-05-20T12:00:00Z' },
    size: { additions: 40, deletions: 900, files: 14 },
    non_merge_count: 2,
  });
  const unreviewed = QUEUE.find((e) => e.bucket === 'team_only');

  const out = renderReviews([reviewed, unreviewed]).split('\n');
  assert.strictEqual(out[0], '## Waiting on your review (0)');
  assert.strictEqual(out[2], '### Team-only (2)');
  assert.ok(out[4].startsWith('- [**alpha-platform#121**]'));
  assert.strictEqual(out[5], '  bmarsh · +40/−900, 14 files · `2 commits since your approval`');
  assert.ok(out[6].startsWith('- [**bravo-platform#807**]'), out[6]);
  assert.strictEqual(out.length, 7, 'the unreviewed row stays a bare link');

  // It is still scan-only work, so it MUST NOT reach the headline count.
  assert.ok(!renderReviews([reviewed]).includes('### Changed since your review'));
});

// The n=0 status names what actually stands: a decision anchors on itself, and
// a comment-only history says so rather than claiming the viewer opened the PR.
test('a quiet team_only row names the standing decision or the comment-only history', () => {
  const approvedQuiet = entry({
    bucket: 'team_only', assignment: 'team',
    my_last_review: { state: 'APPROVED', at: '2026-08-20T12:00:00Z' },
    my_last_decision: { state: 'APPROVED', at: '2026-08-20T12:00:00Z' },
  });
  const approvedMeta = renderReviews([approvedQuiet]).split('\n')[5];
  assert.ok(approvedMeta.endsWith('· `nothing new since your approval`'), approvedMeta);

  const commentedQuiet = entry({
    bucket: 'team_only', assignment: 'team',
    my_last_review: { state: 'COMMENTED', at: '2026-08-20T12:00:00Z' },
  });
  const commentedMeta = renderReviews([commentedQuiet]).split('\n')[5];
  assert.ok(commentedMeta.endsWith('· `nothing new — you have only commented`'), commentedMeta);
});

test('no raw HTML, no table pipes, no fences', () => {
  const out = renderReport({ reviews: QUEUE, mine: [mineEntry({ signals: { ready_to_merge: true } })] });
  assert.ok(!out.includes('<'), 'no raw HTML');
  assert.ok(!out.includes('|'), 'no table pipes');
  assert.ok(!out.includes('```'), 'no fenced blocks');
});

test('mine renders under its own headline with the signal priority order', () => {
  const out = renderMine(MINE).split('\n');
  assert.strictEqual(out[0], '## Your PRs (7)');
  assert.strictEqual(out[2], '- [**acme-marketplace#35**](https://github.com/acme/acme-marketplace/pull/35) — add the pr-queue skill');
  assert.strictEqual(out[3], '  `ready to merge`');
  assert.strictEqual(out[6], '  `osric: 5d, no review` · 5d stale');
  assert.strictEqual(out[9], '  `changes requested` · 3 unresolved');
  assert.strictEqual(out[12], '  `CI failing`');
  assert.strictEqual(out[15], '  `conflicts`');
  assert.strictEqual(out[18], '  `waiting on review` · 2d stale');
  // More than one silent reviewer: the count stands in for the logins, which
  // would not fit, and the longest wait is the one that decides what you do.
  assert.strictEqual(out[21], '  `2 reviewers: 119d, no review` · 12 unresolved · 120d stale');
  assert.strictEqual(renderMine([]), 'nothing needs you on your own PRs');
});

// With the reviewer branch above the three blocking signals, this PR prints as
// `osric: 6d, no review` and points at the wrong action.
test('a silent reviewer does not mask conflicts, red CI or a standing block', () => {
  const blocked = mineEntry({
    number: 42, title: 'KEEL-407 everything at once',
    signals: {
      changes_requested_standing: true, ci_failing: true, has_conflicts: true,
      reviews_since_last_push: 2,
      unresponsive_reviewers: [{ reviewer: 'osric', requested_at: '2026-08-22T12:00:00Z', days: 6 }],
    },
  });
  const meta = renderMine([blocked]).split('\n')[3];
  assert.ok(meta.startsWith('  `changes requested`'), meta);
  assert.ok(meta.includes('osric: 6d, no review'), 'the silent reviewer survives as an extra');
  assert.ok(meta.includes('2 new reviews'), 'reviews_since_last_push is rendered at all');
  assert.ok(meta.length <= MAX_WIDTH, `${meta.length} cols: ${meta}`);
});

test('your own draft is marked rather than hidden', () => {
  const draft = mineEntry({ number: 36, title: 'feat(prototypes): add pr-queue skill', is_draft: true, stale_days: 12 });
  const meta = renderMine([draft]).split('\n')[3];
  assert.strictEqual(meta, '  `waiting on review` · draft · 12d stale');
  const notDraft = renderMine([mineEntry({ number: 37 })]).split('\n')[3];
  assert.ok(!notDraft.includes('draft'), notDraft);
});

test('the report renders only the sections the classifier emitted', () => {
  assert.ok(renderReport({ reviews: QUEUE }).startsWith('## Waiting on your review'));
  assert.ok(!renderReport({ reviews: QUEUE }).includes('## Your PRs'));
  const both = renderReport({ reviews: QUEUE, mine: [mineEntry({})] });
  assert.ok(both.includes('## Waiting on your review'));
  assert.ok(both.includes('## Your PRs (1)'));
  assert.ok(both.includes('\n\n## Your PRs'));
});

console.log('ALL PASSED');

'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const {
  ticketKeys,
  projectKeysFromBranches,
  stackEdges,
  lineage,
  descendants,
  ticketFamily,
  crossRepoProject,
  sharedFiles,
  buildOverlaps,
  buildNeighbors,
  assignWaves,
} = require('./overlap.js');

// The shape that motivated the skill: two repos, one stack of four with two
// unrequested PRs buried in the middle, and a cross-repo ticket family.
const AP_OPEN = [
  { number: 795, headRefName: 'feat/DEF-518-toast-mfe', baseRefName: 'main', title: 'DEF-518 provide the toast helper' },
  { number: 796, headRefName: 'feat/DEF-518-toast-bi', baseRefName: 'feat/DEF-518-toast-mfe', title: 'DEF-518 cut every toast over' },
  { number: 800, headRefName: 'feat/GHI-846-post-scoping', baseRefName: 'feat/DEF-518-toast-bi', title: 'GHI-846 scope added posts' },
  { number: 801, headRefName: 'feat/GHI-846-loadall-gate', baseRefName: 'feat/GHI-846-post-scoping', title: 'GHI-846 gate loadAll' },
  { number: 802, headRefName: 'feat/GHI-846-stale-indicator', baseRefName: 'feat/GHI-846-loadall-gate', title: 'GHI-846 flag stale reports' },
  { number: 803, headRefName: 'feat/GHI-846-in-segment-modal', baseRefName: 'feat/GHI-846-stale-indicator', title: 'GHI-846 rebuild the modal' },
];
const DS_OPEN = [
  { number: 268, headRefName: 'feat/DEF-519-toast-link-actions', baseRefName: 'main', title: 'DEF-519 add link actions' },
  { number: 269, headRefName: 'feat/DEF-520-select-option-groups', baseRefName: 'feat/DEF-519-toast-link-actions', title: 'DEF-520 group options' },
  { number: 271, headRefName: 'feat/DEF-522-test-selector-contract', baseRefName: 'main', title: 'DEF-522 test selector contract' },
];

test('ticket keys come from the title and the branch', () => {
  assert.deepEqual(ticketKeys({ title: 'DEF-504 DEF-505 reconcile', headRefName: 'fix/DEF-504-devbox' }), ['DEF-504', 'DEF-505']);
  assert.deepEqual(ticketKeys({ title: 'no ticket here', headRefName: 'feat/GHI-846-modal' }), ['GHI-846']);
  assert.deepEqual(ticketKeys({ title: 'bump to v2-3', headRefName: 'chore/bump' }), []);
});

test('a cited standard is not a ticket', () => {
  // `KEY-nnn` is also the shape of every standard. Left ungated, two unrelated
  // PRs that both mention UTF-8 get a same-ticket edge — a dependency that does
  // not exist, asserted to a reviewer as if it did.
  for (const title of ['fix UTF-8 handling in export', 'switch to SHA-256', 'HTTP-2 upgrade', 'per RFC-2119', 'see ADR-021']) {
    assert.deepEqual(ticketKeys({ title, headRefName: 'chore/x' }), [], title);
  }
});

test('the project corpus is learned from branch names', () => {
  const branches = ['feat/DEF-518-toast-mfe', 'feat/GHI-846-post-scoping', 'chore/no-ticket', null];
  const projects = projectKeysFromBranches(branches);
  assert.deepEqual([...projects].sort(), ['DEF', 'GHI']);

  // A prefix nobody uses in a branch stays out, so prose cannot mint a ticket.
  assert.deepEqual(ticketKeys({ title: 'ABC-351 consent UI', headRefName: 'chore/x' }, projects), []);
  assert.deepEqual(ticketKeys({ title: 'DEF-518 toast', headRefName: 'chore/x' }, projects), ['DEF-518']);

  // A project with no open PR yet needs the override rather than silence.
  const withOverride = projectKeysFromBranches(branches, 'abc, devx');
  assert.deepEqual(ticketKeys({ title: 'ABC-351 consent UI', headRefName: 'chore/x' }, withOverride), ['ABC-351']);
});

test('a stack edge is base-ref-equals-head-ref, not a name match', () => {
  const edges = stackEdges(AP_OPEN);
  assert.deepEqual(edges.find((e) => e.child === 796), { parent: 795, child: 796 });
  assert.equal(edges.find((e) => e.child === 795), undefined, '#795 sits on main, so it has no parent');
});

test('a default-branch or fork head is never a stack parent', () => {
  const open = [
    { number: 1, headRefName: 'main', baseRefName: 'production', headIsDefault: true },
    { number: 2, headRefName: 'feat', baseRefName: 'main' },
    { number: 3, headRefName: 'patch-1', baseRefName: 'main', isCrossRepository: true },
    { number: 4, headRefName: 'fix', baseRefName: 'patch-1' },
  ];
  assert.deepEqual(stackEdges(open), []);
  assert.deepEqual(lineage(2, open).map((l) => l.number), [2]);
  assert.deepEqual(lineage(4, open).map((l) => l.number), [4]);
  assert.deepEqual(descendants(1, open), []);
  assert.deepEqual(descendants(3, open), []);
});

test('lineage exposes the PRs between two batch members', () => {
  const chain = lineage(803, AP_OPEN).map((l) => l.number);
  assert.deepEqual(chain, [795, 796, 800, 801, 802, 803]);
  // A queue shows #803 next to #800; diffing #803 against #800's head makes the
  // agent report #801's and #802's code as this PR's.
  assert.ok(chain.includes(801) && chain.includes(802));
});

test('descendants expose the children a batch never asked about', () => {
  // Reviewing #796 alone: `overlaps` is empty, `lineage` looks down at #795,
  // and nothing says four PRs are already stacked on this head.
  assert.deepEqual(descendants(796, AP_OPEN).map((d) => d.number), [800, 801, 802, 803]);
  assert.deepEqual(descendants(803, AP_OPEN), [], 'top of the stack has none');
  assert.deepEqual(descendants(271, DS_OPEN), [], 'a PR off main with nothing on it');
  assert.deepEqual(descendants(268, DS_OPEN).map((d) => d.number), [269]);
});

test('descendants flatten a branching stack, breadth first', () => {
  const forked = [
    { number: 10, headRefName: 'base', baseRefName: 'main' },
    { number: 11, headRefName: 'left', baseRefName: 'base' },
    { number: 12, headRefName: 'right', baseRefName: 'base' },
    { number: 13, headRefName: 'leaf', baseRefName: 'left' },
  ];
  assert.deepEqual(descendants(10, forked).map((d) => d.number), [11, 12, 13]);
});

test('ticket family catches one push spread across adjacent tickets', () => {
  assert.deepEqual(ticketFamily(['DEF-518'], ['DEF-519']), [['DEF-518', 'DEF-519']]);
  assert.deepEqual(ticketFamily(['DEF-518'], ['DEF-540']), [], 'far apart is not a family');
  assert.deepEqual(ticketFamily(['DEF-518'], ['GHI-519']), [], 'different projects are not a family');
  assert.deepEqual(ticketFamily(['DEF-518'], ['DEF-518']), [], 'the same key is same-ticket, reported separately');
});

test('shared files are the intersection, sorted', () => {
  assert.deepEqual(sharedFiles(['b.vue', 'a.js'], ['a.js', 'c.ts', 'b.vue']), ['a.js', 'b.vue']);
  assert.deepEqual(sharedFiles([], ['a.js']), []);
});

test('overlaps are symmetric and name the reason', () => {
  const batch = [
    { ref: 'o/ap#795', repo: 'o/ap', number: 795, title: AP_OPEN[0].title, headRefName: AP_OPEN[0].headRefName, files: ['toast.js'] },
    { ref: 'o/ap#796', repo: 'o/ap', number: 796, title: AP_OPEN[1].title, headRefName: AP_OPEN[1].headRefName, files: ['toast.js', 'bi.vue'] },
    { ref: 'o/ds#268', repo: 'o/ds', number: 268, title: DS_OPEN[0].title, headRefName: DS_OPEN[0].headRefName, files: ['toast.vue'] },
  ];
  const { overlaps } = buildOverlaps(batch, { 'o/ap': AP_OPEN, 'o/ds': DS_OPEN });

  const kinds = (ref) => overlaps.get(ref).map((o) => `${o.kind}:${o.other}`).sort();
  assert.ok(kinds('o/ap#796').includes('stack-parent:o/ap#795'));
  assert.ok(kinds('o/ap#795').includes('stack-child:o/ap#796'));
  assert.ok(kinds('o/ap#795').includes('same-ticket:o/ap#796'), 'both carry DEF-518');
  assert.ok(kinds('o/ap#795').includes('shared-files:o/ap#796'), 'both edit toast.js');
  // The cross-repo edge no other signal finds: different repos, no shared key.
  assert.ok(kinds('o/ds#268').includes('ticket-family:o/ap#795'));
  assert.equal(overlaps.get('o/ds#268').filter((o) => o.kind === 'shared-files').length, 0, 'file overlap is same-repo only');
});

// The pair that got past every edge above it: ap#865 (ABC-439) calls cp#37
// (ABC-340), two halves of one feature 99 ticket numbers apart. Reading the
// titles caught it; nothing in the graph did.
test('same project in two repos is a candidate edge, however far apart the tickets', () => {
  const batch = [
    { ref: 'o/ap#865', repo: 'o/ap', number: 865, title: 'ABC-439 call the channel endpoint', headRefName: 'feat/ABC-439-channels' },
    { ref: 'o/cp#37', repo: 'o/cp', number: 37, title: 'ABC-340 serve brand channels', headRefName: 'feat/ABC-340-channels-api' },
  ];
  const { overlaps } = buildOverlaps(batch, { 'o/ap': [], 'o/cp': [] }, new Set(['ABC']));

  // Widening ticketFamily to a gap of 99 would make every ABC pair an edge.
  assert.deepEqual(ticketFamily(['ABC-439'], ['ABC-340']), [], 'still out of the family window');
  assert.deepEqual(overlaps.get('o/ap#865'), [{ kind: 'cross-repo-project', other: 'o/cp#37', projects: ['ABC'] }]);
  assert.deepEqual(overlaps.get('o/cp#37'), [{ kind: 'cross-repo-project', other: 'o/ap#865', projects: ['ABC'] }]);
});

test('the cross-repo candidate never competes with a stronger edge', () => {
  const same = (n, repo, title, head) => ({ ref: `o/${repo}#${n}`, repo: `o/${repo}`, number: n, title, headRefName: head });

  // Same repo: shared-files, stack and family already own the pair.
  const inRepo = buildOverlaps(
    [same(1, 'ap', 'ABC-439 a', 'feat/ABC-439-a'), same(2, 'ap', 'ABC-340 b', 'feat/ABC-340-b')],
    { 'o/ap': [] },
    new Set(['ABC']),
  ).overlaps;
  assert.deepEqual(inRepo.get('o/ap#1'), [], 'cross-repo only — within one repo this is just two tickets');

  // Cross-repo but already linked by a shared key: one bullet, the stronger one.
  const keyed = buildOverlaps(
    [same(1, 'ap', 'ABC-439 a', 'feat/ABC-439-a'), same(2, 'cp', 'ABC-439 b', 'feat/ABC-439-b')],
    { 'o/ap': [], 'o/cp': [] },
    new Set(['ABC']),
  ).overlaps;
  assert.deepEqual(keyed.get('o/ap#1').map((e) => e.kind), ['same-ticket']);

  // Cross-repo, different projects: no candidate at all.
  const unrelated = buildOverlaps(
    [same(1, 'ap', 'ABC-439 a', 'feat/ABC-439-a'), same(2, 'cp', 'DEF-12 b', 'feat/DEF-12-b')],
    { 'o/ap': [], 'o/cp': [] },
    new Set(['ABC', 'DEF']),
  ).overlaps;
  assert.deepEqual(unrelated.get('o/ap#1'), []);
});

test('the shared project prefixes are reported, and a PR with no ticket has none', () => {
  const a = { repo: 'o/ap', tickets: ['ABC-439', 'DEF-12'] };
  const b = { repo: 'o/cp', tickets: ['DEF-900', 'ABC-340'] };
  assert.deepEqual(crossRepoProject(a, b), ['ABC', 'DEF']);
  assert.deepEqual(crossRepoProject(a, { ...b, repo: 'o/ap' }), [], 'same repo');
  assert.deepEqual(crossRepoProject(a, { repo: 'o/cp', tickets: [] }), []);
});

test('waves go bottom-of-stack first and respect the cap', () => {
  const batch = [795, 796, 800, 803].map((n) => ({ ref: `o/ap#${n}`, repo: 'o/ap', number: n }));
  const waved = assignWaves(batch, { 'o/ap': AP_OPEN }, 2);
  assert.deepEqual(waved.map((p) => p.number), [795, 796, 800, 803]);
  assert.deepEqual(waved.map((p) => p.wave), [1, 1, 2, 2]);
});

test('a PR whose base is not an open PR still gets a wave', () => {
  const batch = [{ ref: 'o/ds#271', repo: 'o/ds', number: 271 }];
  assert.deepEqual(assignWaves(batch, { 'o/ds': DS_OPEN }, 4).map((p) => p.wave), [1]);
});

// The case that motivated neighbours: one PR launched alone, with its ticket
// siblings sitting outside the batch where in-batch-only overlaps cannot see
// them.
const ABC_OPEN = [
  { number: 759, headRefName: 'feat/ABC-351-consent-modal', baseRefName: 'main', title: 'ABC-351 consent modal', author: 'alice' },
  { number: 758, headRefName: 'feat/ABC-351-drawer-root', baseRefName: 'main', title: 'ABC-351 drawer root route', author: 'sam' },
  { number: 654, headRefName: 'feat/ABC-334-ycp-card', baseRefName: 'main', title: 'ABC-334 creator partnerships card', author: 'sam' },
  { number: 656, headRefName: 'feat/ABC-335-brand-channels', baseRefName: 'main', title: 'ABC-335 brand channel list', author: 'dana' },
  { number: 755, headRefName: 'feat/ABC-349-consent-copy', baseRefName: 'main', title: 'ABC-349 consent copy', author: 'dana' },
  { number: 700, headRefName: 'chore/bump-deps', baseRefName: 'main', title: 'bump deps', author: 'bot' },
];
const ABC_PROJECTS = new Set(['ABC']);
const ABC_BATCH = [{ ref: 'o/ap#759', repo: 'o/ap', number: 759, title: 'ABC-351 consent modal', headRefName: 'feat/ABC-351-consent-modal' }];

test('a batch of one still sees its ticket siblings outside the batch', () => {
  // `overlaps` pairs batch members against each other, so a one-PR batch has
  // none — and the PRs that decide this review's lane were invisible.
  const { keyed, overlaps } = buildOverlaps(ABC_BATCH, { 'o/ap': ABC_OPEN }, ABC_PROJECTS);
  assert.deepEqual(overlaps.get('o/ap#759'), []);

  const got = buildNeighbors(keyed, { 'o/ap': ABC_OPEN }, ABC_PROJECTS);
  assert.deepEqual(got.get('o/ap#759').map((n) => `${n.kind} ${n.ref}`).sort(), [
    'same-ticket o/ap#758',
    'ticket-family o/ap#755',
  ]);
});

test('the family window is the same 4 out of batch as in it', () => {
  // ABC-334 is 17 tickets from ABC-351, which is not one push spread across
  // adjacent tickets — widening the window to reach it would loosen every
  // in-batch edge too.
  const { keyed } = buildOverlaps(ABC_BATCH, { 'o/ap': ABC_OPEN }, ABC_PROJECTS);
  const refs = buildNeighbors(keyed, { 'o/ap': ABC_OPEN }, ABC_PROJECTS).get('o/ap#759').map((n) => n.ref);
  assert.ok(!refs.includes('o/ap#654'), 'ABC-334 is not in ABC-351\'s family');
  assert.ok(!refs.includes('o/ap#656'), 'ABC-335 is not in ABC-351\'s family');
});

test('a neighbour carries what the prompt needs to name it', () => {
  const got = buildNeighbors(...[buildOverlaps(ABC_BATCH, { 'o/ap': ABC_OPEN }, ABC_PROJECTS).keyed, { 'o/ap': ABC_OPEN }, ABC_PROJECTS]);
  const sibling = got.get('o/ap#759').find((n) => n.ref === 'o/ap#758');
  assert.deepEqual(sibling, {
    kind: 'same-ticket',
    ref: 'o/ap#758',
    title: 'ABC-351 drawer root route',
    author: 'sam',
    tickets: ['ABC-351'],
  });
});

test('a PR in the batch is never its own neighbour, and nor is a skipped one', () => {
  // A skipped PR already has an agent or a draft on it, so calling it
  // "nobody is reviewing this" would be a lie the prompt acts on.
  const { keyed } = buildOverlaps(ABC_BATCH, { 'o/ap': ABC_OPEN }, ABC_PROJECTS);
  const got = buildNeighbors(keyed, { 'o/ap': ABC_OPEN }, ABC_PROJECTS, new Set(['o/ap#759', 'o/ap#758']));
  const refs = got.get('o/ap#759').map((n) => n.ref);
  assert.ok(!refs.includes('o/ap#759'));
  assert.ok(!refs.includes('o/ap#758'));
});

test('a ticketless neighbour is not an edge', () => {
  const { keyed } = buildOverlaps(ABC_BATCH, { 'o/ap': ABC_OPEN }, ABC_PROJECTS);
  const refs = buildNeighbors(keyed, { 'o/ap': ABC_OPEN }, ABC_PROJECTS).get('o/ap#759').map((n) => n.ref);
  assert.ok(!refs.includes('o/ap#700'), 'a dependency bump shares nothing');
});

test('neighbours reach across repos the batch never touches', () => {
  // The `--neighbors` case: an api-platform PR whose paired backend PR
  // lives in a repo with nothing in the batch.
  const { keyed } = buildOverlaps(ABC_BATCH, { 'o/ap': ABC_OPEN }, ABC_PROJECTS);
  const got = buildNeighbors(keyed, {
    'o/ap': ABC_OPEN,
    'o/cp': [{ number: 87, headRefName: 'feat/ABC-351-consent-api', baseRefName: 'main', title: 'ABC-351 consent API', author: 'dana' }],
  }, ABC_PROJECTS);
  assert.ok(got.get('o/ap#759').some((n) => n.ref === 'o/cp#87' && n.kind === 'same-ticket'));
});

test('a neighbour that shares a key is not also reported as family', () => {
  // The prompt gets one bullet per neighbour, and the shared key is the
  // stronger reason: a second entry restates a weaker version of it.
  const open = [
    { number: 759, headRefName: 'feat/ABC-334-a', baseRefName: 'main', title: 'ABC-334 a', author: 'alice' },
    { number: 760, headRefName: 'feat/ABC-334-b', baseRefName: 'main', title: 'ABC-334 ABC-336 b', author: 'sam' },
  ];
  const batch = [{ ref: 'o/ap#759', repo: 'o/ap', number: 759, title: 'ABC-334 a', headRefName: 'feat/ABC-334-a' }];
  const { keyed } = buildOverlaps(batch, { 'o/ap': open }, ABC_PROJECTS);
  const got = buildNeighbors(keyed, { 'o/ap': open }, ABC_PROJECTS);
  assert.deepEqual(got.get('o/ap#759').map((n) => `${n.kind} ${n.ref}`), ['same-ticket o/ap#760']);
});

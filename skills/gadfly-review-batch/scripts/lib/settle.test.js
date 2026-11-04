'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { MISSES_BEFORE_GONE, orcaPane, paneOutcome, promptAsk, loupeEvidence, pickupOutcome } = require('./settle.js');

const fresh = () => ({ ref: 'o/r#7', everWorked: false, misses: 0 });
const pane = (agent_status) => ({ pane: { agent_status } });
const GRACE = 180_000;

test('a pane seen working settles when it stops', () => {
  const s = fresh();
  assert.equal(paneOutcome(s, 'p1', pane('working'), 1000, GRACE), null);
  assert.deepEqual(paneOutcome(s, 'p1', pane('idle'), 2000, GRACE), { stopped: 'idle' });
});

test('idle before the agent ever worked is a pending launch, then a failed one', () => {
  const s = fresh();
  assert.equal(paneOutcome(s, 'p1', pane('unknown'), 1000, GRACE), null);
  const out = paneOutcome(s, 'p1', pane('idle'), GRACE + 1000, GRACE);
  assert.equal(out.failed, true);
  assert.match(out.line, /never started \(still 'idle' after 181s in p1\)/);
});

test('blocked fails at once', () => {
  const out = paneOutcome(fresh(), 'p1', pane('blocked'), 1000, GRACE);
  // `blocked` is flagged, not sniffed out of the line text: `wait` reads the
  // pane's scrollback only for this outcome, and matching on the message
  // couples that to wording.
  assert.deepEqual(out, { failed: true, blocked: true, line: 'o/r#7: blocked — needs a human in p1' });
});

test('a pane is gone only after repeated misses', () => {
  const s = fresh();
  for (let i = 1; i < MISSES_BEFORE_GONE; i++) assert.equal(paneOutcome(s, 'p1', null, 1000, GRACE), null);
  assert.deepEqual(paneOutcome(s, 'p1', null, 1000, GRACE), { failed: true, line: 'o/r#7: pane p1 is gone' });
});

test('a pane that answers again resets its misses', () => {
  const s = fresh();
  paneOutcome(s, 'p1', null, 1000, GRACE);
  paneOutcome(s, 'p1', pane('working'), 1000, GRACE);
  assert.equal(s.misses, 0);
});

test('an interrupted agent fails rather than settling as stopped', () => {
  const s = fresh();
  paneOutcome(s, 'p1', pane('working'), 1000, GRACE);
  const out = paneOutcome(s, 'p1', pane('interrupted'), 2000, GRACE);
  assert.equal(out.failed, true);
  assert.equal(out.stopped, undefined);
  assert.match(out.line, /^o\/r#7: interrupted/);
});

test('an agent row that vanishes after working is lost, after repeated misses', () => {
  const s = fresh();
  paneOutcome(s, 'p1', pane('working'), 1000, GRACE);
  for (let i = 1; i < MISSES_BEFORE_GONE; i++) assert.equal(paneOutcome(s, 'p1', pane('unknown'), 1000, GRACE), null);
  const out = paneOutcome(s, 'p1', pane('unknown'), 1000, GRACE);
  assert.equal(out.failed, true);
  assert.match(out.line, /^o\/r#7: lost/);
});

const LAUNCHED = Date.parse('2026-09-14T12:00:00Z');
const HEAD = 'abc123';
const finished = { headSha: HEAD, summary: 'S', awaiting: [] };

test('a finished round captured since launch is done', () => {
  const runs = [{ ref: 'o/r#7@1', round: 1, state: 'ready', capturedAt: '2026-09-14T12:03:00Z' }];
  assert.deepEqual(loupeEvidence(runs, { 'o/r#7@1': { ...finished, headSha: 'moved' } }, 'o/r#7', HEAD, LAUNCHED), {
    ref: 'o/r#7@1',
    done: true,
  });
});

test('a round captured since launch with no summary is not done', () => {
  const runs = [{ ref: 'o/r#7@1', round: 1, state: 'captured', capturedAt: '2026-09-14T12:03:00Z' }];
  const facts = { 'o/r#7@1': { headSha: HEAD, summary: '', awaiting: [] } };
  assert.deepEqual(loupeEvidence(runs, facts, 'o/r#7', HEAD, LAUNCHED), { ref: 'o/r#7@1', done: false });
});

test('no round for the PR is no loupe run', () => {
  const runs = [
    { ref: 'o/r#8@1', round: 1, state: 'ready', capturedAt: '2026-09-14T12:03:00Z' },
    { ref: 'o/r#7@1', round: 1, state: 'ready', capturedAt: '2026-09-13T12:00:00Z' },
  ];
  const facts = { 'o/r#8@1': finished, 'o/r#7@1': { ...finished, headSha: 'old' } };
  assert.equal(loupeEvidence(runs, facts, 'o/r#7', HEAD, LAUNCHED), null, 'an older round at another head is not this agent\'s');
  assert.equal(loupeEvidence([], {}, 'o/r#7', HEAD, LAUNCHED), null);
});

test('a published round at the head is done: the agent skipped a reviewed head', () => {
  const runs = [{ ref: 'o/r#7@1', round: 1, state: 'published', capturedAt: '2026-09-13T12:00:00Z' }];
  assert.deepEqual(loupeEvidence(runs, { 'o/r#7@1': finished }, 'o/r#7', HEAD, LAUNCHED), { ref: 'o/r#7@1', done: true });
});

test('a newer round captured since launch decides over a published round at the planned head', () => {
  const runs = [
    { ref: 'o/r#7@1', round: 1, state: 'published', capturedAt: '2026-09-13T12:00:00Z' },
    { ref: 'o/r#7@2', round: 2, state: 'captured', capturedAt: '2026-09-14T12:03:00Z' },
  ];
  const facts = { 'o/r#7@1': finished, 'o/r#7@2': { headSha: 'moved', summary: '', awaiting: [] } };
  assert.deepEqual(loupeEvidence(runs, facts, 'o/r#7', HEAD, LAUNCHED), { ref: 'o/r#7@2', done: false });
});

test('a draft at the head from before launch is done only once the agent finished it', () => {
  const runs = [{ ref: 'o/r#7@2', round: 2, state: 'ready', capturedAt: '2026-09-13T12:00:00Z' }];
  const at = (facts) => loupeEvidence(runs, { 'o/r#7@2': facts }, 'o/r#7', HEAD, LAUNCHED);
  assert.deepEqual(at(finished), { ref: 'o/r#7@2', done: true }, 'resumed and finished');
  assert.deepEqual(at({ ...finished, summary: '' }), { ref: 'o/r#7@2', done: false }, 'still no summary');
  assert.deepEqual(at({ ...finished, awaiting: ['n-1'] }), { ref: 'o/r#7@2', done: false }, 'a note still unanswered');
});

test('an older-head round the plan marked for answering is done once its notes are answered', () => {
  const runs = [{ ref: 'o/r#7@2', round: 2, state: 'ready', capturedAt: '2026-09-13T12:00:00Z' }];
  const old = { headSha: 'old', summary: 'S', awaiting: [] };
  const at = (facts, answerRef) => loupeEvidence(runs, { 'o/r#7@2': facts }, 'o/r#7', HEAD, LAUNCHED, answerRef);
  assert.deepEqual(at(old, 'o/r#7@2'), { ref: 'o/r#7@2', done: true }, 'answered');
  assert.deepEqual(at({ ...old, awaiting: ['n-1'] }, 'o/r#7@2'), { ref: 'o/r#7@2', done: false }, 'a note still unanswered');
  assert.equal(at(old, undefined), null, 'not marked by the plan');
});

test('a round captured since launch decides over the round marked for answering', () => {
  const runs = [
    { ref: 'o/r#7@2', round: 2, state: 'ready', capturedAt: '2026-09-13T12:00:00Z' },
    { ref: 'o/r#7@3', round: 3, state: 'captured', capturedAt: '2026-09-14T12:03:00Z' },
  ];
  const facts = { 'o/r#7@2': { headSha: 'old', summary: 'S', awaiting: [] }, 'o/r#7@3': { headSha: HEAD, summary: '', awaiting: [] } };
  assert.deepEqual(loupeEvidence(runs, facts, 'o/r#7', HEAD, LAUNCHED, 'o/r#7@2'), { ref: 'o/r#7@3', done: false });
});

// Shaped after what herdr's own `bash_permission_prompt` rule keys on: the
// "Do you want to proceed?" line, a Bash header, and the three-option list
// with the cursor glyph on the selected one.
const BASH_PROMPT = [
  '  I need the diff before I can review this.',
  '',
  '╭────────────────────────────────────────────────────────────────────╮',
  '│ Bash command                                                       │',
  '│                                                                    │',
  '│   gh pr diff 865 --repo acme/platform-v2                             │',
  '│   Show the PR diff                                                 │',
  '│                                                                    │',
  '│ Do you want to proceed?                                            │',
  "│ ❯ 1. Yes                                                           │",
  "│   2. Yes, and don't ask again for gh commands in this project      │",
  '│   3. No, and tell Claude what to do differently (esc)              │',
  '╰────────────────────────────────────────────────────────────────────╯',
].join('\n');

test('a permission prompt names the command, not the boilerplate', () => {
  // "Do you want to proceed?" is on every prompt alike, so it is the one line
  // that cannot tell four stalled tabs apart.
  assert.equal(
    promptAsk(BASH_PROMPT),
    'Bash command · gh pr diff 865 --repo acme/platform-v2 · Show the PR diff',
  );
});

test('the box padding is not mistaken for the edge of the prompt', () => {
  // Claude pads the inside of the box with blank lines. Treating a blank as the
  // boundary cuts the box at "Do you want to proceed?", leaving only lines the
  // noise filter drops — so the whole capture reports nothing.
  const padded = BASH_PROMPT.split('\n');
  assert.match(promptAsk(padded.join('\n')), /gh pr diff 865/);
  // The same box with its blank padding lines removed must read identically:
  // if it does not, the blanks are being treated as the edge.
  assert.equal(promptAsk(padded.filter((l) => l.replace(/[\u2502\s]/g, '')).join('\n')), promptAsk(BASH_PROMPT));
});

test('a block of pure boilerplate reports nothing rather than a non-answer', () => {
  // A keystroke-hint footer BELOW a box border: the walk-up stops at the
  // border, every line filters out as noise, and appending "Enter to select ·
  // Esc to cancel" to the blocked line would say less than saying nothing.
  const footerOnly = [
    '╭──────────────────────────────╮',
    '│ Where should the fix land?   │',
    '╰──────────────────────────────╯',
    'Enter to select · Esc to cancel',
  ].join('\n');
  assert.equal(promptAsk(footerOnly), null);
  assert.equal(promptAsk('─────────\nDo you want to proceed?'), null);
});

test('a question form reports its question, not its keystroke hints', () => {
  const form = [
    '─────────────────────────────────────────────────────────────────',
    'Where should the fix land?',
    '❯ 1. Batch/loupe seam only (Recommended)',
    '  2. Both sides',
    'Enter to select · Esc to cancel · ↑↓ to navigate',
  ].join('\n');
  assert.equal(promptAsk(form), 'Where should the fix land?');
});

test('only the last prompt in the scrollback is reported', () => {
  // A pane holds every prompt it was ever asked. Naming the first one sends a
  // human to a question that was answered an hour ago.
  const two = [
    '╭───────────────────────╮',
    '│ Bash command          │',
    '│   git fetch origin    │',
    '│ Do you want to proceed?│',
    '╰───────────────────────╯',
    '╭───────────────────────╮',
    '│ Bash command          │',
    '│   gh pr diff 865      │',
    '│ Do you want to proceed?│',
    '╰───────────────────────╯',
  ].join('\n');
  assert.equal(promptAsk(two), 'Bash command · gh pr diff 865');
});

test('a capture with no prompt in it yields nothing to append', () => {
  // The caller keeps its own blocked line when this is null: knowing *that* a
  // pane is blocked must never depend on this parse.
  assert.equal(promptAsk(''), null);
  assert.equal(promptAsk(null), null);
  assert.equal(promptAsk(undefined), null);
  assert.equal(promptAsk('✻ Baked for 39s · done 2:27 PM\n❯\n  ⏵⏵ auto mode on'), null);
});

test('a long prompt is elided rather than printed whole', () => {
  const long = ['╭──╮', `│ Bash command │`, `│   ${'x'.repeat(400)} │`, '│ Do you want to proceed? │', '╰──╯'].join('\n');
  const got = promptAsk(long);
  assert.ok(got.length <= 120, `got ${got.length}`);
  assert.match(got, /…$/);
});

test('Orca agent states fold onto the paneOutcome reads', () => {
  const ps = (state) => [{ worktreeId: 'r::/w', agents: state ? [{ paneKey: 't:l', state }] : [] }];
  assert.deepEqual(orcaPane(ps('working'), 'r::/w', 't:l'), pane('working'));
  assert.deepEqual(orcaPane(ps('waiting'), 'r::/w', 't:l'), pane('blocked'));
  assert.deepEqual(orcaPane(ps('done'), 'r::/w', 't:l'), pane('idle'));
  // Orca marks an Esc or a crash as `done` with a flag, not as its own state.
  const stopped = [{ worktreeId: 'r::/w', agents: [{ paneKey: 't:l', state: 'done', interrupted: true }] }];
  assert.deepEqual(orcaPane(stopped, 'r::/w', 't:l'), pane('interrupted'));
  assert.deepEqual(orcaPane(ps('interrupted'), 'r::/w', 't:l'), pane('interrupted'));
  // No agent row yet is a Claude still booting, which only the grace can fail.
  assert.deepEqual(orcaPane(ps(null), 'r::/w', 't:l'), pane('unknown'));
  // A worktree gone from ps, or a failed ps, is a miss.
  assert.equal(orcaPane(ps('working'), 'r::/other', 't:l'), null);
  assert.equal(orcaPane(null, 'r::/w', 't:l'), null);
});

test('a working pane parked on a background watch reads as monitoring', () => {
  const wts = [{ worktreeId: 'r::/w', agents: [{ paneKey: 't:l', state: 'working', workingMode: 'monitoring' }] }];
  assert.deepEqual(orcaPane(wts, 'r::/w', 't:l'), { pane: { agent_status: 'monitoring' } });
  const busy = [{ worktreeId: 'r::/w', agents: [{ paneKey: 't:l', state: 'working', workingMode: 'thinking' }] }];
  assert.deepEqual(orcaPane(busy, 'r::/w', 't:l'), { pane: { agent_status: 'working' } });
});

test('a monitoring pane is neither failed nor stopped, and counts as having worked', () => {
  const s = { ref: 'o/r#7', everWorked: false, misses: 0 };
  assert.deepEqual(paneOutcome(s, 'p1', { pane: { agent_status: 'monitoring' } }, 1000, 60000), { monitoring: true });
  assert.equal(s.everWorked, true);
});

test('pickupOutcome: an agent row past booting is a started agent', () => {
  for (const s of ['working', 'monitoring', 'blocked', 'interrupted']) assert.deepEqual(pickupOutcome(s, []), { started: true });
  assert.equal(pickupOutcome('unknown', [' 󰉋 …/review-ap-1087   review-ap-1087 $', 'mise all tools are installed']), null);
  assert.equal(pickupOutcome('idle', []), null);
});

test('pickupOutcome: a failed setup reports the last line it printed', () => {
  const tail = [
    ' 󰉋 …/review-ip-1087   review-ip-1087 $',
    'Installing dependencies…',
    'npm ERR! code ERESOLVE',
    'npm ERR! ERESOLVE could not resolve',
    '',
    'review-batch: setup failed (exit 1)',
    ' 󰉋 …/review-ip-1087   review-ip-1087 $',
  ];
  assert.deepEqual(pickupOutcome('unknown', tail), { setupFailed: 'npm ERR! ERESOLVE could not resolve' });
  assert.deepEqual(pickupOutcome('unknown', ['review-batch: setup failed (exit 2)']), { setupFailed: '(the setup printed nothing)' });
});

test('pickupOutcome: the echoed command line is not a setup failure', () => {
  assert.equal(pickupOutcome('unknown', ['{ env A=1 bash /tmp/s.sh || { echo "review-batch: setup failed (exit $?)"; false; }; } && claude "$(cat p.md)"']), null);
});

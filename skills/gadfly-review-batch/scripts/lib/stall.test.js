'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { classifyStall, parseReset, resetInstant, nudgeKey } = require('./stall.js');

const box = [
  '╭──────────────────────────────────────────────────────────────╮',
  '│ >                                                            │',
  '╰──────────────────────────────────────────────────────────────╯',
  '  ⏵⏵ accept edits on (shift+tab to cycle)        Opus 5.5 · 42% ctx',
];
const screen = (...transcript) => [...transcript, '', ...box].join('\n');

test('a turn that ended on an API error is a stall', () => {
  const s = screen(
    '⏺ Reading the reviewer findings back from loupe.',
    '',
    '⏺ Bash(loupe show --run o/r#7@2 --json)',
    '  ⎿  {"loupe":1,"ok":true, ...}',
    '  ⎿  API Error: Connection error.',
  );
  assert.deepStrictEqual(classifyStall(s), { kind: 'api-error', line: '⎿ API Error: Connection error.' });
});

test('an overloaded 529 and a timeout are API errors too', () => {
  assert.strictEqual(classifyStall(screen('  ⎿  API Error: 529 {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}')).kind, 'api-error');
  assert.strictEqual(classifyStall(screen('  ⎿  API Error: Request timed out.')).kind, 'api-error');
});

test('a retry line is Claude still trying, not a stop', () => {
  assert.strictEqual(classifyStall(screen('  ⎿  API Error (Connection error.) · Retrying in 4 seconds… (attempt 2/10)')), null);
});

test('an API error earlier in the transcript does not count once a later message ended the turn', () => {
  const s = screen(
    '  ⎿  API Error: Connection error.',
    '> /gadfly-review-pr 7',
    '⏺ Picking the review back up at Step 6.',
    '  The draft is in loupe as o/r#7@2.',
  );
  assert.strictEqual(classifyStall(s), null);
});

test('an API Error string quoted inside a diff is not a stall', () => {
  const s = screen(
    '⏺ The handler swallows the error:',
    '    throw new Error("API Error: upstream failed")',
    '  and nothing logs it.',
  );
  assert.strictEqual(classifyStall(s), null);
});

test('a session limit names its reset time and zone', () => {
  const s = screen('⏺ Spawning the verifiers.', "  ⎿  You've hit your session limit · resets 3pm (America/New_York)");
  assert.deepStrictEqual(classifyStall(s), {
    kind: 'limit',
    line: "⎿ You've hit your session limit · resets 3pm (America/New_York)",
    reset: { hour: 15, minute: 0, tz: 'America/New_York' },
  });
});

test('a session limit with no time on screen is held with no reset', () => {
  assert.deepStrictEqual(classifyStall(screen('You’ve hit your session limit')).reset, null);
});

test('a loupe hand-off or a finished summary is left alone', () => {
  assert.strictEqual(classifyStall(screen('⏺ Handed off: loupe review is open in the pane beside this one. Waiting on your notes.')), null);
  assert.strictEqual(classifyStall(''), null);
});

test('parseReset reads 12-hour times with minutes', () => {
  assert.deepStrictEqual(parseReset('resets 12:30am (Europe/Paris)'), { hour: 0, minute: 30, tz: 'Europe/Paris' });
  assert.deepStrictEqual(parseReset('Your limit will reset at 12pm'), { hour: 12, minute: 0, tz: null });
  assert.strictEqual(parseReset('resets soon'), null);
});

test('resetInstant picks the first matching wall time after the stop', () => {
  // 1:10pm in New York (EDT).
  const since = Date.parse('2026-10-19T17:10:00Z');
  const at = resetInstant({ hour: 15, minute: 0, tz: 'America/New_York' }, since);
  assert.strictEqual(new Date(at).toISOString(), '2026-10-19T19:00:00.000Z');
});

test('resetInstant rolls to the next day when the time already passed', () => {
  // 11:10pm in New York.
  const since = Date.parse('2026-10-20T03:10:00Z');
  const at = resetInstant({ hour: 2, minute: 0, tz: 'America/New_York' }, since);
  assert.strictEqual(new Date(at).toISOString(), '2026-10-20T06:00:00.000Z');
});

test('resetInstant survives a DST change between the stop and the reset', () => {
  // 12:30am EDT, the night clocks fall back.
  const since = Date.parse('2026-11-01T04:30:00Z');
  const at = resetInstant({ hour: 3, minute: 0, tz: 'America/New_York' }, since);
  assert.strictEqual(new Date(at).toISOString(), '2026-11-01T08:00:00.000Z');
});

test('resetInstant throws on a zone Intl does not know', () => {
  assert.throws(() => resetInstant({ hour: 3, minute: 0, tz: 'Mars/Olympus' }, Date.now()), RangeError);
});

test('nudgeKey ties a stop to the head it happened at', () => {
  assert.notStrictEqual(nudgeKey('term_1', 'aaa'), nudgeKey('term_1', 'bbb'));
});

test('limit names built from parts and the strings Claude Code really prints are limits', () => {
  for (const line of [
    "  ⎿  You've hit your session limit · resets 4:20pm (America/New_York) · progress saved",
    "  ⎿  You've hit your 5-hour limit · resets 4am (America/New_York)",
    "  ⎿  You've hit your weekly Opus limit · resets at UTC midnight",
    "  ⎿  You've hit your fast limit",
  ]) {
    assert.strictEqual(classifyStall([line, ...box].join('\n'))?.kind, 'limit', line);
  }
});

test('a midnight reset parses to 00:00, in UTC when it says so', () => {
  assert.deepStrictEqual(parseReset('resets at UTC midnight'), { hour: 0, minute: 0, tz: 'UTC' });
  assert.deepStrictEqual(parseReset('resets midnight (America/New_York)'), { hour: 0, minute: 0, tz: 'America/New_York' });
});

test('the API errors Claude Code really prints are stalls', () => {
  for (const line of [
    "  ⎿  API Error: Connection lost mid-response",
    "  ⎿  API Error: 529 Overloaded. This is a server-side issue, usually temporary — try again in a moment.",
    "  ⎿  API Error: Your computer went to sleep mid-response. The response above may be incomplete.",
  ]) {
    assert.strictEqual(classifyStall([line, ...box].join('\n'))?.kind, 'api-error', line);
  }
});

test('a wrapped review line about some other limit is not a session limit', () => {
  const screen = ['⏺ The retry path is the risk here.', "  You've hit your retry limit in `fetchWithBackoff` when the", ...box].join('\n');
  assert.strictEqual(classifyStall(screen), null);
});

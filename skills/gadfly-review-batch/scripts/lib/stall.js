'use strict';

// Pure: `review-batch sweep` reads the last screen of an idle review agent from
// an earlier run and asks whether it stopped on something a re-run fixes.

// Claude marks an assistant message with `⏺` (`●` on some terminals) and a
// tool result or an error with the `⎿` gutter. The bottom-most such line is
// where the transcript ended; everything below it is the input box and footer.
const MARK_RE = /^[⏺●⎿]/;
// Anchored at the line start, after the gutter: a review quotes code, and an
// `API Error` string inside a diff is not an agent that stopped.
const API_ERROR_RE = /^(?:⎿\s*)?(?:API Error\b|Connection error\b|Request timed out\b)/i;
// A retry line is Claude still trying, not a stop.
const RETRYING_RE = /\bRetrying in\b/i;
// Claude Code builds the limit name from parts (`session`, `5-hour`, `fast`,
// `weekly Opus`), so any words may sit before `limit`. The clause has to end
// there, or a wrapped "You've hit your retry limit in …" in a review reads as one.
const LIMIT_RE = /^(?:⎿\s*)?(?:You['’]ve hit your [\w '’-]*?limit(?=\s*(?:·|$))|Claude (?:AI )?usage limit reached)/i;
const RESET_RE = /\bresets?\s+(?:at\s+)?(\d{1,2})(?::(\d{2}))?\s*(am|pm)\b(?:\s*\(([^)]+)\))?/i;
const MIDNIGHT_RE = /\bresets?\s+(?:at\s+)?(UTC\s+)?midnight\b(?:\s*\(([^)]+)\))?/i;
const TAIL_LINES = 40;

// `{ kind: 'api-error', line }`, `{ kind: 'limit', line, reset }` with `reset`
// null when the screen names no time, or null for anything else — a finished
// turn, a hand-off, a question.
function classifyStall(screen) {
  const lines = String(screen ?? '')
    .split('\n')
    .map((l) => l.replace(/[│┃║]/g, ' ').replace(/\s+/g, ' ').trim())
    .filter(Boolean)
    .slice(-TAIL_LINES);
  for (let i = lines.length - 1; i >= 0; i--) {
    const line = lines[i];
    if (LIMIT_RE.test(line)) return { kind: 'limit', line, reset: parseReset(line) };
    if (API_ERROR_RE.test(line)) return RETRYING_RE.test(line) ? null : { kind: 'api-error', line };
    if (MARK_RE.test(line)) return null;
  }
  return null;
}

function parseReset(line) {
  const mid = MIDNIGHT_RE.exec(line);
  if (mid) return { hour: 0, minute: 0, tz: mid[1] ? 'UTC' : mid[2]?.trim() || null };
  const m = RESET_RE.exec(line);
  if (!m) return null;
  const hour = Number(m[1]);
  const minute = m[2] ? Number(m[2]) : 0;
  if (hour < 1 || hour > 12 || minute > 59) return null;
  return { hour: (hour % 12) + (m[3].toLowerCase() === 'pm' ? 12 : 0), minute, tz: m[4]?.trim() || null };
}

// The wall-clock fields of `ms` in `tz`, as if they were UTC. Their difference
// from `ms` is the zone's offset at that instant.
function wallAsUtc(ms, tz) {
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', {
      timeZone: tz, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric',
    }).formatToParts(new Date(ms)).map((p) => [p.type, Number(p.value)]),
  );
  return Date.UTC(parts.year, parts.month - 1, parts.day, parts.hour, parts.minute, parts.second);
}

// The first instant at or after `sinceMs` whose wall clock in `tz` reads the
// reset's hour and minute. Claude names a time of day, not a date, so the stop
// time decides which day it means. `tz` null is the local zone. Throws on a zone
// Intl does not know, so the caller names the screen it came from.
function resetInstant(reset, sinceMs, tz = reset.tz ?? undefined) {
  const offset = wallAsUtc(sinceMs, tz) - sinceMs;
  const day = new Date(sinceMs + offset);
  for (let add = 0; add <= 2; add++) {
    const guess = Date.UTC(day.getUTCFullYear(), day.getUTCMonth(), day.getUTCDate() + add, reset.hour, reset.minute) - offset;
    // One correction absorbs a DST change between the stop and the reset.
    const at = guess - (wallAsUtc(guess, tz) - guess - offset);
    if (at >= sinceMs) return at;
  }
  throw new Error(`no ${reset.hour}:${String(reset.minute).padStart(2, '0')} in ${tz ?? 'the local zone'} after ${new Date(sinceMs).toISOString()}`);
}

// The key a nudge is recorded under. A push gives the PR a new head and the
// agent a new review, so a stop there is a new stop.
const nudgeKey = (handle, headSha) => `${handle}@${headSha ?? ''}`;

module.exports = { classifyStall, parseReset, resetInstant, nudgeKey };

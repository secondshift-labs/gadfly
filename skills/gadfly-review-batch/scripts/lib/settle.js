'use strict';

const { isFinished } = require('./placement.js');

// One `worktree ps` can fail on a socket hiccup or an Orca restart. Treating the
// first miss as "pane gone" would end a wave that is still running.
const MISSES_BEFORE_GONE = 3;

// One poll of one pane, against what earlier polls recorded in `s`. Returns
// null while the pane is still pending.
function paneOutcome(s, pane, got, elapsedMs, graceMs) {
  if (!got?.pane) {
    s.misses += 1;
    return s.misses >= MISSES_BEFORE_GONE ? { failed: true, line: `${s.ref}: pane ${pane} is gone` } : null;
  }
  const status = got.pane.agent_status;
  // A row gone after working is an agent that exited or crashed mid-review, not
  // one that finished. One poll can miss a row, so it counts like a lost pane.
  if (s.everWorked && status === 'unknown') {
    s.misses += 1;
    return s.misses >= MISSES_BEFORE_GONE
      ? { failed: true, line: `${s.ref}: lost — its agent vanished after working, so the review may not have finished (${pane})` }
      : null;
  }
  s.misses = 0;

  if (status === 'working') {
    s.everWorked = true;
    return null;
  }
  // A turn that ended on a background watch. It may be a finished review parked
  // on a hand-off or a review still watching its own sub-agents, so only the
  // caller's evidence can tell them apart.
  if (status === 'monitoring') {
    s.everWorked = true;
    return { monitoring: true };
  }
  // Waiting on a permission prompt in its own tab. Nothing else will surface
  // that, and no amount of polling clears it.
  if (status === 'blocked') {
    return { failed: true, blocked: true, line: `${s.ref}: blocked — needs a human in ${pane}` };
  }
  if (status === 'interrupted') {
    return { failed: true, line: `${s.ref}: interrupted — the agent stopped before its review finished (${pane})` };
  }
  // A pane reports `unknown` before its agent attaches and `idle` once it is
  // done, so idleness counts only after it was seen working. Never working
  // inside the grace window is the only signal that the launch failed.
  if (!s.everWorked) {
    if (elapsedMs <= graceMs) return null;
    return {
      failed: true,
      line: `${s.ref}: never started (still '${status}' after ${Math.round(elapsedMs / 1000)}s in ${pane})`,
    };
  }
  return { stopped: status };
}

// `waiting` and `blocked` are both a turn parked on a human, which is what
// `blocked` means to `paneOutcome`.
const ORCA_STATE = { working: 'working', waiting: 'blocked', blocked: 'blocked', done: 'idle', idle: 'idle', interrupted: 'interrupted' };

// No agent row reads `unknown`. Before the agent has worked that is a Claude still
// booting, which only the start grace can fail. After, `paneOutcome` counts it as a
// miss, as it does the null a worktree gone from `ps` returns.
function orcaPane(worktrees, worktreeId, paneKey) {
  if (!Array.isArray(worktrees)) return null;
  const wt = worktrees.find((w) => w.worktreeId === worktreeId);
  if (!wt) return null;
  const agent = (wt.agents ?? []).find((a) => a.paneKey === paneKey);
  // Orca reports an Esc or a crash as `done` plus this flag, which reads the same
  // as a finished turn unless it is checked.
  if (agent?.interrupted === true) return { pane: { agent_status: 'interrupted' } };
  if (agent?.state === 'working' && agent.workingMode === 'monitoring') return { pane: { agent_status: 'monitoring' } };
  return { pane: { agent_status: agent ? (ORCA_STATE[agent.state] ?? agent.state ?? 'unknown') : 'unknown' } };
}

// What Claude's TUI draws when it stops for a human. Claude draws a permission
// box, a question form and an MCP elicitation differently, and no single line
// is common to all three.
const ASK_RE = /(do you want to|would you like to|requests your input|waiting for permission|permission required|allow (?:once|command)|esc to cancel|enter to (?:select|confirm))/i;
// A rule or a box border — drawn glyphs only, never a blank line: Claude pads
// the inside of a permission box with blanks, so treating those as the edge
// cuts the box in half and throws away the command being asked about.
const BOUNDARY_RE = /^[\u2500-\u257f]+[\u2500-\u257f\s]*$/;
// The keystroke hints, the option list and the fixed "proceed?" line are on
// every prompt alike, so none of them says which prompt this is.
const NOISE_RE = /^(?:\u276f\s*)?(?:\d+\.\s|(?:esc|enter|tab|ctrl\+|shift\+|arrows?\b|\u2191|\u2193)|do you want to proceed\?*$|yes$|no$)/i;
const MAX_ASK = 120;
const MAX_BLOCK_LINES = 8;

// One line naming what a blocked pane is waiting on, read off its captured
// scrollback. Returns null when the capture holds no prompt — the caller then
// keeps its own blocked line, because knowing *that* a pane is blocked must
// never depend on this parse succeeding.
function promptAsk(captured, max = MAX_ASK) {
  // The box sides survive `--format text`, which strips only the ANSI. Turning
  // them into spaces is what makes the box body ordinary lines again; the top
  // and bottom borders stay, because they are the boundary.
  const lines = String(captured ?? '')
    .split('\n')
    .map((l) => l.replace(/[\u2502\u2503\u2551]/g, ' ').replace(/\s+/g, ' ').trim());

  // The LAST prompt only: scrollback holds every prompt the pane was ever
  // asked, and naming the first one sends a human to a question already
  // answered.
  let anchor = -1;
  for (let i = lines.length - 1; i >= 0; i--) {
    if (!BOUNDARY_RE.test(lines[i]) && ASK_RE.test(lines[i])) { anchor = i; break; }
  }
  if (anchor < 0) return null;

  // A prompt with no box and no rule above it would otherwise swallow the
  // transcript behind it.
  const floor = Math.max(0, anchor - MAX_BLOCK_LINES);
  let top = anchor;
  while (top > floor && !BOUNDARY_RE.test(lines[top - 1])) top -= 1;

  // A block that is nothing but boilerplate — a keystroke-hint footer below a
  // box border, say — has nothing to add to the blocked line. Printing the
  // anchor anyway would append "Enter to select · Esc to cancel", which is the
  // very non-answer this exists to replace.
  const said = lines.slice(top, anchor + 1).filter((l) => l && !NOISE_RE.test(l));
  if (!said.length) return null;
  const one = said.join(' \u00b7 ');
  return one.length > max ? `${one.slice(0, max - 1).trimEnd()}\u2026` : one;
}

// An agent that died, or quit before capture, idles exactly like one that
// handed off, so a stopped pane counts as done only on loupe's evidence. Returns
// `{ ref, done }` for the round that decides it, or null when this PR has no
// round the agent could have used.
function loupeEvidence(runs, factsByRef, ref, headSha, launchedAtMs, answerRef) {
  const prefix = `${ref}@`.toLowerCase();
  const done = (r) => r.state === 'published' || isFinished(factsByRef[r.ref]);
  const rounds = runs
    .filter((r) => r.ref?.toLowerCase().startsWith(prefix))
    .sort((a, b) => (b.round ?? 0) - (a.round ?? 0));
  // A round captured after launch is the agent's own and decides alone: an older
  // round at the planned head says nothing about a newer one it abandoned.
  const fresh = rounds.find((r) => Date.parse(r.capturedAt) >= launchedAtMs);
  if (fresh) return { ref: fresh.ref, done: done(fresh) };
  // The plan launches an unfinished draft at the head so that it is resumed, and
  // an older-head round owed an answer so that it is answered in place: when the
  // head compare reads `ahead`, the agent replies there and captures nothing.
  const candidates = [
    ...rounds.filter((r) => headSha && factsByRef[r.ref]?.headSha === headSha),
    ...rounds.filter((r) => answerRef && r.ref === answerRef),
  ];
  const hit = candidates.find(done) ?? candidates[0];
  return hit ? { ref: hit.ref, done: done(hit) } : null;
}

// An agent row in any of these states has attached and taken its prompt. `idle`
// and `unknown` before that are a Claude still booting, or one that never will.
const STARTED = new Set(['working', 'monitoring', 'blocked', 'interrupted']);
// What launch-tab prints when the repo setup fails. Its command line spells
// `$?`, never a number, so the command echoed back cannot match.
const SETUP_FAILED_RE = /^review-batch: setup failed \(exit \d+\)$/;

// One poll of a just-launched pane: `{ started }`, `{ setupFailed: <last line
// the setup printed> }`, or null while it is still undecided.
function pickupOutcome(status, tail) {
  if (STARTED.has(status)) return { started: true };
  const lines = (tail ?? []).map((l) => String(l).trim());
  const mark = lines.findLastIndex((l) => SETUP_FAILED_RE.test(l));
  if (mark < 0) return null;
  const last = lines.slice(0, mark).findLast(Boolean);
  return { setupFailed: last ?? '(the setup printed nothing)' };
}

module.exports = { MISSES_BEFORE_GONE, orcaPane, paneOutcome, promptAsk, loupeEvidence, pickupOutcome };

'use strict';

// Pure: the worker `review-batch close-session` starts polls Orca for the
// dispatching pane and feeds each read here. The pane is closed only once its turn has ended and
// stayed ended, so the report it printed is on screen before the tab goes.

// `agent` is the pane's row from `orca worktree ps`, or null when the row is
// gone. `settledAt` is when the pane was first seen at rest, or null.
function closeStep({ agent, startPrompt, settledAt, now, graceMs }) {
  if (!agent) return { action: 'abort', why: 'the pane is gone from Orca' };
  if (agent.interrupted === true) return { action: 'abort', why: 'the turn was interrupted' };
  // A new message means someone is using the session, so it is no longer a
  // finished dispatch.
  if ((agent.prompt ?? null) !== startPrompt) return { action: 'abort', why: 'a new message arrived in the session' };
  if (agent.state === 'waiting' || agent.state === 'blocked') return { action: 'abort', why: 'the session is waiting on you' };
  // Working again after a rest is a new turn, even one started by the same
  // prompt sent twice, which the prompt check above cannot see.
  if (agent.state === 'working') {
    return settledAt === null ? { action: 'wait', settledAt: null } : { action: 'abort', why: 'the session started working again' };
  }
  if (agent.state === 'done' || agent.state === 'idle') {
    const since = settledAt ?? now;
    return now - since >= graceMs ? { action: 'close' } : { action: 'wait', settledAt: since };
  }
  return { action: 'abort', why: `the pane is in an unknown state '${agent.state}'` };
}

// `--tab` closes every pane in the tab, so it is used only when this pane is
// the tab's last one. `terminals` are the rows of `orca terminal list`.
// A list that does not show this pane proves nothing about the others, so it
// gets the pane-only close.
function closeArgs(terminals, terminal, tabId, truncated = false) {
  const seen = !truncated && terminals.some((t) => t.handle === terminal);
  const shared = terminals.filter((t) => t.tabId === tabId && !t.orphaned && t.handle !== terminal);
  return ['terminal', 'close', '--terminal', terminal, ...(tabId && seen && !shared.length ? ['--tab'] : [])];
}

module.exports = { closeStep, closeArgs };

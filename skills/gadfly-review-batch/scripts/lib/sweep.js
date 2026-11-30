'use strict';

// Pure: `review-batch sweep` feeds it pr-queue's `reviews` array and the plans
// it wrote.

const refOf = (r) => `${r.repo}#${r.number}`;
const keyOf = (ref) => ref.toLowerCase();

function queueRefs(reviews) {
  return reviews.map(refOf);
}

// A re-review of a changed head is as clear a call as a first review, but only
// when you were asked (pr-queue also lists PRs you merely commented on) and a
// commit other than a base merge landed.
const autoLaunches = (r) =>
  r.bucket === 'never_reviewed'
  || (r.bucket === 'changed_since_review' && r.assignment === 'direct' && r.non_merge_count > 0);

// A finished draft nobody has read aborts the whole sweep: launching more
// reviews while one sits unread only grows the pile. `openRun` rides on every
// skipped entry, so a live `done` agent does not hide the draft behind it.
function classifySweep(reviews, plan, max) {
  // A `clear` PR is exempt: the owner already reviewed this head on GitHub, loupe
  // has no discard, and pr-queue keeps it until it merges, so its draft would
  // block every sweep.
  const cleared = new Set(reviews.filter((r) => r.bucket === 'clear').map((r) => keyOf(refOf(r))));
  const isUnread = (e) => e.openRun && !cleared.has(keyOf(e.ref));
  const unread = plan.skipped.filter(isUnread);
  const launchable = new Set(plan.launch.map((e) => keyOf(e.ref)));
  // Queue order, not plan order: the plan sorts by stack depth, and the queue
  // already ranks what most needs a read.
  const open = reviews.filter((r) => launchable.has(keyOf(refOf(r))));
  if (unread.length) return { unread, auto: [], rest: open, skipped: plan.skipped.filter((e) => !isUnread(e)) };
  const auto = open.filter(autoLaunches).slice(0, max);
  const picked = new Set(auto.map((r) => keyOf(refOf(r))));
  return { unread, auto, rest: open.filter((r) => !picked.has(keyOf(refOf(r)))), skipped: plan.skipped };
}

const shortRepo = (ref) => ref.replace(/^[^/]+\//, '');

function entryLines(r, note) {
  const size = r.size ? ` · +${r.size.additions}/−${r.size.deletions}, ${r.size.files} file${r.size.files === 1 ? '' : 's'}` : '';
  return [`- [**${shortRepo(refOf(r))}**](${r.url}) — ${r.title}`, `  ${r.author}${size}${note ? ` · \`${note}\`` : ''}`];
}

const bucketNote = (bucket) => bucket.replace(/_/g, ' ');

// `launched` is the auto plan's own launch list and `lateSkips` its skips: state
// can move between the two plans, and the report MUST NOT claim a launch that
// will not happen.
// `sections` are the sweep's own housekeeping, already rendered.
function renderSweep({ unread, rest, skipped }, { reviews, launched = [], lateSkips = [], autoPlan = null, sections = [] }) {
  const byKey = new Map(reviews.map((r) => [keyOf(refOf(r)), r]));
  const queued = (ref) => {
    const r = byKey.get(keyOf(ref));
    if (!r) throw new Error(`${ref} is in the plan but not in the queue`);
    return r;
  };
  const out = [];
  if (unread.length) {
    out.push(`## Unread reviews (${unread.length}) — nothing launched`, '');
    for (const e of unread) {
      out.push(...entryLines(queued(e.ref)), `  \`loupe review ${e.openRun.ref}\``, '');
    }
    out.push(`${rest.length} other PR${rest.length === 1 ? ' is' : 's are'} launchable. Read these first, then sweep again.`);
    for (const s of sections) out.push('', s.replace(/\n+$/, ''));
    return `${out.join('\n')}\n`;
  }
  if (launched.length) {
    out.push(`## Launching (${launched.length})`, '');
    for (const e of launched) out.push(...entryLines(queued(e.ref)));
    out.push('');
  }
  out.push(`## Your pick (${rest.length})`, '');
  if (rest.length) for (const r of rest) out.push(...entryLines(r, bucketNote(r.bucket)));
  else out.push('Nothing else is launchable.');
  out.push('');
  const allSkipped = [...skipped, ...lateSkips];
  if (allSkipped.length) {
    out.push(`## Skipped (${allSkipped.length})`, '');
    for (const e of allSkipped) out.push(`- ${shortRepo(e.ref)} — ${e.skipReason}`);
    out.push('');
  }
  for (const s of sections) out.push(s.replace(/\n+$/, ''), '');
  if (autoPlan) out.push(`auto plan: ${autoPlan}`);
  return `${out.join('\n').replace(/\n+$/, '')}\n`;
}

// What the next sweep diffs against: refs and titles only.
function queueSnapshot(reviews) {
  return reviews.map((r) => ({ ref: refOf(r), title: r.title ?? null }));
}

// The refs in the previous sweep's queue that are not in this one — merged,
// closed, reviewed, or re-requested from someone else. Null on a first sweep,
// which has nothing to compare with.
function leftQueue(previous, reviews) {
  if (!previous) return null;
  const now = new Set(reviews.map((r) => keyOf(refOf(r))));
  return previous.filter((p) => !now.has(keyOf(p.ref)));
}

function renderLeft(left) {
  if (!left?.length) return null;
  return [`## Left the queue since the last sweep (${left.length})`, '', ...left.map((p) => `- ${shortRepo(p.ref)}${p.title ? ` — ${p.title}` : ''}`)].join('\n');
}

// `nudged` entries carry `{ ref, terminal, why, text, error? }` and `held` ones
// `{ ref, terminal, until }`, `until` null when the screen named no time.
function renderNudges({ nudged = [], held = [] }, dryRun = false) {
  const out = [];
  if (nudged.length) {
    out.push(`## ${dryRun ? 'Would nudge' : 'Nudged'} (${nudged.length})`, '');
    for (const n of nudged) {
      out.push(n.error
        ? `- ${shortRepo(n.ref)} — nudge FAILED in ${n.terminal}: ${n.error}`
        : `- ${shortRepo(n.ref)} — ${n.why}; ${dryRun ? 'would send' : 'sent'} \`${n.text}\` to ${n.terminal}`);
    }
  }
  if (held.length) {
    if (out.length) out.push('');
    out.push(`## Held for a session limit (${held.length})`, '');
    for (const h of held) out.push(`- ${shortRepo(h.ref)} — held until ${h.until ?? 'its reset (the screen names no time, so it is not nudged)'} (${h.terminal})`);
  }
  return out.length ? out.join('\n') : null;
}

// `removed` and `failed` are paths, `kept` is `{ path, reason }`.
function renderCleanup({ removed = [], kept = [], failed = [] }, dryRun = false) {
  if (!removed.length && !kept.length && !failed.length) return null;
  const out = [`## Cleaned up subagent worktrees — ${removed.length} ${dryRun ? 'would be removed' : 'removed'}, ${kept.length} kept${failed.length ? `, ${failed.length} failed` : ''}`, ''];
  for (const p of removed) out.push(`- ${dryRun ? 'would remove' : 'removed'} ${p}`);
  for (const k of kept) out.push(`- kept ${k.path} — ${k.reason}`);
  for (const f of failed) out.push(`- FAILED ${f.path} — ${f.error}`);
  return out.join('\n');
}

// A housekeeping section in renderCleanup's shape: what was done, each kept item
// with its reason, and each failure. `done` and `kept` items are `{what}` and
// `{what, reason}`; `failed` items are `{what, error}`.
function renderHousekeeping(title, verbs, { done = [], kept = [], failed = [] }, dryRun) {
  if (!done.length && !kept.length && !failed.length) return null;
  const verb = dryRun ? verbs.dry : verbs.past;
  const out = [`## ${title} — ${done.length} ${verb}, ${kept.length} kept${failed.length ? `, ${failed.length} failed` : ''}`, ''];
  for (const d of done) out.push(`- ${dryRun ? verbs.dryEach : verbs.pastEach} ${d.what}`);
  for (const k of kept) out.push(`- kept ${k.what} — ${k.reason}`);
  for (const f of failed) out.push(`- FAILED ${f.what} — ${f.error}`);
  return out.join('\n');
}

function renderTabCloses(result, dryRun = false) {
  return renderHousekeeping('Closed finished review tabs',
    { past: 'closed', dry: 'would be closed', pastEach: 'closed', dryEach: 'would close' }, result, dryRun);
}

function renderRetired(result, dryRun = false) {
  return renderHousekeeping('Retired merged or closed reviews',
    { past: 'removed', dry: 'would be removed', pastEach: 'removed', dryEach: 'would remove' }, result, dryRun);
}

module.exports = { queueRefs, classifySweep, renderSweep, queueSnapshot, leftQueue, renderLeft, renderNudges, renderCleanup, renderTabCloses, renderRetired };

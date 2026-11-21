'use strict';

// Pure: no I/O, no wall clock, so the layout can be gated by a test. The layout
// MUST live here rather than as prose rules in SKILL.md, which drifted every run.

// Markdown only, never fenced or raw HTML: the terminal renderer emits OSC 8
// hyperlinks for markdown links, returns fenced text verbatim so links go dead,
// and drops HTML entirely.

const MAX_WIDTH = 80;

const SECTIONS = [
  { bucket: 'never_reviewed', heading: 'Never reviewed' },
  { bucket: 'changed_since_review', heading: 'Changed since your review' },
  { bucket: 'blocked_on_author', heading: 'Blocked on the author' },
];

const NONE_MARKER = ' · not asked, you commented';
const EMPTY_REVIEWS = 'nothing waiting on you';
const EMPTY_MINE = 'nothing needs you on your own PRs';

const KNOWN_BUCKETS = new Set(SECTIONS.map((s) => s.bucket).concat(['clear', 'team_only']));

function shortRepo(repo) {
  if (!repo) return 'unknown';
  const slash = repo.indexOf('/');
  return slash === -1 ? repo : repo.slice(slash + 1);
}

// Uppercase is deliberately left alone so a ticket key survives: `KEEL-406:`
// is the thing you scan for, `feat(coder):` is the widest thing on screen and
// carries nothing.
const CC_TYPES = 'build|chore|ci|docs|feat|fix|perf|refactor|revert|style|test';
const CC_PREFIX = new RegExp(`^(${CC_TYPES})(\\([^)]*\\))?!?:\\s*`);

function cleanTitle(title) {
  const raw = String(title || '').trim();
  const stripped = raw.replace(CC_PREFIX, '').trim();
  return neutralizeMarker(stripped || raw) || '(no title)';
}

// NOTE-PENDING is a control token: SKILL.md tells the model to replace every
// one and take owner/name from it, so a title carrying it would forge an
// instruction naming a repo nobody chose. The bracketed form MUST read as dead
// to the model, not merely fail the regex the way an invisible look-alike would.
function neutralizeMarker(text) {
  return text.replace(/NOTE-PENDING/g, '[note-pending]');
}

// The anchor is a pure function of the two review fields — a standing decision,
// else the PR opening when the history is comment-only. Derived here rather
// than carried in the JSON contract, where an independent field can contradict
// the two it restates.
function anchorOf(entry) {
  if (entry.my_last_decision) return 'decision';
  if (entry.my_last_review) return 'opened';
  return null;
}

// Names the anchor classify.js actually counted from — saying "since your
// comment" where the count was measured from an approval states a wrong number.
// Only called under a decision anchor; the opened anchor writes its own text.
function anchorLabel(entry) {
  return entry.my_last_decision.state === 'APPROVED' ? 'your approval' : 'your review';
}

function commitsSinceStatus(entry) {
  const n = entry.non_merge_count || 0;
  if (n === 0) return null;
  if (anchorOf(entry) === 'opened') {
    return `${n} commit${n === 1 ? '' : 's'}, you have only commented`;
  }
  return `${n} commit${n === 1 ? '' : 's'} since ${anchorLabel(entry)}`;
}

// Omitted where the section heading already says it, which is why never_reviewed returns null.
function statusFor(entry) {
  if (entry.bucket === 'blocked_on_author') return 'their turn — you requested changes';
  // Bucket is first-match-wins and team wins outright, so a team-requested PR
  // you already reviewed lands in team_only and would otherwise print
  // byte-identically to one you have never opened.
  if (entry.bucket === 'team_only') {
    if (!entry.my_last_review) return null;
    // team_only never compares head against review time, so a zero count means
    // "no commits since", not "a merge landed".
    const since = commitsSinceStatus(entry);
    if (since) return since;
    return entry.my_last_decision
      ? `nothing new since ${anchorLabel(entry)}`
      : 'nothing new — you have only commented';
  }
  if (entry.bucket !== 'changed_since_review') return null;
  // Under changed_since_review headAt > anchorAt guarantees a commit, so a zero
  // non-merge count means every one of them was a merge.
  return commitsSinceStatus(entry) || 'merge only — nothing to re-read';
}

function refLine(entry) {
  return `- [**${shortRepo(entry.repo)}#${entry.number}**](${entry.url}) — ${cleanTitle(entry.title)}`;
}

function metaLine(entry) {
  const size = entry.size || {};
  const author = entry.author || 'unknown';
  const diff = `+${size.additions || 0}/−${size.deletions || 0}`;
  const files = size.files === undefined || size.files === null
    ? ''
    : `, ${size.files} file${size.files === 1 ? '' : 's'}`;
  const status = statusFor(entry);
  // Never dropped — an entry nobody asked you to review MUST still say so.
  const marker = entry.assignment === 'none' ? NONE_MARKER : '';

  const build = (withFiles, withStatus) => {
    let line = `  ${author} · ${diff}`;
    if (withFiles) line += files;
    if (withStatus && status) line += ` · \`${status}\``;
    return line + marker;
  };

  // Drop order: the file count goes first, then the status span. Rung 3 puts the
  // file count back before both are gone, so a line never loses two fields where
  // dropping one would have fit.
  const ladder = [[true, true], [false, true], [true, false], [false, false]];
  let last = '';
  for (const [withFiles, withStatus] of ladder) {
    last = build(withFiles, withStatus);
    if (last.length <= MAX_WIDTH) return last;
  }
  return last;
}

function renderEntry(entry) {
  const lines = [refLine(entry), metaLine(entry)];
  if (entry.needs_model_pass) {
    // owner/name, not the stripped repo: `gh pr diff --repo` rejects a bare name.
    lines.push(`  NOTE-PENDING ${entry.repo}#${entry.number} — one line: what changed since your review`);
  }
  return lines.join('\n');
}

function renderReviews(reviews) {
  for (const entry of reviews || []) {
    if (!KNOWN_BUCKETS.has(entry.bucket)) {
      throw new Error(`report: unknown bucket '${entry.bucket}' on ${entry.repo}#${entry.number}`
        + ' — classify.js grew a bucket that report.js has no section for');
    }
  }
  const kept = (reviews || []).filter((e) => e.bucket !== 'clear');
  const direct = kept.filter((e) => e.bucket !== 'team_only');
  const team = kept.filter((e) => e.bucket === 'team_only');
  if (!direct.length && !team.length) return EMPTY_REVIEWS;

  // Counted from what is about to be rendered, so the headline cannot disagree
  // with the list underneath it.
  const blocks = [`## Waiting on your review (${direct.length})`];
  for (const section of SECTIONS) {
    const entries = direct.filter((e) => e.bucket === section.bucket);
    if (!entries.length) continue;
    blocks.push(`### ${section.heading} (${entries.length})`);
    blocks.push(entries.map(renderEntry).join('\n\n'));
  }
  if (team.length) {
    // Dense on purpose: a list you scan for a name you recognize, not read. A row
    // you already reviewed is the exception — it carries real history and MUST NOT
    // hide among rows you have never opened.
    blocks.push(`### Team-only (${team.length})`);
    blocks.push(team.map((e) => (e.my_last_review ? `${refLine(e)}\n${metaLine(e)}` : refLine(e))).join('\n'));
  }
  return blocks.join('\n\n');
}

function waitingStatus(signals) {
  const waiting = signals.unresponsive_reviewers || [];
  if (!waiting.length) return null;
  const worst = waiting.reduce((a, b) => (b.days > a.days ? b : a));
  const who = waiting.length === 1 ? worst.reviewer : `${waiting.length} reviewers`;
  return `${who}: ${worst.days}d, no review`;
}

// A silent reviewer MUST NOT mask a blocking signal: with the reviewer branch
// above the other three, a conflicted, red, changes-requested PR prints as
// `osric: 6d, no review` and points at the wrong action.
function mineStatus(signals) {
  if (signals.ready_to_merge) return 'ready to merge';
  if (signals.changes_requested_standing) return 'changes requested';
  if (signals.ci_failing) return 'CI failing';
  if (signals.has_conflicts) return 'conflicts';
  return waitingStatus(signals) || 'waiting on review';
}

function mineMetaLine(entry) {
  const signals = entry.signals || {};
  const status = mineStatus(signals);
  const primary = `\`${status}\``;
  const extras = [];
  if (entry.is_draft) extras.push('draft');
  const waiting = waitingStatus(signals);
  if (waiting && waiting !== status) extras.push(waiting);
  const fresh = signals.reviews_since_last_push || 0;
  if (fresh) extras.push(`${fresh} new review${fresh === 1 ? '' : 's'}`);
  if (signals.unresolved_threads) extras.push(`${signals.unresolved_threads} unresolved`);
  if (entry.stale_days) extras.push(`${entry.stale_days}d stale`);

  // The counts are the droppable half, trailing-first; the primary signal is
  // what you act on and always stays.
  let line = '';
  for (let keep = extras.length; keep >= 0; keep -= 1) {
    line = `  ${[primary].concat(extras.slice(0, keep)).join(' · ')}`;
    if (line.length <= MAX_WIDTH) return line;
  }
  return line;
}

function renderMine(mine) {
  const entries = mine || [];
  if (!entries.length) return EMPTY_MINE;
  const blocks = [`## Your PRs (${entries.length})`];
  blocks.push(entries.map((e) => `${refLine(e)}\n${mineMetaLine(e)}`).join('\n\n'));
  return blocks.join('\n\n');
}

function renderReport(classified) {
  const input = classified || {};
  const blocks = [];
  if (Array.isArray(input.reviews)) blocks.push(renderReviews(input.reviews));
  if (Array.isArray(input.mine)) blocks.push(renderMine(input.mine));
  // Fail loudly: a queue with neither section is a broken classifier upstream,
  // and rendering it as an all-clear is the exact lie the empty strings avoid.
  if (!blocks.length) {
    throw new Error('report: classified queue has neither reviews nor mine — refusing to render an all-clear');
  }
  return blocks.join('\n\n');
}

module.exports = { renderReport, renderReviews, renderMine, cleanTitle, statusFor, MAX_WIDTH };

if (require.main === module) {
  let input = '';
  process.stdin.setEncoding('utf8');
  process.stdin.on('data', (chunk) => { input += chunk; });
  process.stdin.on('end', () => {
    // Fail loudly: an empty payload means the classifier upstream produced
    // nothing, and an empty report would read as "all clear".
    if (!input.trim()) {
      console.error('report: no classified queue on stdin');
      process.exit(1);
    }
    process.stdout.write(renderReport(JSON.parse(input)) + '\n');
  });
}

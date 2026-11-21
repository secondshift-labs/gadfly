'use strict';
const assert = require('assert');
const { classify, classifyReview, classifyMine, assignmentOf, withinOrgs } = require('./classify.js');
const { renderReport } = require('./report.js');

function test(name, fn) { fn(); console.log('ok - ' + name); }

const VIEWER = 'octo-viewer';
const T0 = Date.parse('2026-08-28T12:00:00.000Z');
const HOUR = 3_600_000;
const DAY = 86_400_000;
const iso = (ms) => new Date(ms).toISOString();

function commit(over) {
  return Object.assign({
    oid: 'c0ffee',
    committedDate: iso(T0),
    messageHeadline: 'do a thing',
    parents: { totalCount: 1 },
    authors: { nodes: [{ user: { login: 'octo-author' }, name: 'O Author' }] },
    statusCheckRollup: { state: 'SUCCESS' },
  }, over);
}

function pr(over) {
  return Object.assign({
    repository: { nameWithOwner: 'acme/alpha-platform' },
    number: 730,
    title: 'Add the thing',
    createdAt: iso(T0 - 30 * DAY),
    url: 'https://github.com/acme/alpha-platform/pull/730',
    updatedAt: iso(T0),
    additions: 10, deletions: 2, changedFiles: 3,
    reviewDecision: 'APPROVED', mergeable: 'MERGEABLE', isDraft: false,
    author: { login: 'octo-author' },
    commits: { nodes: [{ commit: commit() }] },
    reviews: { nodes: [] },
    reviewRequests: { nodes: [] },
    reviewThreads: { nodes: [] },
    timelineItems: { nodes: [] },
  }, over);
}

const userRequest = (login) => ({ requestedReviewer: { __typename: 'User', login, slug: null } });
const teamRequest = (slug) => ({ requestedReviewer: { __typename: 'Team', login: null, slug } });
const botRequest = () => ({ requestedReviewer: { __typename: 'Bot', login: null, slug: null } });
const requestEvent = (reviewer, at) => Object.assign({ createdAt: iso(at) }, reviewer);
const review = (login, state, at) => ({ author: { login }, state, submittedAt: at === null ? null : iso(at) });

// Submitting a review clears the pending request, so an already-reviewed PR
// has an EMPTY reviewRequests. Direct assignment must still resolve from the
// REVIEW_REQUESTED_EVENT timeline.
test('already-reviewed PR with no pending request still resolves assignment: direct', () => {
  const p = pr({
    reviewRequests: { nodes: [] },
    timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 5 * DAY)] },
    reviews: { nodes: [review(VIEWER, 'APPROVED', T0 - 4 * DAY)] },
  });
  const r = classifyReview(p, VIEWER);
  assert.strictEqual(r.assignment, 'direct');
  assert.strictEqual(r.bucket, 'changed_since_review');
});

// A team request is real work but is NOT a direct ask, and must never be
// reported as one.
test('team-only request classifies as team_only, never direct', () => {
  const p = pr({
    reviewRequests: { nodes: [teamRequest('platform')] },
    timelineItems: { nodes: [requestEvent(teamRequest('platform'), T0 - 2 * DAY)] },
  });
  const r = classifyReview(p, VIEWER);
  assert.strictEqual(r.assignment, 'team');
  assert.strictEqual(r.bucket, 'team_only');
});

// A Bot reviewer has null login AND null slug, so it is only distinguishable
// by __typename. It must be ignored without crashing or leaking undefined.
test('a Bot reviewer is ignored in both the pending list and the timeline', () => {
  const botOnly = pr({
    reviewRequests: { nodes: [botRequest()] },
    timelineItems: { nodes: [requestEvent(botRequest(), T0 - 6 * DAY)] },
  });
  assert.strictEqual(assignmentOf(botOnly, VIEWER), 'none');
  assert.strictEqual(classifyReview(botOnly, VIEWER).bucket, 'never_reviewed');

  const withMe = pr({
    reviewRequests: { nodes: [botRequest(), userRequest(VIEWER)] },
    timelineItems: { nodes: [requestEvent(botRequest(), T0 - 6 * DAY), requestEvent(userRequest(VIEWER), T0 - 6 * DAY)] },
  });
  assert.strictEqual(assignmentOf(withMe, VIEWER), 'direct');

  const m = classifyMine(botOnly, VIEWER, T0);
  assert.deepStrictEqual(m.signals.unresponsive_reviewers, []);
});

// The gate MUST NOT fire on a PR whose only new commit is a main merge —
// that is the single most common post-review push and carries nothing to read.
test('a lone merge commit since review yields non_merge_count 0 and no model pass', () => {
  const p = pr({
    commits: { nodes: [
      { commit: commit({ oid: 'aaa', committedDate: iso(T0 - 3 * DAY) }) },
      { commit: commit({ oid: 'bbb', committedDate: iso(T0 - HOUR), messageHeadline: "Merge branch 'main' into feat", parents: { totalCount: 2 } }) },
    ] },
    reviews: { nodes: [review(VIEWER, 'APPROVED', T0 - 2 * DAY)] },
  });
  const r = classifyReview(p, VIEWER);
  assert.strictEqual(r.bucket, 'changed_since_review');
  assert.strictEqual(r.commits_since_review.length, 1);
  assert.strictEqual(r.commits_since_review[0].is_merge, true);
  assert.strictEqual(r.non_merge_count, 0);
  assert.strictEqual(r.needs_model_pass, false);
});

test('five non-merge commits since review triggers the model pass', () => {
  const nodes = [{ commit: commit({ oid: 'base', committedDate: iso(T0 - 5 * DAY) }) }];
  for (let i = 1; i <= 5; i++) {
    nodes.push({ commit: commit({ oid: 'sha' + i, committedDate: iso(T0 - (5 - i) * HOUR) }) });
  }
  const r = classifyReview(pr({
    commits: { nodes },
    reviews: { nodes: [review(VIEWER, 'APPROVED', T0 - 2 * DAY)] },
  }), VIEWER);
  assert.strictEqual(r.non_merge_count, 5);
  assert.strictEqual(r.needs_model_pass, true);
});

// Your CHANGES_REQUESTED with nothing pushed since is the author's turn, not
// yours — that is the blocked/changed split.
test('standing CHANGES_REQUESTED is blocked_on_author until something is pushed', () => {
  const blocked = classifyReview(pr({
    commits: { nodes: [{ commit: commit({ committedDate: iso(T0 - 3 * DAY) }) }] },
    reviews: { nodes: [review(VIEWER, 'CHANGES_REQUESTED', T0 - 2 * DAY)] },
  }), VIEWER);
  assert.strictEqual(blocked.bucket, 'blocked_on_author');

  const pushed = classifyReview(pr({
    commits: { nodes: [
      { commit: commit({ oid: 'aaa', committedDate: iso(T0 - 3 * DAY) }) },
      { commit: commit({ oid: 'bbb', committedDate: iso(T0 - HOUR) }) },
    ] },
    reviews: { nodes: [review(VIEWER, 'CHANGES_REQUESTED', T0 - 2 * DAY)] },
  }), VIEWER);
  assert.strictEqual(pushed.bucket, 'changed_since_review');
});

// A PENDING review is an unsubmitted draft only you can see. Treating it as a
// review would report a PR as looked-at when nobody has been told anything.
test('a PENDING review by the viewer is not a submitted review', () => {
  const r = classifyReview(pr({
    reviewRequests: { nodes: [userRequest(VIEWER)] },
    reviews: { nodes: [review(VIEWER, 'PENDING', null)] },
  }), VIEWER);
  assert.strictEqual(r.bucket, 'never_reviewed');
  assert.strictEqual(r.my_last_review, null);
});

// Absence of evidence is not evidence. mergeable UNKNOWN means GitHub is
// still computing; a null rollup means no checks exist.
test('mergeable UNKNOWN and a null statusCheckRollup read as neither mergeable nor failing', () => {
  const m = classifyMine(pr({
    mergeable: 'UNKNOWN',
    commits: { nodes: [{ commit: commit({ statusCheckRollup: null }) }] },
  }), VIEWER, T0);
  assert.strictEqual(m.signals.ready_to_merge, false);
  assert.strictEqual(m.signals.ci_failing, false);
  assert.strictEqual(m.signals.has_conflicts, false);
});

// Computed per author: a later approval from someone else must not mask a
// standing block from the first reviewer.
test('changes_requested_standing survives a later approval by a different reviewer', () => {
  const m = classifyMine(pr({
    reviews: { nodes: [
      review('osric', 'CHANGES_REQUESTED', T0 - 3 * DAY),
      review('thiago', 'APPROVED', T0 - DAY),
    ] },
  }), VIEWER, T0);
  assert.strictEqual(m.signals.changes_requested_standing, true);

  const cleared = classifyMine(pr({
    reviews: { nodes: [
      review('osric', 'CHANGES_REQUESTED', T0 - 3 * DAY),
      review('osric', 'APPROVED', T0 - DAY),
    ] },
  }), VIEWER, T0);
  assert.strictEqual(cleared.signals.changes_requested_standing, false);
});

test('an unresponsive reviewer is reported only past the 3-day threshold', () => {
  const stale = classifyMine(pr({
    reviewRequests: { nodes: [userRequest('osric')] },
    timelineItems: { nodes: [requestEvent(userRequest('osric'), T0 - 5 * DAY)] },
  }), VIEWER, T0);
  assert.deepStrictEqual(stale.signals.unresponsive_reviewers, [
    { reviewer: 'osric', requested_at: iso(T0 - 5 * DAY), days: 5 },
  ]);

  const fresh = classifyMine(pr({
    reviewRequests: { nodes: [userRequest('osric')] },
    timelineItems: { nodes: [requestEvent(userRequest('osric'), T0 - 2 * DAY)] },
  }), VIEWER, T0);
  assert.deepStrictEqual(fresh.signals.unresponsive_reviewers, []);

  const answered = classifyMine(pr({
    reviewRequests: { nodes: [userRequest('osric')] },
    timelineItems: { nodes: [requestEvent(userRequest('osric'), T0 - 5 * DAY)] },
    reviews: { nodes: [review('osric', 'COMMENTED', T0 - 4 * DAY)] },
  }), VIEWER, T0);
  assert.deepStrictEqual(answered.signals.unresponsive_reviewers, []);
});

test('reviews_since_last_push counts only reviews landed after the head commit', () => {
  const m = classifyMine(pr({
    commits: { nodes: [{ commit: commit({ committedDate: iso(T0 - 2 * DAY) }) }] },
    reviews: { nodes: [
      review('osric', 'COMMENTED', T0 - 3 * DAY),
      review('thiago', 'CHANGES_REQUESTED', T0 - DAY),
      review(VIEWER, 'COMMENTED', T0 - HOUR),
    ] },
  }), VIEWER, T0);
  assert.strictEqual(m.signals.reviews_since_last_push, 1);
});

test('the envelope only-flag decides which sections are emitted', () => {
  const envelope = {
    viewer: VIEWER, orgs: ['acme'], generated_at: iso(T0), only: 'reviews',
    reviews_raw: [pr({})], mine_raw: [pr({})],
  };
  const out = classify(envelope);
  assert.ok(Array.isArray(out.reviews));
  assert.strictEqual(out.mine, undefined);
  assert.strictEqual(classify(Object.assign({}, envelope, { only: 'mine' })).reviews, undefined);
  const all = classify(Object.assign({}, envelope, { only: 'all' }), { nowMs: T0 });
  assert.strictEqual(all.reviews.length, 1);
  assert.strictEqual(all.mine.length, 1);
});

test('mine sorts ready_to_merge first, then unresponsive reviewers', () => {
  const ready = pr({ number: 1 });
  const waiting = pr({
    number: 2, reviewDecision: null,
    reviewRequests: { nodes: [userRequest('osric')] },
    timelineItems: { nodes: [requestEvent(userRequest('osric'), T0 - 9 * DAY)] },
  });
  const quiet = pr({ number: 3, reviewDecision: null, mergeable: 'UNKNOWN' });
  const out = classify({
    viewer: VIEWER, orgs: ['acme'], generated_at: iso(T0), only: 'mine',
    mine_raw: [quiet, waiting, ready],
  }, { nowMs: T0 });
  assert.deepStrictEqual(out.mine.map((m) => m.number), [1, 2, 3]);
});

// Renaming `size.files` or `signals.unresolved_threads` in this file passes both
// suites: report.js guards on presence and drops the field silently, so the count
// vanishes from every rendered entry with nothing red. Only a composed assertion
// across the seam catches that.
test('the fields report.js renders survive the classify-to-report seam', () => {
  const out = classify({
    viewer: VIEWER, orgs: ['acme'], generated_at: iso(T0), only: 'all',
    reviews_raw: [pr({
      additions: 60, deletions: 16, changedFiles: 9,
      timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 5 * DAY)] },
    })],
    mine_raw: [pr({
      number: 35, reviewDecision: null, mergeable: 'UNKNOWN',
      reviewThreads: { nodes: [{ isResolved: false }, { isResolved: false }, { isResolved: true }] },
    })],
  }, { nowMs: T0 });

  const rendered = renderReport(out);
  assert.ok(rendered.includes('+60/−16, 9 files'), rendered);
  assert.ok(rendered.includes('2 unresolved'), rendered);
});

// The uncovered shape is a PR that requests you AND a team you are in. Under a
// flipped check order it reads as team_only, which moves it out of the headline
// count and into the scan-only list — so both orderings are asserted.
test('a direct request outranks a team request whichever order they arrive in', () => {
  const both = [userRequest(VIEWER), teamRequest('platform')];
  assert.strictEqual(assignmentOf(pr({ reviewRequests: { nodes: both } }), VIEWER), 'direct');
  assert.strictEqual(assignmentOf(pr({ reviewRequests: { nodes: [...both].reverse() } }), VIEWER), 'direct');

  const events = [requestEvent(teamRequest('platform'), T0 - 6 * DAY), requestEvent(userRequest(VIEWER), T0 - 5 * DAY)];
  assert.strictEqual(assignmentOf(pr({ timelineItems: { nodes: events } }), VIEWER), 'direct');
  assert.strictEqual(assignmentOf(pr({ timelineItems: { nodes: [...events].reverse() } }), VIEWER), 'direct');

  // A team request alone still resolves to team, or the case above proves nothing.
  assert.strictEqual(assignmentOf(pr({ reviewRequests: { nodes: [teamRequest('platform')] } }), VIEWER), 'team');
});

// $GITHUB_ORGS is a scope boundary, and a malformed org: qualifier returns zero
// results rather than erroring — so nothing upstream can be trusted to have
// failed loudly, and the boundary is re-checked here.
test('an entry outside the org list is dropped from both sections', () => {
  const inside = pr({ repository: { nameWithOwner: 'acme/alpha-platform' } });
  const outside = pr({ number: 99, repository: { nameWithOwner: 'someone-else/side-project' } });
  const out = classify({
    viewer: VIEWER, orgs: ['acme'], generated_at: iso(T0), only: 'all',
    reviews_raw: [inside, outside], mine_raw: [inside, outside],
  }, { nowMs: T0 });
  assert.deepStrictEqual(out.reviews.map((r) => r.number), [730]);
  assert.deepStrictEqual(out.mine.map((m) => m.number), [730]);

  assert.strictEqual(withinOrgs([inside, outside], ['ACME']).length, 1, 'org match is case-insensitive');
  assert.strictEqual(withinOrgs([inside, outside], []).length, 0, 'an empty list drops everything');
  assert.strictEqual(withinOrgs([inside, outside], null).length, 0, 'a missing list drops everything');
  assert.strictEqual(withinOrgs([pr({ repository: null })], ['acme']).length, 0, 'an unattributable entry is dropped');
});

test('an envelope with no orgs is refused rather than rendered empty', () => {
  const base = { viewer: VIEWER, generated_at: iso(T0), only: 'reviews', reviews_raw: [pr({})] };
  assert.throws(() => classify(Object.assign({}, base, { orgs: [] })), /no orgs/);
  assert.throws(() => classify(Object.assign({}, base)), /no orgs/);
  assert.ok(classify(Object.assign({}, base, { orgs: ['acme'] }), { nowMs: T0 }).reviews);
});

test('mine carries isDraft so the report can mark a draft rather than hide it', () => {
  assert.strictEqual(classifyMine(pr({ isDraft: true }), VIEWER, T0).is_draft, true);
  assert.strictEqual(classifyMine(pr({ isDraft: false }), VIEWER, T0).is_draft, false);
  assert.strictEqual(classifyMine(pr({ isDraft: undefined }), VIEWER, T0).is_draft, false);
});

// GitHub creates a COMMENTED review on every thread reply, and a COMMENTED does
// not clear a standing CHANGES_REQUESTED. Taking the latest review of any state
// disagreed with GitHub's reviewDecision on two live PRs.
test('a COMMENTED reply does not clear your own standing CHANGES_REQUESTED', () => {
  const p = pr({
    commits: { nodes: [{ commit: commit({ committedDate: iso(T0 - 5 * DAY) }) }] },
    timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 8 * DAY)] },
    reviews: { nodes: [
      review(VIEWER, 'CHANGES_REQUESTED', T0 - 4 * DAY),
      review(VIEWER, 'COMMENTED', T0 - 2 * DAY),
      review(VIEWER, 'COMMENTED', T0 - DAY),
    ] },
  });
  const r = classifyReview(p, VIEWER);
  assert.strictEqual(r.my_last_decision.state, 'CHANGES_REQUESTED');
  assert.strictEqual(r.bucket, 'blocked_on_author');
  // Blocked means nothing was pushed since your review, so there is no new
  // diff to read — the standing CHANGES_REQUESTED alone does not flag it.
  assert.strictEqual(r.needs_model_pass, false);
  // The "when did I last look" question still answers with the reply.
  assert.strictEqual(r.my_last_review.state, 'COMMENTED');

  // Same sequence on your own PR: the signal must agree with GitHub.
  const m = classifyMine(Object.assign({}, p, {
    reviews: { nodes: [
      review('tmerle', 'CHANGES_REQUESTED', T0 - 4 * DAY),
      review('tmerle', 'COMMENTED', T0 - DAY),
    ] },
  }), VIEWER, T0);
  assert.strictEqual(m.signals.changes_requested_standing, true);
});

test('an APPROVED from the same reviewer does clear it', () => {
  const r = classifyReview(pr({
    commits: { nodes: [{ commit: commit({ committedDate: iso(T0 - 5 * DAY) }) }] },
    timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 8 * DAY)] },
    reviews: { nodes: [
      review(VIEWER, 'CHANGES_REQUESTED', T0 - 4 * DAY),
      review(VIEWER, 'APPROVED', T0 - 2 * DAY),
    ] },
  }), VIEWER);
  assert.strictEqual(r.my_last_decision.state, 'APPROVED');
  assert.notStrictEqual(r.bucket, 'blocked_on_author');
  assert.strictEqual(r.needs_model_pass, false);

  const m = classifyMine(pr({
    reviews: { nodes: [
      review('tmerle', 'CHANGES_REQUESTED', T0 - 4 * DAY),
      review('tmerle', 'APPROVED', T0 - 2 * DAY),
    ] },
  }), VIEWER, T0);
  assert.strictEqual(m.signals.changes_requested_standing, false);
});

test('a viewer with only COMMENTED reviews has no standing decision', () => {
  const r = classifyReview(pr({
    timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 8 * DAY)] },
    reviews: { nodes: [review(VIEWER, 'COMMENTED', T0 - 2 * DAY)] },
  }), VIEWER);
  assert.strictEqual(r.my_last_decision, null);
  assert.notStrictEqual(r.bucket, 'blocked_on_author');
});

// Each of the next four tests kills a mutation both suites otherwise pass:
// section order, the review comparator and its tiebreak, and the two thresholds
// at their exact boundary.
test('reviews sort by bucket priority, then newest head first', () => {
  const mk = (number, bucket, headMs, extra) => Object.assign({
    number, createdAt: iso(T0 - 40 * DAY),
    commits: { nodes: [{ commit: commit({ committedDate: iso(headMs) }) }] },
    timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 30 * DAY)] },
  }, extra);

  const never = pr(mk(1, 'never_reviewed', T0 - 9 * DAY));
  const changedOld = pr(mk(2, 'changed_since_review', T0 - 8 * DAY, {
    reviews: { nodes: [review(VIEWER, 'APPROVED', T0 - 20 * DAY)] },
  }));
  const changedNew = pr(mk(3, 'changed_since_review', T0 - DAY, {
    reviews: { nodes: [review(VIEWER, 'APPROVED', T0 - 20 * DAY)] },
  }));
  const blocked = pr(mk(4, 'blocked_on_author', T0 - 15 * DAY, {
    reviews: { nodes: [review(VIEWER, 'CHANGES_REQUESTED', T0 - 10 * DAY)] },
  }));
  const teamOnly = pr(mk(5, 'team_only', T0 - 2 * DAY, {
    timelineItems: { nodes: [requestEvent(teamRequest('platform'), T0 - 30 * DAY)] },
  }));

  const out = classify({
    viewer: VIEWER, orgs: ['acme'], generated_at: iso(T0), only: 'reviews',
    reviews_raw: [teamOnly, changedOld, blocked, changedNew, never],
  }, { nowMs: T0 });

  assert.deepStrictEqual(out.reviews.map((r) => r.bucket), [
    'never_reviewed', 'changed_since_review', 'changed_since_review', 'blocked_on_author', 'team_only',
  ]);
  // Within a bucket the newest head comes first, so the tiebreak cannot invert.
  assert.deepStrictEqual(out.reviews.slice(1, 3).map((r) => r.number), [3, 2]);
});

test('the model pass fires above three non-merge commits and not at three', () => {
  const withCommits = (n) => {
    const nodes = [];
    for (let i = 0; i < n; i += 1) nodes.push({ commit: commit({ oid: `c${i}`, committedDate: iso(T0 - (n - i) * HOUR) }) });
    return classifyReview(pr({
      createdAt: iso(T0 - 40 * DAY),
      timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 30 * DAY)] },
      reviews: { nodes: [review(VIEWER, 'APPROVED', T0 - DAY)] },
      commits: { nodes },
    }), VIEWER);
  };
  assert.strictEqual(withCommits(3).non_merge_count, 3);
  assert.strictEqual(withCommits(3).needs_model_pass, false, 'exactly three MUST NOT fire');
  assert.strictEqual(withCommits(4).needs_model_pass, true, 'four MUST fire');
});

test('an unresponsive reviewer fires at exactly the threshold and not below', () => {
  const atDays = (days) => classifyMine(pr({
    reviewRequests: { nodes: [userRequest('osric')] },
    timelineItems: { nodes: [requestEvent(userRequest('osric'), T0 - days * DAY)] },
  }), VIEWER, T0).signals.unresponsive_reviewers;
  assert.strictEqual(atDays(2).length, 0, 'two days MUST NOT fire');
  assert.strictEqual(atDays(3).length, 1, 'exactly three MUST fire');
  assert.strictEqual(atDays(3)[0].days, 3);
});

test('blocked_on_author holds when the head lands exactly at the blocking review', () => {
  const at = (headMs) => classifyReview(pr({
    createdAt: iso(T0 - 40 * DAY),
    timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 30 * DAY)] },
    reviews: { nodes: [review(VIEWER, 'CHANGES_REQUESTED', T0 - 5 * DAY)] },
    commits: { nodes: [{ commit: commit({ committedDate: iso(headMs) }) }] },
  }), VIEWER).bucket;
  assert.strictEqual(at(T0 - 5 * DAY), 'blocked_on_author', 'equal timestamps are still their turn');
  assert.strictEqual(at(T0 - 6 * DAY), 'blocked_on_author');
  assert.strictEqual(at(T0 - 4 * DAY), 'changed_since_review', 'a push after it is yours again');
});

test('a Team reviewer is chased, and a re-request restarts the clock', () => {
  const teamOnly = classifyMine(pr({
    reviewRequests: { nodes: [teamRequest('platform')] },
    timelineItems: { nodes: [requestEvent(teamRequest('platform'), T0 - 9 * DAY)] },
  }), VIEWER, T0).signals.unresponsive_reviewers;
  assert.deepStrictEqual(teamOnly.map((r) => r.reviewer), ['team/platform']);

  // Reviewed once, then re-requested after a fix push: the clock restarts.
  const reRequested = classifyMine(pr({
    reviewRequests: { nodes: [userRequest('osric')] },
    timelineItems: { nodes: [
      requestEvent(userRequest('osric'), T0 - 20 * DAY),
      requestEvent(userRequest('osric'), T0 - 8 * DAY),
    ] },
    reviews: { nodes: [review('osric', 'COMMENTED', T0 - 15 * DAY)] },
  }), VIEWER, T0).signals.unresponsive_reviewers;
  assert.deepStrictEqual(reRequested.map((r) => r.reviewer), ['osric']);
  assert.strictEqual(reRequested[0].days, 8);

  // Answered AFTER the latest request: not unresponsive.
  const answered = classifyMine(pr({
    reviewRequests: { nodes: [userRequest('osric')] },
    timelineItems: { nodes: [requestEvent(userRequest('osric'), T0 - 8 * DAY)] },
    reviews: { nodes: [review('osric', 'COMMENTED', T0 - 2 * DAY)] },
  }), VIEWER, T0).signals.unresponsive_reviewers;
  assert.strictEqual(answered.length, 0);
});

test('reviews_since_last_push counts reviewers, not thread replies', () => {
  const m = classifyMine(pr({
    commits: { nodes: [{ commit: commit({ committedDate: iso(T0 - 3 * DAY) }) }] },
    reviews: { nodes: [
      review('tmerle', 'COMMENTED', T0 - 2 * DAY),
      review('tmerle', 'COMMENTED', T0 - 2 * DAY + HOUR),
      review('tmerle', 'COMMENTED', T0 - 2 * DAY + 2 * HOUR),
      review('tgenz', 'CHANGES_REQUESTED', T0 - DAY),
    ] },
  }), VIEWER, T0);
  assert.strictEqual(m.signals.reviews_since_last_push, 2, 'three replies from one person count once');
});

// The three shapes that make a pushed PR vanish: each ends with a thread reply
// and NO push after it, so anchoring on the last review of any state leaves the
// head looking unchanged. The anchor MUST be the last decision, or the PR
// opening when none exists.
test('a push followed by any thread reply still surfaces', () => {
  const shape = (reviews) => classifyReview(pr({
    createdAt: iso(T0 - 30 * DAY),
    timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 25 * DAY)] },
    commits: { nodes: [{ commit: commit({ committedDate: iso(T0 - 5 * DAY) }) }] },
    reviews: { nodes: reviews },
  }), VIEWER);

  const requestedThenReplied = shape([
    review(VIEWER, 'CHANGES_REQUESTED', T0 - 10 * DAY),
    review(VIEWER, 'COMMENTED', T0 - 2 * DAY),
  ]);
  assert.strictEqual(requestedThenReplied.bucket, 'changed_since_review');
  assert.strictEqual(requestedThenReplied.commits_since_review.length, 1);
  // A push against your standing CHANGES_REQUESTED flags the diff read even at
  // a low commit count — the fix deserves a look against what you objected to.
  assert.strictEqual(requestedThenReplied.needs_model_pass, true);

  const approvedThenReplied = shape([
    review(VIEWER, 'APPROVED', T0 - 10 * DAY),
    review(VIEWER, 'COMMENTED', T0 - 2 * DAY),
  ]);
  assert.strictEqual(approvedThenReplied.bucket, 'changed_since_review');

  // No decision ever: the anchor is when the PR opened, so the commits still
  // surface — and the entry is NOT never_reviewed, because you did look.
  const commentOnly = shape([review(VIEWER, 'COMMENTED', T0 - 2 * DAY)]);
  assert.strictEqual(commentOnly.bucket, 'changed_since_review');
  assert.strictEqual(commentOnly.my_last_decision, null);
});

// `Never reviewed` is load-bearing: it means "I have not looked at this". A PR
// you wrote comment-only feedback on MUST NOT appear under it.
test('a comment-only review keeps a PR out of never_reviewed', () => {
  const commented = classifyReview(pr({
    createdAt: iso(T0 - 30 * DAY),
    timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 25 * DAY)] },
    commits: { nodes: [{ commit: commit({ committedDate: iso(T0 - 20 * DAY) }) }] },
    reviews: { nodes: [review(VIEWER, 'COMMENTED', T0 - 2 * DAY)] },
  }), VIEWER);
  assert.notStrictEqual(commented.bucket, 'never_reviewed');

  const untouched = classifyReview(pr({
    createdAt: iso(T0 - 30 * DAY),
    timelineItems: { nodes: [requestEvent(userRequest(VIEWER), T0 - 25 * DAY)] },
    commits: { nodes: [{ commit: commit({ committedDate: iso(T0 - 20 * DAY) }) }] },
    reviews: { nodes: [] },
  }), VIEWER);
  assert.strictEqual(untouched.bucket, 'never_reviewed');
});

console.log('ALL PASSED');

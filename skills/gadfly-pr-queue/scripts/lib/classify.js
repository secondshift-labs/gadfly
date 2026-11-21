'use strict';

// Pure classification of a PR queue. Input is the raw GraphQL envelope built by
// scripts/pr-queue; output is the JSON contract documented in
// references/maintainer-notes.md. No I/O and no wall clock: time is injected
// as nowMs.

const DAY_MS = 86_400_000;
const UNRESPONSIVE_DAYS = 3;
// Above this many non-merge commits since your last review, a commit log stops
// being readable on its own and the caller SHOULD read the diff instead.
const MODEL_PASS_COMMITS = 3;

function nodesOf(container) {
  return container && Array.isArray(container.nodes) ? container.nodes.filter(Boolean) : [];
}

// requestedReviewer is a union of User | Team | Bot, and a Bot has null login
// AND null slug. The typename MUST be checked explicitly and never inferred
// from a non-null field, or a Bot reads as a silent false negative.
function userLogin(reviewer) {
  if (!reviewer || reviewer.__typename !== 'User') return null;
  return reviewer.login || null;
}

function isTeam(reviewer) {
  return !!reviewer && reviewer.__typename === 'Team';
}

function commitsOf(pr) {
  return nodesOf(pr.commits).map((n) => n.commit).filter(Boolean);
}

// commits(last: 100) comes back oldest-first, so the head is the final node.
function headCommit(pr) {
  const commits = commitsOf(pr);
  return commits.length ? commits[commits.length - 1] : null;
}

// A review with a null submittedAt is the viewer's own unsubmitted PENDING
// draft. It MUST NOT count as having reviewed anything.
function submittedReviews(pr) {
  return nodesOf(pr.reviews).filter((r) => r.submittedAt);
}

function requestedReviewers(pr) {
  return nodesOf(pr.reviewRequests).map((n) => n.requestedReviewer).filter(Boolean);
}

function requestEvents(pr) {
  return nodesOf(pr.timelineItems).filter((e) => e.createdAt);
}

function latestBy(list, key) {
  let best = null;
  for (const item of list) {
    if (!best || Date.parse(item[key]) >= Date.parse(best[key])) best = item;
  }
  return best;
}

// GitHub keeps a CHANGES_REQUESTED standing until the SAME reviewer submits
// APPROVED or the review is dismissed. A COMMENTED does not clear it — and
// GitHub creates one on every thread reply.
const DECISIVE_STATES = new Set(['APPROVED', 'CHANGES_REQUESTED']);

function isDecisive(review) {
  return !!review && DECISIVE_STATES.has(review.state);
}

// Two different questions:
//   myLastReview     — when did I last LOOK at this (any state, COMMENTED too)
//   myLastDecision   — does my APPROVED/CHANGES_REQUESTED still stand
function myLastReview(pr, viewer) {
  const mine = submittedReviews(pr).filter((r) => r.author && r.author.login === viewer);
  return latestBy(mine, 'submittedAt');
}

function myLastDecision(pr, viewer) {
  const mine = submittedReviews(pr)
    .filter((r) => r.author && r.author.login === viewer)
    .filter(isDecisive);
  return latestBy(mine, 'submittedAt');
}

// reviewRequests lists only PENDING requests — submitting a review removes
// yours. So a PR you have already reviewed shows no request at all, and direct
// assignment MUST come from the REVIEW_REQUESTED_EVENT timeline, with the
// pending list as belt-and-braces.
function assignmentOf(pr, viewer) {
  const pending = requestedReviewers(pr);
  const events = requestEvents(pr);
  if (events.some((e) => userLogin(e.requestedReviewer) === viewer)) return 'direct';
  if (pending.some((r) => userLogin(r) === viewer)) return 'direct';
  if (pending.some(isTeam) || events.some((e) => isTeam(e.requestedReviewer))) return 'team';
  return 'none';
}

function commitAuthor(commit) {
  const author = nodesOf(commit.authors)[0];
  if (!author) return null;
  if (author.user && author.user.login) return author.user.login;
  return author.name || null;
}

function classifyReview(pr, viewer) {
  const assignment = assignmentOf(pr, viewer);
  const last = myLastReview(pr, viewer);
  const decision = myLastDecision(pr, viewer);
  const head = headCommit(pr);
  const headAt = head ? Date.parse(head.committedDate) : null;

  // Anchored on your last DECISION, not your last review: GitHub creates a
  // COMMENTED review on every thread reply, and typing is not reading. The
  // fallbacks — PR open time, then epoch — keep an unreviewed PR surfacing its
  // commits rather than reading as "nothing new".
  const anchorAt = decision ? Date.parse(decision.submittedAt) : (pr.createdAt ? Date.parse(pr.createdAt) : 0);
  const blockingAt = decision && decision.state === 'CHANGES_REQUESTED'
    ? Date.parse(decision.submittedAt)
    : null;

  let bucket;
  if (assignment === 'team') bucket = 'team_only';
  else if (!last) bucket = 'never_reviewed';
  else if (blockingAt !== null && headAt !== null && headAt <= blockingAt) bucket = 'blocked_on_author';
  else if (headAt !== null && headAt > anchorAt) bucket = 'changed_since_review';
  else bucket = 'clear';

  // Counted from the same anchor the bucket used, or the number contradicts the
  // label it sits next to.
  const since = commitsOf(pr).filter((c) => Date.parse(c.committedDate) > anchorAt);
  const commitsSince = since.map((c) => ({
    sha: c.oid,
    date: c.committedDate,
    author: commitAuthor(c),
    subject: c.messageHeadline,
    is_merge: ((c.parents && c.parents.totalCount) || 0) > 1,
  }));
  const nonMergeCount = commitsSince.filter((c) => !c.is_merge).length;

  return {
    repo: pr.repository ? pr.repository.nameWithOwner : null,
    number: pr.number,
    title: pr.title,
    url: pr.url,
    author: pr.author ? pr.author.login : null,
    bucket,
    assignment,
    my_last_review: last ? { state: last.state, at: last.submittedAt } : null,
    my_last_decision: decision ? { state: decision.state, at: decision.submittedAt } : null,
    head_committed_at: head ? head.committedDate : null,
    size: { additions: pr.additions, deletions: pr.deletions, files: pr.changedFiles },
    commits_since_review: commitsSince,
    non_merge_count: nonMergeCount,
    // Only a changed_since_review entry has a new diff to read: blocked_on_author
    // carries the same standing CHANGES_REQUESTED but nothing pushed since it.
    needs_model_pass: bucket === 'changed_since_review'
      && (nonMergeCount > MODEL_PASS_COMMITS || blockingAt !== null),
  };
}

function classifyMine(pr, viewer, nowMs) {
  const head = headCommit(pr);
  const headAt = head ? Date.parse(head.committedDate) : null;
  const rollup = head && head.statusCheckRollup ? head.statusCheckRollup.state : null;

  const others = submittedReviews(pr).filter((r) => r.author && r.author.login !== viewer);
  // Distinct reviewers, not reviews: GitHub creates a review per thread reply,
  // so one person answering four threads would otherwise count as four.
  const reviewsSincePush = headAt === null
    ? 0
    : new Set(others.filter((r) => Date.parse(r.submittedAt) > headAt).map((r) => r.author.login)).size;

  // Latest DECISIVE review per author. Per-author so a later approval by someone
  // else cannot mask a standing block; decisive-only so the blocker's own
  // COMMENTED reply cannot either.
  const byAuthor = new Map();
  for (const r of others.filter(isDecisive)) {
    const login = r.author.login;
    const prev = byAuthor.get(login);
    if (!prev || Date.parse(r.submittedAt) >= Date.parse(prev.submittedAt)) byAuthor.set(login, r);
  }
  const changesRequestedStanding = [...byAuthor.values()].some((r) => r.state === 'CHANGES_REQUESTED');

  // Teams are chased like people: userLogin returns null for Team, Bot,
  // EnterpriseTeam and Mannequin alike, so keying on it exempts a whole class of
  // pending request.
  const reviewerKey = (reviewer) => {
    if (!reviewer) return null;
    if (reviewer.__typename === 'User') return reviewer.login || null;
    if (reviewer.__typename === 'Team') return reviewer.slug ? `team/${reviewer.slug}` : null;
    return null;
  };

  // Latest review per reviewer, so a re-request after a fix push restarts the
  // clock instead of being answered by a review from before it.
  const reviewedAt = new Map();
  for (const r of others) {
    const prev = reviewedAt.get(r.author.login);
    if (!prev || Date.parse(r.submittedAt) > Date.parse(prev)) reviewedAt.set(r.author.login, r.submittedAt);
  }
  const requestedAt = new Map();
  for (const e of requestEvents(pr)) {
    const key = reviewerKey(e.requestedReviewer);
    if (!key) continue;
    const prev = requestedAt.get(key);
    if (!prev || Date.parse(e.createdAt) > Date.parse(prev)) requestedAt.set(key, e.createdAt);
  }
  const unresponsive = [];
  for (const reviewer of requestedReviewers(pr)) {
    const key = reviewerKey(reviewer);
    if (!key) continue;
    const at = requestedAt.get(key);
    if (!at) continue;
    const answered = reviewedAt.get(key);
    if (answered && Date.parse(answered) > Date.parse(at)) continue;
    const days = Math.floor((nowMs - Date.parse(at)) / DAY_MS);
    // `reviewer`, not `login`: the key is `team/<slug>` for a Team request.
    if (days >= UNRESPONSIVE_DAYS) unresponsive.push({ reviewer: key, requested_at: at, days });
  }

  return {
    repo: pr.repository ? pr.repository.nameWithOwner : null,
    number: pr.number,
    url: pr.url,
    title: pr.title,
    is_draft: pr.isDraft === true,
    stale_days: Math.floor((nowMs - Date.parse(pr.updatedAt)) / DAY_MS),
    signals: {
      // mergeable UNKNOWN means GitHub is still computing it, and a null rollup
      // means no checks are configured. Neither is evidence, so neither may
      // satisfy ready_to_merge or trip ci_failing.
      ready_to_merge: pr.reviewDecision === 'APPROVED' && rollup === 'SUCCESS' && pr.mergeable === 'MERGEABLE',
      ci_failing: rollup === 'FAILURE' || rollup === 'ERROR',
      has_conflicts: pr.mergeable === 'CONFLICTING',
      reviews_since_last_push: reviewsSincePush,
      unresolved_threads: nodesOf(pr.reviewThreads).filter((t) => t.isResolved === false).length,
      changes_requested_standing: changesRequestedStanding,
      unresponsive_reviewers: unresponsive,
    },
  };
}

function ownerOf(pr) {
  const name = pr && pr.repository ? pr.repository.nameWithOwner : null;
  if (!name) return null;
  const slash = name.indexOf('/');
  return slash === -1 ? null : name.slice(0, slash);
}

// The second of two locks on a scope boundary. An empty list drops everything
// rather than returning the unfiltered queue — a lock that opens when its input
// is empty is not a lock.
function withinOrgs(prs, orgs) {
  if (!Array.isArray(orgs)) return [];
  const allowed = new Set(orgs.map((o) => String(o).toLowerCase()));
  return prs.filter((pr) => {
    const owner = ownerOf(pr);
    return owner !== null && allowed.has(owner.toLowerCase());
  });
}

const BUCKET_ORDER = ['never_reviewed', 'changed_since_review', 'blocked_on_author', 'clear', 'team_only'];

function reviewRank(entry) {
  const i = BUCKET_ORDER.indexOf(entry.bucket);
  return i === -1 ? BUCKET_ORDER.length : i;
}

// ready_to_merge and an unresponsive reviewer are the two signals nobody tracks
// and the two that most change what you do next.
function mineRank(entry) {
  const s = entry.signals;
  if (s.ready_to_merge) return 0;
  if (s.unresponsive_reviewers.length) return 1;
  if (s.changes_requested_standing || s.ci_failing || s.has_conflicts) return 2;
  return 3;
}

function classify(envelope, opts) {
  const options = opts || {};
  const nowMs = options.nowMs !== undefined
    ? options.nowMs
    : (envelope.generated_at ? Date.parse(envelope.generated_at) : Date.now());
  const viewer = envelope.viewer;
  const only = envelope.only || 'all';
  if (!Array.isArray(envelope.orgs) || !envelope.orgs.length) {
    throw new Error('classify: envelope has no orgs — $GITHUB_ORGS is a scope boundary and MUST be supplied');
  }

  const out = {
    generated_at: envelope.generated_at,
    viewer,
    orgs: envelope.orgs || [],
  };

  if (only === 'reviews' || only === 'all') {
    out.reviews = withinOrgs(envelope.reviews_raw || [], out.orgs)
      .map((pr) => classifyReview(pr, viewer))
      .sort((a, b) => reviewRank(a) - reviewRank(b)
        || Date.parse(b.head_committed_at || 0) - Date.parse(a.head_committed_at || 0));
  }
  if (only === 'mine' || only === 'all') {
    out.mine = withinOrgs(envelope.mine_raw || [], out.orgs)
      .map((pr) => classifyMine(pr, viewer, nowMs))
      .sort((a, b) => mineRank(a) - mineRank(b) || b.stale_days - a.stale_days);
  }
  return out;
}

module.exports = {
  classify, classifyReview, classifyMine, assignmentOf,
  myLastReview, myLastDecision, headCommit, withinOrgs,
};

if (require.main === module) {
  let input = '';
  process.stdin.setEncoding('utf8');
  process.stdin.on('data', (chunk) => { input += chunk; });
  process.stdin.on('end', () => {
    // Fail loudly: an empty or malformed envelope means the gh calls upstream
    // produced nothing, and printing an empty queue would read as "all clear".
    if (!input.trim()) {
      console.error('classify: no envelope on stdin');
      process.exit(1);
    }
    const envelope = JSON.parse(input);
    if (!envelope.viewer) {
      console.error('classify: envelope has no viewer login');
      process.exit(1);
    }
    process.stdout.write(JSON.stringify(classify(envelope), null, 2) + '\n');
  });
}

'use strict';

const { dirname } = require('node:path');

// Clone roots, in search order. Reads GADFLY_CLONE_ROOT first, then
// REVIEW_BATCH_CLONE_ROOT for one release as a fallback. Both are
// colon-separated lists. `repoRootFrom` is passed in so this module stays
// testable without a git repo.
function cloneRoots({ env, cwd, repoRootFrom }) {
  const src = env.GADFLY_CLONE_ROOT ?? env.REVIEW_BATCH_CLONE_ROOT;
  const roots = src ? src.split(':').filter(Boolean) : [];
  const here = repoRootFrom(cwd);
  if (here) roots.push(dirname(here), here);
  else roots.push(cwd);
  return roots;
}

// Path to the pr-queue binary. Reads PR_QUEUE_BIN; throws when unset.
function prQueueBin(env) {
  if (env.PR_QUEUE_BIN) return env.PR_QUEUE_BIN;
  throw new Error('pr-queue not found: set PR_QUEUE_BIN to the pr-queue script');
}

module.exports = { cloneRoots, prQueueBin };

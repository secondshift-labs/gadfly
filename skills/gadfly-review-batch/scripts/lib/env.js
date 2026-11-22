'use strict';

const { readFileSync } = require('node:fs');
const { dirname, join } = require('node:path');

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

// The command that prints the queue of reviews as JSON. It is the gadfly
// binary's, which every skill needs. The sweep once started the program that
// PR_QUEUE_BIN named: that was a path into the plugin's folder, which moved
// with every version, and the variable is no longer read.
function queueCommand() {
  return { cmd: 'gadfly', args: ['queue', 'requested', '--format', 'json'] };
}

// What to print when gadfly is not on PATH.
const INSTALL_GADFLY =
  'gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh';

// Labels for repos whose initials collide, from the overlay's optional
// `batch/abbrev.json`, keyed by lowercase repo name. A file that is present but
// malformed throws rather than falling back: a dropped label silently renames
// that repo's review worktrees. A label is what `prOfReviewName` can read back.
function abbrevOverrides(env) {
  if (!env.GADFLY_OVERLAY) return {};
  const path = join(env.GADFLY_OVERLAY, 'batch', 'abbrev.json');
  let text;
  try {
    text = readFileSync(path, 'utf8');
  } catch (e) {
    if (e.code === 'ENOENT') return {};
    throw new Error(`cannot read ${path}: ${e.message}`);
  }
  let parsed;
  try {
    parsed = JSON.parse(text);
  } catch (e) {
    throw new Error(`${path} is not valid JSON: ${e.message}`);
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error(`${path} must be a JSON object of { "<repo-name>": "<label>" }`);
  }
  const table = {};
  for (const [name, label] of Object.entries(parsed)) {
    if (typeof label !== 'string' || !/^[a-z0-9]+$/.test(label)) {
      throw new Error(`${path}: the label for ${name} must be lowercase letters and digits, got ${JSON.stringify(label)}`);
    }
    table[name.toLowerCase()] = label;
  }
  return table;
}

module.exports = { cloneRoots, queueCommand, INSTALL_GADFLY, abbrevOverrides };

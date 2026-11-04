'use strict';

// The one line a copy of this skill changes to point its agents at a different
// review skill.
const DEFAULT_REVIEW_CMD = '/gadfly:gadfly-review-pr';
// The review commands that write loupe runs. Loupe on PATH is not enough: a
// review that never touches loupe leaves its skip checks and `wait` with
// nothing to find.
// REVIEW_BATCH_LOUPE_CMDS replaces the list, so a copy that ships it empty can opt in.
const LOUPE_REVIEW_CMDS = process.env.REVIEW_BATCH_LOUPE_CMDS !== undefined
  ? process.env.REVIEW_BATCH_LOUPE_CMDS.split(',').map((c) => c.trim()).filter(Boolean)
  : ['/gadfly:gadfly-review-pr', '/gadfly-review-pr'];

module.exports = { DEFAULT_REVIEW_CMD, LOUPE_REVIEW_CMDS };

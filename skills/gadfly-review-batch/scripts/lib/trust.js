'use strict';

// A batch review runs unattended. For a PR from a fork or an outside author, the
// repo's setup script would install that PR's dependencies, and Claude would load
// that PR's project settings and hooks, so untrusted code would run on this
// machine with nobody watching. Such a PR is reviewed by reading only.

// The associations GitHub gives an author in the repo's org or on its collaborator list.
const TRUSTED = new Set(['OWNER', 'MEMBER', 'COLLABORATOR']);

// `pull` is GitHub's `GET /repos/{owner}/{repo}/pulls/{n}`. An answer this cannot
// read is untrusted.
function prTrust(pull) {
  if (!pull || typeof pull !== 'object') return { trusted: false, reason: 'unknown' };
  const head = pull.head?.repo?.full_name;
  const base = pull.base?.repo?.full_name;
  if (!head || !base || head.toLowerCase() !== base.toLowerCase()) return { trusted: false, reason: 'fork' };
  const association = pull.author_association;
  if (!TRUSTED.has(association)) return { trusted: false, reason: `outside author (${association ?? 'unknown'})` };
  return { trusted: true, reason: null };
}

// Only a PR the plan marks trusted launches as trusted. A plan written before
// trust existed carries no mark, and it fails closed.
function trustArgs(pr) {
  return pr.trusted === true ? [] : ['--untrusted'];
}

module.exports = { prTrust, trustArgs };

'use strict';

// The `#` is mandatory on the qualified forms. Without it `acme/platform-v2`
// parses as PR 2 of `acme/platform-v`: a repo name ending in a digit is
// indistinguishable from a repo plus a number, so the separator has to be
// explicit rather than inferred by a regex that will happily backtrack.
//
// `resolveShorthand` is the escape hatch for a bare `repo#N` typed outside a
// clone. It takes the repo name and returns `owner/repo`, or null; every other
// form parses without it.
function parseRef(raw, cwdRepo, resolveShorthand = null) {
  const url = raw.match(/^(?:https?:\/\/)?(?:www\.)?github\.com\/([\w.-]+)\/([\w.-]+)\/pull\/(\d+)(?:[/?#].*)?$/);
  if (url) return { repo: `${url[1]}/${url[2]}`, number: Number(url[3]) };

  const full = raw.match(/^([\w.-]+)\/([\w.-]+)#(\d+)$/);
  if (full) return { repo: `${full[1]}/${full[2]}`, number: Number(full[3]) };

  const shorthand = raw.match(/^([\w.-]+)#(\d+)$/);
  if (shorthand) {
    if (cwdRepo) return { repo: `${cwdRepo.split('/')[0]}/${shorthand[1]}`, number: Number(shorthand[2]) };
    const resolved = resolveShorthand?.(shorthand[1]);
    if (resolved) return { repo: resolved, number: Number(shorthand[2]) };
    return { error: `'${raw}' needs an owner — run from a clone, or write owner/repo#${shorthand[2]}` };
  }

  const bare = raw.match(/^#?(\d+)$/);
  if (bare) {
    if (!cwdRepo) return { error: `'${raw}' has no repo — run from a clone, or write owner/repo#${bare[1]}` };
    return { repo: cwdRepo, number: Number(bare[1]) };
  }

  return { error: `cannot read '${raw}' as a PR reference — use owner/repo#123, repo#123, 123, or a PR URL` };
}

// `owner/name`, however the remote is spelled — ssh, https, with or without
// `.git`. The caller compares it whole: a suffix test lets
// `fork-acme/tools` satisfy `acme/tools` and review a fork instead of
// the repo that was asked for.
function originSlug(url) {
  if (!url) return null;
  const m = url.trim().replace(/\.git$/, '').match(/(?:[:/])([\w.-]+)\/([\w.-]+)$/);
  return m ? `${m[1]}/${m[2]}` : null;
}

// The owner a bare `repo#N` means, decided from the clones found under the
// search roots — `{slug}` each, as their `origin` spells it. Two clones of the
// name under different owners are two different repos, so ambiguity is refused
// rather than resolved by whichever root happened to sort first.
function ownerFromClones(clones) {
  const slugs = [...new Set((clones ?? []).map((c) => c?.slug).filter(Boolean))];
  return slugs.length === 1 ? slugs[0] : null;
}

// The clones among `{dir, slug}` whose `origin` is `repo`, compared whole for
// the reason `originSlug` gives.
function clonesOf(clones, repo) {
  return (clones ?? []).filter((c) => c?.slug === repo).map((c) => c.dir);
}

// The `{dir, slug}` clones whose repo name is `name`, under any owner.
function clonesNamed(clones, name) {
  return (clones ?? []).filter((c) => c?.slug?.split('/')[1] === name);
}

module.exports = { parseRef, originSlug, ownerFromClones, clonesOf, clonesNamed };

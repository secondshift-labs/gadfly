'use strict';

// Deterministic overlap between the PRs in one batch. Every edge here is read
// off GitHub metadata, never inferred from the diff — the model writes the
// "why it matters" line for each edge, and a guessed edge would make it
// hallucinate a dependency that does not exist.

const TICKET_RE = /\b([A-Z][A-Z0-9]+)-(\d+)\b/g;

// `KEY-nnn` is also the shape of every standard anyone cites in a PR title —
// UTF-8, SHA-256, RFC-2119 — and treating those as tickets invents a
// shared-ticket edge between PRs that merely mention the same encoding. This
// list is a backstop; the real discriminator is the branch corpus below.
const NEVER_A_PROJECT = new Set(['UTF', 'SHA', 'MD', 'HTTP', 'HTTPS', 'RFC', 'ISO', 'UTC', 'AES', 'RSA', 'TLS', 'SSL', 'IPV', 'BASE', 'GZIP', 'ADR', 'CVE', 'PEP', 'ES', 'X']);

// Learns the live project keys from how open PRs name their branches, where a
// key appears as its own `KEY-nnn` segment. `extra` is a space- or
// comma-separated override for a project that has no open PR yet.
function projectKeysFromBranches(branchNames, extra) {
  const keys = new Set();
  for (const branch of branchNames ?? []) {
    for (const [, project] of (branch ?? '').matchAll(TICKET_RE)) {
      if (!NEVER_A_PROJECT.has(project)) keys.add(project);
    }
  }
  for (const k of (extra ?? '').split(/[\s,]+/).filter(Boolean)) keys.add(k.toUpperCase());
  return keys;
}

// Titles and branch names both carry the key, and either one alone misses
// cases: a branch can be `fix/typo` on a ticketed PR, and a title can say
// "GHI-846" on a branch that does not.
//
// `projects` gates which prefixes count; passing nothing accepts every prefix
// that is not a known standard, which is looser than what `plan` does.
function ticketKeys(pr, projects = null) {
  const keys = new Set();
  for (const text of [pr.title ?? '', pr.headRefName ?? '']) {
    for (const [, project, num] of text.matchAll(TICKET_RE)) {
      if (NEVER_A_PROJECT.has(project)) continue;
      if (projects && !projects.has(project)) continue;
      keys.add(`${project}-${num}`);
    }
  }
  return [...keys].sort();
}

// A head can only be a stack parent when it is a branch of this repo other than
// the default: a fork's `patch-1` or a release PR's `main` shares its name with
// what every other PR is based on, and would become everyone's parent.
function canParent(p) {
  return !p.isCrossRepository && !p.headIsDefault;
}

function byStackHead(openPrs) {
  return new Map(openPrs.filter(canParent).map((p) => [p.headRefName, p]));
}

// A stack edge is an identity, not a heuristic: B sits on A when B's base ref
// IS A's head ref, in the same repo.
function stackEdges(openPrs) {
  const byHead = byStackHead(openPrs);
  const edges = [];
  for (const child of openPrs) {
    const parent = byHead.get(child.baseRefName);
    if (parent && parent.number !== child.number) {
      edges.push({ parent: parent.number, child: child.number });
    }
  }
  return edges;
}

// Walks from a PR down to whatever it ultimately sits on, including PRs that
// are NOT in the batch — a queue can show #803 next to #800 while two
// unrequested PRs sit between them, and an agent told the wrong parent diffs
// against the wrong ref and reports its ancestor's code.
function lineage(number, openPrs) {
  const byNumber = new Map(openPrs.map((p) => [p.number, p]));
  const byHead = byStackHead(openPrs);
  const chain = [];
  const seen = new Set();
  let cur = byNumber.get(number);
  while (cur && !seen.has(cur.number)) {
    seen.add(cur.number);
    chain.unshift({ number: cur.number, head: cur.headRefName, base: cur.baseRefName });
    cur = byHead.get(cur.baseRefName);
  }
  return chain;
}

// Walks UP from a PR to the open PRs built on top of it, transitively — the
// mirror of `lineage`, and the half nothing else surfaces: a child is code
// already sitting on this head, so a signature this review asks to change
// costs every PR above it. Stacks branch, so this is a tree, not a chain.
function descendants(number, openPrs) {
  const root = openPrs.find((p) => p.number === number);
  if (!root || !canParent(root)) return [];
  const childrenOf = (head) => openPrs.filter((p) => p.baseRefName === head && p.number !== number);
  const out = [];
  const seen = new Set([number]);
  const queue = [...childrenOf(root.headRefName)];
  while (queue.length) {
    const cur = queue.shift();
    if (seen.has(cur.number)) continue;
    seen.add(cur.number);
    out.push({ number: cur.number, head: cur.headRefName, base: cur.baseRefName });
    if (canParent(cur)) queue.push(...childrenOf(cur.headRefName));
  }
  return out;
}

// Same project prefix, numbers close together. Weaker than a shared key and
// deliberately kept separate from it: one push can spread across adjacent
// tickets in two repos, with no shared key and no stack edge for any other
// signal here to catch.
function ticketFamily(aKeys, bKeys, window = 4) {
  const hits = [];
  for (const a of aKeys) {
    const [ap, an] = a.split('-');
    for (const b of bKeys) {
      const [bp, bn] = b.split('-');
      if (ap !== bp || a === b) continue;
      if (Math.abs(Number(an) - Number(bn)) <= window) hits.push([a, b]);
    }
  }
  return hits;
}

// Deliberately weaker than `ticketFamily`, and cross-repo only: two halves of
// one feature can sit 99 ticket numbers apart — ABC-340 in one repo calling
// ABC-439 in another — and nothing else here links them. Widening the family
// window to reach that would make every pair of ECO PRs an edge.
//
// A CANDIDATE, not a claim: two PRs in the same project and different repos may
// be one feature or may be unrelated. The reviewer's prompt asks; the graph
// cannot answer.
function crossRepoProject(a, b) {
  if (a.repo === b.repo) return [];
  const prefixes = (keys) => new Set(keys.map((k) => k.split('-')[0]));
  const theirs = prefixes(b.tickets ?? []);
  return [...prefixes(a.tickets ?? [])].filter((p) => theirs.has(p)).sort();
}

// `pr.files` is the PR's own delta (GitHub computes it against the PR's base),
// so an intersection here means both PRs edit the same file — it is not an
// artifact of one containing the other's commits.
function sharedFiles(aFiles, bFiles) {
  const set = new Set(aFiles);
  return bFiles.filter((f) => set.has(f)).sort();
}

// Ticket edges to open PRs that are NOT in the batch, free because `plan`
// already fetches every open PR per repo for the stack lineage. Without them a
// batch of one sees no ticket siblings at all — the context that keeps an agent
// out of a neighbour's code. Nobody is reviewing these: background, not targets.
//
// `shared-files` is deliberately absent: it needs a changed-file list per PR,
// which is one GitHub call per neighbour.
function buildNeighbors(keyed, openPrsByRepo, projects = null, exclude = null) {
  const mine = exclude ?? new Set(keyed.map((pr) => pr.ref));
  const neighbors = new Map(keyed.map((pr) => [pr.ref, []]));

  for (const [repo, open] of Object.entries(openPrsByRepo ?? {})) {
    for (const other of open ?? []) {
      const ref = `${repo}#${other.number}`;
      if (mine.has(ref)) continue;
      const theirs = ticketKeys(other, projects);
      if (!theirs.length) continue;
      const card = { ref, title: other.title ?? null, author: other.author ?? null };
      for (const pr of keyed) {
        const shared = pr.tickets.filter((k) => theirs.includes(k));
        if (shared.length) {
          neighbors.get(pr.ref).push({ kind: 'same-ticket', ...card, tickets: shared });
          // The prompt gets one bullet per neighbour, and a shared key is the
          // stronger reason — a second entry for the same PR spends a bullet
          // restating a weaker version of it.
          continue;
        }
        const family = ticketFamily(pr.tickets, theirs);
        if (family.length) neighbors.get(pr.ref).push({ kind: 'ticket-family', ...card, pairs: family });
      }
    }
  }
  return neighbors;
}

function buildOverlaps(batch, openPrsByRepo, projects = null) {
  const keyed = batch.map((pr) => ({ ...pr, tickets: ticketKeys(pr, projects) }));
  const overlaps = new Map(keyed.map((pr) => [pr.ref, []]));
  const add = (from, edge) => overlaps.get(from).push(edge);

  for (const repo of new Set(keyed.map((p) => p.repo))) {
    for (const { parent, child } of stackEdges(openPrsByRepo[repo] ?? [])) {
      const p = keyed.find((x) => x.repo === repo && x.number === parent);
      const c = keyed.find((x) => x.repo === repo && x.number === child);
      if (p && c) {
        add(c.ref, { kind: 'stack-parent', other: p.ref });
        add(p.ref, { kind: 'stack-child', other: c.ref });
      }
    }
  }

  for (let i = 0; i < keyed.length; i++) {
    for (let j = i + 1; j < keyed.length; j++) {
      const a = keyed[i];
      const b = keyed[j];
      const shared = a.tickets.filter((k) => b.tickets.includes(k));
      if (shared.length) {
        add(a.ref, { kind: 'same-ticket', other: b.ref, tickets: shared });
        add(b.ref, { kind: 'same-ticket', other: a.ref, tickets: shared });
      }
      const family = ticketFamily(a.tickets, b.tickets);
      if (family.length) {
        add(a.ref, { kind: 'ticket-family', other: b.ref, pairs: family });
        add(b.ref, { kind: 'ticket-family', other: a.ref, pairs: family });
      }
      if (a.repo === b.repo) {
        const files = sharedFiles(a.files ?? [], b.files ?? []);
        if (files.length) {
          add(a.ref, { kind: 'shared-files', other: b.ref, files });
          add(b.ref, { kind: 'shared-files', other: a.ref, files });
        }
      }
    }
  }

  // Last, and only where nothing stronger already links the pair: a same-ticket,
  // ticket-family or stack edge already says more than "same project", and a
  // second bullet restating it weakly costs the prompt a line. This bounds the
  // kind, not the count — each counterpart still gets its own bullet.
  for (let i = 0; i < keyed.length; i++) {
    for (let j = i + 1; j < keyed.length; j++) {
      const a = keyed[i];
      const b = keyed[j];
      if (overlaps.get(a.ref).some((e) => e.other === b.ref)) continue;
      const projects = crossRepoProject(a, b);
      if (!projects.length) continue;
      add(a.ref, { kind: 'cross-repo-project', other: b.ref, projects });
      add(b.ref, { kind: 'cross-repo-project', other: a.ref, projects });
    }
  }

  return { keyed, overlaps };
}

// Bottom of a stack first. The reviews are independent, so this is not a
// dependency order — it is the order the reviews are worth reading in, because
// a fundamental problem in the base PR is what decides whether the ones above
// it are worth reading at all.
function stackDepth(pr, openPrsByRepo) {
  return lineage(pr.number, openPrsByRepo[pr.repo] ?? []).length;
}

function assignWaves(batch, openPrsByRepo, max) {
  const ordered = [...batch].sort((a, b) => {
    const d = stackDepth(a, openPrsByRepo) - stackDepth(b, openPrsByRepo);
    return d !== 0 ? d : a.ref.localeCompare(b.ref);
  });
  return ordered.map((pr, i) => ({ ...pr, wave: Math.floor(i / max) + 1 }));
}

module.exports = {
  ticketKeys,
  projectKeysFromBranches,
  stackEdges,
  lineage,
  descendants,
  ticketFamily,
  crossRepoProject,
  sharedFiles,
  buildOverlaps,
  buildNeighbors,
  stackDepth,
  assignWaves,
};

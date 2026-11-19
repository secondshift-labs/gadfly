'use strict';

// Runs `review-batch sweep` and `plan` against a real temporary git repository
// and fake `orca`, `gh`, `loupe` and `pr-queue` on PATH, so the tab, retire and
// subagent-tree housekeeping, and the plan's trust mark, are tested through the
// git, GitHub and Orca calls they make.

const test = require('node:test');
const assert = require('node:assert');
const { mkdtempSync, mkdirSync, writeFileSync, readFileSync, existsSync, chmodSync, utimesSync, rmSync, readdirSync } = require('node:fs');
const { join } = require('node:path');
const { tmpdir } = require('node:os');
const { spawnSync, execFileSync } = require('node:child_process');
const { randomBytes } = require('node:crypto');

const SCRIPT = join(__dirname, '..', 'review-batch');
const HOUR = 3600_000;
const made = [];
test.after(() => { for (const d of made) rmSync(d, { recursive: true, force: true }); });

function git(dir, ...args) {
  return execFileSync('git', ['-C', dir, '-c', 'user.name=t', '-c', 'user.email=t@t', '-c', 'commit.gpgsign=false', ...args], { encoding: 'utf8' }).trim();
}

function fakeBin(dir, name, body) {
  const path = join(dir, name);
  writeFileSync(path, `#!/usr/bin/env node\nconst fs = require('fs');\nconst dir = ${JSON.stringify(dir)};\nconst args = process.argv.slice(2);\n${body}\n`);
  chmodSync(path, 0o755);
  return path;
}

// One repo, `<owner>/widget`, with a review worktree for each PR in `prs`. Each PR
// has `state` (GitHub), `runs` (loupe states of its rounds), an optional
// `extraCommit` on its branch, `worktree: false` for a ref with no worktree, and
// `fork: true` for a head in another repo. `queue` lists the PR numbers pr-queue
// returns. A test that reaches `plan` MUST pass a unique `owner`, because the
// plan file's path is a fixed name in /tmp.
function scenario(prs, { owner = 'acme', queue = [] } = {}) {
  const slug = `${owner}/widget`;
  const root = mkdtempSync(join(tmpdir(), 'retire-sweep-'));
  made.push(root);
  const bin = join(root, 'bin');
  const repo = join(root, 'widget');
  const ws = join(root, 'ws');
  mkdirSync(bin);
  mkdirSync(ws);
  execFileSync('git', ['init', '-q', '-b', 'main', repo]);
  git(repo, 'remote', 'add', 'origin', `git@github.com:${slug}.git`);
  writeFileSync(join(repo, 'f'), 'base\n');
  git(repo, 'add', '-A');
  git(repo, 'commit', '-q', '-m', 'base');

  const old = (Date.now() - 2 * HOUR) / 1000;
  const rows = [];
  const runs = [];
  const states = {};
  for (const [n, pr] of Object.entries(prs)) {
    states[n] = pr.state;
    for (const [i, st] of (pr.runs ?? []).entries()) runs.push({ ref: `${slug}#${n}@${i + 1}`, state: st });
    git(repo, 'checkout', '-q', '-b', `pr${n}`, 'main');
    writeFileSync(join(repo, `pr${n}`), `${n}\n`);
    git(repo, 'add', '-A');
    git(repo, 'commit', '-q', '-m', `pr ${n}`);
    git(repo, 'update-ref', `refs/review-batch/pr${n}`, 'HEAD');
    git(repo, 'checkout', '-q', 'main');
    git(repo, 'branch', '-q', '-D', `pr${n}`);
    if (pr.worktree === false) continue;
    const path = join(ws, `review-wi-${n}`);
    if (pr.detached) git(repo, 'worktree', 'add', '-q', '--detach', path, `refs/review-batch/pr${n}`);
    else git(repo, 'worktree', 'add', '-q', '-b', `t/review-wi-${n}`, path, `refs/review-batch/pr${n}`);
    if (pr.extraCommit) {
      writeFileSync(join(path, 'local'), 'mine\n');
      git(path, 'add', '-A');
      git(path, 'commit', '-q', '-m', 'local work');
    }
    const gitDir = git(path, 'rev-parse', '--absolute-git-dir');
    for (const p of [path, join(gitDir, 'index'), join(gitDir, 'HEAD')]) utimesSync(p, old, old);
    rows.push({
      worktreeId: `r1::${path}`, repoId: 'r1', path,
      agents: [{ paneKey: `tab${n}:leaf${n}`, state: pr.agentState ?? 'done', interrupted: false, stateStartedAt: Date.now() - 2 * HOUR }],
    });
  }
  writeFileSync(join(root, 'rows.json'), JSON.stringify(rows));
  writeFileSync(join(root, 'runs.json'), JSON.stringify(runs));
  writeFileSync(join(root, 'states.json'), JSON.stringify(states));

  fakeBin(bin, 'orca', `
const root = ${JSON.stringify(root)};
const ok = (result) => process.stdout.write(JSON.stringify({ ok: true, result }));
fs.appendFileSync(root + '/orca.log', args.join(' ') + '\\n');
const rows = JSON.parse(fs.readFileSync(root + '/rows.json', 'utf8'));
if (args[0] === 'repo' && args[1] === 'list') ok({ repos: [{ id: 'r1', path: ${JSON.stringify(repo)} }] });
else if (args[0] === 'worktree' && args[1] === 'ps') ok({ worktrees: rows, truncated: false });
else if (args[0] === 'worktree' && args[1] === 'list') ok({ worktrees: [] });
else if (args[0] === 'worktree' && args[1] === 'rm') {
  const id = args[args.indexOf('--worktree') + 1].slice(3);
  const row = rows.find((r) => r.worktreeId === id);
  require('child_process').execFileSync('git', ['-C', ${JSON.stringify(repo)}, 'worktree', 'remove', '--force', row.path]);
  ok({});
} else if (args[0] === 'terminal' && args[1] === 'list') {
  const id = args[args.indexOf('--worktree') + 1].slice(3);
  const row = rows.find((r) => r.worktreeId === id);
  ok({ terminals: row.agents.map((a, i) => ({ handle: 'term-' + a.paneKey, tabId: a.paneKey.split(':')[0], leafId: a.paneKey.split(':')[1], orphaned: false })) });
} else if (args[0] === 'terminal' && args[1] === 'close') ok({});
else process.stdout.write(JSON.stringify({ ok: false, error: { message: 'unexpected ' + args.join(' ') } }));
`);
  const prsJson = JSON.stringify(prs);
  fakeBin(bin, 'gh', `
const states = JSON.parse(fs.readFileSync(${JSON.stringify(join(root, 'states.json'))}, 'utf8'));
const prs = ${prsJson};
const slug = ${JSON.stringify(slug)};
const out = (v) => process.stdout.write((typeof v === 'string' ? v : JSON.stringify(v)) + '\\n');
const pull = /^repos\\/[^/]+\\/[^/]+\\/pulls\\/(\\d+)(\\/\\w+)?$/.exec(args[1] ?? '');
if (args[0] === 'pr' && args[1] === 'view' && args.includes('--jq')) out(states[args[2]]);
else if (args[0] === 'pr' && args[1] === 'view') {
  out({ number: Number(args[2]), title: 'pr ' + args[2], author: { login: 'dev' }, headRefName: 'pr' + args[2], baseRefName: 'main',
    headRefOid: '0'.repeat(40), additions: 1, deletions: 0, changedFiles: 1, isDraft: false, url: 'https://github.com/' + slug + '/pull/' + args[2] });
} else if (args[0] === 'pr' && args[1] === 'list') {
  out(Object.entries(prs).filter(([, p]) => p.state === 'OPEN').map(([n, p]) => ({ number: Number(n), headRefName: 'pr' + n, baseRefName: 'main',
    title: 'pr ' + n, author: { login: 'dev' }, isDraft: false, isCrossRepository: Boolean(p.fork) })));
} else if (args[0] === 'repo' && args[1] === 'view' && args[2] === slug) out('main');
else if (args[0] === 'api' && args[1] === 'user') out('me');
else if (args[0] === 'api' && pull && !pull[2]) {
  const p = prs[pull[1]] ?? {};
  out({ head: { repo: { full_name: p.fork ? 'outsider/widget' : slug } }, base: { repo: { full_name: slug } }, author_association: p.fork ? 'NONE' : 'MEMBER' });
} else if (args[0] === 'api' && pull && pull[2] === '/files') out('f');
else if (args[0] === 'api' && pull && pull[2] === '/reviews') out('');
else { process.stderr.write('unexpected gh ' + args.join(' ')); process.exit(1); }
`);
  fakeBin(bin, 'loupe', `
const runs = JSON.parse(fs.readFileSync(${JSON.stringify(join(root, 'runs.json'))}, 'utf8'));
if (fs.existsSync(${JSON.stringify(join(root, 'loupe-fails'))})) { process.stdout.write(JSON.stringify({ runs: [] })); process.exit(1); }
if (args[0] === 'list') process.stdout.write(JSON.stringify({ runs }));
else { process.stderr.write('unexpected loupe ' + args.join(' ')); process.exit(1); }
`);
  const reviews = queue.map((n) => ({ repo: slug, number: n, bucket: 'never_reviewed', assignment: 'direct' }));
  const queueBin = fakeBin(bin, 'pr-queue', `process.stdout.write(${JSON.stringify(JSON.stringify({ reviews }))});`);
  return { root, bin, repo, ws, queue: queueBin, slug };
}

function sweep(s, ...flags) {
  return batch(s, 'sweep', ...flags);
}

function batch(s, verb, ...args) {
  const env = { ...process.env, PATH: `${s.bin}:${process.env.PATH}`, XDG_STATE_HOME: join(s.root, 'state'), PR_QUEUE_BIN: s.queue };
  for (const k of ['GIT_DIR', 'GIT_INDEX_FILE', 'GIT_WORK_TREE', 'GIT_PREFIX', 'GADFLY_OVERLAY']) delete env[k];
  const r = spawnSync(process.execPath, [SCRIPT, verb, ...args], { encoding: 'utf8', env, cwd: s.root });
  const orcaLog = existsSync(join(s.root, 'orca.log')) ? readFileSync(join(s.root, 'orca.log'), 'utf8') : '';
  return { ...r, orcaLog };
}

const refExists = (s, ref) => spawnSync('git', ['-C', s.repo, 'rev-parse', '-q', '--verify', ref]).status === 0;

test('a merged PR\'s published review loses its worktree, folder, branch and ref', () => {
  const s = scenario({ 7: { state: 'MERGED', runs: ['published'] } });
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.match(r.stdout, /## Retired merged or closed reviews — 3 removed, 0 kept/);
  assert.ok(!existsSync(join(s.ws, 'review-wi-7')));
  assert.ok(!refExists(s, 'refs/heads/t/review-wi-7'));
  assert.ok(!refExists(s, 'refs/review-batch/pr7'));
  assert.match(r.orcaLog, /worktree rm --worktree id:r1::.*review-wi-7 --force/);
});

test('a dry run reports the retirement and removes nothing', () => {
  const s = scenario({ 7: { state: 'MERGED', runs: ['published'] } });
  const r = sweep(s, '--dry-run');
  assert.strictEqual(r.status, 0, r.stderr);
  assert.match(r.stdout, /3 would be removed/);
  assert.ok(existsSync(join(s.ws, 'review-wi-7')));
  assert.ok(refExists(s, 'refs/heads/t/review-wi-7'));
  assert.ok(refExists(s, 'refs/review-batch/pr7'));
  assert.doesNotMatch(r.orcaLog, /worktree rm|terminal close/);
});

test('a merged PR with an unpublished round keeps everything', () => {
  const s = scenario({ 7: { state: 'MERGED', runs: ['published', 'ready'] } });
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.match(r.stdout, /kept acme\/widget#7 worktree .*review-wi-7 — an unpublished loupe round/);
  assert.ok(existsSync(join(s.ws, 'review-wi-7')));
  assert.ok(refExists(s, 'refs/review-batch/pr7'));
});

test('an open PR\'s published review has its tab closed and keeps its worktree', () => {
  const s = scenario({ 7: { state: 'OPEN', runs: ['published'] } });
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.match(r.stdout, /## Closed finished review tabs — 1 closed, 0 kept/);
  assert.match(r.orcaLog, /terminal close --terminal term-tab7:leaf7 --tab/);
  assert.ok(existsSync(join(s.ws, 'review-wi-7')));
  assert.doesNotMatch(r.stdout, /Retired/);
});

test('a working agent keeps its tab open', () => {
  const s = scenario({ 7: { state: 'OPEN', runs: ['published'], agentState: 'working' } });
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.match(r.stdout, /kept acme\/widget#7 review tab \(review-wi-7\) — the agent is working/);
  assert.doesNotMatch(r.orcaLog, /terminal close/);
});

test('a branch with a local commit is kept when its worktree goes', () => {
  const s = scenario({ 7: { state: 'CLOSED', runs: ['published'], extraCommit: true } });
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.ok(!existsSync(join(s.ws, 'review-wi-7')));
  assert.ok(refExists(s, 'refs/heads/t/review-wi-7'));
  assert.match(r.stdout, /kept branch t\/review-wi-7 .* holds commits found on no other ref/);
  assert.ok(!refExists(s, 'refs/review-batch/pr7'));
});

test('a leftover ref goes when its PR is closed and stays while it is open', () => {
  const s = scenario({ 9: { state: 'CLOSED', worktree: false }, 10: { state: 'OPEN', worktree: false } });
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.ok(!refExists(s, 'refs/review-batch/pr9'));
  assert.ok(refExists(s, 'refs/review-batch/pr10'));
  assert.match(r.stdout, /kept ref refs\/review-batch\/pr10 .* — the PR is open/);
});

test('a failing loupe keeps the review, even when it prints an empty run list', () => {
  const s = scenario({ 7: { state: 'MERGED', runs: ['published'] } });
  writeFileSync(join(s.root, 'loupe-fails'), '');
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.match(r.stdout, /kept acme\/widget#7 worktree .* — loupe list failed/);
  assert.ok(existsSync(join(s.ws, 'review-wi-7')));
});

test('a sweep without loupe on PATH keeps the review', () => {
  const s = scenario({ 7: { state: 'MERGED', runs: ['published'] } });
  require('node:fs').unlinkSync(join(s.bin, 'loupe'));
  const env = { ...process.env, PATH: `${s.bin}:${require('node:path').dirname(process.execPath)}:/usr/bin:/bin`, XDG_STATE_HOME: join(s.root, 'state'), PR_QUEUE_BIN: s.queue };
  for (const k of ['GIT_DIR', 'GIT_INDEX_FILE', 'GIT_WORK_TREE', 'GIT_PREFIX']) delete env[k];
  const r = spawnSync(process.execPath, [SCRIPT, 'sweep'], { encoding: 'utf8', env });
  assert.strictEqual(r.status, 0, r.stderr);
  assert.match(r.stdout, /kept acme\/widget#7 worktree .* — loupe is not on PATH/);
  assert.ok(existsSync(join(s.ws, 'review-wi-7')));
});

test('a detached review worktree with a local commit is kept', () => {
  const s = scenario({ 7: { state: 'MERGED', runs: ['published'], detached: true, extraCommit: true } });
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.match(r.stdout, /kept acme\/widget#7 worktree .* holds commits found on no other ref/);
  assert.ok(existsSync(join(s.ws, 'review-wi-7')));
});

test('a detached review worktree at the PR head is removed', () => {
  const s = scenario({ 7: { state: 'MERGED', runs: ['published'], detached: true } });
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.ok(!existsSync(join(s.ws, 'review-wi-7')));
  assert.ok(!refExists(s, 'refs/review-batch/pr7'));
});

test('another review ref does not protect a branch, since the sweep may delete it', () => {
  const s = scenario({ 7: { state: 'CLOSED', runs: ['published'], extraCommit: true }, 8: { state: 'CLOSED', worktree: false } });
  git(s.repo, 'update-ref', 'refs/review-batch/pr8', 'refs/heads/t/review-wi-7');
  const r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.ok(!refExists(s, 'refs/review-batch/pr8'));
  assert.ok(refExists(s, 'refs/heads/t/review-wi-7'));
  assert.match(r.stdout, /kept branch t\/review-wi-7 .* holds commits found on no other ref/);
});

test('a leftover ref is kept while loupe fails or its PR has an unpublished round', () => {
  const s = scenario({ 9: { state: 'CLOSED', worktree: false, runs: ['ready'] }, 11: { state: 'CLOSED', worktree: false } });
  let r = sweep(s);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.ok(refExists(s, 'refs/review-batch/pr9'));
  assert.ok(!refExists(s, 'refs/review-batch/pr11'));
  git(s.repo, 'update-ref', 'refs/review-batch/pr11', 'main');
  writeFileSync(join(s.root, 'loupe-fails'), '');
  r = sweep(s);
  assert.ok(refExists(s, 'refs/review-batch/pr11'));
  assert.match(r.stdout, /kept ref refs\/review-batch\/pr11 .* — loupe list failed/);
});

const uniqueOwner = () => `acme${randomBytes(4).toString('hex')}`;

// `plan` writes to a fixed /tmp path, so each test removes the plans its owner made.
function removePlans(t, owner) {
  t.after(() => {
    for (const f of readdirSync('/tmp').filter((n) => /^review-batch-plan-\w+\.json$/.test(n))) {
      const path = join('/tmp', f);
      try { if (readFileSync(path, 'utf8').includes(`${owner}/widget`)) rmSync(path, { force: true }); } catch {}
    }
  });
}

// A leftover subagent tree, `agent-<hex>`, detached and idle for two hours. With
// `extraCommit` its HEAD holds a commit that no ref carries.
function subagentTree(s, name, { extraCommit = false } = {}) {
  const path = join(s.ws, name);
  git(s.repo, 'worktree', 'add', '-q', '--detach', path, 'main');
  if (extraCommit) {
    writeFileSync(join(path, 'scratch'), 'lost\n');
    git(path, 'add', '-A');
    git(path, 'commit', '-q', '-m', 'only here');
  }
  const old = (Date.now() - 2 * HOUR) / 1000;
  const gitDir = git(path, 'rev-parse', '--absolute-git-dir');
  for (const p of [path, join(gitDir, 'index'), join(gitDir, 'HEAD')]) utimesSync(p, old, old);
  return path;
}

test('the plan marks a same-repo member\'s PR trusted and a fork\'s PR untrusted', (t) => {
  const owner = uniqueOwner();
  removePlans(t, owner);
  const s = scenario({ 7: { state: 'OPEN', worktree: false }, 8: { state: 'OPEN', worktree: false, fork: true } }, { owner });
  const r = batch(s, 'plan', `${owner}/widget#7`, `${owner}/widget#8`, '--review-cmd', '/code-review');
  assert.strictEqual(r.status, 0, r.stderr);
  const planned = JSON.parse(readFileSync(r.stdout.trim(), 'utf8'));
  const byNumber = Object.fromEntries(planned.launch.map((p) => [p.number, p]));
  assert.strictEqual(byNumber[7].trusted, true);
  assert.strictEqual(byNumber[8].trusted, false);
  assert.strictEqual(byNumber[8].trustReason, 'fork');
});

test('a sweep removes an idle subagent tree whose HEAD is on a ref, and keeps one whose HEAD is not', (t) => {
  const owner = uniqueOwner();
  removePlans(t, owner);
  const s = scenario({ 7: { state: 'OPEN', worktree: false } }, { owner, queue: [7] });
  const reachable = subagentTree(s, 'agent-a1');
  const lost = subagentTree(s, 'agent-b2', { extraCommit: true });
  const r = sweep(s, '--review-cmd', '/code-review');
  assert.strictEqual(r.status, 0, r.stderr);
  assert.ok(!existsSync(reachable), r.stdout);
  assert.ok(existsSync(lost), r.stdout);
  assert.match(r.stdout, /agent-b2 — HEAD is on no other ref/);
});

test('a review agent waiting or blocked in the repo keeps an idle subagent tree, as a working one does', (t) => {
  for (const agentState of ['working', 'waiting', 'blocked']) {
    const owner = uniqueOwner();
    removePlans(t, owner);
    const s = scenario({ 7: { state: 'OPEN', runs: ['published'], agentState } }, { owner, queue: [7] });
    const tree = subagentTree(s, 'agent-c3');
    const r = sweep(s, '--review-cmd', '/code-review');
    assert.strictEqual(r.status, 0, r.stderr);
    assert.ok(existsSync(tree), `${agentState}: ${r.stdout}`);
    assert.match(r.stdout, /agent-c3 — a review agent is working in this repo \(review-wi-7\)/, agentState);
  }
});

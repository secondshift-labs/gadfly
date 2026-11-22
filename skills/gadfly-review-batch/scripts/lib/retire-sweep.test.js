'use strict';

// Runs `review-batch sweep` with an empty queue against a real temporary git
// repository and fake `orca`, `gh`, `loupe` and `gadfly` on PATH, so the tab
// and retire housekeeping is tested through the git and Orca calls it makes.

const test = require('node:test');
const assert = require('node:assert');
const { mkdtempSync, mkdirSync, writeFileSync, readFileSync, existsSync, chmodSync, utimesSync } = require('node:fs');
const { join } = require('node:path');
const { tmpdir } = require('node:os');
const { spawnSync, execFileSync } = require('node:child_process');

const SCRIPT = join(__dirname, '..', 'review-batch');
const HOUR = 3600_000;

function git(dir, ...args) {
  return execFileSync('git', ['-C', dir, '-c', 'user.name=t', '-c', 'user.email=t@t', '-c', 'commit.gpgsign=false', ...args], { encoding: 'utf8' }).trim();
}

function fakeBin(dir, name, body) {
  const path = join(dir, name);
  writeFileSync(path, `#!/usr/bin/env node\nconst fs = require('fs');\nconst dir = ${JSON.stringify(dir)};\nconst args = process.argv.slice(2);\n${body}\n`);
  chmodSync(path, 0o755);
  return path;
}

// One repo, `acme/widget`, with a review worktree for each PR in `prs`. Each PR
// has `state` (GitHub), `runs` (loupe states of its rounds), an optional
// `extraCommit` on its branch, and `worktree: false` for a ref with no worktree.
function scenario(prs) {
  const root = mkdtempSync(join(tmpdir(), 'retire-sweep-'));
  const bin = join(root, 'bin');
  const repo = join(root, 'widget');
  const ws = join(root, 'ws');
  mkdirSync(bin);
  mkdirSync(ws);
  execFileSync('git', ['init', '-q', '-b', 'main', repo]);
  git(repo, 'remote', 'add', 'origin', 'git@github.com:acme/widget.git');
  writeFileSync(join(repo, 'f'), 'base\n');
  git(repo, 'add', '-A');
  git(repo, 'commit', '-q', '-m', 'base');

  const old = (Date.now() - 2 * HOUR) / 1000;
  const rows = [];
  const runs = [];
  const states = {};
  for (const [n, pr] of Object.entries(prs)) {
    states[n] = pr.state;
    for (const [i, st] of (pr.runs ?? []).entries()) runs.push({ ref: `acme/widget#${n}@${i + 1}`, state: st });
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
  fakeBin(bin, 'gh', `
const states = JSON.parse(fs.readFileSync(${JSON.stringify(join(root, 'states.json'))}, 'utf8'));
if (args[0] === 'pr' && args[1] === 'view') process.stdout.write(states[args[2]] + '\\n');
else { process.stderr.write('unexpected gh ' + args.join(' ')); process.exit(1); }
`);
  fakeBin(bin, 'loupe', `
const runs = JSON.parse(fs.readFileSync(${JSON.stringify(join(root, 'runs.json'))}, 'utf8'));
if (fs.existsSync(${JSON.stringify(join(root, 'loupe-fails'))})) { process.stdout.write(JSON.stringify({ runs: [] })); process.exit(1); }
if (args[0] === 'list') process.stdout.write(JSON.stringify({ runs }));
else { process.stderr.write('unexpected loupe ' + args.join(' ')); process.exit(1); }
`);
  // The queue is gadfly's. It is empty unless a test writes `queue.json`, and it fails when `queue-fails` exists.
  fakeBin(bin, 'gadfly', `
if (args.join(' ') !== 'queue requested --format json') { process.stderr.write('unexpected gadfly ' + args.join(' ')); process.exit(2); }
if (fs.existsSync(${JSON.stringify(join(root, 'queue-fails'))})) { process.stderr.write('pr-queue: no organizations are set\\n'); process.exit(1); }
const queue = ${JSON.stringify(join(root, 'queue.json'))};
process.stdout.write(fs.existsSync(queue) ? fs.readFileSync(queue, 'utf8') : JSON.stringify({ reviews: [] }));
`);
  return { root, bin, repo, ws };
}

function sweep(s, ...flags) {
  const env = { ...process.env, PATH: `${s.bin}:${process.env.PATH}`, XDG_STATE_HOME: join(s.root, 'state') };
  for (const k of ['GIT_DIR', 'GIT_INDEX_FILE', 'GIT_WORK_TREE', 'GIT_PREFIX', 'PR_QUEUE_BIN']) delete env[k];
  const r = spawnSync(process.execPath, [SCRIPT, 'sweep', ...flags], { encoding: 'utf8', env });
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
  const env = { ...process.env, PATH: `${s.bin}:${require('node:path').dirname(process.execPath)}:/usr/bin:/bin`, XDG_STATE_HOME: join(s.root, 'state') };
  for (const k of ['GIT_DIR', 'GIT_INDEX_FILE', 'GIT_WORK_TREE', 'GIT_PREFIX', 'PR_QUEUE_BIN']) delete env[k];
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

// The sweep reads the queue from the gadfly binary. It once started the program
// that PR_QUEUE_BIN named, which was a path into the plugin's folder.

test('a sweep does not start the program that PR_QUEUE_BIN names', () => {
  const s = scenario({});
  const ran = join(s.root, 'old-queue-ran');
  const old = fakeBin(s.bin, 'pr-queue', `fs.writeFileSync(${JSON.stringify(ran)}, 'ran'); process.stdout.write(JSON.stringify({ reviews: [] }));`);
  const env = { ...process.env, PATH: `${s.bin}:${process.env.PATH}`, XDG_STATE_HOME: join(s.root, 'state'), PR_QUEUE_BIN: old };
  for (const k of ['GIT_DIR', 'GIT_INDEX_FILE', 'GIT_WORK_TREE', 'GIT_PREFIX']) delete env[k];
  const r = spawnSync(process.execPath, [SCRIPT, 'sweep'], { encoding: 'utf8', env });
  assert.strictEqual(r.status, 0, r.stderr);
  assert.ok(!existsSync(ran), 'the program that PR_QUEUE_BIN names was started');
});

test('a sweep stops with gadfly\'s own line when the queue fails', () => {
  const s = scenario({});
  writeFileSync(join(s.root, 'queue-fails'), '');
  const r = sweep(s);
  assert.notStrictEqual(r.status, 0);
  assert.match(r.stderr, /gadfly queue failed: pr-queue: no organizations are set/);
  assert.strictEqual(r.stdout, '');
});

test('a sweep with no gadfly on PATH stops with the command that installs it', () => {
  const s = scenario({});
  require('node:fs').unlinkSync(join(s.bin, 'gadfly'));
  const env = { ...process.env, PATH: `${s.bin}:${require('node:path').dirname(process.execPath)}:/usr/bin:/bin`, XDG_STATE_HOME: join(s.root, 'state') };
  for (const k of ['GIT_DIR', 'GIT_INDEX_FILE', 'GIT_WORK_TREE', 'GIT_PREFIX', 'PR_QUEUE_BIN']) delete env[k];
  const r = spawnSync(process.execPath, [SCRIPT, 'sweep'], { encoding: 'utf8', env });
  assert.notStrictEqual(r.status, 0);
  assert.match(r.stderr, /gadfly is not on PATH, and the sweep reads the queue from it — install it: gh release download --repo github\.com\/secondshift-labs\/gadfly --pattern install\.sh --output - \| sh/);
});

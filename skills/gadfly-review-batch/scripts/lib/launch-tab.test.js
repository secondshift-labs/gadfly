'use strict';

// Runs `launch-tab` with a fake `orca` on PATH, so the fetch plan, the parent a
// review nests under, and an untrusted agent's git hooks are tested without Orca
// or a network.

const test = require('node:test');
const assert = require('node:assert');
const { mkdtempSync, mkdirSync, writeFileSync, readFileSync, existsSync, chmodSync, rmSync } = require('node:fs');
const { join } = require('node:path');
const { tmpdir } = require('node:os');
const { spawnSync, execFileSync } = require('node:child_process');

const SCRIPT = join(__dirname, '..', 'launch-tab');
const made = [];
test.after(() => { for (const d of made) rmSync(d, { recursive: true, force: true }); });

// `current` is what `orca worktree current --json` prints, and `setup` the repo's
// setup script that `orca repo show --json` reports. The `hang` call, as
// `<verb> <noun>`, never answers.
function dryRun(current, extra = [], setup = 'pnpm install', { hang = null, env = {} } = {}) {
  const root = mkdtempSync(join(tmpdir(), 'launch-tab-'));
  made.push(root);
  const bin = join(root, 'bin');
  const repo = join(root, 'widget');
  mkdirSync(bin);
  mkdirSync(join(repo, '.git'), { recursive: true });
  const prompt = join(root, 'wi-7.md');
  writeFileSync(prompt, 'review\n');
  const repoShow = { ok: true, result: { repo: { hookSettings: { scripts: { setup } } } } };
  writeFileSync(join(bin, 'orca'), `#!/bin/sh\n[ "$1 $2" = "${hang}" ] && sleep 30\nif [ "$1 $2" = "repo show" ]; then\ncat <<'EOF'\n${JSON.stringify(repoShow)}\nEOF\nelse\ncat <<'EOF'\n${JSON.stringify(current)}\nEOF\nfi\n`);
  chmodSync(join(bin, 'orca'), 0o755);
  const r = spawnSync(SCRIPT, [
    '--repo-root', repo, '--repo-id', 'r1', '--worktree-name', 'review-wi-7', '--pr', '7',
    '--base', 'feat', '--ref', 'acme/widget#7', '--wave', '1', '--prompt-file', prompt,
    '--tab-label', 'wi#7', ...extra, '--dry-run',
  ], { encoding: 'utf8', timeout: 20_000, env: { ...process.env, PATH: `${bin}:${process.env.PATH}`, ...env } });
  return { ...r, repo };
}

const outside = { ok: false, error: { code: 'selector_not_found', message: 'No Orca workspace contains the current directory' } };

test('a stacked PR fetches the PRs above it and the stack\'s bottom base', () => {
  const r = dryRun(outside, ['--stack-pr', '8', '--stack-pr', '9', '--stack-base', 'main']);
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /would fetch pull\/7\/head and origin\/feat, stack PRs 8,9 and origin\/main,/);
  assert.notEqual(dryRun(outside, ['--stack-pr', 'x']).status, 0, 'a stack PR that is not a number is refused');
});

test('a review nests under the dispatching session\'s worktree, even in another repo', () => {
  const r = dryRun({ ok: true, result: { worktree: { id: 'r2::/ws/other/batch-task' } } });
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /nested under id:r2::\/ws\/other\/batch-task$/m);
});

test('outside an Orca worktree, a review nests under its repo\'s main worktree', () => {
  const r = dryRun(outside);
  assert.equal(r.status, 0, r.stderr);
  assert.ok(r.stdout.includes(`nested under id:r1::${r.repo}\n`), r.stdout);
});

test('a dispatcher that is itself a review worktree is not used as the parent', () => {
  const r = dryRun({ ok: true, result: { worktree: { id: 'r2::/ws/other/review-ot-3' } } });
  assert.equal(r.status, 0, r.stderr);
  assert.ok(r.stdout.includes(`nested under id:r1::${r.repo}\n`), r.stdout);
});

test('any other Orca refusal stops the launch, so a wave cannot split across parents', () => {
  const r = dryRun({ ok: false, error: { code: 'runtime_unavailable', message: 'Orca is not running' } });
  assert.notEqual(r.status, 0);
  assert.match(r.stderr, /orca worktree current failed: Orca is not running/);
});

test('an untrusted PR skips the repo setup and starts claude without project settings', () => {
  const r = dryRun(outside, ['--untrusted']);
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /untrusted PR: would skip the repo setup/);
  assert.match(r.stdout, /claude --setting-sources user /);
});

test('a trusted PR runs the repo setup and claude with its usual settings', () => {
  const r = dryRun(outside);
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /running the repo setup, then: (env \S+ )*claude "/);
  assert.doesNotMatch(r.stdout, /setting-sources/);
});

test('a repo with no setup script says so', () => {
  const r = dryRun(outside, [], '');
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /with no repo setup, running: /);
});

test('an untrusted PR\'s worktree is created at its base, so a checkout hook runs only base code', () => {
  const untrusted = dryRun(outside, ['--untrusted']);
  assert.equal(untrusted.status, 0, untrusted.stderr);
  assert.match(untrusted.stdout, /ensure Orca worktree 'review-wi-7' in repo r1 at origin\/feat, then reset to pull\/7\/head with git hooks off/);
  assert.match(untrusted.stdout, /mark its mise config untrusted/);
  const trusted = dryRun(outside);
  assert.match(trusted.stdout, /ensure Orca worktree 'review-wi-7' in repo r1 at pull\/7\/head,/);
});

function git(dir, ...args) {
  return execFileSync('git', ['-C', dir, '-c', 'user.name=t', '-c', 'user.email=t@t', '-c', 'commit.gpgsign=false', ...args], { encoding: 'utf8' }).trim();
}

// A real launch, not a dry run: an `origin` whose PR 7 head adds a
// post-checkout hook under `.githooks`, a clone whose config points
// `core.hooksPath` there, and a fake `orca` that makes the worktree with git
// and records the terminal's command. `env` adds variables to the launch.
function realLaunch(extra = [], env = {}) {
  const root = mkdtempSync(join(tmpdir(), 'launch-tab-'));
  made.push(root);
  const bin = join(root, 'bin');
  mkdirSync(bin);
  const origin = join(root, 'origin');
  execFileSync('git', ['init', '-q', '-b', 'feat', origin]);
  writeFileSync(join(origin, 'f'), 'base\n');
  git(origin, 'add', '-A');
  git(origin, 'commit', '-q', '-m', 'base');
  mkdirSync(join(origin, '.githooks'));
  writeFileSync(join(origin, '.githooks', 'post-checkout'), `#!/bin/sh\ntouch ${JSON.stringify(join(root, 'hook-ran'))}\n`);
  chmodSync(join(origin, '.githooks', 'post-checkout'), 0o755);
  git(origin, 'add', '-A');
  git(origin, 'commit', '-q', '-m', 'pr 7');
  git(origin, 'update-ref', 'refs/pull/7/head', 'HEAD');
  git(origin, 'reset', '-q', '--hard', 'HEAD~1');
  const repo = join(root, 'widget');
  execFileSync('git', ['clone', '-q', origin, repo]);
  git(repo, 'config', 'core.hooksPath', '.githooks');
  const prompt = join(root, 'wi-7.md');
  writeFileSync(prompt, 'review\n');
  writeFileSync(join(bin, 'orca'), `#!/usr/bin/env node
const fs = require('fs');
const { execFileSync } = require('child_process');
const args = process.argv.slice(2);
const opt = (k) => args[args.indexOf(k) + 1];
const ok = (result) => process.stdout.write(JSON.stringify({ ok: true, result }));
const verb = args[0] + ' ' + args[1];
if (verb === 'worktree current') process.stdout.write(JSON.stringify({ ok: false, error: { code: 'selector_not_found', message: 'outside' } }));
else if (verb === 'repo show') ok({ repo: { path: ${JSON.stringify(repo)}, hookSettings: { scripts: { setup: 'touch setup-ran' } } } });
else if (verb === 'worktree list') ok({ worktrees: [] });
else if (verb === 'worktree create') {
  const path = ${JSON.stringify(join(root, 'ws'))} + '/' + opt('--name');
  execFileSync('git', ['-C', ${JSON.stringify(repo)}, 'worktree', 'add', '-q', '-b', opt('--name'), path, opt('--base-branch')]);
  ok({ worktree: { id: 'r1::' + path, path } });
} else if (verb === 'terminal list') ok({ terminals: [] });
else if (verb === 'worktree set') ok({});
else if (verb === 'terminal create') { fs.writeFileSync(${JSON.stringify(join(root, 'command'))}, opt('--command')); ok({ terminal: { handle: 'h1' } }); }
else if (verb === 'terminal show') ok({ terminal: { tabId: 't1', leafId: 'l1' } });
else { process.stdout.write(JSON.stringify({ ok: false, error: { message: 'unexpected ' + args.join(' ') } })); }
`);
  chmodSync(join(bin, 'orca'), 0o755);
  // The fake mise keeps the launch off the real trust list.
  writeFileSync(join(bin, 'mise'), '#!/bin/sh\nexit 0\n');
  chmodSync(join(bin, 'mise'), 0o755);
  // The fake claude does what a reviewer does first: it checks out a commit.
  writeFileSync(join(bin, 'claude'), '#!/bin/sh\ngit checkout -q --detach HEAD\n');
  chmodSync(join(bin, 'claude'), 0o755);
  const runEnv = { ...process.env, PATH: `${bin}:${process.env.PATH}`, ...env };
  for (const k of ['GIT_DIR', 'GIT_INDEX_FILE', 'GIT_WORK_TREE', 'GIT_PREFIX', 'GIT_CONFIG_COUNT', 'LOUPE_HOME', 'XDG_DATA_HOME']) delete runEnv[k];
  const r = spawnSync(SCRIPT, [
    '--repo-root', repo, '--repo-id', 'r1', '--worktree-name', 'review-wi-7', '--pr', '7',
    '--base', 'feat', '--ref', 'acme/widget#7', '--wave', '1', '--prompt-file', prompt,
    '--tab-label', 'wi#7', ...extra,
  ], { encoding: 'utf8', env: runEnv });
  const line = r.status === 0 ? JSON.parse(r.stdout.trim().split('\n').pop()) : null;
  const command = existsSync(join(root, 'command')) ? readFileSync(join(root, 'command'), 'utf8') : null;
  // Runs the recorded command as the agent's terminal would, from its worktree.
  const runAgent = () => spawnSync('zsh', ['-c', command], { cwd: line.worktree, encoding: 'utf8', env: runEnv });
  return { ...r, root, line, command, runAgent, hookRan: () => existsSync(join(root, 'hook-ran')) };
}

test('an untrusted review\'s agent runs with git hooks off, so its own checkout runs no PR hook', () => {
  const r = realLaunch(['--untrusted']);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.ok(!r.hookRan(), 'launch-tab itself ran the PR hook');
  assert.match(r.command, /GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=\/dev\/null .*claude --setting-sources user /);
  const agent = r.runAgent();
  assert.strictEqual(agent.status, 0, agent.stderr);
  assert.ok(!r.hookRan(), 'the agent\'s checkout ran the PR hook');
});

test('a trusted review\'s agent keeps the repo\'s hooks', () => {
  const r = realLaunch();
  assert.strictEqual(r.status, 0, r.stderr);
  assert.doesNotMatch(r.command, /GIT_CONFIG/);
});

test('a hung Orca call dies within the Orca timeout and names the call', () => {
  for (const hang of ['worktree current', 'repo show']) {
    const started = Date.now();
    const r = dryRun(outside, [], 'pnpm install', { hang, env: { REVIEW_BATCH_ORCA_TIMEOUT_S: '0.5' } });
    assert.notEqual(r.status, 0, hang);
    assert.match(r.stderr, new RegExp(`orca ${hang} did not answer within 0.5s`), hang);
    assert.ok(Date.now() - started < 10_000, `${hang} took ${Date.now() - started}ms`);
  }
});

test('a timeout that is not a positive number is refused', () => {
  const r = dryRun(outside, [], 'pnpm install', { env: { REVIEW_BATCH_ORCA_TIMEOUT_S: 'soon' } });
  assert.notEqual(r.status, 0);
  assert.match(r.stderr, /REVIEW_BATCH_ORCA_TIMEOUT_S=soon is not a positive number of seconds/);
});

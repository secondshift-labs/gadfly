'use strict';

// Runs `launch-tab --dry-run` with a fake `orca` on PATH, so the fetch plan and
// the parent a review nests under are tested without Orca or a network.

const test = require('node:test');
const assert = require('node:assert');
const { mkdtempSync, mkdirSync, writeFileSync, chmodSync, rmSync } = require('node:fs');
const { join } = require('node:path');
const { tmpdir } = require('node:os');
const { spawnSync } = require('node:child_process');

const SCRIPT = join(__dirname, '..', 'launch-tab');
const made = [];
test.after(() => { for (const d of made) rmSync(d, { recursive: true, force: true }); });

// `current` is what `orca worktree current --json` prints, and `setup` the repo's
// setup script that `orca repo show --json` reports.
function dryRun(current, extra = [], setup = 'pnpm install') {
  const root = mkdtempSync(join(tmpdir(), 'launch-tab-'));
  made.push(root);
  const bin = join(root, 'bin');
  const repo = join(root, 'widget');
  mkdirSync(bin);
  mkdirSync(join(repo, '.git'), { recursive: true });
  const prompt = join(root, 'wi-7.md');
  writeFileSync(prompt, 'review\n');
  const repoShow = { ok: true, result: { repo: { hookSettings: { scripts: { setup } } } } };
  writeFileSync(join(bin, 'orca'), `#!/bin/sh\nif [ "$1 $2" = "repo show" ]; then\ncat <<'EOF'\n${JSON.stringify(repoShow)}\nEOF\nelse\ncat <<'EOF'\n${JSON.stringify(current)}\nEOF\nfi\n`);
  chmodSync(join(bin, 'orca'), 0o755);
  const r = spawnSync(SCRIPT, [
    '--repo-root', repo, '--repo-id', 'r1', '--worktree-name', 'review-wi-7', '--pr', '7',
    '--base', 'feat', '--ref', 'acme/widget#7', '--wave', '1', '--prompt-file', prompt,
    '--tab-label', 'wi#7', ...extra, '--dry-run',
  ], { encoding: 'utf8', env: { ...process.env, PATH: `${bin}:${process.env.PATH}` } });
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

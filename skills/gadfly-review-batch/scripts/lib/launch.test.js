'use strict';

// Runs `review-batch launch` on a plan whose two PRs share one label, which it
// refuses before anything opens, and as a dry run through `launch-tab`, so the
// trust mark it passes on is tested.

const test = require('node:test');
const assert = require('node:assert');
const { mkdtempSync, mkdirSync, writeFileSync, chmodSync, rmSync } = require('node:fs');
const { join } = require('node:path');
const { tmpdir } = require('node:os');
const { spawnSync } = require('node:child_process');

const SCRIPT = join(__dirname, '..', 'review-batch');

test('two repos that abbreviate alike stop the wave and point at the overlay\'s label table', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'launch-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const planPath = join(dir, 'plan.json');
  const pr = (repo) => ({ ref: `acme/${repo}#38`, repo: `acme/${repo}`, number: 38, wave: 1, tabLabel: 'wa#38' });
  writeFileSync(planPath, JSON.stringify({ plan_path: planPath, launch: [pr('widget-api'), pr('web-app')] }));
  const r = spawnSync(SCRIPT, ['launch', planPath, '--wave', '1', '--prompt-dir', dir], { encoding: 'utf8' });
  assert.notEqual(r.status, 0);
  assert.match(r.stderr, /acme\/web-app#38 and acme\/widget-api#38 both want wa-38\.md/);
  assert.match(r.stderr, /\$GADFLY_OVERLAY\/batch\/abbrev\.json/);
});

// A fake `orca` that answers the two calls `launch-tab --dry-run` makes.
function fakeOrca(dir) {
  const bin = join(dir, 'bin');
  mkdirSync(bin);
  const repoShow = { ok: true, result: { repo: { hookSettings: { scripts: { setup: 'pnpm install' } } } } };
  const outside = { ok: false, error: { code: 'selector_not_found', message: 'outside' } };
  writeFileSync(join(bin, 'orca'), `#!/bin/sh\nif [ "$1 $2" = "repo show" ]; then echo '${JSON.stringify(repoShow)}'; else echo '${JSON.stringify(outside)}'; fi\n`);
  chmodSync(join(bin, 'orca'), 0o755);
  return bin;
}

test('a dry-run launch passes --untrusted for every PR the plan does not mark trusted', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'launch-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const bin = fakeOrca(dir);
  const repo = join(dir, 'widget');
  mkdirSync(join(repo, '.git'), { recursive: true });
  const planPath = join(dir, 'plan.json');
  const pr = (n, trusted) => ({
    ref: `acme/widget#${n}`, repo: 'acme/widget', number: n, wave: 1, tabLabel: `wi#${n}`, repoRoot: repo, repoId: 'r1',
    worktreeName: `review-wi-${n}`, baseRefName: 'main', ...(trusted === undefined ? {} : { trusted }),
  });
  writeFileSync(planPath, JSON.stringify({ plan_path: planPath, launch: [pr(1, true), pr(2, false), pr(3)] }));
  for (const n of [1, 2, 3]) writeFileSync(join(dir, `wi-${n}.md`), 'review\n');
  const r = spawnSync(SCRIPT, ['launch', planPath, '--wave', '1', '--prompt-dir', dir, '--dry-run'], {
    encoding: 'utf8', env: { ...process.env, PATH: `${bin}:${process.env.PATH}` },
  });
  assert.strictEqual(r.status, 0, r.stderr);
  const blocks = r.stdout.split(/(?=would fetch pull\/)/);
  assert.match(blocks.find((b) => b.includes('pull/1/head')), /running the repo setup/);
  for (const n of [2, 3]) assert.match(blocks.find((b) => b.includes(`pull/${n}/head`)), /untrusted PR: would skip the repo setup/, `pr ${n}`);
});

test('a launch-tab that hangs outside Orca stops the wave once its time is up', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'launch-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const bin = fakeOrca(dir);
  // The fetch is the one call in launch-tab that no Orca timeout bounds.
  // Its sleep lets go of stdout and stderr, so only launch-tab holds this test's pipes.
  writeFileSync(join(bin, 'git'), '#!/bin/sh\nexec sleep 30 >/dev/null 2>&1\n');
  chmodSync(join(bin, 'git'), 0o755);
  const repo = join(dir, 'widget');
  mkdirSync(join(repo, '.git'), { recursive: true });
  const planPath = join(dir, 'plan.json');
  writeFileSync(planPath, JSON.stringify({ plan_path: planPath, launch: [{
    ref: 'acme/widget#1', repo: 'acme/widget', number: 1, wave: 1, tabLabel: 'wi#1', repoRoot: repo, repoId: 'r1',
    worktreeName: 'review-wi-1', baseRefName: 'main', trusted: true,
  }] }));
  writeFileSync(join(dir, 'wi-1.md'), 'review\n');
  const started = Date.now();
  const r = spawnSync(SCRIPT, ['launch', planPath, '--wave', '1', '--prompt-dir', dir, '--no-confirm'], {
    encoding: 'utf8', timeout: 25_000, env: { ...process.env, PATH: `${bin}:${process.env.PATH}`, REVIEW_BATCH_ORCA_TIMEOUT_S: '0.1' },
  });
  assert.notEqual(r.status, 0);
  assert.match(r.stderr, /launch-tab for acme\/widget#1 did not finish within 1\.5s/);
  assert.ok(Date.now() - started < 15_000, `took ${Date.now() - started}ms`);
});

'use strict';

// Runs `review-batch close-session-worker` against a fake `orca` on PATH, so the worker's
// sequence of Orca calls is tested, not only the pure closeStep it feeds.

const test = require('node:test');
const assert = require('node:assert');
const { mkdtempSync, writeFileSync, readFileSync, existsSync, chmodSync, rmSync } = require('node:fs');
const { join } = require('node:path');
const { tmpdir } = require('node:os');
const { spawnSync } = require('node:child_process');

const SCRIPT = join(__dirname, '..', 'review-batch');
const made = [];
test.after(() => { for (const d of made) rmSync(d, { recursive: true, force: true }); });

// `prompts` is what each successive `orca worktree ps` reports as the pane's prompt.
function runWorker(prompts) {
  const dir = mkdtempSync(join(tmpdir(), 'close-worker-'));
  made.push(dir);
  const fake = join(dir, 'orca');
  writeFileSync(join(dir, 'prompts.json'), JSON.stringify(prompts));
  writeFileSync(fake, `#!/usr/bin/env node
const fs = require('fs');
const dir = ${JSON.stringify(dir)};
const args = process.argv.slice(2);
const ok = (result) => process.stdout.write(JSON.stringify({ ok: true, result }));
fs.appendFileSync(dir + '/calls.log', args.join(' ') + '\\n');
if (args[0] === 'worktree' && args[1] === 'ps') {
  const prompts = JSON.parse(fs.readFileSync(dir + '/prompts.json', 'utf8'));
  const countFile = dir + '/ps-count';
  const n = fs.existsSync(countFile) ? Number(fs.readFileSync(countFile, 'utf8')) : 0;
  fs.writeFileSync(countFile, String(n + 1));
  const prompt = prompts[Math.min(n, prompts.length - 1)];
  ok({ worktrees: [{ worktreeId: 'wt1', agents: [{ paneKey: 'pk1', state: 'done', prompt }] }] });
} else if (args[0] === 'terminal' && args[1] === 'list') {
  ok({ terminals: [{ handle: 'term1', tabId: 'tab1' }] });
} else if (args[0] === 'terminal' && args[1] === 'close') {
  fs.appendFileSync(dir + '/closed.log', args.join(' ') + '\\n');
  ok({});
} else {
  process.stdout.write(JSON.stringify({ ok: false, error: { message: 'unexpected ' + args.join(' ') } }));
}
`);
  chmodSync(fake, 0o755);
  const result = spawnSync(process.execPath, [SCRIPT, 'close-session-worker'], {
    encoding: 'utf8',
    env: {
      ...process.env,
      PATH: `${dir}:${process.env.PATH}`,
      XDG_STATE_HOME: dir,
      ORCA_TERMINAL_HANDLE: 'term1',
      ORCA_PANE_KEY: 'pk1',
      ORCA_WORKTREE_ID: 'wt1',
      ORCA_TAB_ID: 'tab1',
      REVIEW_BATCH_CLOSE_PROMPT: JSON.stringify(prompts[0]),
      // The grace MUST be positive, so the first poll only starts it and the next one, five seconds on, closes.
      REVIEW_BATCH_CLOSE_GRACE_S: '0.001',
      REVIEW_BATCH_CLOSE_DEADLINE_S: '30',
    },
  });
  const closedLog = join(dir, 'closed.log');
  return { ...result, closed: existsSync(closedLog) ? readFileSync(closedLog, 'utf8') : '' };
}

test('a quiet session is closed, with its tab when it is the tab\'s last pane', () => {
  const r = runWorker(['/gadfly-review-batch sweep']);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.match(r.closed, /terminal close --terminal term1 --tab/);
  assert.match(r.stdout, /closed the tab/);
});

test('a message that arrives while the terminals are listed keeps the session open', () => {
  // The third ps is the re-check after the terminal list.
  const r = runWorker(['/gadfly-review-batch sweep', '/gadfly-review-batch sweep', 'one more thing']);
  assert.strictEqual(r.status, 0, r.stderr);
  assert.strictEqual(r.closed, '');
  assert.match(r.stdout, /left open — a new message arrived/);
});

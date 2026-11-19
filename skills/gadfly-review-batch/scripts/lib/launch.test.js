'use strict';

// Runs `review-batch launch` on a plan whose two PRs share one label, which it
// refuses before anything opens.

const test = require('node:test');
const assert = require('node:assert');
const { mkdtempSync, writeFileSync, rmSync } = require('node:fs');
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

// Run: node --test web/  (plain Node, no dependencies)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

const ctx = { window: {} };
vm.runInNewContext(readFileSync(new URL('./qe.js', import.meta.url), 'utf8'), ctx);
const { testState, runFor } = ctx.window.QE;

test('a proposal no run matched says it did not run, and why', () => {
  assert.equal(testState('proposed', false, false).label, 'Not run yet');
  assert.match(testState('proposed', true, false).label, /^Not run: no Go test has this name/);
});

test('results read as words with the say() kind for their icon', () => {
  assert.deepEqual({ ...testState('pass', true, false) }, { label: 'Passed', kind: 'ok' });
  assert.deepEqual({ ...testState('fail', true, false) }, { label: 'Failed', kind: 'err' });
  assert.deepEqual({ ...testState('skip', true, false) }, { label: 'Skipped', kind: 'warn' });
  assert.equal(testState('pass', true, true).label, 'Running…');
});

test('runFor finds the module a test ran in; the root module is "."', () => {
  const runs = [{ dir: '.', exit: 1 }, { dir: 'svc', exit: 0 }];
  assert.equal(runFor('svc', runs).exit, 0);
  assert.equal(runFor('', runs).dir, '.');
  assert.equal(runFor('gone', runs), null);
  assert.equal(runFor('.', undefined), null);
});

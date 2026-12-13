// Run: node --test web/
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

const ctx = { window: {} };
vm.runInNewContext(readFileSync(new URL('./mention.js', import.meta.url), 'utf8'), ctx);
const { activeToken, insertMention } = ctx.window.Mentions;

test('opens at the start, after whitespace and a newline', () => {
  assert.deepEqual({ ...activeToken('@do', 3) }, { start: 0, query: 'do' });
  assert.deepEqual({ ...activeToken('review @docs/sp', 15) }, { start: 7, query: 'docs/sp' });
  assert.deepEqual({ ...activeToken('a\n@', 3) }, { start: 2, query: '' });
});

test('stays closed for emails, versions and finished tokens', () => {
  assert.equal(activeToken('mail me a@b.com', 15), null);
  assert.equal(activeToken('pkg@1.2', 7), null);
  assert.equal(activeToken('see @docs and', 13), null);
});

test('inserting replaces only the typed query and moves the caret past the space', () => {
  const value = 'review @do and more';
  const caret = 10; // after "@do"
  const out = insertMention(value, activeToken(value, caret), caret, 'docs/');
  assert.equal(out.value, 'review @docs/  and more');
  assert.equal(out.value.slice(0, out.caret), 'review @docs/ ');
});

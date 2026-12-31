// Run: node --test web/
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

const ctx = { window: {}, URL };
vm.runInNewContext(readFileSync(new URL('./remotesetup.js', import.meta.url), 'utf8'), ctx);
const { checkAddress, checkProject, checkToken, plainError, STEPS } = ctx.window.RemoteSetup;

test('addresses: https, or http only for this computer; empty keeps a saved one', () => {
  assert.equal(checkAddress('https://store.test'), '');
  assert.equal(checkAddress('http://127.0.0.1:4495'), '');
  assert.equal(checkAddress('http://localhost:3000'), '');
  assert.match(checkAddress('http://store.test'), /https/);
  assert.match(checkAddress('store.test'), /full web address/);
  assert.match(checkAddress('https://store.test/backups'), /only the address/);
  assert.equal(checkAddress('https://planner.test/planner/'), '');
  assert.match(checkAddress(''), /Add the address/);
  assert.equal(checkAddress('', { url: 'https://saved.test' }), '');
});

test('project names', () => {
  assert.equal(checkProject('work-laptop.2'), '');
  assert.match(checkProject('my laptop'), /no spaces/);
  assert.match(checkProject(''), /Add a project name/);
  assert.equal(checkProject('', { project: 'x' }), '');
});

test('tokens in the wrong field are refused with the server words', () => {
  const hash = 'a'.repeat(64);
  assert.match(checkToken('store', 'hs1_' + hash), /your secret itself/);
  assert.match(checkToken('planner', 'hs1_' + hash), /your secret itself/);
  assert.match(checkToken('store', 'hsk1_x'), /sessions key/);
  assert.match(checkToken('planner', 'hsk1_x'), /sessions key/);
  assert.match(checkToken('store', hash), /store hash/);
  assert.match(checkToken('planner', hash), /store hash/);
  assert.match(checkToken('store', 'hsu_x'), /planner sync token/);
  assert.match(checkToken('planner', 'abc'), /starts with hsu_/);
  assert.equal(checkToken('planner', 'hsu_x'), '');
  assert.equal(checkToken('store', ''), '');
  assert.match(checkToken('planner', '', true), /Paste the sync token/);
  assert.equal(checkToken('planner', '', false), '');
});

test('test failures in plain words', () => {
  assert.match(plainError('store', 'the store answered 401: it does not accept'), /HARNESS_STORE_TOKEN_SHA256/);
  assert.match(plainError('store', 'the token works, but this store is older'), /redeploy/);
  assert.match(plainError('planner', 'Post "x": dial tcp 127.0.0.1:1: connect: connection refused'), /Could not reach the planner/);
  assert.equal(plainError('store', 'something else'), 'something else');
});

test('the seven steps, by name', () => {
  assert.deepEqual([...STEPS.map((s) => s.label)], ['Secret', 'Prepare the store', 'Connect the store', 'Connect the planner', 'Planner key', 'Sync', 'Review']);
});

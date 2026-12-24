import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as v from './vault.js';

test('a passphrase unwraps the data key and decrypts the planner', async () => {
  const acct = await v.newAccount('correct horse battery staple', 'ana');
  const blob = await v.encryptJSON(acct.dataKey, { blocks: [{ title: 'run' }] }, 'ana');
  assert.ok(!blob.data.includes('run'));
  const { wrapKey } = await v.derive('correct horse battery staple', acct.body.kdf_salt, acct.body.kdf_iter);
  const dk = await v.unwrapDataKey(wrapKey, acct.body.wrapped_key, 'ana');
  assert.deepEqual(await v.decryptJSON(dk, blob.iv, blob.data, 'ana'), { blocks: [{ title: 'run' }] });
});

test('the recovery code unwraps the same key; a wrong passphrase does not', async () => {
  const acct = await v.newAccount('correct horse battery staple', 'ana');
  const rec = await v.derive(v.cleanCode(acct.code.toLowerCase()), acct.body.rec_salt);
  assert.equal(rec.authKey, acct.body.rec_auth_key);
  await v.unwrapDataKey(rec.wrapKey, acct.body.rec_wrapped_key, 'ana');
  const bad = await v.derive('wrong horse battery staple', acct.body.kdf_salt);
  await assert.rejects(v.unwrapDataKey(bad.wrapKey, acct.body.wrapped_key, 'ana'));
  assert.notEqual(bad.authKey, acct.body.auth_key);
});

test('ciphertext is bound to its user', async () => {
  const acct = await v.newAccount('correct horse battery staple', 'ana');
  const blob = await v.encryptJSON(acct.dataKey, { x: 1 }, 'ana');
  await assert.rejects(v.decryptJSON(acct.dataKey, blob.iv, blob.data, 'bob'));
});

test('recovery codes are 40 letters without look-alikes; weak passphrases are named', () => {
  const c = v.recoveryCode();
  assert.match(c, /^([A-HJ-NP-Z2-9]{5}-){7}[A-HJ-NP-Z2-9]{5}$/);
  assert.ok(v.passphraseProblem('short', 'ana'));
  assert.ok(v.passphraseProblem('ana-is-my-name-ok', 'ana'));
  assert.equal(v.passphraseProblem('plum tractor cello  north', 'ana'), '');
});

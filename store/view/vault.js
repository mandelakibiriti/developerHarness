// End-to-end encryption for the planner, with WebCrypto only.
//
// The passphrase never leaves the browser. PBKDF2 stretches it into a root
// secret, and HKDF splits that into two keys: a sign-in key, which the server
// hashes again and compares, and a wrapping key, which never leaves the
// browser. A random data key encrypts the planner (AES-GCM). The server keeps
// that data key only wrapped: once by the passphrase and once by a recovery
// code shown one time. Without one of them the server's copy is noise.

const enc = new TextEncoder();
const dec = new TextDecoder();
export const ITERATIONS = 600_000;
const AAD = 'harness-planner-v1';

export const b64 = (bytes) => btoa(String.fromCharCode(...new Uint8Array(bytes)));
export const unb64 = (s) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
export const random = (n) => crypto.getRandomValues(new Uint8Array(n));

const normal = (s) => s.normalize('NFKC');

// derive turns a secret (passphrase or recovery code) into the sign-in key it
// sends and the wrapping key it keeps.
export async function derive(secret, saltB64, iterations = ITERATIONS) {
  const base = await crypto.subtle.importKey('raw', enc.encode(normal(secret)), 'PBKDF2', false, ['deriveBits']);
  const root = await crypto.subtle.deriveBits({ name: 'PBKDF2', hash: 'SHA-256', salt: unb64(saltB64), iterations }, base, 256);
  const hk = await crypto.subtle.importKey('raw', root, 'HKDF', false, ['deriveBits', 'deriveKey']);
  const info = (s) => ({ name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array(32), info: enc.encode(s) });
  const auth = await crypto.subtle.deriveBits(info('harness auth v1'), hk, 256);
  const wrap = await crypto.subtle.deriveKey(info('harness wrap v1'), hk, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt']);
  return { authKey: b64(auth), wrapKey: wrap };
}

async function seal(key, bytes, aad) {
  const iv = random(12);
  const ct = await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: enc.encode(aad) }, key, bytes);
  return { iv: b64(iv), data: b64(ct) };
}

async function open(key, iv, data, aad) {
  return crypto.subtle.decrypt({ name: 'AES-GCM', iv: unb64(iv), additionalData: enc.encode(aad) }, key, unb64(data));
}

// A wrapped key is "iv.ciphertext", both base64.
export async function wrapDataKey(wrapKey, dataKey, username) {
  const raw = await crypto.subtle.exportKey('raw', dataKey);
  const s = await seal(wrapKey, raw, 'key:' + username);
  return s.iv + '.' + s.data;
}

export async function unwrapDataKey(wrapKey, wrapped, username) {
  const [iv, data] = wrapped.split('.');
  const raw = await open(wrapKey, iv, data, 'key:' + username); // throws on a wrong passphrase
  return crypto.subtle.importKey('raw', raw, 'AES-GCM', true, ['encrypt', 'decrypt']);
}

export const newDataKey = () => crypto.subtle.generateKey({ name: 'AES-GCM', length: 256 }, true, ['encrypt', 'decrypt']);

export async function encryptJSON(dataKey, value, username) {
  return seal(dataKey, enc.encode(JSON.stringify(value)), AAD + ':' + username);
}

export async function decryptJSON(dataKey, iv, data, username) {
  return JSON.parse(dec.decode(await open(dataKey, iv, data, AAD + ':' + username)));
}

// A recovery code: 25 random bytes as 40 base32 letters in groups of five.
const B32 = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789'; // no I, O, 0 or 1
export function recoveryCode() {
  let bits = 0, n = 0, out = '';
  for (const byte of random(25)) {
    n = (n << 8) | byte; bits += 8;
    while (bits >= 5) { out += B32[(n >>> (bits - 5)) & 31]; bits -= 5; }
  }
  return out.match(/.{5}/g).join('-');
}
export const cleanCode = (s) => s.toUpperCase().replace(/[^A-Z0-9]/g, '');

// keyMaterial builds what the server stores for a new passphrase.
export async function keyMaterial(passphrase, dataKey, username) {
  const salt = b64(random(16));
  const { authKey, wrapKey } = await derive(passphrase, salt);
  return { kdf_salt: salt, kdf_iter: ITERATIONS, auth_key: authKey, wrapped_key: await wrapDataKey(wrapKey, dataKey, username) };
}

// newAccount makes a data key and wraps it twice: by the passphrase and by a fresh recovery code.
export async function newAccount(passphrase, username) {
  const dataKey = await newDataKey();
  const code = recoveryCode();
  const recSalt = b64(random(16));
  const rec = await derive(cleanCode(code), recSalt);
  return {
    dataKey, code,
    body: { ...(await keyMaterial(passphrase, dataKey, username)), rec_salt: recSalt, rec_auth_key: rec.authKey, rec_wrapped_key: await wrapDataKey(rec.wrapKey, dataKey, username) },
  };
}

// passphraseStrength is a rough check: length counts most.
export function passphraseProblem(p, username) {
  if (p.length < 12) return 'Use at least 12 characters. A few unrelated words work well.';
  if (username && p.toLowerCase().includes(username.toLowerCase())) return 'Leave your name out of the passphrase.';
  if (new Set(p).size < 6) return 'Use more different characters.';
  return '';
}

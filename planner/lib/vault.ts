// End-to-end encryption for the planner, with WebCrypto only.
//
// The passphrase never leaves the browser. PBKDF2 stretches it into a root
// secret, and HKDF splits that into a sign-in key (which the server hashes
// again and compares) and a wrapping key (which never leaves the browser). A
// random data key encrypts the planner with AES-GCM. The server keeps that
// data key only wrapped: once by the passphrase and once by a recovery code
// shown one time. Without one of them, the server's copy is noise.

const enc = new TextEncoder();
const dec = new TextDecoder();
export const ITERATIONS = 600_000;
const AAD = 'harness-planner-v1';

export const b64 = (bytes: ArrayBuffer | Uint8Array): string => {
  let s = '';
  for (const b of new Uint8Array(bytes)) s += String.fromCharCode(b);
  return btoa(s);
};
export const unb64 = (s: string): Uint8Array<ArrayBuffer> => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
export const random = (n: number): Uint8Array<ArrayBuffer> => crypto.getRandomValues(new Uint8Array(n));

const normal = (s: string) => s.normalize('NFKC');

export interface Derived {
  authKey: string;
  wrapKey: CryptoKey;
}

// derive turns a secret (passphrase or recovery code) into the sign-in key it
// sends and the wrapping key it keeps.
export async function derive(secret: string, saltB64: string, iterations = ITERATIONS): Promise<Derived> {
  const base = await crypto.subtle.importKey('raw', enc.encode(normal(secret)), 'PBKDF2', false, ['deriveBits']);
  const root = await crypto.subtle.deriveBits({ name: 'PBKDF2', hash: 'SHA-256', salt: unb64(saltB64), iterations }, base, 256);
  const hk = await crypto.subtle.importKey('raw', root, 'HKDF', false, ['deriveBits', 'deriveKey']);
  const info = (s: string) => ({ name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array(32), info: enc.encode(s) });
  const auth = await crypto.subtle.deriveBits(info('harness auth v1'), hk, 256);
  const wrapKey = await crypto.subtle.deriveKey(info('harness wrap v1'), hk, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt']);
  return { authKey: b64(auth), wrapKey };
}

async function seal(key: CryptoKey, bytes: BufferSource, aad: string) {
  const iv = random(12);
  const ct = await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: enc.encode(aad) }, key, bytes);
  return { iv: b64(iv), data: b64(ct) };
}

function open(key: CryptoKey, iv: string, data: string, aad: string) {
  return crypto.subtle.decrypt({ name: 'AES-GCM', iv: unb64(iv), additionalData: enc.encode(aad) }, key, unb64(data));
}

// A wrapped key is "iv.ciphertext", both base64.
export async function wrapDataKey(wrapKey: CryptoKey, dataKey: CryptoKey, username: string): Promise<string> {
  const raw = await crypto.subtle.exportKey('raw', dataKey);
  const s = await seal(wrapKey, raw, 'key:' + username);
  return s.iv + '.' + s.data;
}

export async function unwrapDataKey(wrapKey: CryptoKey, wrapped: string, username: string): Promise<CryptoKey> {
  const [iv, data] = wrapped.split('.');
  const raw = await open(wrapKey, iv, data, 'key:' + username); // throws on a wrong passphrase
  return crypto.subtle.importKey('raw', raw, 'AES-GCM', true, ['encrypt', 'decrypt']);
}

export const newDataKey = () => crypto.subtle.generateKey({ name: 'AES-GCM', length: 256 }, true, ['encrypt', 'decrypt']);

export function encryptJSON(dataKey: CryptoKey, value: unknown, username: string) {
  return seal(dataKey, enc.encode(JSON.stringify(value)), AAD + ':' + username);
}

export async function decryptJSON<T>(dataKey: CryptoKey, iv: string, data: string, username: string): Promise<T> {
  return JSON.parse(dec.decode(await open(dataKey, iv, data, AAD + ':' + username))) as T;
}

// A recovery code: 25 random bytes as 40 base32 letters in groups of five.
const B32 = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789'; // no I, O, 0 or 1
export function recoveryCode(): string {
  let bits = 0;
  let n = 0;
  let out = '';
  for (const byte of random(25)) {
    n = ((n << 8) | byte) & 0xffff;
    bits += 8;
    while (bits >= 5) {
      out += B32[(n >>> (bits - 5)) & 31];
      bits -= 5;
    }
  }
  return out.match(/.{5}/g)!.join('-');
}
export const cleanCode = (s: string) => s.toUpperCase().replace(/[^A-Z0-9]/g, '');

export interface KeyMaterial {
  kdf_salt: string;
  kdf_iter: number;
  auth_key: string;
  wrapped_key: string;
}

// keyMaterial builds what the server stores for a new passphrase.
export async function keyMaterial(passphrase: string, dataKey: CryptoKey, username: string): Promise<KeyMaterial> {
  const salt = b64(random(16));
  const { authKey, wrapKey } = await derive(passphrase, salt);
  return { kdf_salt: salt, kdf_iter: ITERATIONS, auth_key: authKey, wrapped_key: await wrapDataKey(wrapKey, dataKey, username) };
}

// newAccount makes a data key and wraps it twice: by the passphrase and by a fresh recovery code.
export async function newAccount(passphrase: string, username: string) {
  const dataKey = await newDataKey();
  const code = recoveryCode();
  const recSalt = b64(random(16));
  const rec = await derive(cleanCode(code), recSalt);
  return {
    dataKey,
    code,
    body: {
      ...(await keyMaterial(passphrase, dataKey, username)),
      rec_salt: recSalt,
      rec_auth_key: rec.authKey,
      rec_wrapped_key: await wrapDataKey(rec.wrapKey, dataKey, username),
    },
  };
}

// passphraseProblem is a rough check: length counts most.
export function passphraseProblem(p: string, username: string): string {
  if (p.length < 12) return 'Use at least 12 characters. A few unrelated words work well.';
  if (username && p.toLowerCase().includes(username.toLowerCase())) return 'Leave your name out of the passphrase.';
  if (new Set(p).size < 6) return 'Use more different characters.';
  return '';
}

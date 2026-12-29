// Opens a harness backup in the browser: "HBK1", a 12-byte nonce, then AES-256-GCM over gzipped JSON, with
// "HBK1"+project as additional data (internal/localdb/backup.go). The key is typed here and never sent anywhere.
(function (root) {
  const MAX = 256 << 20; // decompressed bytes: a backup is at most 4 MiB sealed, so more than this is not one
  const hex = (s) => { const t = s.trim(); if (!/^[0-9a-fA-F]{64}$/.test(t)) throw new Error('The key is 64 hex characters, as in your backup.key file.'); return Uint8Array.from(t.match(/../g), (h) => parseInt(h, 16)); };

  async function openBackup(sealed, project, keyHex) {
    const b = new Uint8Array(sealed);
    if (b.length < 4 + 12 + 16 || new TextDecoder().decode(b.subarray(0, 4)) !== 'HBK1') throw new Error('This is not a harness backup.');
    const key = await crypto.subtle.importKey('raw', hex(keyHex), 'AES-GCM', false, ['decrypt']);
    let plain;
    try { plain = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: b.subarray(4, 16), additionalData: new TextEncoder().encode('HBK1' + project) }, key, b.subarray(16)); }
    catch { throw new Error('This backup does not open with this key (another key, or another project\'s backup).'); }
    const text = await gunzip(plain);
    return JSON.parse(text);
  }

  async function gunzip(buf) {
    const reader = new Blob([buf]).stream().pipeThrough(new DecompressionStream('gzip')).getReader();
    const parts = []; let n = 0;
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      if ((n += value.length) > MAX) { await reader.cancel(); throw new Error('This backup is larger than expected once unpacked.'); }
      parts.push(value);
    }
    return new TextDecoder().decode(await new Blob(parts).arrayBuffer());
  }

  // search returns the chats and events whose text contains every word, newest first as stored, at most limit.
  function search(archive, query, limit = 50) {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean);
    const hit = (x) => { const t = JSON.stringify(x).toLowerCase(); return words.every((w) => t.includes(w)); };
    const out = [];
    for (const kind of ['chats', 'events']) for (const x of archive[kind] || []) if (out.length < limit && hit(x)) out.push({ kind, item: x });
    return out;
  }

  const api = { openBackup, search };
  if (typeof module === 'object' && module.exports) module.exports = api; else root.HarnessBackup = api;
})(typeof globalThis === 'object' ? globalThis : this);

// Run: node --test web/
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

const ctx = { window: {} };
vm.runInNewContext(readFileSync(new URL('./graphbubbles.js', import.meta.url), 'utf8'), ctx);
const { pack, radii, model } = ctx.window.GraphBubbles;

test('bubbles never overlap and stay inside the orbit', () => {
  const rs = radii([40, 12, 9, 5, 5, 3, 2, 1, 1, 1, 1, 1], 26, 118);
  const pos = pack(rs, 500, 320, 286);
  for (let i = 0; i < pos.length; i++) {
    assert.ok(Math.hypot(pos[i].x - 500, pos[i].y - 320) + pos[i].r <= 286.5, 'inside the orbit: ' + i);
    for (let j = i + 1; j < pos.length; j++) {
      const d = Math.hypot(pos[i].x - pos[j].x, pos[i].y - pos[j].y);
      assert.ok(d >= pos[i].r + pos[j].r - 0.5, `bubbles ${i} and ${j} overlap`);
    }
  }
  assert.deepEqual(pack(rs, 500, 320, 286), pos, 'the same graph always looks the same');
});

test('the model counts files, declarations and imports per group', () => {
  const m = model({
    communities: [{ id: 0, name: 'API', folder: 'server/api' }, { id: 1, name: 'Store', folder: 'server/store' }],
    nodes: [
      { id: 'f:a.go', kind: 'file', label: 'a.go', source_file: 'server/api/a.go', community: 0 },
      { id: 's:a.go#H', kind: 'symbol', label: 'H', community: 0 },
      { id: 'f:s.go', kind: 'file', label: 's.go', source_file: 'server/store/s.go', community: 1 },
    ],
    links: [{ source: 'f:a.go', target: 's:a.go#H', relation: 'declares' }, { source: 'f:a.go', target: 'f:s.go', relation: 'imports' }],
  });
  assert.equal(m.groups.length, 2);
  assert.equal(m.symbols, 1);
  assert.equal(m.imports, 1);
  assert.equal(m.groups[0].links, 1, 'a link to another group counts for the group it leaves');
  assert.equal(m.files.get('f:s.go').in.length, 1);
});

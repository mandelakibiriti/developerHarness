import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
const { render } = createRequire(import.meta.url)('./markdown.js');

test('hides markdown symbols', () => {
  const h = render('# Title\n\nSome **bold**, _it_ and `code`.\n\n- a\n- b\n\n1. x\n2. y');
  assert.match(h, /<h1>Title<\/h1>/);
  assert.match(h, /<strong>bold<\/strong>/);
  assert.match(h, /<em>it<\/em>/);
  assert.match(h, /<code>code<\/code>/);
  assert.match(h, /<ul><li>a<\/li><li>b<\/li><\/ul>/);
  assert.match(h, /<ol><li>x<\/li><li>y<\/li><\/ol>/);
  assert.doesNotMatch(h, /[#*`]/);
});

test('renders tables and code fences literally', () => {
  const h = render('| A | B |\n|---|---|\n| 1 | 2 |\n\n```go\nx := **no**\n```');
  assert.match(h, /<th>A<\/th><th>B<\/th>/);
  assert.match(h, /<td>1<\/td><td>2<\/td>/);
  assert.match(h, /<code class="lang-go">x := \*\*no\*\*<\/code>/);
});

test('never lets html or script urls through', () => {
  const h = render('<script>alert(1)</script> [x](javascript:alert(1)) [ok](https://a.dev/p?q=1&r=2)');
  assert.doesNotMatch(h, /<script/);
  assert.doesNotMatch(h, /javascript:/);
  assert.match(h, /href="https:\/\/a\.dev\/p\?q=1&amp;r=2"/);
});

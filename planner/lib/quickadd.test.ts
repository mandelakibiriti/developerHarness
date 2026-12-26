import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseQuick } from './quickadd.ts';

test('a time range, a title and an area tag', () => {
  assert.deepEqual(parseQuick('7:00-7:45 Run #fitness'), { title: 'Run', area: 'fitness', start: '07:00', end: '07:45', dayOffset: 0 });
  assert.deepEqual(parseQuick('9-11 deep work'), { title: 'deep work', area: 'work', start: '09:00', end: '11:00', dayOffset: 0 });
  assert.deepEqual(parseQuick('tomorrow 18:30 to 19 review budget #money'), { title: 'review budget', area: 'budget', start: '18:30', end: '19:00', dayOffset: 1 });
});

test('unknown tags stay in the title; nonsense is refused', () => {
  assert.equal(parseQuick('9-10 read #rust #learn')?.title, 'read #rust');
  assert.equal(parseQuick('9-10 read #rust #learn')?.area, 'learning');
  assert.equal(parseQuick('no time here'), null);
  assert.equal(parseQuick('11-9 backwards'), null);
  assert.equal(parseQuick('25-26 never'), null);
  assert.equal(parseQuick('9-10'), null);
});

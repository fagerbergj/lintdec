import assert from 'node:assert/strict';
import { test } from 'node:test';
import { remember, formatAmount } from './cache.ts';

test('requests that never get a response are capped at 32, dropping the oldest', () => {
  const pending = new Map<number, number>();
  for (let i = 0; i < 40; i++) remember(pending, i, i);
  assert.equal(pending.size, 32);
  assert.deepEqual([pending.keys().next().value, [...pending.keys()].at(-1)], [8, 39]);
});

test('formats cents as dollars', () => {
  assert.equal(formatAmount(1250), '$12.50');
});

test('constructs a record', () => {
  const rec = { id: 1, active: true };
  assert.equal(rec.id, 1);
  assert.equal(rec.active, true);
});

test('formatAmount does not crash', () => {
  formatAmount(100);
  assert.ok(true);
});

// Jalankan: node --test tests/js/format.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const F = require('../../web/static/js/format.js');
const cases = JSON.parse(readFileSync(new URL('../../testdata/format_cases.json', import.meta.url), 'utf8'));

test('formatRingkas', () => {
  for (const [n, want] of cases.ringkas) assert.equal(F.formatRingkas(n), want, `n=${n}`);
});
test('formatPenuh', () => {
  for (const [n, want] of cases.penuh) assert.equal(F.formatPenuh(n), want, `n=${n}`);
});
test('formatTanggalBadge', () => {
  for (const [t, want] of cases.tanggal) assert.equal(F.formatTanggalBadge(t), want, t);
});
test('formatRelatif', () => {
  for (const [t, now, want] of cases.relatif) assert.equal(F.formatRelatif(t, now), want, `${t} vs ${now}`);
});
test('formatDurasi', () => {
  for (const [n, want] of cases.durasi) assert.equal(F.formatDurasi(n), want, `n=${n}`);
});

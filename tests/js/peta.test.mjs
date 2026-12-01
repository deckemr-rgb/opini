// Jalankan: node --test tests/js/peta.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const P = require('../../web/static/js/peta.js');
// Kasus yang SAMA dengan internal/web/views/peta_test.go (TestPetaLevelKasusBersama).
const cases = JSON.parse(readFileSync(new URL('../../testdata/peta_level_cases.json', import.meta.url), 'utf8'));

test('level choropleth sama dengan Go', () => {
  for (const [n, max, want] of cases) assert.equal(P.level(n, max), want, `n=${n} max=${max}`);
});

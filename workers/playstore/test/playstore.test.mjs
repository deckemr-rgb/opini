// Test kontrak worker Play Store: node --test test/
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { readFileSync, readdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import fake from './fake-gplay.mjs';
import {
  parseRequest, encodeCursor, decodeCursor, mapReview, matchType, classifyError, collect,
  redactText, EXIT, WorkerError
} from '../lib.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const worker = path.join(here, '..', 'playstore.mjs');
const fixtureDir = path.join(here, '..', '..', '..', 'testdata', 'playstore');

// ---- validasi skema baris kontrak (KONSEP §5) ----
const ISO = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z$/;
function validateLine (o) {
  assert.equal(typeof o.type, 'string');
  if (o.type === 'item') {
    assert.equal(o.platform, 'playstore');
    assert.ok(o.native_id && typeof o.native_id === 'string', 'native_id');
    assert.match(o.url, /^https:\/\/play\.google\.com\/store\/apps\/details\?id=[\w.]+&reviewId=/);
    assert.equal(o.url_public, o.url);
    assert.equal(typeof o.author, 'object');
    assert.equal(typeof o.author.handle, 'string');
    assert.equal(typeof o.text, 'string');
    assert.match(o.created_at, ISO);
    assert.ok(['exact', 'relative', 'day', 'unknown'].includes(o.created_at_precision));
    assert.ok(['keyword_match', 'reply_context', 'weak_match'].includes(o.match_type));
    for (const [k, v] of Object.entries(o.metrics || {})) assert.ok(Number.isInteger(v), `metrics.${k}`);
    for (const m of o.media || []) {
      assert.ok(['image', 'video', 'audio', 'thumbnail'].includes(m.type));
      assert.match(m.url, /^https:\/\//);
    }
  } else if (o.type === 'checkpoint') {
    assert.equal(typeof o.cursor, 'string');
    decodeCursor(o.cursor);
  } else if (o.type === 'done') {
    assert.ok(Number.isInteger(o.count));
    assert.equal(typeof o.truncated, 'boolean');
  } else if (o.type === 'log') {
    assert.equal(typeof o.msg, 'string');
  } else {
    assert.fail('type tidak dikenal: ' + o.type);
  }
}

function parseJSONL (text) {
  return text.split('\n').map((l) => l.replace(/\r$/, '')).filter(Boolean).map((l) => JSON.parse(l));
}

function runWorker (input, env = {}, onLine) {
  return new Promise((resolve) => {
    const p = spawn(process.execPath, [worker], {
      env: { ...process.env, OPINI_GPLAY_MODULE: path.join(here, 'fake-gplay.mjs'), OPINI_PAUSE_MS: '0', ...env },
      stdio: ['pipe', 'pipe', 'pipe']
    });
    let out = '';
    let err = '';
    p.stdout.setEncoding('utf8');
    p.stdout.on('data', (d) => {
      out += d;
      if (onLine) onLine(out, p);
    });
    p.stderr.on('data', (d) => { err += d; });
    p.on('close', (code) => resolve({ code, lines: parseJSONL(out), stderr: err }));
    if (input !== null) p.stdin.write(input);
    if (!onLine) p.stdin.end();
  });
}

// ---- unit ----
test('parseRequest: ejaan Go dan snake_case, waktu nol Go', () => {
  const a = parseRequest('{"Query":"bpjs","Since":"2026-11-01T00:00:00Z","Until":"0001-01-01T00:00:00Z","Limit":0}');
  assert.equal(a.term, 'bpjs');
  assert.equal(a.until, null);
  assert.equal(a.limit, 200);
  assert.equal(a.country, 'id');
  assert.equal(a.lang, 'id');
  const b = parseRequest('{"query":"pln","variant":"pln mobile","since":"2026-11-01T00:00:00+07:00","limit":5,"sort_mode":"latest"}');
  assert.equal(b.term, 'pln mobile');
  assert.equal(b.since.toISOString(), '2026-10-31T17:00:00.000Z');
  // Bentuk WireRequest runner (internal/collect/external): type/contract/tmp_dir ikut terkirim.
  const w = parseRequest('{"type":"request","contract":1,"platform":"playstore","collector":"gplay","run_id":9,"query":"bpjs","since":"2026-11-01T00:00:00Z","limit":50,"tmp_dir":"E:\\\\opini-data\\\\tmp\\\\x"}');
  assert.equal(w.runId, 9);
  assert.equal(w.limit, 50);
  assert.throws(() => parseRequest('{"type":"request","contract":2,"query":"a"}'), (e) => e.code === EXIT.BAD_INPUT);
  assert.throws(() => parseRequest('{"type":"cancel"}'), (e) => e.code === EXIT.BAD_INPUT);
});

test('parseRequest: input tidak valid → kode 13', () => {
  for (const bad of ['', 'xx', '[]', '{"Query":""}', '{"Query":"a","Limit":-1}', '{"Query":"a","Since":"kemarin"}',
    '{"Query":"a","Since":"2026-12-02T00:00:00Z","Until":"2026-12-01T00:00:00Z"}', '{"Query":"a","Cursor":"!!"}',
    '{"Query":"a","SortMode":"acak"}']) {
    assert.throws(() => parseRequest(bad), (e) => e instanceof WorkerError && e.code === EXIT.BAD_INPUT, bad);
  }
});

test('cursor bolak-balik', () => {
  const c = { appIndex: 2, appId: 'x.y', token: 'Tok_-' };
  assert.deepEqual(decodeCursor(encodeCursor(c)), c);
});

test('matchType', () => {
  assert.equal(matchType('Aplikasi PLN Mobile error', 'pln mobile'), 'keyword_match');
  assert.equal(matchType('mobile ... pln', 'pln mobile'), 'keyword_match');
  assert.equal(matchType('aplikasinya lemot', 'pln mobile'), 'weak_match');
});

test('mapReview: field wajib, mode anonim membuang avatar dan nama', () => {
  const app = { appId: 'a.b', title: 'AB', icon: 'https://play-lh.googleusercontent.com/i' };
  const rv = { id: 'r1', userName: 'Budi Santoso', userImage: 'https://x/a', date: '2026-11-30T01:02:03.456Z', score: 4, thumbsUp: 3, text: 'mantap', replyText: 'Halo Kak Budi Santoso, hub 081234567890' };
  const it = mapReview(rv, app, 'ab');
  validateLine(it);
  assert.equal(it.author.handle, 'Budi Santoso');
  assert.equal(it.author.avatar_url, 'https://x/a');
  assert.deepEqual(it.metrics, { like: 3, rating_x10: 40 });
  assert.equal(it.image_url, app.icon);
  const an = mapReview(rv, app, 'ab', { anonSalt: 's' });
  assert.match(an.author.handle, /^pengulas_[0-9a-f]{10}$/);
  assert.equal(an.author.avatar_url, undefined);
  assert.equal(an.raw.reply_text, 'Halo Kak [nama], hub [telepon]');
  assert.throws(() => mapReview({ userName: 'x' }, app, 'ab'), (e) => e.code === EXIT.PLATFORM);
});

test('redactText', () => {
  assert.equal(redactText('Kak Dwi. Sbg langkah', 'zz'), 'Kak [nama]. Sbg langkah');
  assert.equal(redactText('email a.b@c.id NIK 3201234567890123', ''), 'email [email] NIK [nik]');
  assert.equal(redactText('id c9f8d086-8777-4e45', ''), 'id c9f8d086-8777-4e45');
});

test('classifyError', () => {
  assert.equal(classifyError({ status: 429, message: 'x' }), EXIT.RATE_LIMITED);
  assert.equal(classifyError(new Error('Response code 429 (Too Many Requests)')), EXIT.RATE_LIMITED);
  assert.equal(classifyError(new SyntaxError('Unexpected token <')), EXIT.PLATFORM);
  assert.equal(classifyError(new Error('ETIMEDOUT')), EXIT.UNKNOWN);
  assert.equal(classifyError(new WorkerError(EXIT.BAD_INPUT, 'x')), EXIT.BAD_INPUT);
});

test('collect: rentang tanggal, limit, checkpoint, dedup', async () => {
  const out = [];
  const req = parseRequest('{"Query":"bpjs","Since":"2026-11-30T00:00:00Z","Until":"2026-11-30T10:30:00Z","Limit":100}');
  const res = await collect(req, { gplay: fake, emit: (o) => out.push(o), pauseMs: 0 });
  const items = out.filter((o) => o.type === 'item');
  assert.equal(res.count, items.length);
  assert.ok(items.length > 0);
  for (const it of items) {
    validateLine(it);
    const t = Date.parse(it.created_at);
    assert.ok(t >= req.since.getTime() && t <= req.until.getTime(), it.created_at);
  }
  assert.equal(new Set(items.map((i) => i.native_id)).size, items.length);
  assert.equal(res.truncated, false);

  const out2 = [];
  const res2 = await collect(parseRequest('{"Query":"bpjs","Limit":7}'), { gplay: fake, emit: (o) => out2.push(o), pauseMs: 0 });
  assert.equal(res2.count, 7);
  assert.equal(res2.truncated, true);
  const last = out2[out2.length - 1];
  assert.equal(last.type, 'checkpoint');
  // Lanjut dari cursor: tanpa celah — gabungan dua run = 12 item pertama berurutan (duplikat boleh,
  // diserap UNIQUE native_id).
  const out3 = [];
  await collect(parseRequest(JSON.stringify({ Query: 'bpjs', Limit: 7, Cursor: last.cursor })), { gplay: fake, emit: (o) => out3.push(o), pauseMs: 0 });
  const ids = new Set([...out2, ...out3].filter((o) => o.type === 'item').map((o) => o.native_id));
  for (let i = 0; i < 12; i++) assert.ok(ids.has(`id.contoh.satu-r${i}`), `celah pada r${i}`);
});

// ---- proses nyata (stdin/stdout/exit) ----
test('proses: sukses, UTF-8 emoji & aksara Jawa, done terakhir', async () => {
  const r = await runWorker('{"Query":"bpjs","Limit":12}\n');
  assert.equal(r.code, 0, r.stderr);
  r.lines.forEach(validateLine);
  const done = r.lines[r.lines.length - 1];
  assert.equal(done.type, 'done');
  assert.equal(done.count, 12);
  assert.ok(r.lines.some((o) => o.type === 'item' && o.text.includes('😭') && o.text.includes('ꦲꦏ꧀ꦱꦫ')));
});

test('proses: kode keluar 10/12/13', async () => {
  assert.equal((await runWorker('{"Query":"bpjs"}\n', { FAKE_GPLAY_MODE: '429' })).code, 10);
  assert.equal((await runWorker('{"Query":"bpjs"}\n', { FAKE_GPLAY_MODE: 'parse' })).code, 12);
  assert.equal((await runWorker('bukan json\n')).code, 13);
  assert.equal((await runWorker('')).code, 13);
  assert.equal((await runWorker('{"Query":"   "}\r\n')).code, 13);
});

test('proses: Request rusak saat stdin tetap terbuka (runner) → exit 13, tidak menggantung', async () => {
  const code = await new Promise((resolve) => {
    const p = spawn(process.execPath, [worker], {
      env: { ...process.env, OPINI_GPLAY_MODULE: path.join(here, 'fake-gplay.mjs'), OPINI_PAUSE_MS: '0' },
      stdio: ['pipe', 'ignore', 'ignore']
    });
    const guard = setTimeout(() => p.kill(), 5000);
    p.on('close', (c) => { clearTimeout(guard); resolve(c); });
    p.stdin.write('{"type":"request", rusak\n'); // stdin sengaja tidak ditutup
  });
  assert.equal(code, 13);
});

test('proses: tanpa aplikasi → done count 0', async () => {
  const r = await runWorker('{"Query":"zzz"}\n', { FAKE_GPLAY_MODE: 'empty' });
  assert.equal(r.code, 0);
  assert.deepEqual(r.lines.at(-1), { type: 'done', count: 0, truncated: false });
});

test('proses: cancel lewat stdin → done truncated, exit 0', async () => {
  let sent = false;
  const r = await runWorker('{"Query":"bpjs","Limit":5000,"Deep":true}\n', { FAKE_GPLAY_MODE: 'slow' }, (out, p) => {
    if (!sent && out.includes('"type":"item"')) {
      sent = true;
      p.stdin.write('{"type":"cancel"}\n');
    }
  });
  assert.equal(r.code, 0, r.stderr);
  const done = r.lines.at(-1);
  assert.equal(done.type, 'done');
  assert.equal(done.truncated, true);
  assert.ok(done.count < 5000);
});

// ---- fixture rekaman nyata ----
test('fixture testdata/playstore/*.jsonl lolos skema dan anonim', () => {
  const files = readdirSync(fixtureDir).filter((f) => f.endsWith('.jsonl'));
  assert.ok(files.length >= 2, 'minimal 2 fixture');
  for (const f of files) {
    const lines = parseJSONL(readFileSync(path.join(fixtureDir, f), 'utf8'));
    lines.forEach(validateLine);
    const items = lines.filter((o) => o.type === 'item');
    assert.ok(items.length > 0 && items.length <= 50, f);
    assert.equal(lines.at(-1).type, 'done', f);
    assert.equal(lines.at(-1).count, items.length, f);
    for (const it of items) {
      assert.match(it.author.handle, /^pengulas_[0-9a-f]{10}$/, f);
      assert.equal(it.author.avatar_url, undefined, f);
      assert.equal(it.lang, 'id');
    }
  }
});

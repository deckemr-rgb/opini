#!/usr/bin/env node
// Worker Play Store opini (kontrak JSONL, KONSEP §5).
//   stdin : baris pertama = Request JSON; baris berikutnya boleh {"type":"cancel"}.
//   stdout: JSON Lines item/checkpoint/log/done (UTF-8, satu objek per baris).
//   exit  : 0 selesai, 10 rate limit, 11 akun (tidak dipakai: tanpa akun), 12 platform berubah,
//           13 input tidak valid, 1 lainnya (boleh diulang).
// Env:
//   OPINI_ANON_SALT  bila diisi, nama pengulas diganti pseudonim dan avatar dibuang (rekam fixture).
//   OPINI_PAUSE_MS   jeda antar-halaman (bawaan 800 ms).
//   OPINI_GPLAY_MODULE  path modul pengganti google-play-scraper (KHUSUS test kontrak/runner).
import { createInterface } from 'node:readline';
import { pathToFileURL } from 'node:url';
import { collect, parseRequest, classifyError, EXIT } from './lib.mjs';

let cancelled = false;
let exiting = false;

function emit (obj) {
  process.stdout.write(JSON.stringify(obj) + '\n');
}

function log (msg, level = 'info') {
  emit({ type: 'log', level, msg });
}

// Tunggu stdout terkuras sebelum keluar supaya baris terakhir tidak hilang di pipe.
function finish (code) {
  if (exiting) return;
  exiting = true;
  process.exitCode = code;
  process.stdout.write('', () => process.exit(code));
}

// Baca Request: baris pertama yang bisa di-parse sebagai JSON (atau gabungan baris bila Request
// dikirim berformat rapi). Sisa baris dipantau untuk {"type":"cancel"}.
function readRequest () {
  return new Promise((resolve, reject) => {
    const rl = createInterface({ input: process.stdin, crlfDelay: Infinity });
    let buf = '';
    let got = false;
    rl.on('line', (line) => {
      const s = line.replace(/^﻿/, '').trim();
      if (!s) return;
      if (!got) {
        buf += s;
        try {
          JSON.parse(buf);
        } catch {
          return; // mungkin JSON multi-baris
        }
        got = true;
        resolve(buf);
        return;
      }
      try {
        const m = JSON.parse(s);
        if (m && m.type === 'cancel') cancelled = true;
      } catch {
        // abaikan baris kontrol rusak
      }
    });
    rl.on('close', () => {
      if (!got) {
        if (buf) resolve(buf); // biar parseRequest yang melaporkan JSON rusak
        else reject(Object.assign(new Error('stdin kosong: Request tidak diterima'), { code: EXIT.BAD_INPUT }));
      }
    });
  });
}

process.on('SIGTERM', () => { cancelled = true; });
process.on('SIGINT', () => { cancelled = true; });
process.stdout.on('error', (e) => {
  if (e.code === 'EPIPE') finish(EXIT.UNKNOWN);
});

async function loadGplay () {
  const alt = process.env.OPINI_GPLAY_MODULE;
  const mod = alt ? await import(pathToFileURL(alt).href) : await import('google-play-scraper');
  return mod.default;
}

async function main () {
  let req;
  try {
    req = parseRequest(await readRequest());
  } catch (e) {
    log(String(e.message || e), 'error');
    finish(e.code === EXIT.BAD_INPUT ? EXIT.BAD_INPUT : classifyError(e));
    return;
  }
  const pauseMs = Number.parseInt(process.env.OPINI_PAUSE_MS ?? '', 10);
  log(`mulai: kata kunci "${req.term}", limit ${req.limit}, gl=${req.country} hl=${req.lang}`);
  try {
    const gplay = await loadGplay();
    const res = await collect(req, {
      gplay,
      emit,
      log: (m) => log(m),
      cancelled: () => cancelled,
      pauseMs: Number.isFinite(pauseMs) ? pauseMs : undefined,
      anonSalt: process.env.OPINI_ANON_SALT || undefined
    });
    if (cancelled) log('dibatalkan lewat stdin/sinyal', 'warn');
    emit({ type: 'done', count: res.count, truncated: res.truncated });
    finish(EXIT.OK);
  } catch (e) {
    const code = classifyError(e);
    log(String(e.message || e), 'error');
    finish(code);
  }
}

main();

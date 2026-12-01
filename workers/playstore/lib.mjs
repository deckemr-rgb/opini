// Worker Play Store opini — logika murni + loop koleksi (kontrak JSONL, KONSEP §5).
// Dipisah dari playstore.mjs supaya bisa diuji dengan klien gplay palsu (node --test).
import { createHmac } from 'node:crypto';

export const COLLECTOR = 'gplay';
export const PLATFORM = 'playstore';

// Kode keluar (KONSEP §5; sama dengan internal/collect.Exit*).
export const EXIT = Object.freeze({ OK: 0, RATE_LIMITED: 10, BANNED: 11, PLATFORM: 12, BAD_INPUT: 13, UNKNOWN: 1 });

export class WorkerError extends Error {
  constructor (code, message, cause) {
    super(message);
    this.code = code;
    if (cause) this.cause = cause;
  }
}

// Ambil field Request dengan beberapa ejaan: Go tanpa tag json mengirim "RunID"/"Since",
// draf kontrak memakai snake_case ("run_id"/"since").
function pick (obj, ...names) {
  for (const n of names) {
    if (obj[n] !== undefined && obj[n] !== null) return obj[n];
  }
  const lower = new Map(Object.keys(obj).map((k) => [k.toLowerCase().replace(/_/g, ''), k]));
  for (const n of names) {
    const k = lower.get(n.toLowerCase().replace(/_/g, ''));
    if (k !== undefined && obj[k] !== undefined && obj[k] !== null) return obj[k];
  }
  return undefined;
}

// Waktu nol Go ("0001-01-01T00:00:00Z") dan string kosong = tidak dibatasi.
function parseTime (v, field) {
  if (v === undefined || v === null || v === '') return null;
  if (typeof v !== 'string') throw new WorkerError(EXIT.BAD_INPUT, `${field} bukan string waktu`);
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) throw new WorkerError(EXIT.BAD_INPUT, `${field} tidak valid: ${v}`);
  if (d.getUTCFullYear() <= 1) return null;
  return d;
}

export const DEFAULT_LIMIT = 200;
export const MAX_LIMIT = 5000;

// parseRequest memvalidasi Request JSON dari stdin. Galat → WorkerError(13).
export function parseRequest (text) {
  let obj;
  try {
    obj = JSON.parse(text);
  } catch (e) {
    throw new WorkerError(EXIT.BAD_INPUT, 'Request bukan JSON valid: ' + e.message);
  }
  if (!obj || typeof obj !== 'object' || Array.isArray(obj)) {
    throw new WorkerError(EXIT.BAD_INPUT, 'Request harus objek JSON');
  }
  const type = pick(obj, 'type');
  if (type !== undefined && type !== 'request') throw new WorkerError(EXIT.BAD_INPUT, 'baris pertama bukan request: ' + type);
  const contract = pick(obj, 'contract');
  if (contract !== undefined && contract !== 1) throw new WorkerError(EXIT.BAD_INPUT, 'versi kontrak tidak didukung: ' + contract);
  const query = String(pick(obj, 'Query', 'query') ?? '').trim();
  const variant = String(pick(obj, 'Variant', 'variant') ?? '').trim();
  const term = variant || query;
  if (!term) throw new WorkerError(EXIT.BAD_INPUT, 'Query kosong');
  if (term.length > 200) throw new WorkerError(EXIT.BAD_INPUT, 'Query terlalu panjang (>200)');
  const since = parseTime(pick(obj, 'Since', 'since'), 'Since');
  const until = parseTime(pick(obj, 'Until', 'until'), 'Until');
  if (since && until && since > until) throw new WorkerError(EXIT.BAD_INPUT, 'Since setelah Until');
  let limit = pick(obj, 'Limit', 'limit');
  if (limit === undefined || limit === 0) limit = DEFAULT_LIMIT;
  if (!Number.isInteger(limit) || limit < 0) throw new WorkerError(EXIT.BAD_INPUT, 'Limit tidak valid');
  limit = Math.min(limit, MAX_LIMIT);
  const sortMode = String(pick(obj, 'SortMode', 'sort_mode') ?? 'latest') || 'latest';
  if (!['latest', 'top', 'relevance'].includes(sortMode)) {
    throw new WorkerError(EXIT.BAD_INPUT, 'SortMode tidak dikenal: ' + sortMode);
  }
  const cursorRaw = pick(obj, 'Cursor', 'cursor') ?? '';
  const cursor = cursorRaw ? decodeCursor(String(cursorRaw)) : null;
  return {
    runId: pick(obj, 'RunID', 'run_id') ?? 0,
    query,
    term,
    since,
    until,
    limit,
    sortMode,
    deep: Boolean(pick(obj, 'Deep', 'deep')),
    cursor,
    // Kode negara/bahasa tetap Indonesia (tugas M2); bisa diganti lewat Request untuk uji.
    country: String(pick(obj, 'Country', 'country') ?? 'id'),
    lang: String(pick(obj, 'Lang', 'lang', 'hl') ?? 'id')
  };
}

// Cursor = base64url JSON {a: indeks aplikasi, id: appId, t: token halaman ulasan}.
export function encodeCursor (c) {
  return Buffer.from(JSON.stringify({ a: c.appIndex, id: c.appId, t: c.token ?? null }), 'utf8').toString('base64url');
}

export function decodeCursor (s) {
  try {
    const o = JSON.parse(Buffer.from(s, 'base64url').toString('utf8'));
    if (!Number.isInteger(o.a) || o.a < 0 || typeof o.id !== 'string') throw new Error('bentuk salah');
    return { appIndex: o.a, appId: o.id, token: o.t ?? null };
  } catch (e) {
    throw new WorkerError(EXIT.BAD_INPUT, 'Cursor tidak valid: ' + e.message);
  }
}

// Token pencocokan: kata ≥ 3 huruf dari kata kunci (huruf kecil).
function queryTokens (term) {
  return term.toLowerCase().split(/[^\p{L}\p{N}]+/u).filter((t) => t.length >= 3);
}

// matchType: ulasan yang teksnya memuat frasa kata kunci (atau semua tokennya) = keyword_match;
// selebihnya ulasan dari aplikasi hasil pencarian = weak_match (skema run_items, ADR M2-playstore).
export function matchType (text, term) {
  const t = (text || '').toLowerCase();
  const phrase = term.toLowerCase().trim();
  if (phrase && t.includes(phrase)) return 'keyword_match';
  const toks = queryTokens(term);
  if (toks.length > 0 && toks.every((k) => t.includes(k))) return 'keyword_match';
  return 'weak_match';
}

// Pseudonim nama pengulas untuk fixture (bukan pengganti HMAC per scope di sisi Go).
export function anonName (name, salt) {
  const h = createHmac('sha256', salt).update(String(name ?? '')).digest('hex').slice(0, 10);
  return 'pengulas_' + h;
}

// Sapaan + nama pada balasan pengembang ("Kak Suratin") dan pola kontak di teks.
const HONORIFIC_RE = /\b(Kak|Kakak|Kk|Bapak|Ibu|Pak|Bu|Sdr|Sdri|Saudara|Saudari|Mas|Mbak)(\.?\s+)(\p{Lu}[\p{L}']*(?:[ \t]+\p{Lu}[\p{L}']*){0,2})/gu;
const CONTACT_RE = [
  [/[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}/g, '[email]'],
  [/(?<![\w-])(?:\+62|62|0)8[0-9][0-9 -]{6,13}[0-9](?![\w-])/g, '[telepon]'],
  [/(?<![\w-])[0-9]{16}(?![\w-])/g, '[nik]']
];

const escRe = (x) => x.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

// redactText dipakai hanya pada mode anonim (rekam fixture): nama pengulas, sapaan + nama, kontak.
export function redactText (text, userName) {
  if (text === null || text === undefined) return text;
  let out = String(text);
  const name = String(userName ?? '').trim();
  if (name.length >= 3) out = out.replace(new RegExp(escRe(name), 'giu'), '[nama]');
  for (const tok of name.split(/\s+/).filter((t) => t.length >= 3)) {
    out = out.replace(new RegExp('(?<!\\p{L})' + escRe(tok) + '(?!\\p{L})', 'giu'), '[nama]');
  }
  out = out.replace(HONORIFIC_RE, (m, h, sp, n) => (n.startsWith('[nama]') ? m : h + sp + '[nama]'));
  for (const [re, rep] of CONTACT_RE) out = out.replace(re, rep);
  return out;
}

// mapReview mengubah ulasan google-play-scraper menjadi baris item kontrak.
// Galat struktur (id/tanggal hilang) = platform berubah (exit 12).
export function mapReview (rv, app, term, opts = {}) {
  if (!rv || typeof rv !== 'object' || !rv.id || !rv.date) {
    throw new WorkerError(EXIT.PLATFORM, 'struktur ulasan berubah (id/date kosong)');
  }
  const created = new Date(rv.date);
  if (Number.isNaN(created.getTime())) throw new WorkerError(EXIT.PLATFORM, 'tanggal ulasan tidak terbaca: ' + rv.date);
  const url = rv.url || `https://play.google.com/store/apps/details?id=${encodeURIComponent(app.appId)}&reviewId=${encodeURIComponent(rv.id)}`;
  const anonymize = Boolean(opts.anonSalt);
  const author = { handle: anonymize ? anonName(rv.userName, opts.anonSalt) : String(rv.userName ?? '') };
  if (!anonymize && rv.userImage) author.avatar_url = rv.userImage;
  const metrics = {};
  if (Number.isFinite(rv.thumbsUp)) metrics.like = rv.thumbsUp;
  if (Number.isFinite(rv.score)) metrics.rating_x10 = Math.round(rv.score * 10);
  const item = {
    type: 'item',
    platform: PLATFORM,
    native_id: String(rv.id),
    url,
    url_public: url, // URL ulasan tidak memuat nama pengulas
    author,
    title: app.title || app.appId,
    text: anonymize ? redactText(rv.text ?? '', rv.userName) : String(rv.text ?? ''),
    created_at: created.toISOString(),
    created_at_precision: 'exact',
    match_type: matchType(rv.text, term),
    metrics,
    lang: opts.lang || 'id',
    collector: COLLECTOR,
    raw: {
      app_id: app.appId,
      app_title: app.title ?? null,
      app_url: app.url ?? null,
      developer: app.developer ?? null,
      score: rv.score ?? null,
      version: rv.version ?? null,
      reply_text: anonymize ? redactText(rv.replyText ?? null, rv.userName) : (rv.replyText ?? null),
      reply_date: rv.replyDate ?? null,
      criterias: Array.isArray(rv.criterias) ? rv.criterias : []
    }
  };
  if (app.icon) {
    item.image_url = app.icon;
    item.media = [{ type: 'thumbnail', url: app.icon }];
  }
  return item;
}

// classifyError memetakan galat pustaka/jaringan ke kode keluar kontrak.
export function classifyError (err) {
  if (err instanceof WorkerError) return err.code;
  const status = err && (err.status ?? err.statusCode ?? (err.response && err.response.statusCode));
  if (status === 429 || status === 403 || status === 503) return EXIT.RATE_LIMITED;
  if (status === 400 || status === 404) return EXIT.PLATFORM;
  const msg = String((err && err.message) || '');
  if (/\b429\b|too many requests|captcha|unusual traffic/i.test(msg)) return EXIT.RATE_LIMITED;
  // Galat parsing respons (struktur JSON/HTML berubah).
  if (err instanceof SyntaxError || err instanceof TypeError || /Unexpected token|Cannot read propert|is not iterable/i.test(msg)) {
    return EXIT.PLATFORM;
  }
  return EXIT.UNKNOWN; // jaringan/timeout: boleh diulang
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// collect menjalankan pencarian aplikasi lalu mengambil ulasan terbaru per aplikasi.
// deps: {gplay, emit(obj), cancelled(): bool, pauseMs, anonSalt, log(msg)}.
// Mengembalikan {count, truncated}. Galat dilempar (dipetakan classifyError oleh pemanggil).
export async function collect (req, deps) {
  const { gplay, emit } = deps;
  const cancelled = deps.cancelled || (() => false);
  const log = deps.log || (() => {});
  const pauseMs = deps.pauseMs ?? 800;
  const numApps = req.deep ? 8 : 3;
  const pageSize = req.deep ? 150 : 100;
  const maxPages = deps.maxPages ?? (req.deep ? 40 : 10); // batas halaman per aplikasi

  let apps;
  try {
    apps = await gplay.search({ term: req.term, lang: req.lang, country: req.country, num: numApps });
  } catch (e) {
    throw wrap(e, 'cari aplikasi');
  }
  if (!Array.isArray(apps)) throw new WorkerError(EXIT.PLATFORM, 'hasil search bukan array');
  apps = apps.filter((a) => a && typeof a.appId === 'string' && a.appId);
  log(`aplikasi ditemukan: ${apps.map((a) => a.appId).join(', ') || '(tidak ada)'}`);

  let start = 0;
  let token = null;
  if (req.cursor) {
    const i = apps.findIndex((a) => a.appId === req.cursor.appId);
    if (i >= 0) {
      start = i;
      token = req.cursor.token;
    } else {
      start = Math.min(req.cursor.appIndex, apps.length);
    }
  }

  let count = 0;
  let truncated = false;
  const seen = new Set();
  for (let ai = start; ai < apps.length; ai++) {
    const app = apps[ai];
    let first = true;
    let pages = 0;
    while (true) {
      if (cancelled()) return { count, truncated: true };
      if (count >= req.limit) return { count, truncated: true };
      if (!first || ai > start) await sleep(pauseMs);
      first = false;
      let page;
      try {
        page = await gplay.reviews({
          appId: app.appId,
          lang: req.lang,
          country: req.country,
          sort: req.sortMode === 'top' || req.sortMode === 'relevance' ? gplay.sort.HELPFULNESS : gplay.sort.NEWEST,
          num: pageSize,
          paginate: true,
          nextPaginationToken: token
        });
      } catch (e) {
        throw wrap(e, `ulasan ${app.appId}`);
      }
      if (!page || !Array.isArray(page.data)) throw new WorkerError(EXIT.PLATFORM, 'respons ulasan tanpa data[]');
      let olderThanSince = false;
      let consumed = 0; // jumlah ulasan halaman ini yang sudah diproses
      for (const rv of page.data) {
        consumed++;
        const item = mapReview(rv, app, req.term, { anonSalt: deps.anonSalt, lang: req.lang });
        const t = new Date(item.created_at);
        if (req.until && t > req.until) continue;
        if (req.since && t < req.since) {
          // Urutan NEWEST menurun: ulasan berikutnya pasti lebih lama.
          if (req.sortMode === 'latest') { olderThanSince = true; break; }
          continue;
        }
        if (seen.has(item.native_id)) continue;
        seen.add(item.native_id);
        emit(item);
        count++;
        if (count >= req.limit) break;
      }
      const pageToken = token;
      token = page.nextPaginationToken || null;
      if (count >= req.limit) {
        // Halaman belum habis: cursor menunjuk halaman ini lagi (duplikat diserap UNIQUE native_id),
        // supaya ulasan sisa halaman tidak terlewat saat dilanjutkan.
        const rest = consumed < page.data.length && !olderThanSince;
        const nextPage = !olderThanSince && Boolean(token);
        truncated = rest || nextPage || ai < apps.length - 1;
        if (truncated) {
          const c = rest
            ? { appIndex: ai, appId: app.appId, token: pageToken }
            : nextPage ? { appIndex: ai, appId: app.appId, token } : { appIndex: ai + 1, appId: apps[ai + 1].appId, token: null };
          emit({ type: 'checkpoint', cursor: encodeCursor(c) });
        }
        return { count, truncated };
      }
      if (olderThanSince || !token) break;
      if (++pages >= maxPages) {
        // Rentang tanggal belum habis tapi batas halaman tercapai.
        truncated = true;
        log(`batas ${maxPages} halaman tercapai untuk ${app.appId}`);
        break;
      }
      emit({ type: 'checkpoint', cursor: encodeCursor({ appIndex: ai, appId: app.appId, token }) });
    }
    token = null;
    if (ai + 1 < apps.length) {
      emit({ type: 'checkpoint', cursor: encodeCursor({ appIndex: ai + 1, appId: apps[ai + 1].appId, token: null }) });
    }
  }
  return { count, truncated };
}

function wrap (e, ctx) {
  const code = classifyError(e);
  const err = new WorkerError(code, `${ctx}: ${(e && e.message) || e}`, e);
  return err;
}

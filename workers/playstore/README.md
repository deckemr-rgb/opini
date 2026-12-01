# Worker Play Store (Node)

Kontrak JSONL KONSEP §5 (`internal/collect/external`). Tanpa akun, endpoint publik saja.

- **stdin**: baris 1 = Request JSON. Bentuk `WireRequest` runner (`{"type":"request","contract":1,"query":…,"since":…,"limit":…}`)
  dan bentuk `collect.Request` Go tanpa tag (`Query`/`Since`/`Until`/`Limit`/`Cursor`/`Deep`) sama-sama diterima.
  Baris berikutnya boleh `{"type":"cancel"}` → berhenti rapi, `done` dengan `truncated:true`, exit 0.
- **Alur**: `search` aplikasi (gl=id, hl=id; 3 aplikasi, 8 bila `deep`) → ulasan urut terbaru per aplikasi, halaman
  100 (150 bila `deep`), berhenti saat ulasan lebih lama dari `since` atau batas halaman (10/40 per aplikasi).
  `sort_mode` `top`/`relevance` memakai urutan HELPFULNESS (filter tanggal tetap diterapkan, tanpa berhenti dini).
- **Item**: `native_id` = reviewId, `url`/`url_public` = URL ulasan (tanpa nama pengulas), `author.handle` = nama
  tampilan pengulas (+`avatar_url`) — dipseudonimkan di Go (HMAC per scope), `title` = nama aplikasi,
  `created_at_precision` = `exact`, `metrics` = `like` (thumbsUp) + `rating_x10`, `media`/`image_url` = ikon aplikasi,
  `match_type` = `keyword_match` bila teks ulasan memuat frasa/semua token kata kunci, selain itu `weak_match`
  (ulasan aplikasi hasil pencarian; nilai sah di `run_items`). `raw` = app_id, versi, balasan pengembang.
- **Cursor** (`checkpoint`): base64url `{a: indeks aplikasi, id: appId, t: token halaman}`. Bila limit tercapai di
  tengah halaman, cursor menunjuk halaman itu lagi (duplikat diserap `UNIQUE(platform,native_id)`, tanpa celah).
- **Exit**: 0 selesai · 10 HTTP 429/403/503 atau captcha · 12 struktur respons berubah (parse) / 400/404 ·
  13 Request tidak valid · 1 lainnya (jaringan, boleh diulang). 11 tidak dipakai (tanpa akun).
- **Env**: `OPINI_PAUSE_MS` (jeda antar-halaman, bawaan 800), `OPINI_ANON_SALT` (mode rekam fixture: nama pengulas →
  `pengulas_<hmac10>`, avatar dibuang, nama/sapaan "Kak X", telepon, email, NIK di teks & balasan dimasking),
  `OPINI_GPLAY_MODULE` (khusus test: modul pengganti pustaka).

```bash
npm_config_cache='E:\opini-data\npm-cache' npm ci
npm test                                   # node --test (pakai klien palsu, tanpa jaringan)
# rekam ulang fixture (jaringan, ≤50 ulasan):
echo '{"query":"bpjs","since":"2026-11-20T00:00:00Z","limit":40}' | OPINI_ANON_SALT=$(node -p "crypto.randomBytes(16).toString('hex')") node playstore.mjs > ../../testdata/playstore/bpjs.jsonl
```

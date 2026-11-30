# Gelombang 2 — Pencarian live (M1): kontrak bersama

Semua agen gelombang 2 membaca file ini + `docs/tasks/00-common.md`. Hasil gelombang 1 sudah di-merge ke `main`
(server+auth, UI/views, ops/doctor, imgproxy+netsafe, ingest+pseudo+jsonl, collect news/youtube). Baca kode
paket-paket itu sebelum mulai — JANGAN menulis ulang, gunakan.

## Alur
0. CATATAN gelombang 1: GDELT memakai `sourcecountry:indonesia` (IDN ditolak GDELT) dan tidak andal dari IP ini (429); tautan gnews tidak bisa di-resolve (url_resolved=false, tautan tetap mengarah ke news.google.com yang mengalihkan di browser). Kanal news memakai collector `portal` (agen PORTAL, `internal/collect/portal`, `Name()` "portal") + `gdelt` + `gnews`; prioritas tampilan kartu: portal > gdelt > gnews.
1. `POST /api/search` (form dari `views.PencarianForm` atau JSON `{query, variants[], channels[], since, until,
   mode, targets{}}`) → buat `search_sessions` (uuid), satu `collection_runs` per (kanal × varian; varian kosong =
   query utama) dengan `search_session_id`, lalu insert job River ber-priority 1 ke antrean `collect` →
   redirect 303 ke `/pencarian/{id}` (htmx: `HX-Redirect`).
2. Job `collect` (args `{run_id}`) memanggil collector sesuai `collection_runs.collector`
   (`gdelt`, `gnews`, `ytdlp`; telegram belum — tandai run `gagal` dengan error_code `belum_tersedia`), mengalirkan
   `collect.RawItem` → per batch ≤25 item dalam satu transaksi `ingest.Upsert(...)` (scope = `session:<uuid>`)
   → commit → `pg_notify('search_events', payload)` dengan payload JSON berisi ID saja, < 8000 byte (pecah bila
   perlu): `{"sid":"<uuid>","ch":"news","pks":[1,2,3]}`. Update `collection_runs` (status, items_found, items_new,
   started_at/finished_at, error) dan kirim `{"sid":..,"type":"progress"}`. Untuk item ber-gambar: `imgproxy.Enqueue`
   + job `thumbs` (args `{hash}`, priority 1 bila sesi aktif). Untuk berita: job `enrich_article` (args
   `{post_pk}`; go-trafilatura via `news.EnrichArticle`; konkurensi 8; update teks/og:image/canonical) dan
   `linkresolve` untuk `url_resolved=false` (gnews). Setelah job pengayaan / thumbs selesai:
   `pg_notify('post_updates', '{"pks":[..]}')`.
3. Semua job River idempoten (upsert, ON CONFLICT), `MaxAttempts` wajar, galat rate-limit → snooze/backoff.
   Antrean: `collect` (MaxWorkers 6), `ingest`, `enrich_article` (8), `thumbs` (8), `linkresolve` (4). Antrean
   `gpu` TIDAK dikonsumsi `opini.exe` (hanya opini-gpu).
4. Sesi selesai bila semua run selesai/gagal → `search_sessions.status='selesai'`, notify
   `{"sid":..,"type":"done"}`.

## SSE `GET /api/search/{id}/stream`
- Dikecualikan dari gzip/timeout (path berakhiran `/stream`); `http.ResponseController.SetWriteDeadline(time.Time{})`;
  header `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`; `Flush()` tiap
  event; heartbeat komentar `: hb` tiap 15 detik.
- Saat connect (dan setiap reconnect): kirim `snapshot-<kanal>` (HTML ≤24 kartu teratas, untuk `hx-swap=innerHTML`)
  untuk setiap kanal sesi, lalu `stats` lengkap, lalu `progress`, baru inkremen. Server melacak `post_pk` terkirim
  PER KONEKSI. Tidak bergantung Last-Event-ID.
- Inkremen: `items-<kanal>` berisi HTML kartu baru (`views.MediaCard`) untuk `hx-swap=beforeend`;
  `card-update` = HTML kartu dengan `hx-swap-oob="outerHTML"` (id `card-{pk}`) saat post terkirim diperbarui
  (gambar siap → src `/img/{hash}?v=1`, enrich, sentimen); `stats` JSON (bentuk PROMPT §7) maks tiap ~2 detik
  (throttle, hanya bila berubah); `progress` (HTML oob strip progres per kanal atau JSON — pilih satu, konsisten
  dengan live.js); `channel_error` (HTML chip oob); `done`.
- Hub: SATU koneksi `LISTEN search_events` + `LISTEN post_updates` (pgx, reconnect otomatis dengan backoff),
  fan-out ke subscriber per sesi. Jaring pengaman: polling `run_items.first_seen_at > cursor` per sesi tiap 2 detik
  dan rekonsiliasi penuh tiap 15 detik. Harus lulus juga bila worker & serve proses terpisah (notify lewat DB).
- Kartu diambil dengan `WHERE post_pk = ANY($1)` + render templ. Coder (role) tidak boleh melihat `source_url`:
  untuk coder, tombol memakai `url_public` dan nama sumber pseudonim; `authors_private` hanya admin.

## Halaman `/pencarian/{id}` (PROMPT §5.4B)
Strip progres per kanal (ikon, hitungan live, status ⏳/✓/⚠/⏸, progress bar), 4 KPI live (total hasil, sumber unik,
sentimen bersih + donut mini — sentimen "menyusul" bila belum ada label, engagement total), grid chart live
(ChartCard; entitas & klaster `active=false`), tab Galeri (SectionCard + Carousel per kanal, maks 24 kartu DOM,
pill "+N baru", "Lihat semua (N)" → `/explorer?sid=..&ch=..`), Tautan & Media (tautan paling banyak dibagikan
dari `post_links` + berita; video YouTube paling banyak dirujuk; galeri gambar), Daftar padat (keyset 100 baris +
"Muat lagi" `hx-trigger="revealed"`, maks 500 baris DOM), Timeline; rail kanan: "Baru masuk" (5), notifikasi kanal,
tombol "Simpan sebagai Survei" (POST `/api/search/{id}/promote`, boleh stub 501 dengan pesan "Tersedia di M2"),
"Ekspor cepat CSV" (GET `/api/search/{id}/export.csv` — kolom tanpa handle, url_public, masking pseudo.Mask),
"Buat ringkasan AI" (disabled "Aktif mulai M5"), region `aria-live="polite"` ringkasan tiap 15 detik & saat selesai.
Membuka ulang URL memulihkan seluruh state dari DB (render server-side awal + SSE snapshot).

## Stats (Go, SQL agregat per sesi)
`total`, `by_channel`, `sentiment{pos,neu,neg,pending}` (dari `labels` task sentiment; semua pending dulu),
`timeline` (per jam, per kanal untuk area bertumpuk: `{"series":{"news":[[ts,n],...]}}` boleh diperluas, catat di
live.js), `top_terms` (`ingest.TopTerms` atas `text_norm`), `top_hashtags`, `top_entities` [], `top_domains`,
`top_links` (url, title, shares, img `/img/..`), `top_videos` (id, title, refs), `regions` {}, `geo_coverage` 0,
`hours` [[hari,jam,n]]. Inkremental: cache per sesi di memori, hitung ulang maks tiap 2 detik.

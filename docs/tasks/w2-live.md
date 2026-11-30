# Gelombang 2 — agen LIVE: SSE hub, kartu, halaman hasil, rute

Baca `docs/tasks/00-common.md` + `docs/tasks/w2-kontrak.md` + `docs/tasks/w2-backend.md` (API yang disediakan
agen backend — signature persis; agen backend bekerja PARALEL di worktree lain, jadi untuk kompilasi lokal buat
file sementara `internal/search/zz_stub_backend.go` dengan signature yang sama yang TIDAK kamu commit — atau
commit dengan build tag `//go:build stubbackend` — orkestrator yang menggabungkan).

## File milikmu
`internal/search/hub.go`, `internal/search/sse.go`, `internal/search/cards.go`, `internal/search/routes.go`,
`internal/search/pages.go`, `internal/search/*_live_test.go`, `internal/web/views/hasil*.templ` (+ `_templ.go`),
`internal/web/views/explorer*.templ`, `web/static/js/live.js`, `web/static/js/charts.js` (penyesuaian bentuk stats),
`internal/server/routes_img.go` (wiring `/img/{hash}` → `imgproxy.Service` lewat `server.Extras`).

## Wajib
1. Hub (`hub.go`): satu goroutine LISTEN `search_events` & `post_updates` (koneksi pgx khusus dari pool:
   `pool.Acquire` → `conn.Conn().WaitForNotification`, reconnect backoff), subscriber per sesi (channel ber-buffer,
   drop/coalesce bila penuh — jangan blokir hub), jaring pengaman polling 2 s (`run_items.first_seen_at > cursor`
   per sesi aktif yang punya subscriber) & rekonsiliasi 15 s.
2. SSE (`sse.go`) sesuai w2-kontrak: snapshot per kanal + stats + progress saat connect, set terkirim per koneksi,
   `items-<kanal>`, `card-update` (oob outerHTML), `stats` throttle 2 s, `progress`, `channel_error`, `done`,
   heartbeat 15 s, `SetWriteDeadline(time.Time{})`, Flush tiap event. Data multi-baris HTML: tiap baris diawali
   `data: `. Auth wajib (route lewat `s.Protected`).
3. `cards.go`: query post + author (nama tampilan: berita = outlet; lainnya = nama penulis didekripsi HANYA untuk
   peran admin/peneliti, coder → pseudonim "Akun #<8 hex author_hash>") → `views.CardVM`: ImageURL `/img/{image_hash}`
   (placeholder bila kosong), DateBadge/RelTime via `internal/web` format, Title segmen via `ingest.Highlight`
   (terms sesi), WeakMatch dari run_items.match_type, Sentiment dari labels (else "pending"), URL = source_url
   (coder: url_public), YouTubeID untuk youtube, Vertical untuk shorts/tiktok/reels, Kind video/article/post/review.
4. Halaman hasil (`hasil*.templ`, `pages.go`) sesuai w2-kontrak §Halaman: render awal server-side lengkap dari DB
   (memulihkan state), `<div hx-ext="sse" sse-connect="/api/search/{id}/stream">`, track per kanal
   `<div id="track-<kanal>" sse-swap="items-<kanal>" hx-swap="beforeend">` dan snapshot `sse-swap="snapshot-<kanal>"
   hx-swap="innerHTML"` (boleh elemen pembungkus berbeda), `<div id="stats-sink" sse-swap="stats" hx-swap="none"
   hidden>`, strip progres, KPI, ChartCard grid, tab (Galeri/Tautan & Media/Daftar padat/Timeline — tab via
   `hx-get` fragmen atau Alpine CSP), rail kanan. Tinggi strip progres + KPI ≤120 px agar galeri terlihat di
   1536×730. Explorer dasar `/explorer` (FTS `tsv @@ websearch_to_tsquery('simple', q)`, filter kanal/sid, keyset
   100 + "Muat lagi" revealed, galeri+tabel).
5. `routes.go` (`init()` → `server.Extras = append(...)`): `POST /api/search` (ParseCreateForm → CreateSession → 303/HX-Redirect),
   `GET /pencarian/{id}`, `GET /api/search/{id}/stream`, `POST /api/search/{id}/promote` (501 + pesan),
   `GET /api/search/{id}/export.csv`, `GET /api/search/{id}/list?after=` (fragmen daftar padat),
   `GET /api/search/{id}/links` (fragmen Tautan & Media), `GET /explorer`, `GET /api/posts` (keyset JSON/fragmen).
6. `live.js`: satu EventSource per tab (lewat htmx-ext-sse), tangani `htmx:sseBeforeMessage` untuk `stats` (JSON →
   `Charts.update`) & progress/done; pangkas track >24 kartu (hapus yang tertua, tambah pill "+N baru");
   pengumuman aria-live tiap 15 s; tidak ada innerHTML untuk data JSON. Update `charts.js` bila bentuk stats
   berbeda dari asumsi agen UI.
7. Test: hub menerima NOTIFY & meneruskan ke subscriber sesi yang benar (testpg); SSE handler mengirim snapshot →
   stats → inkremen tanpa duplikat (httptest + parser SSE sederhana), reconnect mengirim snapshot lagi; coder tidak
   melihat source_url/nama asli (integration); XSS: post berjudul `<img src=x onerror=alert(1)>` dirender ter-escape.

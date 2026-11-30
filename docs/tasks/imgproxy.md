# Tugas agen IMGPROXY — klien aman (anti-SSRF) + proksi thumbnail

Rujukan: PROMPT §5.4C "Pipeline gambar" — SETIAP poin punya unit test.

## File milikmu
`internal/netsafe/**`, `internal/imgproxy/**`, `testdata/img/**`.

## Wajib
1. `internal/netsafe`: `NewClient(opts Options) *http.Client`:
   - hanya skema http/https dan port 80/443;
   - `net.Dialer.Control` menolak IP loopback, privat (10/8, 172.16/12, 192.168/16), link-local (169.254/16,
     fe80::/10), CGNAT 100.64/10, ULA fc00::/7, multicast, 0.0.0.0/8, unspecified, broadcast, IPv4-mapped IPv6
     (cek setelah `Unmap()` juga) — pengecekan di tingkat dial juga menahan DNS rebinding;
   - `Transport.Proxy = nil` (tidak memakai proxy env);
   - `CheckRedirect` maksimal 3 dan validasi ulang tiap hop (skema + port);
   - Timeout total 10 s, `ResponseHeaderTimeout` 5 s; tanpa header Referer; UA generik
     `Mozilla/5.0 (compatible; OpiniResearch/0.1)`;
   - `Options.AllowLoopbackForTest` hanya untuk test (tidak bisa diset dari config produksi);
   - `ExpandURL(ctx, client, url)` untuk linkresolve: HEAD, fallback GET, ikuti ≤3 redirect, kembalikan URL final.
2. `internal/imgproxy`: `Key(url) string` = hex sha256(url). `Service{DB *pgxpool.Pool; Dir string; Client
   *http.Client; QuotaBytes int64; Log *slog.Logger; OnReady func(hash string)}`.
   - `Enqueue(ctx, url, platform) (key string, err error)` → upsert `img_cache` (status `pending`).
   - `Fetch(ctx, key) error`: unduh via netsafe; `io.LimitReader` 2 MB (+1 byte untuk deteksi kelebihan → tolak);
     `http.DetectContentType` hanya image/jpeg, image/png, image/gif, image/webp (daftarkan decoder
     `golang.org/x/image/webp`); `image.DecodeConfig` SEBELUM decode: tolak >6000 px per sisi atau >24 MP; decode;
     resize ke lebar 480 (proporsional, tidak upscale) dengan `x/image/draw` CatmullRom; encode JPEG q=78; tulis
     atomik ke `Dir\<2 char>\<hash>.jpg`; update `img_cache` ok/bytes/fetched_at; gagal → `failed` + error,
     negative cache 24 jam (Fetch dalam 24 jam langsung gagal tanpa jaringan). Panggil `OnReady` bila sukses.
   - `Prefetcher`: konkurensi 8, maksimal 2 per host, `singleflight` per URL; prioritas (antrean prioritas
     sederhana: sesi pencarian aktif & IG/FB/TikTok lebih dulu).
   - `Evict(ctx)`: LRU — hapus file `last_access` tertua sampai total ≤ QuotaBytes (default 5 GB).
3. `ServeHTTP` untuk `GET /img/{hash}` (pemanggil membungkus auth): hash wajib 64 hex; hanya kunci, query string
   apa pun (mis. `?url=`) ditolak 400 kecuali `v` (cache-buster `?v=1`); file ada → `Content-Type: image/jpeg`,
   `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'`, `Cache-Control: private,
   max-age=31536000, immutable`, update `last_access` (ringan/async); belum ada → JANGAN menunggu jaringan >300 ms:
   picu fetch di latar (singleflight, context terpisah dengan timeout sendiri), tunggu maks 300 ms, bila belum
   selesai kembalikan placeholder SVG kanal (dibuat kode, warna kanal PROMPT §5.1, `image/svg+xml`,
   `Cache-Control: no-store`). Hash tak dikenal di `img_cache` → placeholder generik 404-less (200 + no-store).
   SVG eksternal tidak pernah dilayani.
4. Test (WAJIB lulus, tempel output): 127.0.0.1, 10.0.0.1, 169.254.169.254, [::1], `::ffff:127.0.0.1` ditolak;
   redirect ke 169.254.169.254 ditolak (httptest + AllowLoopbackForTest untuk hop pertama, hop kedua ke link-local
   tetap ditolak — pastikan pemeriksaan per-IP tetap aktif untuk IP selain loopback saat mode test); port 8080
   ditolak (di luar mode test); file 3 MB ditolak; PNG 20000×20000 (header PNG kecil dengan IHDR besar) ditolak
   sebelum decode; SVG ditolak; JPEG/PNG/GIF/WebP valid diterima → JPEG lebar ≤480; handler menolak hash non-hex
   dan `?url=`; handler membalas placeholder < 350 ms saat upstream lambat (sleep 2 s); negative cache 24 jam;
   integrasi `img_cache` dengan `testpg.Start(t)`; Evict menghapus file tertua.

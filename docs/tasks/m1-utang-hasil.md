# Hasil agen UTANG (M1), branch `wt/utang`

## 1. E2E "tautan = URL asli" sekarang dicek terhadap URL mentah collector
- `internal/e2e/rawurl.go`: pemeriksaan baru **"tautan Buka Sumber/Tonton = URL mentah collector (fixture)"**.
  Href tombol utama tiap kartu dicocokkan dengan `RawItem.URL` item fixture yang sama (platform, native_id),
  yaitu keluaran parser produksi atas `testdata/`. Href harus **sama persis**. Satu-satunya pengecualian: URL
  mentah ditandai belum final (`URLResolved=false`, redirect Google News) dan worker sudah me-resolve-nya
  (`posts.url_resolved=true`). Dalam kasus itu href harus sama dengan `posts.source_url` dan berskema http(s).
  Kartu yang tidak punya padanan di fixture dianggap gagal. Kanal berita dan YouTube wajib sama-sama terwakili
  supaya regresi yang hanya mengenai satu kanal tidak lolos begitu saja. Mode `--live` melewati pemeriksaan ini.
- Pemeriksaan lama terhadap DB tetap dijalankan. Unit test ada di `internal/e2e/rawurl_test.go`.
- **Uji mutasi**: R3 dimunculkan lagi secara lokal dengan `git apply -R` pada hunk upsert dari commit 35535cc,
  di-build ke `E:\opini-data\tmp\utang\opini-r3.exe`, lalu perubahan dikembalikan dengan `git checkout`
  (tidak di-commit). Hasilnya:
  ```
  LULUS  tautan Buka Sumber/Tonton = URL asli DB                     44/44 cocok
  GAGAL  tautan Buka Sumber/Tonton = URL mentah collector (fixture)  24/44 cocok (news 24, youtube 20)
         — card-27 (youtube) href="https://www.youtube.com/watch" mentah="https://www.youtube.com/watch?v=7SJbnM…"
  23 lulus, 2 gagal
  ```
  Pemeriksaan DB yang lama tetap lulus, sedangkan pemeriksaan baru menangkap regresinya. Setelah kode
  dikembalikan, E2E resmi lulus 25/25 (lihat §4).

## 2. R20: stats ringan untuk sesi besar (`internal/search/stats.go`)
- Lima query yang selalu diperlukan dijalankan **paralel** lewat errgroup: ringkasan+sentimen, sumber unik,
  video, daftar post sesi `(post_pk, xmin, created_at)`, dan sidik `post_links`.
- Bagian berat (timeline, jam, domain, tautan, hashtag, istilah) **di-cache per sesi** dan hanya dihitung
  ulang bila sidik `(post_pk, xmin)` post sesi atau sidik `post_links` berubah. Nilai xmin berubah pada setiap
  UPDATE, sehingga post baru, enrich, thumbnail, dan metrik semuanya membatalkan cache. Label sentimen,
  survey_authors (crypto-shredding), dan video di luar sesi tidak ikut di-cache karena dihitung setiap kali.
- Hashtag dan top_terms dihitung **inkremental per post**: hanya teks post yang baru atau berubah yang diambil
  dan diproses. Kontribusi post yang keluar dari jendela 2000 post terbaru dikurangkan. Urutan akhir hashtag
  diserahkan ke Postgres supaya collation-nya sama dengan versi lama.
- Cache inkremental dibatasi 8 sesi (LRU) dan dibuang setelah 15 menit menganggur.
- Keluaran tidak berubah. `TestStatsSamaLamaBaru` membandingkan `computeStatsLama` (salinan persis versi
  lama) dengan versi baru, baik lewat DeepEqual maupun JSON identik, pada sesi 3.000 post. Perbandingan
  diulang setelah 14 jenis perubahan: post baru, enrich teks, judul, thumbnail, created_at NULL, tautan
  dihapus/baru, label, metrik video, crypto-shredding, post keluar dari sesi, post dihapus, dan sesi kosong.
  Uji mutasi: bila sidik post_links diabaikan, test ini gagal.
- Waktu pada sesi **10.000 post sintetis** (`TestStatsBesarWaktu`, Postgres `opini-test-pg-*`, 20 iterasi):

  | | p50 | p95 |
  |---|---|---|
  | lama | 0,86–1,28 s | 1,00–1,76 s |
  | baru, sesi tak berubah | 32–35 ms | 35–43 ms ✅ (< 150 ms) |
  | baru, sesi aktif (+1 post setiap hitung) | 107–140 ms | 122–184 ms (bergantung beban mesin) |

## 3. Sprite Lucide disubset
- Alat: `go run ./internal/tools/spritesubset` (dengan `-check` untuk verifikasi). Sumber lengkap disimpan di
  `internal/tools/spritesubset/testdata/lucide-sprite-1.84.0.svg` (sha256 di-pin `c6b4c805…`, tidak ikut
  di-embed). Ikon terpakai ditentukan dari semua literal string di *.templ/*.go/*.js yang sama dengan id
  simbol. Target alias `<use href>` ikut disertakan secara transitif.
- Ukuran: **627.187 B → 22.201 B** (94 dari 2.465 simbol). Nama berkas tetap
  `vendor/lucide-sprite-1.84.0.svg`, jadi `iconHref` tidak perlu diubah. `TestSpriteMutakhir` gagal bila ada
  ikon baru tetapi alat belum dijalankan ulang.
- axe-core (654 KB) belum dipisah dari embed karena `internal/web/views/render_test.go` memuatnya lewat
  `static.URL`. Detailnya ada di issues.

## 4. Verifikasi
- `go build ./...`, `go vet ./...`, dan `staticcheck ./...` bersih.
- `go test ./internal/search/... ./internal/e2e/... ./web/... ./internal/tools/...` lulus. Paket
  internal/server dan internal/web juga lulus.
- `bin\opini.exe e2e` (fixture, durasi default): **25 lulus, 0 gagal**, termasuk "URL mentah collector
  (fixture) 44/44 cocok (news 24, youtube 20)".

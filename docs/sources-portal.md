# Sumber berita: halaman pencarian portal (collector `portal`)

Tanggal cek: **2026-12-01 ±02.00 WIB**, laptop pengembang (IP rumah), query `banjir jakarta`, UA Chrome generik.
Kode: `internal/collect/portal` (parser lewat Colly `HTMLElement`, fetch lewat `*http.Client` pemanggil).
Fixture: `testdata/portal/<portal>.html` (HTML nyata, `<script>/<style>/<svg>`/komentar dibuang).

## Portal yang dipakai (server-rendered)

| Portal | URL pencarian | Selector kartu | Per halaman | Tanggal | Gambar |
|---|---|---|---|---|---|
| detik | `https://www.detik.com/search/searchall?query=<q>&result_type=latest&page=N` | `article.list-content__item` | 12 | `span[d-time]` = unix (exact); cadangan `title="Senin, 30 Nov 2026 22:17 WIB"` | `img[data-src]`/`src` (akcdn.detik.net.id) |
| kompas | `https://search.kompas.com/search?q=<q>&page=N` | `div.articleItem` | 20 | jam dari URL `/read/YYYY/MM/DD/HHMMxxxx/` (exact); cadangan "26 November 2026" (day) | `img src` (asset.kompas.com) |
| antara | `https://www.antaranews.com/search?q=<q>&page=N` | `div.card__post.card__post-list.card__post__transition` | 15 | "4 jam lalu" (relative) / tanggal absolut | `img[data-src]` lazyload (img.antaranews.com) |
| republika | `https://www.republika.co.id/search/v3/all/N/?q=<q>` | `div.news-item` | 25 | "8 jam yang lalu" / "29 November 2026, 23:00" | `img[data-original]` (detailnews) / `src` (thumb) |
| sindonews | `https://www.sindonews.com/search/go[/<offset>]?type=artikel&q=<q>` (offset 10/halaman) | `div.list-article` | 10 | "Senin, 30 November 2026 - 15:16 WIB" (exact) | `img[data-src]` (src = placeholder `pre-images`, dilewati) |

Catatan:
- Republika menulis tautan `.../berita//<id>/<slug>`; `//` di path dirapikan menjadi `/` (URL artikel asli).
- Antara: kolom kanan "Terpopuler" memakai kelas `card__post card__post-list` juga, sehingga selector wajib
  menyertakan `card__post__transition`. Hasil pencarian Antara longgar (tidak semua judul memuat kata kunci).
- detik `sortby=time` diabaikan server; yang berlaku `result_type=latest` (urutan masih campuran).
- Item: `URL` = URL kanonik (`news.CanonicalURL`), `NativeID` = `news.NativeID` (sha256 URL kanonik — sama dengan
  GDELT, sehingga dedup lintas collector), `Outlet` = host artikel tanpa `www.` (mis. `megapolitan.kompas.com`),
  `Collector` = `portal:<nama>`, `TextOrigin` = `article`, `Text` = cuplikan (atau judul bila tak ada cuplikan),
  `ImageURL` + `Media[thumbnail]`. Teks lengkap menyusul lewat job `enrich_article`.

## Uji live (`go test -tags live -run TestLive -v ./internal/collect/portal/`, Limit 40, maks 3 halaman)

| Collector | Item | Bergambar | Bertanggal | Waktu (3 halaman, 1 req/dtk) |
|---|---|---|---|---|
| portal:detik | 36 | 100% | 36 | 2,3 dtk |
| portal:kompas | 40 | 100% | 40 | 1,5 dtk |
| portal:antara | 40 | 100% | 40 | 2,0 dtk |
| portal:republika | 40 | 100% | 40 | 1,2 dtk |
| portal:sindonews | 30 | 100% | 30 | 2,1 dtk |
| **Multi `portal`** (Limit 24/portal) | 120 | — | — | kartu pertama 20 ms setelah respons pertama, total 2,05 dtk |

Respons halaman pertama: 0,2–0,7 dtk per portal (curl). Contoh gambar (detik/antara/sindonews) dicek: HTTP 200
`image/jpeg`/`image/webp` tanpa Referer.

## Portal yang dilewati

| Portal | URL dicoba | Hasil |
|---|---|---|
| tribunnews | `https://www.tribunnews.com/search?q=<q>` | 200, tetapi hasil dari Google CSE (JS `gcse`), HTML tanpa hasil |
| cnnindonesia | `https://www.cnnindonesia.com/search/?query=<q>` | 200, kartu hanya placeholder `animate-pulse`; hasil dirender JS |
| tempo | `https://www.tempo.co/search?q=<q>` | 403 Cloudflare "Just a moment..." |
| inews | `https://www.inews.id/search?q=<q>` | 403 |
| liputan6 | `https://www.liputan6.com/search?q=<q>` | redirect ke beranda |
| merdeka | `https://www.merdeka.com/cari/?q=<q>` | 404 |
| okezone | `https://search.okezone.com/searchsphinx/loaddata/article/<q>/0` | 404 |
| suara | `https://www.suara.com/search?q=<q>` | 200, tetapi hanya 3 kemunculan "banjir" (mis. artikel shio); tidak tampak hasil pencarian yang memadai, belum diselidiki |
| kompas.tv | `https://www.kompas.tv/search?q=<q>` | 200 ("Video Banjir Jakarta - Kompas TV"); berisi video, belum diparse (kandidat berikutnya) |

## Galat & perilaku

- HTTP 429 → `ErrRateLimit`; 403 → `ErrBanned`; 5xx/jaringan → `ErrRetry`; 3xx/4xx lain → `ErrPlatformChanged`.
- Halaman besar (>20 KB) tanpa satu pun kartu dan tanpa teks "tidak ditemukan" → `ErrPlatformChanged`
  (struktur berubah). Halaman lanjutan gagal setelah ada item → item yang sudah terkirim tetap dipakai.
- Paginasi berhenti pada Limit, `MaxPages` (default 3), halaman kosong, atau halaman tanpa item baru.
- Rate: 1 request/detik per portal (limiter per Collector); portal berbeda berjalan paralel di `Multi`.
- `Multi` (Name `portal`): `req.Limit` berlaku **per portal**; dedup per `NativeID`; satu portal gagal → `slog.Warn`
  + `Multi.Failed()`; galat (`*MultiError` dibungkus `collect.Error`) hanya bila semua portal gagal tanpa item.
- Filter Since/Until dilakukan setelah ambil (`news.FilterByDate`); `Caps.DateFilter=false`.
- ToS: halaman pencarian publik, dibaca seperlunya untuk riset (1 req/dtk, maks 3 halaman). robots.txt tidak
  diperiksa otomatis — periksa sebelum dipakai untuk volume besar.

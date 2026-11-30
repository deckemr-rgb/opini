# Gelombang 2 — agen PORTAL: collector halaman pencarian portal berita (Colly)

Baca `docs/tasks/00-common.md` + `docs/tasks/w2-kontrak.md`. Konteks: hasil gelombang 1 menunjukkan GDELT tidak
andal malam ini (429 / `{}` / TLS timeout dari IP ini) dan tautan Google News RSS tidak bisa di-resolve (0/5).
Demo jam 09.00 butuh **kartu berita bergambar** yang tautannya ke artikel ASLI. PROMPT §5.4C urutan 3: halaman
pencarian portal (detik, kompas, cnnindonesia, tempo, liputan6, tribun) lewat Colly, satu parser per portal
dengan fixture HTML.

## File milikmu
`internal/collect/portal/**`, `testdata/portal/**`, tambahan bagian "Portal" di `docs/sources.md` (tulis ke file
terpisah `docs/sources-portal.md` agar tidak bentrok).

## Wajib
1. Verifikasi LIVE (curl / Go http) halaman pencarian tiap portal untuk "banjir jakarta": mana yang
   server-rendered (hasil ada di HTML), mana yang butuh JS/Google CSE (lewati, catat). Kandidat: detik
   `https://www.detik.com/search/searchall?query=<q>&sortby=time`, liputan6 `https://www.liputan6.com/search?q=<q>`,
   tribun `https://www.tribunnews.com/search?q=<q>`, tempo `https://www.tempo.co/search?q=<q>`, cnnindonesia
   `https://www.cnnindonesia.com/search/?query=<q>`, kompas `https://search.kompas.com/search/?q=<q>`, juga
   alternatif seperti `https://www.antaranews.com/search?q=<q>`, `https://www.merdeka.com/cari/?q=<q>`,
   `https://www.suara.com/search?q=<q>`, `https://www.kompas.tv/search?q=...` dan RSS portal. Target: minimal
   3 portal bekerja. Simpan HTML nyata (dipangkas) sebagai fixture `testdata/portal/<portal>.html`.
2. Collector per portal (`Name()` = `portal:<nama>`, `Platform()` = news) memakai Colly v2.3.0 (baca API di
   `E:\go\pkg\mod\github.com\gocolly\colly\v2@v2.3.0`) ATAU net/http + `golang.org/x/net/html`? (x/net TIDAK ada di
   go.mod langsung — cek `go list -m golang.org/x/net`; Colly membawa goquery/cascadia → pakai lewat Colly
   `HTMLElement`). HTTP client dari pemanggil (`Options{Client *http.Client}`; pasang ke Colly lewat
   `c.SetClient`/`WithTransport` — baca source). Hasil per item: URL artikel asli (absolut), judul, gambar
   thumbnail (atribut `src`/`data-src`/`srcset`; resolusi URL relatif), tanggal (parse format Indonesia:
   "Senin, 30 Nov 2026 14:05 WIB", "2 jam yang lalu" → precision relative), cuplikan bila ada, Outlet = domain.
   NativeID = hex sha256 URL kanonik (sama dengan aturan GDELT: host lower, tanpa utm_*/query tracking) supaya
   dedup lintas collector. Collector "portal:<nama>", TextOrigin "article". Paginasi sampai Limit (maks 3 halaman
   untuk mode cepat). Rate: 1 req/detik per portal, UA generik, hormati ctx.
3. `portal.All(opts) []collect.Collector` dan `portal.Multi` (satu collector `Name()` "portal" yang menjalankan
   semua portal paralel dan menggabungkan item — dipakai backend untuk kanal news). Satu portal gagal → lanjut
   (laporkan lewat log/galat ber-tipe, jangan gagal total kecuali semua gagal).
4. Test: parser tiap portal terhadap fixture (jumlah item, URL absolut, gambar, tanggal), parser tanggal Indonesia,
   NativeID sama dengan GDELT untuk URL sama, Multi dengan satu portal gagal. Uji live singkat "banjir jakarta":
   jumlah item per portal, % punya gambar, waktu respons — tempel di verification.

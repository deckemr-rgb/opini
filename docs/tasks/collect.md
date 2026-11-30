# Tugas agen COLLECT — berita (GDELT, Google News) & YouTube (yt-dlp), mode Cepat

Rujukan: PROMPT §5.4C "Sumber berita berbasis keyword", "YouTube di mode Cepat", §3.10 (verifikasi format).

## File milikmu
`internal/collect/news/**`, `internal/collect/youtube/**`, `testdata/gdelt/**`, `testdata/gnews/**`,
`testdata/youtube/**`, `docs/sources.md`.

## Wajib
1. VERIFIKASI LIVE format & batas tiap sumber (Desember 2026) dan simpan respons nyata sebagai fixture (pangkas
   ≤30 item):
   - GDELT: `https://api.gdeltproject.org/api/v2/doc/doc?query=%22banjir%20jakarta%22%20sourcecountry:IDN&mode=artlist&format=json&sort=datedesc&maxrecords=75`
     (catat field url, url_mobile, title, seendate "YYYYMMDDTHHMMSSZ", socialimage, domain, language,
     sourcecountry; catat pesan rate-limit bila ada).
   - Google News RSS: `https://news.google.com/rss/search?q=banjir+jakarta&hl=id&gl=ID&ceid=ID:id` (title, link
     `news.google.com/rss/articles/...`, pubDate RFC1123, `<source url>`, description).
   - yt-dlp: `E:\uv\bin\yt-dlp.exe "ytsearch20:banjir jakarta" --flat-playlist -J` (catat field entries apa adanya;
     flat-playlist sering tanpa tanggal → `created_at_precision` `unknown`, `date_filter_supported=false`).
   - Tulis `docs/sources.md`: tanggal cek 2026-12-01, URL, field, batas/rate-limit, ToS singkat, waktu respons.
2. `internal/collect/news`:
   - `GDELT` collector (`Name()` "gdelt", `Platform()` news): rate limiter GLOBAL ~1 request / 5 detik (aman
     konkuren; interval bisa diinjeksi untuk test), cache respons memori + disk `E:\opini-data\tmp\gdelt-cache`
     (kunci = URL, TTL 10 menit). Query: `"<kw>" sourcecountry:IDN` (frasa multi-kata dikutip; >1 varian →
     `("a" OR "b")`), `startdatetime`/`enddatetime` (YYYYMMDDHHMMSS) dari Since/Until atau `timespan=7d`,
     `maxrecords` ≤250, sort datedesc. Map ke `collect.RawItem`: Platform news; NativeID = hex sha256 URL kanonik
     (host lower, tanpa utm_*); URL; Outlet = domain; Title; Text = title (teks penuh menyusul enrich:article);
     CreatedAt dari seendate (UTC) precision exact; ImageURL = socialimage; Lang; Collector "gdelt";
     TextOrigin "article". Respons non-JSON / teks error / HTTP 429 → `&collect.Error{Kind: collect.ErrRateLimit}`.
   - `GNews` collector (`Name()` "gnews"): parse RSS (`encoding/xml`), NativeID = hex sha256 link, URL = link,
     `URLResolved=false`, Outlet dari `<source url>` (domain), Title tanpa akhiran " - Nama Outlet", CreatedAt
     pubDate, Collector "gnews".
   - `ResolveGoogleNews(ctx, client *http.Client, link string) (string, error)`: URL Google News kini ter-encode;
     coba (a) ikuti redirect, (b) bila halaman perantara, cari URL artikel di HTML; bila gagal kembalikan error
     (url_resolved tetap false — JANGAN memalsukan). Laporkan tingkat keberhasilan nyata.
   - `EnrichArticle(ctx, client *http.Client, url string) (ArticleInfo{Text, Image, Canonical, Published, Title},
     error)` dengan go-trafilatura v1.12.2 (BACA API di `E:\go\pkg\mod\github.com\markusmobius\go-trafilatura@v1.12.2`),
     timeout 5 s, body dibatasi 3 MB.
   - Semua fungsi menerima `*http.Client` dari pemanggil (orkestrator memberi netsafe client); test pakai httptest.
3. `internal/collect/youtube`: collector `Name()` "ytdlp": exec yt-dlp (path dari env `OPINI_YTDLP`, lalu
   `E:\uv\bin\yt-dlp.exe`, lalu PATH) dengan argumen slice (bukan shell): `ytsearch<N>:<query>` (N = Limit, default
   20, maks 100), `--flat-playlist -J --no-warnings`; env `TEMP=E:\opini-data\tmp`, `PYTHONUTF8=1`,
   `PYTHONIOENCODING=utf-8`; timeout lewat ctx. Parser terpisah dari exec. Map: Platform youtube; NativeID id;
   URL `https://www.youtube.com/watch?v=<id>`; Title; Text = title (+ description bila ada); Author{Handle:
   channel_id atau uploader_id, Name: channel}; Metrics view; DurationS; ImageURL `https://i.ytimg.com/vi/<id>/hqdefault.jpg`
   (atau thumbnail terbesar ≤480 lebar dari JSON); CreatedAt dari timestamp/release_timestamp bila ada (lain
   zero + precision unknown); Collector "ytdlp". `Capabilities().DateFilter=false`. Filter tanggal pasca-ambil
   bila tanggal diketahui. Shorts → tandai Vertical lewat `Raw` atau Kind (laporkan cara yang dipilih).
4. Uji live singkat (manual, tempel ringkasan di `verification`): GDELT "banjir jakarta" → jumlah item & berapa
   punya socialimage; gnews → jumlah item & tingkat resolve (sampel 5); yt-dlp → jumlah video & contoh thumbnail;
   waktu respons tiap sumber (untuk target kartu pertama < 5 detik).
5. Unit test: parser GDELT (fixture), deteksi rate-limit, query builder (kutip, OR varian, sourcecountry, tanggal),
   limiter global (dua panggilan konkuren berjarak ≥ interval), parser RSS + pembersihan judul, NativeID stabil,
   parser yt-dlp (fixture), exec dengan yt-dlp palsu (pola `TestHelperProcess` / `os.Args`), filter tanggal.

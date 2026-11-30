# Sumber data mode Cepat: berita & YouTube

Tanggal cek: **2026-12-01**, dari laptop pengembang (Windows 11, IP rumah). Fixture ada di `testdata/gdelt`,
`testdata/gnews`, dan `testdata/youtube`. Kode ada di `internal/collect/news` dan `internal/collect/youtube`.

## 1. GDELT DOC 2.0 API

- URL: `https://api.gdeltproject.org/api/v2/doc/doc?query=<q>&mode=artlist&format=json&sort=datedesc&maxrecords=<≤250>`
  plus `timespan=7d` atau `startdatetime`/`enddatetime` (`YYYYMMDDHHMMSS`, UTC). API ini tidak butuh kunci.
- Field artlist yang dipakai: `url`, `url_mobile`, `title`, `seendate` (`YYYYMMDDTHHMMSSZ`, UTC), `socialimage`,
  `domain`, `language` (nama bahasa, misalnya "Indonesian"), `sourcecountry` (nama negara).
- **Temuan live:**
  - `sourcecountry:IDN`, seperti tertulis di PROMPT, **ditolak**. GDELT membalas HTTP 200 dengan teks polos
    `Invalid/Unsupported Country.` (fixture `error_invalid_country.txt`). GDELT hanya menerima nama negara
    (`indonesia`) atau kode FIPS (`ID`). Kode memakai `DefaultGDELTCountry = "indonesia"`.
  - `"banjir jakarta"` dengan `sourcecountry:ID`, `sourcecountry:indonesia`, maupun tanpa filter negara
    mengembalikan `{}` (HTTP 200, `Content-Type: application/json`, `Cache-Control: public, max-age=900`).
    Hasilnya **0 artikel**. Respons kosong ditangani sebagai 0 item tanpa galat.
  - Rate limit: HTTP 429 dengan teks polos `Please limit requests to one every 5 seconds or contact ...`.
    Limit ini tetap muncul walau jeda antar-request 25–70 detik. Penyebab yang paling mungkin: IP yang sama
    dipakai bersama proses lain yang paralel. Limit ini dihitung per IP, bukan per proses.
  - Waktu respons: **11–33 detik** per request, termasuk yang 429. Uji live lewat collector Go (`go test -tags live`) berakhir dengan `TLS handshake timeout` setelah 10,5 detik. Untuk target kartu pertama < 5 detik,
    **GDELT tidak bisa diandalkan sebagai sumber kartu pertama**. Google News RSS yang jadi sumber kartu pertama.
- Penanganan di kode: limiter global 1 request / 5 detik, ditambah penalti 10 detik setelah 429. Respons
  sukses di-cache di memori dan di disk `E:\opini-data\tmp\gdelt-cache` (kunci = URL, TTL 10 menit).
  Galat dipetakan ke `collect.Error` sebagai berikut:
  - teks rate-limit, HTTP 429, dan teks non-JSON lain → `ErrRateLimit`;
  - teks "Invalid/Unsupported/too short/too common" → `ErrPermanent` (retry tidak menolong);
  - HTTP 5xx → `ErrRetry`.
- ToS: data GDELT terbuka dan boleh dipakai ulang dengan atribusi. Pengguna bervolume tinggi diminta beralih
  ke dataset ngrams.

## 2. Google News RSS search

- URL: `https://news.google.com/rss/search?q=banjir+jakarta&hl=id&gl=ID&ceid=ID:id`
- Hasil live: HTTP 200, **100 item**, waktu 0,18–0,6 detik.
- Field per item:
  - `title`, dengan akhiran `" - Nama Outlet"` (dibersihkan oleh `CleanGNewsTitle`);
  - `link` berbentuk `https://news.google.com/rss/articles/CBMi...?oc=5`;
  - `guid` (ID artikel);
  - `pubDate` dalam format RFC1123 GMT;
  - `description` (HTML `<a>` + `<font>` nama outlet);
  - `<source url="https://domain">Nama Outlet</source>`.
- Penanganan tanggal: feed tidak punya filter tanggal yang andal, jadi `Caps.DateFilter=false` dan penyaringan
  dilakukan setelah item diambil.
- **Resolve URL asli:**
  - ID artikel sekarang berformat baru (payload base64 diawali `AU_yqL…`) dan ter-enkripsi, sehingga tidak bisa
    di-decode secara lokal.
  - Mengikuti redirect juga tidak membantu: `rss/articles/...` membalas 200 dengan halaman perantara berisi
    `data-n-a-id`, `data-n-a-ts`, dan `data-n-a-sg`. Halaman itu tidak memuat URL artikel; URL asli hanya bisa
    didapat lewat endpoint internal `batchexecute`. Endpoint itu sengaja **tidak** dipakai karena merupakan API
    internal tak resmi.
  - **Tingkat resolve live: 0/5.** Percobaan pertama sempat melaporkan 5/5, tetapi itu positif palsu
    (`google-analytics.com/analytics.js`). Filternya sudah diperbaiki: semua host Google dan aset `.js`/`.css`
    ditolak.
  - Akibatnya, `url_resolved=false` tetap dipertahankan dan tautan kartu mengarah ke news.google.com, yang tetap
    bisa diklik pengguna dan dialihkan oleh browser lewat JS.
  - Decoder ID format lama tetap ada untuk berjaga-jaga.
- ToS: feed hanya untuk pembaca feed pribadi dan non-komersial (teks `<copyright>` di feed). Untuk riset
  akademik, pakai seperlunya.

## 3. yt-dlp (YouTube, ytsearch)

- Perintah: `E:\uv\bin\yt-dlp.exe "ytsearch20:banjir jakarta" --flat-playlist -J --no-warnings`, dengan env
  `TEMP=E:\opini-data\tmp`, `PYTHONUTF8=1`, `PYTHONIOENCODING=utf-8`.
- Hasil live: **20 video** dalam **2,3 detik**.
- Field `entries[]`:
  - identitas & teks: `_type=url`, `ie_key`, `id`, `url` (`watch?v=`), `title`, `description` (potongan);
  - metrik: `duration` (detik), `view_count`;
  - kanal: `channel_id`, `channel`, `channel_url`, `channel_is_verified`, `uploader`, `uploader_id` (`@handle`),
    `uploader_url`;
  - thumbnail: `thumbnails[]` berisi `{url, width, height}`, yaitu hq720 360×202 dan 720×404, atau hqdefault
    480×270;
  - lain-lain: `timestamp`, `release_timestamp`, `availability`, `live_status`.
- **`timestamp` dan `release_timestamp` bernilai `null` di semua 20 entri.** Akibatnya `created_at_precision=unknown`
  dan `date_filter_supported=false`. Filter tanggal pasca-ambil hanya berlaku bila tanggal diketahui; item tanpa
  tanggal dipertahankan. Metadata penuh menyusul di job lanjutan.
- Thumbnail: kode memilih thumbnail terlebar dengan lebar ≤ 480, atau memakai
  `https://i.ytimg.com/vi/<id>/hqdefault.jpg` bila tidak ada. Contoh hasil live:
  `https://i.ytimg.com/vi/Gm8OTGW3-QU/hq720.jpg?sqp=...` (360×202).
- Shorts ditandai lewat `Raw` = `{"vertical":true,"kind":"short"}`. Sebuah entri dianggap Shorts bila URL-nya
  memuat `/shorts/` atau thumbnail-nya potret. Di sampel live tidak ada Shorts.
- ToS: yt-dlp mengakses YouTube tanpa API resmi dan bisa terkena 429 atau "Sign in to confirm you're not a bot".
  Galat ini dipetakan ke `ErrRateLimit` dan `ErrBanned`.

## 4. Enrich artikel (go-trafilatura v1.12.2)

- Timeout 5 detik, body ≤ 3 MB, hanya HTML.
- Hasil yang diambil: teks penuh, `og:image`, URL kanonik, tanggal terbit, dan judul.
- Live: antaranews.com selesai dalam 0,93 detik (teks 36 rb karakter); news.detik.com dalam 0,45 detik
  (`og:image` terisi).

## Ringkasan untuk target kartu pertama < 5 detik

| Sumber | Waktu live | Item | Gambar |
|---|---|---|---|
| Google News RSS | 0,2–0,6 dtk | 100 | tidak ada (menyusul dari enrich:article) |
| yt-dlp ytsearch20 | 2,3 dtk | 20 | 20/20 thumbnail |
| GDELT | 11–33 dtk | 0 (`{}`/429) | – |

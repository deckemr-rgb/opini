# Worker TikTok (`tiktokapi`)

Kontrak: `docs/KONTRAK-WORKER.md`. Keputusan: `docs/DECISIONS.md` (ADR-018).

| Berkas | Isi |
|---|---|
| `tiktok.py` | titik masuk (stdin Request → stdout JSONL, kode exit) |
| `tiktok_lib.py` | request, cookie, pemetaan itemStruct → item, klasifikasi galat, paging/cursor (tanpa jaringan) |
| `tiktok_client.py` | TikTokApi 7.3.6 (Playwright) + yt-dlp |
| `tests/` | pytest + klien tiruan + pembangun respons mentah anonim |

## Pasang (semua di E:)

```bash
cd workers/tiktok
export UV_CACHE_DIR='E:\uv\cache' UV_PROJECT_ENVIRONMENT='E:\opini-data\venv\tiktok'
uv sync --locked
PLAYWRIGHT_BROWSERS_PATH='E:\opini-data\ms-playwright' /e/opini-data/venv/tiktok/Scripts/python.exe -I -m playwright install chromium
```

Akun: `opini account add --platform tiktok --label <nama> --file cookies.json` (ekspor cookie JSON, cookies.txt,
atau header `Cookie:` dari browser yang sudah login; wajib `sessionid`/`msToken`). Isi tidak pernah dicetak.

Query `#tag` = video hashtag; kata kunci = pencarian video (butuh sesi login); mode Riset (`deep`) = pencarian lalu
hashtag gabungan kata kunci.

## Test (tanpa jaringan/login)

```bash
/e/opini-data/venv/tiktok/Scripts/python.exe -I -X utf8 -m pytest -q -p no:cacheprovider tests   # dari workers/tiktok
go test -p 1 ./internal/collect/external -run TikTok                                             # dari akar repo
bash workers/tiktok/tests/regen_fixtures.sh   # bangun ulang testdata/tiktok/*.jsonl
```

## Pencarian video dengan akses Research API

Opini memakai kolektor resmi `tiktok-research` bila operator memasang client access token sebuah proyek TikTok Research yang disetujui dengan scope `research.data.basic`. Simpan hanya nilai token dalam berkas teks UTF-8 tanpa BOM di `E:\opini-data\secrets\tiktok-research.token` (atau direktori secrets pada OPINI_DATA). Batasi akses berkas ke akun Windows yang menjalankan Opini. Mulai ulang server dan worker sesudah pertama kali memasang atau menghapus berkas. Untuk memperbarui token kedaluwarsa, ganti isi berkas; setiap run baru membaca token terkini. Dalam konfigurasi tim, setiap worker yang menerima pekerjaan TikTok Research membutuhkan konfigurasi tersebut.

Pilih TikTok di halaman Pencarian seperti biasa. Kata kunci dikirim sebagai filter keyword, sedangkan masukan berawalan # memakai filter hashtag_name. Pencarian membagi rentang menjadi jendela UTC paling lama 30 hari, mengikuti paginasi dan menyimpan asal hasil sebagai tiktok-research. Cakupan serta kesegaran mengikuti indeks Research API. [Spesifikasi Query Videos](https://developers.tiktok.com/docs/en/research-api-specs-query-videos)

Untuk kolektor berbasis cookie, respons HTTP 200 dengan isi kosong mengakhiri run sebagai respons_kosong tanpa mengubah status akun. HTTP 429 dengan isi kosong dan captcha eksplisit tetap menerapkan jeda. Di laptop ini, pengujian terhadap kata jokowi pada 4 Desember 2026 pukul 08.12 WIB menghasilkan HTTP 200 dengan isi kosong. Tes integrasi untuk Research API memakai respons sintetis dua halaman, River dan PostgreSQL uji.

## Penelusuran isi kosong pada 4 Desember 2026

Pada run 105 (jokowi) dan 106 (kuliner) respons endpoint pencarian menyatakan HTTP 200, application/json, Content-Length 0. Chromium melaporkan cookie sesi ikut pada permintaan. Pada run 106 pembacaan badan respons langsung melalui Playwright menghasilkan 0 byte, sebelum parser JSON, filter tanggal, maupun ingest. Penghitung transfer pada uji awal tidak dipakai sebagai ukuran isi respons. Kedua permintaan tidak menghasilkan indikator redirect login atau header verifikasi yang diperiksa. Keberhasilan autentikasi dan alasan internal TikTok tidak dapat disimpulkan dari metadata tersebut. Halaman pencarian publik pembanding di Chrome tanpa login mengirim HTML dan tab navigasi, dengan nol tautan video pada waktu pengamatan.

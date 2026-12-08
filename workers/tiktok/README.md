# Worker TikTok (`tiktokapi`)

Kontrak: `docs/KONTRAK-WORKER.md`. Keputusan: `docs/DECISIONS.md` (ADR-018).

| Berkas | Isi |
|---|---|
| `tiktok.py` | titik masuk (stdin Request → stdout JSONL, kode exit) |
| `tiktok_lib.py` | request, cookie, pemetaan itemStruct → item, klasifikasi galat, paging/cursor (tanpa jaringan) |
| `tiktok_browser.py` | Pencarian baru melalui Chromium desktop, formulir Search dan tab Videos |
| `tiktok_client.py` | Jalur lama TikTokApi 7.3.6 + yt-dlp |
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

## Pencarian dari browser laptop

Di Opini, buka Pencarian, pilih TikTok lalu masukkan kata kunci. Untuk run baru yang memakai akun cookie, worker menjalankan Chromium dalam keadaan diminimalkan dengan profil tersimpan khusus akun dan kredensial yang dipakai, mengetik kueri di Search dan memilih Videos. Jika kontrol belum tersedia, worker menggunakan URL pencarian Videos publik untuk kata kunci yang sama. Saat panel verifikasi terdeteksi, Chromium tampil di depan. Ikuti instruksi TikTok di jendela itu. Setelah panel hilang, jendela diminimalkan kembali. Worker menunggu hingga total dua menit per pencarian, lalu melanjutkan jika panel hilang dan halaman pencarian tersedia. Jika waktu habis, run berhenti. Permintaan login terpisah juga menghentikan run. Jika tampilan belum memberikan kartu atau pesan hasil kosong, run mencatat halaman belum terbaca.

Worker membaca tautan video dari area hasil, menyimpan ID, tautan dan teks kartu yang tersedia dengan sumber `tiktok:browser`. Tanggal yang tidak terlihat diberi presisi unknown. Mode Riset menggulir lebih banyak halaman. Kueri hashtag dapat diketik di kotak pencarian yang sama.

Di Windows, worker Opini (`serve --with-worker` atau `worker`) membuka Chromium pada pencarian pertama. Pencarian berikutnya untuk akun dan kredensial yang sama memakai kembali tab tersebut. Pencarian TikTok dilayani bergiliran dan jendela tetap diminimalkan setelah satu pencarian selesai. Chromium ditutup saat worker Opini berhenti. Pergantian akun atau kredensial membuka profil terpisah di `secrets/tiktok-browser-profiles`. Bila proses Opini lain sedang memakai profil akun yang sama, worker kedua memakai profil sementara untuk sesinya sendiri. Jika TikTok meminta verifikasi baru, jendela tampil dan worker menunggu tindakan operator sampai batas waktu. Log tiap run mencatat waktu permintaan verifikasi.

Jalur resmi Research API diprioritaskan bila token proyek tersedia. Run dengan cursor API lama tetap menggunakan pembaca asalnya. Mode API lama dapat dipilih eksplisit melalui `OPINI_TIKTOK_MODE=api` di lingkungan worker.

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

Pada 5 Desember 2026 bentuk kontrol pada web desktop diverifikasi dengan Chromium: tombol dengan role searchbox membuka input bertipe combobox. Fixture Chromium menguji klik, ketik, submit, tab Videos, penyaringan tautan rekomendasi, pembacaan kartu, dan penghentian saat verifikasi. Dalam pencarian live Opini untuk kuliner (run 118, pukul 01.05 WIB), TikTok menampilkan verifikasi dan run berakhir tanpa video.

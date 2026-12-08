# Collector statistik BPS

Perintah `opini bps` mengantrekan satu job River `bps_statistik` pada basis data Opini dan menunggu worker menyelesaikan paket. Worker membaca collector `bps-kabupaten` dari registry. Collector menerbitkan paket statistik dan mengirim tanda terima JSON ke River. Angka desimal asli, dimensi, halaman, produsen, tanda revisi dan periode tersimpan di CSV. Pengayaan berita dan analisis sentimen tidak berjalan pada tabel ini.

## Menjalankan di Windows

Jalankan dari akar checkout Opini. Instalasi yang diuji memakai PostgreSQL Opini dalam container `opini-postgres` pada `127.0.0.1:5433`, database `opini`. Konfigurasi membaca rahasia dari `OPINI_DATA/secrets/opini.env` atau `OPINI_DB_URL`. Prasyarat lainnya ialah Go sesuai `go.mod`, curl, Python 3.11 dan Microsoft Edge terpasang. Pada Linux gunakan Chromium yang dipasang lewat `python -m playwright install chromium`.

```powershell
python -m venv .venv-bps
.\.venv-bps\Scripts\python.exe -m pip install -r workers/bps/requirements.txt
$env:OPINI_BPS_PYTHON = (Resolve-Path .\.venv-bps\Scripts\python.exe).Path
go build -o bin/opini-bps.exe ./cmd/opini
.\bin\opini-bps.exe bps --output E:/sandbox-kendal/hasil-bps/kendal/2021-2025
```

Keluaran standar memberikan nomor job dan lokasi manifest. Sandbox lokal dapat memilih checkout melalui `OPINI_REPO`, executable melalui `OPINI_BPS_EXE`, dan direktori penyimpanan melalui `SANDBOX_BPS_PACKAGES`. Untuk pemeriksaan ulang PDF oleh Sandbox, pasang Poppler dan arahkan `BPS_PDFTOTEXT` ke `pdftotext.exe` bila executable belum ada di PATH. Instalasi Kendal menggunakan Poppler dari Atlas.

## Sumber dan pemulihan

Daftar sumber dan kode tabel berada di `collector.py`. `editions.py` memeriksa geometri sel dan header edisi PDF. `dynamic_table.py` memilih tahun pada tabel BPS yang menggunakan dropdown dan menunggu respons serta sel wilayah. Kode tidak memerlukan token WebAPI pada jalur portal publik ini. Setiap tabel SIMDASI yang ditargetkan adalah satu response satu tahun. Untuk publikasi, satu unduhan mendukung beberapa tabel dan tahun. Arsip JSON SIMDASI menyimpan muatan tabel asli yang tertanam di halaman BPS, sedangkan sumber dinamis menyimpan header dan sel tabel yang tampil untuk setiap tahun.

Paket final berada di `<output>/<id_river>/`. Manifest diterbitkan sesudah seluruh berkas ekspor selesai ditulis. Berkas sementara di `.pages` mempertahankan posisi lanjut job. Bila portal gagal, collector dapat membaca salinan mentah dari paket final terdahulu di direktori keluaran yang sama. URL, hash manifest dan daftar sumber diperiksa sebelum parsing ulang. Kolom `retrieval`, `archive_job`, `live_error` dan `access_time` menunjukkan jalur bukti. Nomor River mengidentifikasi percobaan pengumpulan. ID snapshot mengikat konten statistik dan edisi terpilih, sehingga unduh ulang dapat menghasilkan ID snapshot yang sama.

Tanggal publikasi, revisi yang dibaca dari katalog, dan tanggal efektif untuk cutoff tersedia di `sumber.csv`. Jika tanggal revisi katalog live berbeda dari salinan terindeks dan edisi lama yang identik belum terbukti, pengikatan PDF memakai tanggal verifikasi berkas. Perbandingan tingkat PDRB memerlukan satuan miliar rupiah dan dasar harga konstan 2010. Statistik harga konsumen hanya berlaku di wilayah sampel BPS.

```powershell
python -m unittest discover -s workers/bps
go test ./internal/jobs -run TestBPSCollectorRegistration -count=1
```

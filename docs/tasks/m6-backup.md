# M6 · Cadangan lokal dan pekerjaan malam

## Menyiapkan instalasi

Gunakan restic 0.20.0 Windows AMD64 (BSD-2-Clause). Arsip rilis yang diuji memiliki SHA-256 `bba9061c3dce081701ab353ec8cb73a78be73b71a538aad560f2d1067602b7fe`. Ekstrak biner pada E:. Docker Desktop menjalankan PostgreSQL 17 dan utilitas `pg_dump`/`pg_restore` dari image `pgvector/pgvector:pg17`. [Rilis resmi restic](https://github.com/restic/restic/releases/tag/v0.20.0)

1. Gunakan direktori `E:\opini-data\secrets` yang telah dibatasi ACL oleh penyiapan Opini. Simpan kata sandi panjang dan acak pada `secrets\restic.password`. Simpan salinan sandi dan ledger pencabutan terbaru `secrets\revocations.jsonl` secara independen untuk pemulihan bencana. Simpan kedua bahan pemulihan secara aman dan perbarui salinan ledger setiap ada pencabutan.
2. Inisialisasi repositori khusus sekali, lalu jalankan pencadangan. Kedua operasi memerlukan basis data sumber yang telah dimigrasi.

```powershell
$restic = 'E:\tools\restic\restic_0.20.0_windows_amd64.exe'
& .\bin\opini.exe backup init --restic $restic
& .\bin\opini.exe backup buat --restic $restic
```

Bawaan repositori adalah `E:\opini-data\backup\restic`. Cadangan mencakup PostgreSQL, rahasia aplikasi, arsip, raw, media, thumbnail, dan ekspor. Model bisa dipasang kembali dari manifest model. Semua `secrets/restic.*` dan ledger pencabutan dikecualikan dari snapshot. Cadangan ini menyimpan data operasional pada drive E: yang sama. Kehilangan drive memerlukan salinan repositori dan bahan pemulihan di media lain.

Setiap pekerjaan menerapkan retensi, mengosongkan antrean penghapusan dan memegang kunci pembacaan ledger selama pencadangan. Proses menyusun dump sementara di `secrets\.opini-backup-stage\database.dump` agar ACL rahasia berlaku. File dihapus pada akhir operasi. Setelah pemutusan proses paksa, pekerjaan berikut membersihkan file tersebut sebelum membuat dump baru. Periksa juga ruang disk E: saat melakukan pemulihan.

Setelah restic membuat snapshot baru dan `restic check` memeriksa metadata, pekerjaan membuang snapshot dengan watermark pencabutan lama dan menjalankan `prune`. Untuk watermark yang sama, kebijakannya menyimpan tujuh snapshot terakhir dan empat mingguan. Jika pengganti gagal dibuat atau diperiksa, snapshot terakhir tetap tersedia dalam keadaan terenkripsi. Perbaiki pekerjaan dan jalankan ulang agar penghapusan fisik snapshot lama selesai. Pemulihan melalui Opini selalu menerapkan ledger aktif pada snapshot lama. Operator pemegang sandi restic memiliki akses langsung pada bahan cadangan dan wajib mengikuti prosedur pemulihan ini.

## Menjadwalkan

Pembuatan tugas bersifat eksplisit. Perintah pertama membentuk objek Task Scheduler untuk diperiksa. Perintah kedua mendaftarkannya untuk akun Windows saat ini. Docker Desktop harus sudah siap di sesi pengguna tersebut. Jadwal bisa berjalan saat layar terkunci dan komputer menyala. Bangun dari tidur memerlukan dukungan wake timer perangkat dan pengaturan daya Windows. Saat job berjalan, Opini memanggil `SetThreadExecutionState(ES_CONTINUOUS | ES_SYSTEM_REQUIRED)` pada thread yang sama sampai job selesai.

```powershell
.\deploy\schedule-backup.ps1 -Opini E:\Superapp\opini\bin\opini.exe -Restic $restic -At '02:00'
.\deploy\schedule-backup.ps1 -Opini E:\Superapp\opini\bin\opini.exe -Restic $restic -At '02:00' -Register
Get-ScheduledTaskInfo -TaskName 'Opini - Cadangan malam'
```

## Memulihkan ke lingkungan terpisah

Siapkan basis data PostgreSQL kosong pada port loopback khusus, direktori induk E: dengan ACL privat, ledger terbaru dan kata sandi restic. Akun basis data pemulihan membutuhkan izin membuat basis data sementara. Letakkan URL PostgreSQL target pada variabel proses `OPINI_RESTORE_DB_URL` melalui pengelola rahasia. Pada contoh ini materi pemulihan dan repositori berada pada direktori data sumber. Opsi `--data`, `--repo` dan `--password-file` dapat menunjuk instalasi pemulihan khusus.

```powershell
& .\bin\opini.exe backup pulihkan --target E:\opini-pemulihan\data --snapshot latest --restic $restic
```

Pemulihan memverifikasi snapshot, memuat dump ke basis data sementara dengan akses publik dicabut, menerapkan ulang ledger independen dan retensi, serta membersihkan salinan terkait. Sesudah pemeriksaan, database target menerima dump yang sudah dibersihkan dalam satu transaksi. Kegagalan replay meninggalkan target kosong sehingga perintah dapat diulang pada target yang sama. Pemeriksaan pada sumber aktif memakai kunci ledger saat publikasi. Gunakan `--sumber-offline` pada pemulihan bencana setelah memastikan sumber dan semua penulis ledger benar-benar berhenti.

Jika ada tugas Label Studio yang perlu dicabut, arahkan `OPINI_RESTORE_LS_URL` dan `OPINI_LABELSTUDIO_URL` ke salinan Label Studio terisolasi dan sediakan token salinan tersebut. Sebelum menjalankan server atau worker atas hasil pemulihan, periksa koneksi database dan endpoint eksternal pada `secrets/opini.env` yang ikut dipulihkan. Cutover layanan merupakan langkah operator setelah pemeriksaan. Setelah mati daya di tengah pemulihan, administrator dapat menemukan DB sementara bernama `opini_restore_<acak>` dan direktori privat `.opini-restore-*` pada induk target. Pastikan tidak ada proses restore aktif sebelum membersihkannya.

## Hasil uji 3 Desember 2026

Uji end-to-end menggunakan dua container PostgreSQL sekali pakai, sandi fixture, file rahasia sintetis, dan repositori restic sebenarnya di E:. Uji memeriksa penolakan kata sandi salah, pengecualian sandi dan ledger dari snapshot, pemulihan rahasia dan post aktif, pencabutan post beserta raw setelah snapshot dibuat, kegagalan replay ledger rusak, pemulihan ulang di target yang sama, penolakan target terisi, preservasi snapshot saat dump pengganti gagal, penghapusan snapshot lama sesudah pengganti berhasil, dan `restic check --read-data`. Log ada pada `E:\opini-data\logs\m6-restic-final.log`. Panggilan Windows untuk menahan tidur diuji langsung.

Task Scheduler Windows juga diuji dengan tugas sementara `opini-test-m6-2f80aabfdf`. Skrip `deploy/schedule-backup.ps1` mendaftarkan jadwal harian pukul 02.00 dengan binary `bin/opini-m6.exe`. Tugas dipicu langsung pada sesi pengguna dan menghasilkan `LastTaskResult=0`. Daftar restic pada repositori fixture memuat satu snapshot, `6d13d2d3`. Konfigurasi pengujian menggunakan database `opini_scheduler_fixture` di container tersendiri dan direktori E: tersendiri. Setelah pengujian, definisi tugas dan container tersebut terverifikasi sudah dihapus. Pemicu waktu pukul 02.00 dan bangun fisik dari tidur masih belum diuji.

```powershell
$env:OPINI_TEST_RESTIC = $restic
$env:OPINI_TEST_BACKUP_TMP = 'E:\opini-data\tmp'
go test -count=1 -v ./internal/backup
```

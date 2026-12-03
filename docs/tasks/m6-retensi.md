# M6. Retensi, arsip lokal dan linkcheck

## Operasi

Dari **Pengaturan**, admin dapat menetapkan tanggal akhir simpan per survei dan memusnahkan kunci survei atau sesi. Perubahan via web memerlukan sesi admin dan token CSRF. Pemusnahan mengharuskan konfirmasi scope dan persetujuan dampaknya. Perintah CLI menggunakan akses lokal operator ke basis data dan rahasia instans. [Prosedur takedown](../takedown.md)

Worker utama River memeriksa survei jatuh tempo setiap jam. Tanggal akhir masih termasuk dalam masa simpan menurut tanggal basis data. Setelah tanggal tersebut, worker menghancurkan kunci survei, membuang keterkaitan identitas, memutus keanggotaan dan mencabut bukti beku. Post yang juga diperlukan survei lain tetap ada pada survei tersebut. Untuk takedown penulis, penghapusan berlaku lintas scope. Salinan tertaut yang dihapus meliputi teks asli dan versi, entitas, hasil model, sampel/anotasi, transkrip tertaut, WARC, thumbnail yang tidak lagi dipakai dan hasil ekspor lokal terkelola. Sebuah batch raw dengan banyak post yang berbagi berkas harus dibuang seluruhnya bila satu post ditarik.

Loop pemeriksaan tautan mengambil paling banyak 25 sumber setiap 10 menit dan menunggu sekurang-kurangnya tujuh hari sebelum memeriksa URL yang sama. Komentar widget yang memakai URL artikel dilewati. Komentar lain memerlukan induk dan URL HTTP tersendiri. Batch yang terputus membiarkan URL yang belum dicoba tetap siap diperiksa. Klien `netsafe` memeriksa tujuan saat resolusi, dial dan redirect. Respons HEAD 404/410 menandai sumber dihapus. HEAD 200/204 memulihkan status aktif. Respons ambigu seperti 401, 403, 429, galat jaringan dan timeout mempertahankan status sebelumnya. Post yang dicabut lewat takedown tidak diperiksa kembali.

Sebelum pemeriksaan tautan, worker menyimpan teks termasking dari maksimal 25 post aktif yang disitasi brief. WARC 1.1 tipe resource memuat teks yang sudah dihimpun dan ID lokal. Berkas disimpan di `archive/<post_pk>.warc.gcm` dengan AES-256-GCM dan kunci acak per arsip. Pengguna admin dan peneliti dapat mengunduh WARC melalui tautan **Arsip lokal** bila arsip tersedia dan sumber hilang. Penghapusan penulis membuang kunci arsip pada transaksi pencabutan. Permintaan ulang mendapat 404.

## Pemulihan dan bukti historis

Dalam satu transaksi, salinan snapshot diganti dengan proyeksi tanpa teks, URL, dan hash penulis. Checksum proyeksi baru dan komitmen historis disimpan terpisah. Agregat snapshot tetap dapat diverifikasi. Ledger di luar backup menyimpan fingerprint penulis/sumber, ID dan referensi salinan terkelola. Saat replay, identitas sumber dibandingkan dengan digest, sehingga PK yang telah dipakai sumber berbeda dapat dipertahankan. Salinan file historis diperiksa dengan hash apabila tersedia. Unduhan browser dan file di luar direktori data memerlukan koordinasi operator.

Publikasi ekspor, backup, dan kirim tugas ke Label Studio menggunakan lock bersama. Takedown dan replay memegang lock eksklusif. Worker mengulang penghapusan salinan file dan tugas Label Studio yang gagal. Verifikasi `removal_queue` kosong sebelum membuka hasil pemulihan. Gunakan ledger terkini, staging basis data yang sudah dimigrasikan, dan endpoint Label Studio staging yang terpisah dari layanan aktif.

## Uji penerimaan terisolasi

Tes Go menggunakan PostgreSQL sementara dan direktori data unik. Fixture meliputi WARC terenkripsi, penarikan lintas survei, sumber berbeda pada PK yang sama, sumber lama pada PK baru, ledger hilang/terpotong, dan retensi post bersama. Tes route memeriksa admin, peneliti, coder, CSRF, serta konfirmasi ganda. Tes kapasitas satu koneksi memeriksa publikasi yang menjalankan query di dalam lock. Tes linkcheck memakai server HTTP lokal dengan opsi loopback khusus tes.

~~~powershell
go test ./internal/retention ./internal/ingest ./internal/snapshot -count=1
go test ./internal/server -run TestRetentionAdminAndArchiveRole -count=1
~~~

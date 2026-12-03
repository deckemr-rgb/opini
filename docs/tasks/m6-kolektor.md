# M6 · Komentar portal dan Kaskus

## Penggunaan

Di **Pencarian**, pilih **Berita** untuk mengambil artikel serta sampel komentar pembaca Detik dan Antara. Pilih **Kaskus** untuk mencari thread. Kolom kata kunci juga menerima URL thread atau forum Kaskus, misalnya `ONE https://m.kaskus.co.id/forum`. URL saja membaca seed tanpa filter kata. Dengan seed dan kata kunci, semua kata harus muncul pada judul kartu forum atau isi thread yang dipilih secara langsung.

## Asal data dan batas cakupan

- Run portal mengirim artikel ke ingest terlebih dahulu. Pada kueri utama, collector memeriksa paling banyak satu artikel per portal dalam mode Cepat dan tiga dalam mode Riset. Maksimal 40 balasan per artikel. Varian kata kunci tidak menggandakan pengambilan komentar. Daftar ini merupakan sampel dari urutan artikel yang ditemukan, sehingga distribusinya dipengaruhi pemilihan portal, urutan pencarian, ketersediaan widget dan urutan komentar.
- Untuk Detik, pembacaan dibatasi pada DOM widget artikel dan permintaan GET widget publik yang diizinkan. Untuk Antara, pembacaan memakai daftar komentar di HTML artikel. Komentar terdeteksi masuk sebagai `text_origin=comment`, `reply_context`, dan terhubung ke induk. Tanggal tidak tersedia disimpan dengan presisi `unknown`. Identitas tampilan dan avatar tidak dikumpulkan. Komentar dengan teks dan waktu identik dapat digabung bila portal tidak menyediakan ID.
- Hasil komentar dikecualikan dari pengayaan teks artikel dan dari perhitungan sebaran tautan artikel akibat URL induk yang sama. Kompas, Republika, dan Sindonews tetap menyediakan artikel melalui collector portal terdahulu. Cakupan komentar rilis ini adalah Detik dan Antara.
- Spider mencari di `m.kaskus.co.id/search?q=…`, mengikuti tautan thread dan paginasi dalam domain. Jika indeks hanya merender kerangka JavaScript, spider mencocokkan kata di kartu pada `/forum`. Kekosongan kerangka ditandai sebagai keterbatasan sumber. Seed eksplisit mendukung `/thread/<id>`, `/forum` dan `/komunitas/<id>`. Kartu publik yang memiliki judul tetapi tubuh thread tidak tersedia hanya menghasilkan judul dengan provenance `kaskus:judul`, teks kosong, dan status parsial. Balasan thread yang terbaca memakai `reply_context`.
- Setiap pembacaan baru menggunakan HTTPS, klien netsafe, User-Agent `OpiniResearch/1.0`, aturan robots per host dan jeda paling sedikit satu detik. Respons 401, 403 dan 429 menghasilkan status kegagalan yang dapat dibedakan. Cookie, pengalihan otomatis, permintaan POST, endpoint Kaskus `/api/` dan formulir login tidak digunakan.

## Review performa laptop

Job memakai dua slot browser bernama lintas proses Windows yang juga dipakai worker TikTok. Chrome diluncurkan langsung dalam Windows Job Object dengan `KILL_ON_JOB_CLOSE` dan profil sekali pakai di `E:/opini-data/tmp/chrome-komentar/` (atau `OPINI_DATA` absolut di E:). Browser tidak memakai jaringan langsung. Collector meneruskan respons halaman dan maksimal delapan sumber widget yang diizinkan per artikel melalui CDP. Batas waktu total 16 detik per artikel termasuk antrean slot. Badan respons dibatasi 2 MiB. Profil sementara dibersihkan sesudah pembacaan. Spider menggunakan satu GET detail pada satu waktu, memeriksa paling banyak 12 thread/3 halaman per run Cepat atau 60 thread/8 halaman per run Riset. Hasil dibatasi lagi oleh target sesi.

Pada host pengembangan Windows, fixture Detik dan Antara masing-masing menghasilkan satu komentar dinamis dalam 0,65–1,68 detik per artikel. Fixture pencarian portal nyata melalui transport lokal menghasilkan artikel lalu anaknya. Fixture Kaskus memerlukan tiga GET termasuk robots dan sekitar satu detik dengan jeda host aktif. Uji pencarian normal lewat River dan PostgreSQL sekali pakai memverifikasi tiga hasil, relasi induk, judul tanpa isi, serta status parsial; durasi termasuk migrasi 11,14 detik. Pencacahan direktori sesudah pengujian menemukan nol profil sementara.

## Verifikasi 3 Desember 2026

| Jalur yang diperiksa | Hasil |
|---|---|
| Fixture Chrome fisik dan HTML sintetis | Dua widget menghasilkan teks komentar setelah DOM awal. Tracker eksternal tidak diteruskan. |
| Artikel Detik d-8780158, artikel Antara 5895983 | Widget terbaca, masing-masing 0 teks komentar terambil. Jumlah ini mengukur apa yang dapat dibaca collector. Pengambilan komentar live dengan isi belum terkonfirmasi. |
| Kaskus perambanan langsung | Indeks keyword pendidikan menghasilkan shell, `/sitemap.xml` mengembalikan 404, `/forum` menunjukkan 20 tautan thread. Seed forum dengan kata `ONE` dan batas dua menghasilkan dua judul dengan status parsial. Kedua halaman detail tidak menyediakan isi thread dalam HTML publik yang terbaca. |
| Kontrol akses fixture | Robots melarang jalur privat, penolakan 403 pada robots, URL di luar domain, kredensial dalam URL, serta pengalihan tidak diikuti. |
| Batas proses | Dua slot tersedia. Permintaan slot ketiga dapat dibatalkan, dan slot bisa dipakai lagi setelah dilepas. |

Untuk mengulang pengujian, jalankan `go test -count=1 ./internal/collect/browserslot ./internal/collect/publicweb ./internal/collect/comments ./internal/collect/kaskus`, lalu `go test ./internal/jobs ./internal/search -run 'TestPortalSearchWithComment|TestKaskusSessionPublicForum|TestSessionEndToEnd'`. Pengujian live opsional memakai `OPINI_LIVE_KASKUS=1` atau `OPINI_LIVE_COMMENT_URL=<URL artikel publik>` dengan `-run TestLive -v`. Koneksi produksi dan migrasi skema baru tidak diperlukan.

## Uji lapangan lanjutan, 3 Desember 2026

Artikel Detik d-8772952 tercantum di daftar Komentar Terbanyak. Sebelum perbaikan, kolektor membaca nol teks. Pada artikel yang sama, versi baru membaca dua teks komentar unik dalam 5,09 detik melalui pratinjau publik yang ditautkan artikel. Jumlah ini adalah ukuran sampel pratinjau. Tautan pratinjau dicocokkan dengan ID artikel. Jika DOM kosong, kolektor membaca format daftar dan format lama melalui klien biasa yang memeriksa robots. Hanya teks komentar yang diteruskan. Fixture memeriksa deduplikasi dua format, hubungan ke artikel induk, dan tanggal yang tidak diketahui. [Artikel uji Detik](https://news.detik.com/berita/d-8772952/hasto-ungkit-ambisi-kekuasaan-tak-puas-2-periode-singgung-karma-bekerja)

Uji ulang Kaskus dengan seed forum dan kata ONE kembali menghasilkan dua kartu judul dengan status parsial. Isi thread Kaskus masih perlu diverifikasi. Pada artikel arsip Antara 138260, kolektor membaca lima teks komentar langsung dari halaman artikel publik dalam 4,26 detik. Sampel arsip tahun 2009 ini memverifikasi pembacaan komentar yang tersedia. [Artikel uji Antara](https://www.antaranews.com/berita/138260/kecelakaan-maut-di-batu-karena-ban-pecah)

Pada pemeriksaan lanjutan thread futsal 6b10c9f5d1bfc993b7045f78, URL berjudul dan URL berbasis ID pada host seluler serta www mengembalikan HTTP 200. Keempat respons tidak memiliki elemen h1 atau article. HTML seluler hanya memuat deskripsi umum Kaskus dan data aplikasi dengan fallback kosong. Sampel ini tetap berstatus judul parsial. [Thread yang diperiksa](https://www.kaskus.co.id/thread/6b10c9f5d1bfc993b7045f78)

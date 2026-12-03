# Jaringan survei dan laptop kolektor

## Menganalisis jaringan

Masuk sebagai peneliti atau admin. Dari dasbor survei, pilih **Lihat jaringan**. Halaman menampilkan interaksi dari maksimal 2.000 post aktif berstatus masuk, diurutkan menurut ID terbaru. Hanya post dengan pseudonim pada survei itu yang menyumbang simpul akun. Tabel tetap dapat digunakan ketika WebGL tidak tersedia. Unduhan GEXF memuat simpul dan relasi pada pilihan yang sedang dilihat.

- Balasan menghubungkan penulis post dengan penulis induk. Mention dicocokkan ke akun pada kanal dan sampel yang sama. Tagar membentuk simpul tersendiri. Bobot relasi menghitung post berbeda.
- PageRank berbobot memakai arah hubungan, damping 0,85 dan 40 iterasi. Nomor komunitas menunjukkan komponen terhubung lemah. Sebelum PageRank, proyeksi membatasi graf kerja pada 180 simpul dan 720 relasi. Balasan, mention, dan tagar mendapat giliran untuk menyertakan relasi terkuat dari tiap sumber dan jenis, lengkap dengan kedua simpulnya. Sisa anggaran diisi menurut bobot relasi, lalu jumlah post untuk simpul tersisa. Bobot seri diurutkan menurut ID sumber dan tujuan agar hasil konsisten. Pemilihan ini menjaga keberagaman jenis relasi dan sumber, tetapi bukan sampel probabilitas. PageRank dan komponen dihitung pada proyeksi ini. Tampilan membandingkan jumlah simpul, relasi, dan total bobot yang dipertahankan dengan hitungan sebelum proyeksi. Sinyal koordinasi tetap dihitung dari seluruh sampel post sebelum filter akun. GEXF menyertakan jenis simpul, jumlah post, skor, komunitas, dan sinyal.
- Sinyal koordinasi memerlukan setidaknya tiga pseudonim berbeda dengan teks identik setelah normalisasi atau tautan identik dalam jendela bergerak lima menit. Waktu sumber harus presisi. Persamaan teks memakai setidaknya 32 karakter. Berita yang dikutip serentak juga dapat menghasilkan sinyal. Hasil tidak menetapkan identitas atau maksud penulis.
- Pilihan sensitivitas menghitung kembali graf setelah mengeluarkan akun yang memunculkan sinyal, atau setelah mengeluarkan 1% akun dengan post terbanyak. Perbandingan berlaku dalam batas sampel yang tertera. Perhitungan interaktif membaca hingga 8.000 karakter per post.

### Uji beban graf

Uji `go test ./internal/jaringan -bench BenchmarkTagarUnik -benchtime=1x -benchmem` pada Ryzen 7 7435HS memproses 2.000 post sintetis dari 180 akun. Setiap tagar dalam uji ini hanya muncul sekali. Pengukuran mencakup pembentukan graf di memori; alokasi kumulatif berbeda dari puncak memori proses. Waktu SQL, render Sigma, dan permintaan serentak berada di luar pengukuran.

| Tagar per post | Relasi dalam sampel | Sebelum (durasi / alokasi) | Sesudah (durasi / alokasi) | Relasi tampil sebelum / sesudah |
|---|---:|---|---|---:|
| 5 | 10.000 | 0,872 dtk / 49,9 MB | 0,080 dtk / 5,7 MB | 0 / 90 |
| 64 | 128.000 | 11,97 dtk / 806,6 MB | 0,691 dtk / 71,5 MB | 0 / 90 |

Pada graf ini, setiap relasi terpilih memakai satu simpul akun dan satu simpul tagar. Uji terpisah dengan 50 akun dan 2.450 relasi dua arah mengonfirmasi bahwa 720 relasi masuk ke PageRank, sedangkan hitungan sumber tetap 2.450.

## Menyiapkan mode S2

Gunakan laptop kolektor yang dikelola tim. Worker melakukan ingest dan memerlukan akses tepercaya ke DB dan kunci instans. Admin menempatkan rahasia langsung dalam konfigurasi lokal masing-masing perangkat. Batasi akses tailnet ke perangkat tim untuk port yang diperlukan.

1. Pada laptop utama, jalankan basis data dan worker lokal sebagaimana biasa. PostgreSQL Compose mendengarkan pada `127.0.0.1:5433`. Dengan Tailscale aktif, `tailscale ip -4` menampilkan alamat laptop utama. Untuk menyediakan koneksi PostgreSQL dalam tailnet, jalankan `tailscale serve --tcp=5433 tcp://127.0.0.1:5433`. Perintah ini berakhir saat terminal ditutup. [Panduan TCP forwarder Tailscale](https://tailscale.com/kb/1242/tailscale-serve)
2. Bila UI perlu diakses laptop tim, jalankan `opini serve --listen IP-TAILSCALE-UTAMA:8080` pada laptop utama, dengan alamat numerik sebenarnya. Bawaan UI tetap loopback.
3. Di laptop kolektor, gunakan versi aplikasi dan worker kanal yang sama. Atur `OPINI_DB_URL` di `E:\opini-data\secrets\opini.env` agar memakai IP Tailscale numerik laptop utama dan port 5433. Atur `OPINI_INSTANCE_KEY` untuk instans yang sama. Koneksi PostgreSQL dan rahasia tidak ditampilkan saat verifikasi.
4. Jalankan `opini worker --team --queues=collect:*`. Worker memeriksa bahwa IP basis data muncul sebagai peer dari `tailscale status --json`, kemudian mengambil job pencarian cepat dan riset. Migrasi, pengayaan GPU, penyapuan utama dan penugasan isu tetap berjalan pada laptop utama. Detak worker tim memakai nama host sendiri.

Uji PostgreSQL/River terisolasi mengonfirmasi bahwa dua job koleksi diambil dan job pada antrean GPU tetap menunggu dengan nol percobaan. Uji parser mencakup IPv4/IPv6 dan menolak alamat alternatif di parameter koneksi. Koneksi dua laptop melalui tailnet nyata memerlukan perangkat dan akun tim.

Pada laptop tim yang memakai DB remote, `opini worker` tanpa mode tim dan `opini serve --with-worker` menolak memulai worker utama. Worker primer memakai PostgreSQL loopback atau `host.docker.internal` pada container lokal. Verifikasi alamat mencakup semua host cadangan yang dipilih pgx.

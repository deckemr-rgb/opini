# M5 · Analisis opini lokal

Pada halaman hasil pencarian, **Ringkasan AI** memilih maksimal delapan post. **Simpan sebagai survei** menampilkan perkiraan kapasitas dan menerima anggaran 0,01–24 jam GPU. CLI menerima anggaran yang sama melalui `opini survei buat --jam-gpu`. Pada survei, **Analisis sampel dengan AI** membuat satu rencana per versi prompt.

Prompt `opini-id-v1` mengekstrak sikap, klaim, tuntutan dan indikasi sarkasme. Kalibrasi survei mengambil 1% anggota aktif berstatus masuk, dibulatkan ke atas. Sampel juga mempertimbangkan contoh isu dan kasus meragukan. Komposisi hasil per sikap menggambarkan sampel yang dipilih. Setiap contoh dapat dibuka lewat sitasi. Perubahan isi atau pencabutan akses sumber membuat hasil terkait langsung hilang dari ringkasan dan halaman bukti. Post aktif dengan judul atau isi baru dapat dianalisis ulang selama anggaran masih ada.

Pekerja River memakai lease GPU bersama dengan prioritas 4, maksimal sepuluh post per panggilan, waktu aktual ditagihkan dan sisa reservasi dikembalikan. Estimasi antarmuka mengacu pada 6.193 post/jam dari tolok ukur M0b. Saat proses terhenti sebelum mencatat pengembalian, reservasi paling lama 90 detik tetap ditagihkan. Ukuran batch normal 5–10, sementara sampel kecil atau penarikan sumber bisa menghasilkan batch lebih kecil.

## Verifikasi lokal pada 3 Desember 2026

- Satu pekerja Linux dan basis data pgvector sekali pakai memproses enam post menggunakan Ollama lokal `sealion-e2b:q4_k_m` di CPU. Enam post menghasilkan keempat bidang, satu masuk kalibrasi, dan 44,96 detik ditagihkan. Ini pengujian jalur integrasi. Kecepatan inferensi GPU dan akurasi label terhadap penilai manusia membutuhkan pengukuran tersendiri.
- Dua pengukuran untuk 10.000 anggota sintetis aktif tanpa label/topik memerlukan 156 dan 353 ms dari pemilihan sampel hingga River terisi. Hasilnya 100 post kalibrasi dalam sepuluh batch. Query memakai kunci per post pada label dan topik, tetapi tetap mengurutkan populasi untuk kalibrasi tepat dan peringkat per isu. Data berjuta-juta post dan histori label/topik yang padat belum diukur.
- Pengujian regresi mencakup promosi tanpa duplikasi, penarikan ketika inferensi berjalan, perubahan judul sesudah inferensi, larangan coder, masking, dan pembatasan anggaran.

# Penarikan sumber dan penulis

Operator instans memverifikasi permintaan dan memperoleh pseudonim lengkap 64 digit heksadesimal serta scope asal melalui saluran internal. Catat nomor permintaan dalam register akses terbatas. Hindari menaruh handle, teks sumber, token atau kunci pada log.

Untuk permintaan penghapusan penulis yang telah disetujui, jalankan pada instans yang tepat.

~~~powershell
opini delete --author-hash <HMAC-64-hex> --scope survey:<id>
~~~

Scope juga menerima bentuk `session:<UUID>`. Satu pseudonim cukup untuk menemukan seluruh post penulis di berbagai scope instans tersebut. Perintah menghapus identitas privat, sumber, media dan anotasi tertaut. Kutipan di brief dan snapshot dicabut. Identitas sumber yang telah dicabut mencegah kolektor memasukkannya kembali. Snapshot mempertahankan statistik serta komitmen hash awal.

Periksa kode keluar dan queue `removal_queue`. Bila Label Studio atau berkas terkelola belum dapat dijangkau, pencabutan di DB tetap berlaku, dan worker mencoba membersihkan kembali. Gunakan `opini retensi jalankan` untuk mengulang. Dokumen yang telah diunduh, dikirim atau disimpan di luar direktori terkelola memerlukan penarikan tersendiri oleh penerimanya. Catat konfirmasi dari penerima dan operator salinan luar.

Riwayat pencabutan berada di `secrets/revocations.jsonl` pada direktori data. Simpan salinan mutakhir pada media akses terbatas yang independen dari backup basis data. Pemulihan harus memakai ledger aktif dan verifikasi sidik entri DB sebelum data dibuka. Backup terenkripsi yang lama dapat menyimpan ciphertext hingga jadwal kedaluwarsa/prune repositori. Runbook pemulihan mengatur replay di staging dan pemeriksaan salinan tertaut. Gunakan endpoint Label Studio staging untuk replay staging.

Pemusnahan kunci scope dilakukan melalui **Pengaturan** oleh admin atau melalui perintah lokal berikut. Masukkan dua kali scope yang persis sama. Penghapusan ini juga menutup rekonstruksi pseudonim dan memutus bukti tingkat post pada snapshot survei tersebut.

~~~powershell
opini retensi musnahkan --scope survey:<id> --konfirmasi survey:<id>
~~~

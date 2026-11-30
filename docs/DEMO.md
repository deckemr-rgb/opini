# Panduan demo Opini (presentasi 1 Des 2026, 09.00)

## Sebelum demo (sekali, ±5 menit)
1. Pastikan **Docker Desktop** menyala (ikon paus: *Engine running*).
2. Buka PowerShell di `E:\Superapp\opini`, lalu buat akun admin (kata sandi diketik sendiri, tidak tampil, min. 12 karakter):
   ```powershell
   .\bin\opini.exe user add --username admin --role admin --name "Nama Anda"
   ```
3. Nyalakan aplikasi:
   ```powershell
   .\tasks.ps1 up
   ```
   Tunggu baris `worker river berjalan ... collector=gdelt,gnews,portal,ytdlp`. Biarkan jendela ini terbuka.
4. **Sentimen GPU live:** jendela PowerShell kedua: `.\tasks.ps1 gpu-up` (container `opini-gpu`; cek
   `docker logs opini-gpu` → "worker gpu berjalan"). Tanpa ini kartu tetap "sentimen menyusul".
5. Buka browser: <http://127.0.0.1:8080> → login.

## Alur demo yang disarankan (±7 menit)
1. **Login** → Beranda: kerangka UI kaca, sidebar 12 menu, tema terang/gelap (tombol bulan), efek kaca penuh/hemat.
2. **Pencarian** → ketik `banjir Jakarta` → kanal Berita + YouTube → **Mulai Cari**.
   - Kartu pertama muncul < 1 detik (terukur 0,6–0,7 dtk dengan sumber nyata).
   - Strip progres per kanal, 4 KPI live, galeri kartu berita **bergambar** (detik, kompas, antara, republika,
     sindonews) & video YouTube **bertumbnail** dengan durasi + jumlah tayangan.
   - Kata kunci disorot; label "kecocokan lemah" untuk hasil yang tidak memuat seluruh kata kunci.
   - **Buka Sumber** / **Tonton** → artikel/video asli (tab baru). Video YouTube diputar di lightbox (youtube-nocookie).
3. Gulir ke bawah: **grafik live** — volume per waktu, sentimen, hasil per kanal, kata teratas, hashtag, domain, jam aktif.
4. Tab **Tautan & Media** (tautan & video paling banyak beredar), **Daftar padat**, **Timeline**.
5. Rail kanan: "Baru masuk", notifikasi kanal (Telegram belum aktif — butuh sesi akun), **Ekspor cepat CSV**
   (tanpa handle, data pribadi dimasking).
6. **Explorer**: cari teks penuh lintas pencarian.
7. Tunjukkan mode gelap + bahwa membuka ulang URL hasil memulihkan seluruh state.

## Angka yang bisa disebut (semua terukur, lihat docs/E2E.md, docs/E2E-live.md, docs/BENCH.md)
| Ukuran | Hasil | Target |
|---|---|---|
| Kartu pertama (sumber nyata) | 0,63–0,71 s | < 5 s |
| Hasil "banjir Jakarta" mode cepat | ±200 (berita ±150, YouTube 50) | — |
| Stabilitas layout (CLS) | 0,0003 | < 0,05 |
| Frame p95 saat scroll + streaming | 7,1 ms | ≤ 20 ms |
| Memori JS halaman | 14 MB | < 150 MB |
| Sentimen di GPU (RTX 4060) | 1.307 post/dtk (43× CPU) | ≥ 5× CPU |
| Sentimen live di pencarian | 210/210 post berlabel, p95 0,51 s setelah post masuk | ≤ 15 s |
| Uji otomatis | 21 paket Go lulus; E2E 24/24 (fixture & live) | — |
| Keamanan | 0 pelanggaran CSP, uji XSS lulus, anti-SSRF teruji, aksesibilitas axe 0 serius | — |

## Yang jujur disebut "belum" (roadmap)
- Kanal X, TikTok, Instagram, Facebook, Threads, Play Store (M2 — butuh akun tumbal), Telegram (butuh sesi akun).
- Emosi (butuh fine-tune), NER, peta wilayah (M3); sentimen saat ini model dasar w11wo — akurasinya belum divalidasi manusia (M4), isu/BERTopic + validasi α (M4), LLM SEA-LION + policy brief (M5).
- GDELT & Google News sedang tidak andal dari jaringan ini → berita memakai portal langsung (ADR-008).

## Bila ada masalah saat demo
- Halaman tidak terbuka → jendela `tasks.ps1 up` masih jalan? `.\bin\opini.exe doctor` untuk cek.
- Kartu berita sedikit → portal kadang lambat; YouTube tetap jalan. Coba keyword lain (mis. `kenaikan PPN 12%`).
- Cadangan tanpa internet: `.\bin\opini.exe e2e --headful` memutar demo otomatis dengan data contoh.

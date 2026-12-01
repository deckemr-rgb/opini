# Perbaikan review M1 putaran 2 — pembagian tugas

Baca `docs/tasks/00-common.md` (aturan keras; CATATAN: gotd sudah ada di go.mod, build pertama paket gotd/td/tg berat
memori → `GOGC=25 go build -p 1`; jalankan test dengan `-p 1`), lalu `docs/tasks/review-m1-r2.md` (detail tiap temuan:
skenario + saran perbaikan + hasil verifikasi). Perbaiki SEMUA temuan di kelompokmu; tiap perbaikan perilaku WAJIB
punya test regresi yang gagal sebelum perbaikan (buktikan dengan menjalankan test pada kode lama, mis. `git stash`
sementara, lalu kembalikan). Bila sebuah saran perbaikan tidak tepat, pilih perbaikan lain yang benar dan jelaskan.
Jangan build ke `E:\Superapp\opini\bin` (server demo memakainya) — build ke `<worktree>\bin\`.
Container uji hanya `opini-test-*`, hapus setelah selesai. Commit di worktree-mu.

## Agen RISET (E:\opini-wt\riset2, branch wt/riset2)
Temuan: K-1 (rentang lampau: portal & YouTube), K-07 + P-11 (jalur Riset dipicu Limit → bawa mode/flag `Deep` di
`collect.Request` dan `CollectArgs`), F/P-1 (target Riset per varian berlipat → bagi target / kedalaman hanya query utama
+ semafor global yt-dlp), F/P-2 (antrean terpisah `collect_riset` dengan MaxWorkers kecil agar Cepat tidak tertahan;
limiter portal: run Cepat tidak boleh antre di belakang paging Riset), P-5 (429/403 → Penalize limiter + circuit
breaker per portal), P-6 (YouTube Riset kirim item per argSet + timeout per pencarian), K-04 + K-11 (bukti riset:
cek rentang termasuk presisi day ±1 hari, pengaman DB uji via pgx.ParseConfig: port 5433 / host:port DB utama ditolak),
K-05 (ADR-013 di `docs/DECISIONS.md`: penundaan 6 s GDELT/GNews + GNews dilewati di Riset, bukti 27 judul ganda;
perbaiki komentar kode yang merujuk ADR-008 keliru).
File milikmu: `internal/collect/collector.go` (HANYA menambah field di Request), `internal/collect/portal/**`,
`internal/collect/youtube/**`, `internal/collect/news/limiter.go`, `internal/search/service.go`,
`internal/jobs/args.go`, `internal/jobs/client.go` (HANYA pendaftaran antrean collect_riset), `internal/jobs/portal.go`,
`internal/jobs/collect.go` (HANYA meneruskan Deep/mode ke Request), `cmd/opini/cmd_riset.go`, `docs/DECISIONS.md`
(append ADR-013), `docs/RISET-BUKTI.md`, test terkait.
Verifikasi tambahan WAJIB: ulangi bukti nyata `opini riset-bukti` 7 hari (DB uji) → tetap ≥ 1.000 item, 0 duplikat;
plus satu sesi Riset rentang lampau (mis. 7 hari di bulan Oktober 2026) → portal menghasilkan > 0 item dalam rentang
(laporkan angka jujur). Perbarui RISET-BUKTI.md.

## Agen TELEGRAM (E:\opini-wt\tg2, branch wt/tg2)
Temuan: F-1 (FLOOD_WAIT panjang → bukan permanen; ErrRateLimit + snooze sampai cooldown), F-2 (cache access_hash per
(kanal, akun) — migrasi baru `00005_telegram_peers.sql`), K-2 (jatah per kanal adil + rotasi urutan), K-3 (tolak
supergrup/megagroup — hanya kanal broadcast), K-4 (UpdateSecret optimistik), F/P-7 (semafor Telegram: jangan blok
slot collect — snooze bila sibuk).
File milikmu: `internal/collect/telegram/**`, `internal/accounts/**`, `cmd/opini/cmd_account.go`,
`internal/store/migrations/00005_telegram_peers.sql`, `docs/tasks/m1-telegram-hasil.md`, test terkait.
Bila butuh perubahan di `internal/jobs/collect.go` (mis. snooze sampai waktu tertentu), buat sekecil mungkin dan
laporkan di issues (agen RISET juga menyentuh file itu).

## Agen GPU-JOBS (E:\opini-wt\gpujobs, branch wt/gpujobs)
Temuan: P/K-02 (dua klien River dengan set worker berbeda: rescuer/leader membuang kind yang tak dikenal → daftarkan
worker stub untuk SEMUA kind di kedua klien yang men-snooze/menolak dengan aman; test integrasi: job sentiment macet
tidak dibuang oleh klien non-gpu), K-09 (nvidia-smi gagal → snooze + WARN, bukan lanjut), F/P-3 (sentimen hanya untuk
pk belum berlabel model_version kini; kedaluwarsa backlog), K/P-1 (env_file opini-gpu tanpa OPINI_INSTANCE_KEY —
mis. `E:/opini-data/secrets/opini-gpu.env` berisi hanya POSTGRES_PASSWORD, dibuat oleh tasks.ps1 gpu-up dari opini.env
tanpa mencetak nilai), F/P-10 (stats tidak inline di loop SSE: goroutine per sesi di hub, SSE hanya menerima hasil),
K-06 (E2E golden URL tulisan tangan per item fixture, termasuk berita), K-10 (VERSIONS.md baris sprite subset).
File milikmu: `internal/jobs/gpu.go`, `internal/jobs/gpu_worker_gpu.go`, `internal/jobs/workers_stub.go` (baru),
`internal/jobs/client.go` (HANYA pendaftaran stub; agen RISET menambah antrean di file yang sama — perubahan kecil),
`internal/jobs/collect.go` (HANYA fungsi enqueue sentimen), `deploy/docker-compose.yml`, `tasks.ps1` (gpu-up),
`internal/search/sse.go`, `internal/search/hub.go`, `internal/e2e/**`, `internal/collect/fixture/**`,
`docs/VERSIONS.md`, test terkait. Setelah selesai: bangun ulang image opini-gpu HANYA bila Dockerfile/kode gpu berubah,
dengan tag `opini-gpu:r2` (JANGAN timpa `opini-gpu:dev` yang dipakai demo, JANGAN restart container opini-gpu).

## Agen GEO (E:\opini-wt\geo, branch wt/geo)
Temuan: P/K-01 (geoparse syarat M1 belum ada) + F/P-12 (kamus istilah/hashtag stats tumbuh tanpa batas).
Kerjakan geoparse M1 sesuai PROMPT (gazetteer `cahyadsn/wilayah` + alias; verifikasi lisensi dari repo resmi dan
catat di VERSIONS.md; data disimpan di repo bila kecil (provinsi+kab/kota cukup untuk M1) atau diunduh oleh
`tasks.ps1 setup` ke `E:\opini-data\` dengan sha256 dipin): paket `internal/geo` (matcher teks → kode wilayah ADM1/ADM2
dengan alias, hindari salah tangkap kata umum, mis. "Batu", "Bangli" sebagai kata biasa — uji presisi pada contoh
judul berita), panggil di ingest (isi `post_regions` sesuai skema 00001; bila tabel tidak ada, migrasi `00006_geo.sql`),
isi `regions`/geo_coverage di stats (peta provinsi terisi live; state kosong bila belum ada). Pangkas kamus termWindow.
File milikmu: `internal/geo/**`, `internal/ingest/**` (HANYA pemanggilan geoparse), `internal/search/stats.go`,
`internal/store/migrations/00006_geo.sql` (bila perlu), `docs/VERSIONS.md` (append baris — agen GPU-JOBS juga append;
konflik akan digabung orkestrator), `tasks.ps1` (HANYA target setup bila perlu unduh), test terkait.

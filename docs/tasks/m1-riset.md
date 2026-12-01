# Tugas agen RISET — bukti Mode Riset 7 hari ≥1.000 item berita + YouTube tanpa duplikat

Baca `docs/tasks/00-common.md` (aturan keras; worktree-mu: E:\opini-wt\riset, branch wt/riset), PROMPT §5.4 +
kriteria terima M1 ("Mode Riset 7 hari menghasilkan ≥ 1.000 item berita + YouTube tanpa duplikat (bukti: query SQL)"),
ADR-008 (GDELT/GNews tidak andal dari jaringan ini → portal), ADR-010 (priority riset 3).

Kode terkait: `internal/search/service.go` (planRuns: hanya gdelt yang di-fan-out per hari pada mode riset;
splitDays), `internal/jobs/portal.go` (Limit sesi dibagi per portal, min 8), `internal/collect/portal/**`
(5 portal: detik, kompas, antara, republika, sindonews; FilterByDate), `internal/collect/youtube/ytdlp.go`,
`internal/jobs/collect.go`, `internal/ingest/**` (dedup UNIQUE(platform,native_id), MinHash).

## File milikmu
`internal/search/service.go` (planRuns/limit mode riset saja — agen TELEGRAM juga menyentuh cabang telegram di
planRuns; jangan ubah cabang itu), `internal/jobs/portal.go`, `internal/collect/portal/**`,
`internal/collect/youtube/**`, test terkait, perintah baru `cmd/opini/cmd_riset.go` (opsional, mis.
`opini riset-bukti --q ... --days 7` yang membuat sesi riset di DB yang diberikan, menunggu selesai, lalu mencetak
query SQL bukti), `docs/RISET-BUKTI.md`.

## Wajib
1. Mode Riset harus benar-benar mengumpulkan banyak: portal di-fan-out per hari dan/atau paging lebih dalam
   (halaman indeks/pencarian portal ke-2..N sampai keluar rentang tanggal), limit per portal jauh lebih besar di mode
   riset (mis. 300–500/portal), YouTube mode riset memakai lebih banyak hasil (ytsearchN dengan N besar dan/atau
   beberapa varian query, filter tanggal upload dalam rentang). Tetap sopan: rate limit per domain yang ada
   dipertahankan, User-Agent sama, robots yang dipatuhi kode tetap dipatuhi. Mode Cepat TIDAK boleh melambat.
2. Tanpa duplikat: buktikan dengan SQL bahwa (platform,native_id) unik DAN tidak ada duplikat URL kanonik / judul
   identik antarportal sebagai baris ganda (laporkan jumlah near-dup MinHash bila ada; itu boleh sebagai klaster).
3. Verifikasi NYATA dengan internet: jalankan SATU sesi mode riset 7 hari untuk keyword umum (mis. "banjir" atau
   "harga beras") di DB UJI (container bernama `opini-test-*`, via testpg atau container sendiri; JANGAN DB utama
   port 5433; jangan hapus volume non-test). Hasil wajib ≥ 1.000 item (berita + youtube) dalam satu sesi.
   Tempel query SQL + output: total per platform/collector, rentang published_at, query duplikat
   (`... GROUP BY platform, native_id HAVING count(*)>1` → 0 baris; duplikat canonical_url → 0 baris).
   Bila < 1.000, perdalam paging (jangan memalsukan) dan ulangi; laporkan jujur bila tetap gagal.
4. `go build ./... ; go vet ./... ; staticcheck ./... ; go test` paket yang diubah (+ ./internal/search/...).
5. Tulis `docs/RISET-BUKTI.md` (perintah + output). Jangan build ke `E:\Superapp\opini\bin` (server demo memakai
   bin\opini.exe yang sedang berjalan) — build ke `E:\opini-wt\riset\bin\`.
6. Commit di worktree-mu.

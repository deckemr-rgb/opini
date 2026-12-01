# Tugas agen UTANG — utang teknis M1

Baca `docs/tasks/00-common.md` (worktree-mu: E:\opini-wt\utang, branch wt/utang), `docs/PROGRESS.md` §5 (utang),
`docs/tasks/review-m1-r1.md` (R20), `internal/e2e/**`, `internal/search/stats.go`, `internal/search/sse.go`,
`internal/collect/fixture/**`, `web/static/**` (sprite Lucide 627 KB, axe-core ikut di-embed).

## File milikmu
`internal/e2e/**`, `internal/search/stats.go` (+test), `internal/collect/fixture/**` (hanya bila perlu ekspor URL
mentah sebagai pembanding), `web/static/**` + skrip pembuat subset sprite, `docs/tasks/m1-utang-hasil.md`.
JANGAN ubah `internal/search/service.go` (milik agen lain).

## Wajib
1. E2E "tautan = URL asli": selain membandingkan href kartu dengan URL di DB, bandingkan juga dengan URL MENTAH dari
   fixture collector (sumber kebenaran) — harus menangkap regresi seperti R3 (YouTube `?v=` hilang). Buktikan:
   rusak sementara upsert secara lokal (TIDAK di-commit) → E2E gagal; kembalikan → lulus.
2. R20: stats ringan untuk sesi besar — kurangi 10 query/2 s (gabung query, atau cache per sesi dengan invalidasi
   saat ada post baru, atau inkremental). Ukur waktu stats pada sesi 10.000 post sintetis di DB uji (`opini-test-*`)
   sebelum vs sesudah; target p95 < 150 ms. Keluaran stats tidak boleh berubah (test pembanding lama vs baru).
3. Sprite Lucide: subset ke ikon yang dipakai (grep nama ikon di *.templ, *.go, JS), skrip subset reproducible
   (Go kecil, mis. `internal/tools/spritesubset`), catat ukuran sebelum/sesudah. axe-core: bila memisahkannya butuh
   mengubah server, cukup laporkan di issues.
4. `go build ./... ; go vet ./... ; staticcheck ./... ; go test ./internal/search/... ./internal/e2e/... ./web/...`,
   build exe ke `E:\opini-wt\utang\bin\opini.exe` (BUKAN E:\Superapp\opini\bin — server demo memakainya), lalu
   jalankan E2E fixture dari exe itu → tempel ringkasan (harus lulus semua).
5. Commit di worktree-mu.

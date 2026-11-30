# Aturan bersama agen pembangun (gelombang 1)

Kamu agen pembangun di repo Go "Opini" (module `github.com/opini-riset/opini`). Kamu bekerja di WORKTREE git
terpisah (folder kerjamu saat ini). Baca dulu: `CLAUDE.md`, `docs/PROMPT.md` (spesifikasi lengkap),
`docs/reference/KONSEP-GO.md`, dan file KONTRAK yang sudah di-commit:
`internal/store/migrations/00001_init.sql` (skema DB), `internal/web/views/vm.go` (view-model),
`internal/collect/collector.go` (RawItem/Collector), `internal/config/config.go`, `internal/cli/cli.go`
(registri subcommand: tambah perintah lewat `init()` di `cmd/opini/cmd_<nama>.go`), `internal/logx`,
`internal/store/store.go`, `internal/testpg/testpg.go` (Postgres uji sekali-pakai via Docker, nama
`opini-test-pg-*`), `web/static/static.go`.

## Aturan keras
- Windows 11. Di Git Bash SELALU set dulu:
  `export PATH="/e/tools/go/bin:/e/go/bin:/e/uv/bin:$PATH" GOPATH='E:\go' GOMODCACHE='E:\go\pkg\mod' GOCACHE='E:\go\cache' GOTMPDIR='E:\go\tmp' CGO_ENABLED=0`
  Jangan menulis apa pun ke C:. File sementara ke `E:\opini-data\tmp\<namamu>\`.
- JANGAN ubah `go.mod`/`go.sum`. Dependensi yang sudah di-pin: pgx v5.13.0, river v0.51.2 (+riverpgxv5),
  goose v3.30.2, templ v0.3.1118, pgvector-go v0.4.1, x/crypto v0.59, x/sys v0.50, x/image v0.48,
  x/sync v0.25, x/term v0.48, klauspost/compress v1.20.5, chromedp v0.24.1, colly/v2 v2.3.0,
  go-trafilatura v1.12.2. Butuh dependensi lain → laporkan di `deps_needed`, pakai stdlib.
- JANGAN ubah file kontrak di atas (kebutuhan perubahan → `issues`).
- Hanya ubah/buat file MILIKMU (daftar di file tugasmu).
- Jangan menebak signature API pustaka: baca source di `E:\go\pkg\mod\<modul>@<versi>`.
- Kualitas: `go vet` + `E:\go\bin\staticcheck.exe` bersih untuk paketmu; error dibungkus konteks
  (`fmt.Errorf("...: %w", err)`); tanpa panic di jalur request; slog untuk log; komentar & teks UI Bahasa Indonesia.
- Rahasia tidak pernah di-log/di-commit. Docker hanya untuk container uji `opini-test-*` (hapus setelah selesai).
  DILARANG: `docker compose down -v`, `docker volume rm/prune`, `docker system prune`.
- Verifikasi sebelum klaim: `go build ./...`, `go vet`, staticcheck, `go test` paketmu; tempel output ringkas
  di field `verification`. Kegagalan dilaporkan apa adanya.
- Selesai: `git add` file milikmu lalu `git commit` di worktree-mu (pesan Bahasa Indonesia, baris terakhir
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`). Laporkan branch (`git rev-parse --abbrev-ref HEAD`)
  dan sha commit.

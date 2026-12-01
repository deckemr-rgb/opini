# Tugas agen TELEGRAM — collector gotd + `opini account add --platform telegram`

Baca `docs/tasks/00-common.md` (aturan keras; worktree-mu: E:\opini-wt\telegram, branch wt/telegram), PROMPT M1
("Telegram: gotd untuk daftar kanal publik yang dikurasi. Sesi dibuat pengguna lewat `opini account add --platform
telegram` (OTP diketik pengguna sendiri)"), PROMPT §2.5 + CLAUDE.md butir 5–7 (kredensial TIDAK pernah lewat chat;
rahasia hanya di E:\opini-data\secrets\; tidak di-log), ADR-009, KONSEP-GO bagian telegram, skema `accounts`
(secret_enc AES-GCM) di `internal/store/migrations/00001_init.sql`, `internal/pseudo/**` (AES-GCM & kunci yang ada),
`internal/collect/collector.go` (kontrak), `internal/search/service.go` (planRuns: telegram kini selalu
`belum_tersedia` dengan jobs.MsgTelegram), `internal/jobs/collect.go`, `cmd/opini/cmd_user.go` (pola input
tersembunyi via x/term).

## Pengecualian go.mod
Kamu BOLEH menambah dependensi `github.com/gotd/td` (rilis stabil terbaru — cek proxy.golang.org / GitHub release,
pin persis) + transitifnya ke go.mod/go.sum, dan baris di `internal/deps/deps.go` bila perlu. Pastikan
`CGO_ENABLED=0 go build ./cmd/opini` tetap jalan. Catat versi, tanggal cek, URL, lisensi di `docs/VERSIONS.md`
(append baris saja).

## File milikmu
`internal/collect/telegram/**` (baru), `internal/accounts/**` (baru: simpan/ambil sesi terenkripsi di tabel
accounts, pakai kunci AES dari secrets yang sudah dipakai pseudo — jangan bikin format kunci baru tanpa alasan),
`cmd/opini/cmd_account.go` (baru), `internal/search/service.go` (HANYA cabang telegram di planRuns; agen RISET
mengubah bagian lain fungsi itu — buat perubahanmu sekecil mungkin, mis. satu pemanggilan helper), `internal/jobs/collect.go`
(registrasi collector bila perlu, minimal), `cmd/opini/zz_imports.go`, go.mod/go.sum/deps.go, migrasi baru
`internal/store/migrations/00004_telegram.sql` bila perlu (mis. tabel `telegram_channels`: username, judul, aktif,
created_at), test terkait, `docs/VERSIONS.md` (append), `docs/SETUP-MANUAL.md` (append bagian Telegram),
`docs/tasks/m1-telegram-hasil.md`.

## Wajib
1. `opini account add --platform telegram --label <nama>`: meminta api_id, api_hash, nomor telepon, kode OTP, dan
   kata sandi 2FA bila ada — SEMUA lewat input tersembunyi terminal (x/term), tidak pernah lewat flag/env/argumen,
   tidak di-log. Sesi gotd disimpan terenkripsi AES-GCM di `accounts.secret_enc` (beserta api_id/api_hash), bukan
   file plaintext. Juga `opini account list` (tanpa rahasia) dan `opini account disable`.
   Daftar kanal kurasi: `opini telegram channel add <username>` / `list` / `remove`.
2. Collector `telegram` (kontrak collect.Collector): untuk setiap kanal kurasi aktif, cari pesan berisi keyword dalam
   rentang since/until (messages.search per kanal), map ke RawItem: native_id `<channel_id>:<msg_id>`, URL publik
   `https://t.me/<username>/<msg_id>`, teks, waktu, views/forwards/replies ke metrics; tanpa gambar boleh (kartu
   tetap rapi). Hormati FLOOD_WAIT (middleware floodwait/ratelimit gotd), ErrRateLimit → snooze. Tidak pernah
   bergabung ke kanal atau mengirim pesan.
3. planRuns: kanal Telegram menjadi run nyata bila ada akun telegram aktif + ≥1 kanal kurasi; jika tidak, tetap
   `belum_tersedia` dengan pesan langkah aktivasi.
4. Test unit TANPA jaringan: pemetaan pesan → RawItem (struct tg palsu), enkripsi/dekripsi sesi roundtrip, planRuns
   dengan/tanpa akun (DB uji testpg, container `opini-test-*`), perintah account tidak menerima rahasia lewat flag.
   Bukti live tidak mungkin (butuh OTP pengguna) — tulis langkah verifikasi untuk pengguna di SETUP-MANUAL.
5. `go build ./... ; go vet ./... ; staticcheck ./... ; go test ./internal/collect/... ./internal/accounts/... ./internal/search/...`
   + `CGO_ENABLED=0 go build -o E:\opini-wt\telegram\bin\opini.exe ./cmd/opini`. Jangan build ke E:\Superapp\opini\bin.
6. Commit di worktree-mu. Laporan: versi gotd, file diubah, output verifikasi, langkah manual pengguna.

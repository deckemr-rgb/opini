# Hasil agen TELEGRAM (M1)

Branch `wt/telegram`. gotd `github.com/gotd/td v0.166.1` (MIT, cek 2026-12-01; rilis stabil terbaru).

## Yang dibangun
- `internal/accounts`: simpan/ambil akun di `accounts.secret_enc` (AES-256-GCM, kunci instans yang sama
  dengan pseudo — `pseudo.Keys.Seal/Open`, tanpa format kunci baru). `TelegramSecret{api_id, api_hash, session}`
  dienkripsi utuh. Acquire (akun aktif / cooldown lewat, paling lama tak dipakai, `FOR UPDATE SKIP LOCKED`),
  SetStatus (cooldown/checkpoint/banned/nonaktif), List tanpa rahasia, kanal kurasi (`telegram_channels`),
  `TelegramReadiness`.
- Migrasi `00004_telegram.sql`: tabel `telegram_channels` (username unik + CHECK pola, title, aktif,
  channel_id/access_hash + akun yang me-resolve, last_error).
- `internal/collect/telegram`: collector `telegram` (kontrak collect.Collector). Per kanal aktif:
  resolve (cache DB per akun, resolve ulang bila CHANNEL_INVALID) → `messages.search` berhalaman dengan
  min/max_date → RawItem (native_id `<channel_id>:<msg_id>`, URL `https://t.me/<username>/<id>`,
  url_public tanpa handle `https://t.me/c/<channel_id>/<id>`, metrik view/share/comment, tanpa gambar).
  Middleware sendiri (gotd/contrib tidak dipakai agar dependensi minimal): jeda 700 ms antarpermintaan,
  FLOOD_WAIT ≤30 dtk ditunggu+ulang (maks 2), lebih lama → `FloodError` → akun `cooldown` + `ErrRateLimit`
  (job di-snooze). AUTH_KEY_UNREGISTERED/SESSION_REVOKED/401 → `checkpoint` (ban → `banned`) + `ErrBanned`.
  Satu sesi Telegram per proses (semafor). Sesi yang diperbarui gotd disimpan kembali terenkripsi.
  Tidak ada join/kirim pesan; logger gotd nil.
- `cmd/opini/cmd_account.go`: `account add --platform telegram --label N` (api_id, api_hash, nomor, OTP, 2FA
  semuanya via `term.ReadPassword`; flag lain/argumen posisi ditolak), `account list`, `account disable`,
  `account enable`, `telegram channel add|list|remove`.
- `internal/search/service.go`: field `tg` di CreateReq + cabang telegram planRuns memakai `req.tg.ready`;
  CreateSession mengisi lewat `telegramReadiness` (file baru `internal/search/telegram.go`, di luar transaksi).
- `internal/jobs/collect.go`: `MsgTelegram` = pesan aktivasi; `collectorFor` membangun collector telegram dari
  Deps (DB + kunci) bila tidak di-Override fixture.

## Catatan untuk orkestrator
- File baru di luar daftar eksplisit: `internal/search/telegram.go` (+test) — dipisah agar diff
  `service.go` minimal (3 hunk kecil) dan tidak bentrok dengan agen RISET.
- `go mod tidy` SENGAJA tidak dijalankan: tidy menarik hugot/gomlx (file tag gpu) ke go.mod. Dependensi
  ditambah via `go get <paket gotd>@v0.166.1`; hanya penambahan baris (versi pin lama tidak berubah).
- Kompilasi paket `github.com/gotd/td/tg` sangat berat memori; di laptop dengan commit memory rendah gagal
  "out of memory" — atasi `GOGC=25 go build -p 1 -gcflags='all=-c=1' ...` (sekali, lalu ter-cache).
- `views/hasil_test.go` masih memakai teks lama pesan Telegram secara literal (tidak memanggil konstanta) — tidak gagal.
- Bukti live tidak mungkin (butuh OTP pengguna): langkah verifikasi di `docs/SETUP-MANUAL.md` bagian (f).

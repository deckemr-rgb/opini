# Tugas agen SERVER — HTTP, auth, perintah serve/user

Rujukan: PROMPT §2.6, §5.4C (header keamanan), §6 M0a "Auth minimal", §7 (`/healthz`, `/readyz`).

## File milikmu
`internal/server/**`, `internal/auth/**`, `cmd/opini/cmd_serve.go`, `cmd/opini/cmd_user.go`.

## Wajib
1. `internal/auth`:
   - `HashPassword`/`VerifyPassword` argon2id (`golang.org/x/crypto/argon2`), format PHC
     `$argon2id$v=19$m=65536,t=3,p=2$<salt b64>$<hash b64>`, perbandingan constant-time.
   - Sesi: token acak 32 byte → cookie `opini_sesi` HttpOnly, SameSite=Strict, Path=/, Secure=false (http lokal);
     DB menyimpan `sha256(token)` di `web_sessions` + `csrf_token` per sesi; kedaluwarsa 7 hari.
   - `Login(ctx, username, password, ip, ua)`: rate-limit di memori per IP+username (mis. 10 gagal / 15 menit),
     pesan generik "Nama pengguna atau kata sandi salah"; audit ke `audit_log`; update `last_login_at`.
   - `Logout`. Middleware `RequireLogin` (tanpa login → 303 ke `/login?next=<path relatif aman>`; request htmx →
     header `HX-Redirect`), `RequireRole(roles...)` (403 → ErrorPage). `UserFrom(ctx)`.
   - CSRF: semua metode selain GET/HEAD/OPTIONS wajib header `X-CSRF-Token` ATAU field form `csrf` yang cocok
     dengan sesi (constant-time). Halaman login memakai token pra-login double-submit cookie `opini_csrf_pre`
     (HttpOnly, SameSite=Strict).
   - `CreateUser(ctx, username, display, role, password)`, `ListUsers`.
2. `cmd/opini/cmd_user.go`: `opini user add --username U --role admin|peneliti|coder [--name N]` → minta kata
   sandi DUA kali lewat `golang.org/x/term.ReadPassword` (input tersembunyi; tidak di-echo/di-log), min 12
   karakter. `opini user list`. JANGAN pernah membuat atau mencetak password.
3. `internal/server`: `type Server struct{ Cfg *config.Config; DB *pgxpool.Pool; Log *slog.Logger; Extra
   []func(*Server) }`; `New(...)`; `Handler() http.Handler`; `Mux() *http.ServeMux`; `Protected(h
   http.Handler) http.Handler` (RequireLogin + CSRF); `Page(r *http.Request, title, subtitle, active string)
   views.PageVM` helper; `Render(w, r, comp templ.Component)`. Pola route Go 1.22+ (`"GET /path"`). Panggil
   semua `Extra` di `Handler()` sebelum finalisasi (agar fitur gelombang 2 — pencarian, `/img` — menambah rute).
   - Middleware: recover (log + 500 ErrorPage, panic tidak keluar), request log slog, security headers di SEMUA
     respons: `Content-Security-Policy: default-src 'self'; img-src 'self' data:; frame-src
     https://www.youtube-nocookie.com; connect-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self';
     object-src 'none'; base-uri 'self'` (PERSIS), `Referrer-Policy: strict-origin-when-cross-origin`,
     `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Permissions-Policy: camera=(), microphone=(),
     geolocation=()`. Jangan menimpa header yang sudah diset handler (mis. CSP `/img`).
   - Gzip (stdlib `compress/gzip`) untuk html/css/js/json KECUALI path berakhiran `/stream` (SSE) dan `/img/`.
   - `http.Server{ReadHeaderTimeout: 10s}`, TANPA WriteTimeout global; timeout per-handler 30s untuk non-SSE
     (bukan untuk `/stream`).
4. Rute: `GET /login`, `POST /login`, `POST /logout`, `GET /healthz` (200 "ok", tanpa auth), `GET /readyz` (ping DB
   + versi migrasi, JSON, tanpa auth), `GET /static/` → `static.Handler()` (tanpa auth). Ber-login: `GET /`
   (Beranda), `GET /pencarian` (PencarianForm; Channels: news "Berita" Enabled default 200, youtube "YouTube"
   Enabled 50, telegram "Telegram" Enabled 200, lalu x, tiktok, instagram, facebook, threads, kaskus, playstore
   disabled; Recent = 10 `search_sessions` terbaru milik user dengan jumlah `run_items`), `/survei` `/explorer`
   `/isu` `/peta` `/jaringan` `/validasi` `/brief` `/ekspor` `/operasional` `/pengaturan` (Placeholder dengan
   Title/Active yang sesuai), `/dev/komponen` hanya bila `Cfg.Dev`, 404 → ErrorPage. PageVM diisi user sesi,
   CSRF sesi, `config.Version`, status DB (ping), GPU/Worker false.
5. `cmd/opini/cmd_serve.go`: `opini serve [--with-worker] [--listen ADDR] [--dev]`: `config.Load`,
   `logx.Setup(cfg.LogDir, "serve", dev)`, `store.Open`, `store.MigrateUp` otomatis (log versi). Default listen
   `127.0.0.1:8080`; alamat non-loopback hanya bila `--listen` eksplisit (log peringatan). Graceful shutdown pada
   ctx. Sediakan `var WorkerStarter func(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log
   *slog.Logger) error` di paket `server`, dipanggil (goroutine) bila `--with-worker` dan non-nil; bila nil log
   "worker belum tersedia". Sediakan juga `var Extras []func(*Server)` global di paket server yang ditambahkan ke
   setiap Server baru (fitur lain mendaftar lewat init()).
6. Test: argon2 (hash≠plaintext, verify benar/salah, parameter terbaca), CSRF (POST tanpa token → 403), CSP
   header persis, redirect tanpa login ke `/login`, `/healthz` tanpa auth, gzip tidak aktif untuk `/x/stream`.
   Integration (`testpg.Start(t)`): CreateUser → GET /login (ambil cookie+token pra-login) → POST /login →
   cookie sesi HttpOnly & SameSite=Strict → GET / 200 → POST /logout → GET / redirect. Pakai `httptest`.

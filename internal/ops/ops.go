// Package ops halaman Operasional (PROMPT §5 tabel halaman, M2): status worker eksternal per kanal, kesehatan
// runner (detak worker/GPU, antrean River, RAM, disk), pool akun, dan form tambah/login ulang akun.
//
// Rahasia akun (cookie/sesi) hanya masuk lewat POST form (multipart, CSRF, admin), langsung dienkripsi
// accounts.Store.Upsert (AES-256-GCM kunci instans), dan TIDAK PERNAH dikembalikan, di-log, atau dirender ulang:
// halaman hanya menampilkan status, terakhir dipakai, cooldown, dan jumlah gagal.
package ops

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/server"
	"github.com/opini-riset/opini/internal/web/views"
)

func init() {
	server.Extras = append(server.Extras, Register)
}

// Ops state halaman Operasional untuk satu Server.
type Ops struct {
	S   *server.Server
	Log *slog.Logger

	// Keys kunci instans (enkripsi rahasia akun). nil → dimuat dari config saat pertama dibutuhkan.
	Keys     *pseudo.Keys
	keysOnce sync.Once

	// Sys pembaca RAM/disk (diganti di test). nil → sysInfo bawaan.
	Sys func() SysInfo
	// Specs sumber spec worker (diganti di test). nil → external.LoadSpecs(ConfigPath()).
	Specs SpecSource
	// Now jam (diganti di test).
	Now func() time.Time
}

var instances sync.Map // *server.Server → *Ops

// Of Ops yang terpasang pada server (nil bila belum).
func Of(s *server.Server) *Ops {
	if v, ok := instances.Load(s); ok {
		return v.(*Ops)
	}
	return nil
}

// Register memasang rute Operasional (lewat server.Extras).
func Register(s *server.Server) {
	o := &Ops{S: s, Log: s.Log}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	instances.Store(s, o)
	view := func(h http.HandlerFunc) http.Handler {
		return s.Auth.RequireLogin(s.Auth.RequireRole("admin", "peneliti")(s.Auth.CSRF(h)))
	}
	admin := func(h http.HandlerFunc) http.Handler {
		return s.Auth.RequireLogin(s.Auth.RequireRole("admin")(s.Auth.CSRF(h)))
	}
	m := s.Mux()
	m.Handle("GET /operasional", view(o.handlePage))
	m.Handle("GET /operasional/status", view(o.handleStatus))
	m.Handle("POST /operasional/akun", admin(o.handleAdd))
	m.Handle("POST /operasional/akun/{id}/status", admin(o.handleSetStatus))
}

func (o *Ops) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

func (o *Ops) keys() *pseudo.Keys {
	o.keysOnce.Do(func() {
		if o.Keys != nil || o.S == nil || o.S.Cfg == nil || o.S.Cfg.SecretsDir == "" {
			return
		}
		v, err := o.S.Cfg.Secret("OPINI_INSTANCE_KEY")
		if err != nil {
			o.Log.Warn("kunci instans tidak terbaca", "err", err)
			return
		}
		k, err := pseudo.NewKeys(v)
		if err != nil {
			o.Log.Warn("kunci instans tidak valid", "err", err)
			return
		}
		o.Keys = k
	})
	return o.Keys
}

func (o *Ops) page(r *http.Request) views.PageVM {
	return o.S.Page(r, "Operasional", "Status worker, kesehatan runner, dan pool akun pengumpul", "operasional")
}

func canEdit(r *http.Request) bool {
	u, ok := auth.UserFrom(r.Context())
	return ok && u.Role == "admin"
}

// platformOpts pilihan form: platform pool akun generik (Telegram memakai login OTP di terminal).
func platformOpts() []views.OpsPlatformOpt {
	hint := map[string]string{"x": "auth_token, ct0", "tiktok": "sessionid", "instagram": "sessionid",
		"facebook": "c_user, xs", "threads": "sessionid"}
	label := map[string]string{"x": "X", "tiktok": "TikTok", "instagram": "Instagram", "facebook": "Facebook",
		"threads": "Threads"}
	out := make([]views.OpsPlatformOpt, 0, len(accounts.GenericPlatforms))
	for _, p := range accounts.GenericPlatforms {
		l := label[p]
		if l == "" {
			l = p
		}
		out = append(out, views.OpsPlatformOpt{Key: p, Label: l, Hint: hint[p]})
	}
	return out
}

// build mengisi OpsVM lengkap (tanpa pesan).
func (o *Ops) build(r *http.Request) views.OpsVM {
	ctx := r.Context()
	v := views.OpsVM{CanEdit: canEdit(r), Platforms: platformOpts()}
	v.Live = o.live(ctx)
	accs, err := o.accounts(ctx)
	if err != nil {
		o.Log.Warn("operasional: daftar akun", "err", err)
	}
	v.Accounts = accs
	return v
}

func (o *Ops) handlePage(w http.ResponseWriter, r *http.Request) {
	v := o.build(r)
	q := r.URL.Query()
	v.Flash, v.Warn = flashFromQuery(q)
	o.S.Render(w, r, views.Operasional(o.page(r), v))
}

func (o *Ops) handleStatus(w http.ResponseWriter, r *http.Request) {
	o.S.Render(w, r, views.OpsLive(o.live(r.Context())))
}

// flashFromQuery pesan setelah redirect PRG. Hanya kunci yang dikenal; label di-escape oleh templ.
func flashFromQuery(q url.Values) (flash, warn string) {
	// akun dipantulkan dari URL: hanya bentuk "platform/label" (label ≤ 64 tanpa spasi) agar tautan buatan pihak
	// lain tidak bisa menyisipkan kalimat bebas ke pesan sukses (content spoofing).
	akun := q.Get("akun")
	if !akunRe.MatchString(akun) {
		return "", ""
	}
	switch q.Get("ok") {
	case "baru":
		flash = "Akun " + akun + " ditambahkan dan siap dipakai."
	case "ganti":
		flash = "Sesi akun " + akun + " diganti; status dipulihkan ke aktif."
	case "aktif":
		flash = "Akun " + akun + " diaktifkan kembali."
	case "nonaktif":
		flash = "Akun " + akun + " dinonaktifkan."
	}
	if wv := q.Get("warn"); wv != "" && flash != "" {
		var names []string
		for _, n := range strings.Split(wv, ",") {
			if cookieNameOK(n) {
				names = append(names, n)
			}
		}
		if len(names) > 0 {
			warn = "Peringatan: cookie " + strings.Join(names, ", ") + " tidak ditemukan di isian. Bila worker gagal login (sesi kedaluwarsa), ekspor ulang cookie lalu login ulang dengan label yang sama."
		}
	}
	return flash, warn
}

var akunRe = regexp.MustCompile(`^[a-z0-9_]{1,32}/\S{1,64}$`)

func cookieNameOK(n string) bool {
	if n == "" || len(n) > 32 {
		return false
	}
	for _, c := range n {
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// maxForm batas badan POST akun (rahasia ≤ 1 MiB + field lain).
const maxForm = accounts.MaxGenericSecret + 256<<10

// formError galat validasi untuk pengguna (pesan aman: tidak pernah memuat isi rahasia).
type formError struct{ msg string }

func (e *formError) Error() string { return e.msg }

// readSecret membaca rahasia dari berkas unggahan (prioritas) atau textarea.
func readSecret(r *http.Request) ([]byte, error) {
	if r.MultipartForm != nil {
		if fhs := r.MultipartForm.File["secret_file"]; len(fhs) > 0 && fhs[0].Size > 0 {
			return readFileHeader(fhs[0])
		}
	}
	return []byte(r.PostFormValue("secret")), nil
}

func readFileHeader(fh *multipart.FileHeader) ([]byte, error) {
	if fh.Size > accounts.MaxGenericSecret {
		return nil, &formError{fmt.Sprintf("Berkas terlalu besar (maks. %d KiB).", accounts.MaxGenericSecret>>10)}
	}
	f, err := fh.Open()
	if err != nil {
		return nil, fmt.Errorf("buka berkas unggahan: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, accounts.MaxGenericSecret+1))
	if err != nil {
		return nil, fmt.Errorf("baca berkas unggahan: %w", err)
	}
	return b, nil
}

// validateLabel aturan label sama dengan `opini account add`.
func validateLabel(l string) error {
	switch {
	case l == "":
		return &formError{"Label akun wajib diisi."}
	case len(l) > 64 || strings.ContainsAny(l, " \t\r\n"):
		return &formError{"Label maksimal 64 karakter tanpa spasi."}
	}
	return nil
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func (o *Ops) handleAdd(w http.ResponseWriter, r *http.Request) {
	// CSRF middleware sudah mengurai form (multipart/urlencoded) dengan batas 10 MiB; pastikan terurai juga
	// bila token datang lewat header.
	if r.MultipartForm == nil && r.PostForm == nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxForm)
		if err := r.ParseMultipartForm(maxForm); err != nil && !errors.Is(err, http.ErrNotMultipart) {
			o.renderFormErr(w, r, "", "", http.StatusBadRequest, "Formulir tidak valid atau terlalu besar.")
			return
		}
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	platform := strings.ToLower(strings.TrimSpace(r.PostFormValue("platform")))
	label := strings.TrimSpace(r.PostFormValue("label"))
	if !accounts.IsGeneric(platform) {
		o.renderFormErr(w, r, "", label, http.StatusUnprocessableEntity,
			"Platform tidak didukung form ini. Telegram memakai login OTP di terminal: opini account add --platform telegram --label <nama>.")
		return
	}
	if err := validateLabel(label); err != nil {
		o.renderFormErr(w, r, platform, label, http.StatusUnprocessableEntity, err.Error())
		return
	}
	secret, err := readSecret(r)
	if err != nil {
		var fe *formError
		if errors.As(err, &fe) {
			o.renderFormErr(w, r, platform, label, http.StatusUnprocessableEntity, fe.msg)
			return
		}
		o.Log.Error("operasional: baca rahasia", "err", err)
		o.renderFormErr(w, r, platform, label, http.StatusBadRequest, "Berkas tidak dapat dibaca.")
		return
	}
	defer wipe(secret)
	missing, err := accounts.ValidateGenericSecret(platform, secret)
	if err != nil {
		// pesan ValidateGenericSecret tidak memuat isi rahasia (lihat lease.go)
		o.renderFormErr(w, r, platform, label, http.StatusUnprocessableEntity, "Isian cookie/sesi tidak valid: "+err.Error()+".")
		return
	}
	keys := o.keys()
	if keys == nil || o.S.DB == nil {
		o.renderFormErr(w, r, platform, label, http.StatusServiceUnavailable,
			"Kunci instans atau basis data belum siap; akun tidak disimpan. Jalankan opini doctor.")
		return
	}
	st := accounts.New(o.S.DB, keys)
	id, inserted, err := st.Upsert(r.Context(), platform, label, secret)
	if err != nil {
		o.Log.Error("operasional: simpan akun", "platform", platform, "err", err)
		o.renderFormErr(w, r, platform, label, http.StatusInternalServerError, "Akun gagal disimpan. Lihat log server.")
		return
	}
	u, _ := auth.UserFrom(r.Context())
	o.Log.Info("operasional: akun disimpan", "platform", platform, "account_id", id, "baru", inserted, "user_id", u.ID)
	o.audit(r, "akun_tambah", id, platform)
	q := url.Values{"akun": {platform + "/" + label}}
	if inserted {
		q.Set("ok", "baru")
	} else {
		q.Set("ok", "ganti")
	}
	if len(missing) > 0 {
		q.Set("warn", strings.Join(missing, ","))
	}
	o.redirect(w, r, "/operasional?"+q.Encode())
}

func (o *Ops) renderFormErr(w http.ResponseWriter, r *http.Request, platform, label string, code int, msg string) {
	v := o.build(r)
	v.Error = msg
	v.Form = views.OpsFormVM{Platform: platform, Label: label}
	o.S.RenderStatus(w, r, code, views.Operasional(o.page(r), v))
}

func (o *Ops) redirect(w http.ResponseWriter, r *http.Request, to string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", to)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (o *Ops) handleSetStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		o.renderFormErr(w, r, "", "", http.StatusBadRequest, "ID akun tidak valid.")
		return
	}
	if o.S.DB == nil {
		o.renderFormErr(w, r, "", "", http.StatusServiceUnavailable, "Basis data tidak tersedia.")
		return
	}
	aksi := r.PostFormValue("aksi")
	var sql, ok string
	switch aksi {
	case "aktifkan":
		ok = "aktif"
		sql = `UPDATE accounts SET status = 'aktif', cooldown_until = NULL, fail_count = 0 WHERE id = $1
			RETURNING platform || '/' || label`
	case "nonaktifkan":
		// Lease run yang sedang berjalan diputus (lease_token NULL) agar Release run itu tidak mengembalikan
		// status ke 'aktif'; akun nonaktif tidak dipinjam lagi.
		ok = "nonaktif"
		sql = `UPDATE accounts SET status = 'nonaktif', cooldown_until = NULL, leased_until = NULL, lease_token = NULL
			WHERE id = $1 RETURNING platform || '/' || label`
	default:
		o.renderFormErr(w, r, "", "", http.StatusBadRequest, "Aksi tidak dikenal.")
		return
	}
	var name string
	if err := o.S.DB.QueryRow(r.Context(), sql, id).Scan(&name); err != nil {
		if isNoRows(err) {
			o.renderFormErr(w, r, "", "", http.StatusNotFound, "Akun tidak ditemukan.")
			return
		}
		o.Log.Error("operasional: ubah status akun", "account_id", id, "err", err)
		o.renderFormErr(w, r, "", "", http.StatusInternalServerError, "Status akun gagal diubah.")
		return
	}
	o.audit(r, "akun_"+aksi, id, "")
	o.redirect(w, r, "/operasional?"+url.Values{"ok": {ok}, "akun": {name}}.Encode()+"#akun-"+strconv.FormatInt(id, 10))
}

// audit mencatat tindakan ke audit_log (bila tabel ada); kegagalan hanya di-log. Tanpa rahasia.
func (o *Ops) audit(r *http.Request, action string, id int64, platform string) {
	if o.S.DB == nil {
		return
	}
	u, _ := auth.UserFrom(r.Context())
	var uid any
	if u.ID > 0 {
		uid = u.ID
	}
	detail := map[string]any{"account_id": id}
	if platform != "" {
		detail["platform"] = platform
	}
	if _, err := o.S.DB.Exec(r.Context(), `INSERT INTO audit_log (user_id, action, target, detail) VALUES ($1, $2, $3, $4)`,
		uid, action, "accounts:"+strconv.FormatInt(id, 10), detail); err != nil {
		o.Log.Warn("operasional: audit", "err", err)
	}
}

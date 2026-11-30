package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// SessionCookie nama cookie sesi.
	SessionCookie = "opini_sesi"
	// PreCSRFCookie cookie double-submit untuk halaman login.
	PreCSRFCookie = "opini_csrf_pre"
	// SessionTTL umur sesi.
	SessionTTL = 7 * 24 * time.Hour

	rateMaxFail = 10
	rateWindow  = 15 * time.Minute
)

// Kesalahan login. Teks untuk pengguna ada di Msg* (generik, tidak membocorkan apakah user ada).
var (
	ErrInvalidCredentials = errors.New("kredensial salah")
	ErrRateLimited        = errors.New("terlalu banyak percobaan login gagal")
)

// Pesan login untuk UI.
const (
	MsgInvalidCredentials = "Nama pengguna atau kata sandi salah"
	MsgRateLimited        = "Terlalu banyak percobaan gagal. Coba lagi dalam beberapa menit."
)

// UserMessage teks aman untuk ditampilkan di halaman login.
func UserMessage(err error) string {
	if errors.Is(err, ErrRateLimited) {
		return MsgRateLimited
	}
	if errors.Is(err, ErrInvalidCredentials) {
		return MsgInvalidCredentials
	}
	return "Terjadi galat saat login. Coba lagi."
}

// Roles peran yang sah.
var Roles = []string{"admin", "peneliti", "coder"}

// User pengguna ber-sesi / hasil ListUsers.
type User struct {
	ID          int64
	Username    string
	DisplayName string
	Role        string
	Disabled    bool
	CreatedAt   time.Time
	LastLoginAt *time.Time
}

// Session sesi aktif yang terpasang di context request.
type Session struct {
	User User
	CSRF string
}

type ctxKey struct{}

// WithSession memasang sesi ke context (dipakai middleware & test).
func WithSession(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// SessionFrom mengambil sesi dari context.
func SessionFrom(ctx context.Context) (*Session, bool) {
	s, ok := ctx.Value(ctxKey{}).(*Session)
	return s, ok && s != nil
}

// UserFrom mengambil pengguna yang login dari context.
func UserFrom(ctx context.Context) (*User, bool) {
	s, ok := SessionFrom(ctx)
	if !ok {
		return nil, false
	}
	return &s.User, true
}

// CSRFFrom token CSRF sesi ("" bila tidak ada sesi).
func CSRFFrom(ctx context.Context) string {
	if s, ok := SessionFrom(ctx); ok {
		return s.CSRF
	}
	return ""
}

// Service layanan autentikasi.
type Service struct {
	DB  *pgxpool.Pool
	Log *slog.Logger
	// Forbidden dipanggil untuk respons 403 (peran salah / CSRF). nil → teks polos.
	Forbidden func(w http.ResponseWriter, r *http.Request, msg string)

	mu    sync.Mutex
	fails map[string][]time.Time
	now   func() time.Time
}

// NewService membuat Service.
func NewService(db *pgxpool.Pool, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{DB: db, Log: log, fails: map[string][]time.Time{}, now: time.Now}
}

// RandomToken token acak n byte, base64url tanpa padding.
func RandomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("token acak: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

func validRole(r string) bool {
	for _, x := range Roles {
		if x == r {
			return true
		}
	}
	return false
}

// ---- rate limit ----

func (s *Service) rateKey(ip, username string) string {
	return ip + "|" + strings.ToLower(username)
}

func (s *Service) limited(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := s.now().Add(-rateWindow)
	kept := s.fails[key][:0]
	for _, t := range s.fails[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(s.fails, key)
		return false
	}
	s.fails[key] = kept
	return len(kept) >= rateMaxFail
}

func (s *Service) recordFail(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fails[key] = append(s.fails[key], s.now())
	// Batasi memori: bersihkan kunci basi bila peta membesar.
	if len(s.fails) > 10000 {
		cut := s.now().Add(-rateWindow)
		for k, v := range s.fails {
			if len(v) == 0 || !v[len(v)-1].After(cut) {
				delete(s.fails, k)
			}
		}
	}
}

func (s *Service) clearFails(key string) {
	s.mu.Lock()
	delete(s.fails, key)
	s.mu.Unlock()
}

// ---- audit ----

func (s *Service) audit(ctx context.Context, userID *int64, action, target string, detail map[string]any) {
	if s.DB == nil {
		return
	}
	d, err := json.Marshal(detail)
	if err != nil {
		d = []byte("{}")
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO audit_log (user_id, action, target, detail) VALUES ($1,$2,$3,$4)`,
		userID, action, target, d); err != nil {
		s.Log.Warn("audit gagal", "action", action, "err", err)
	}
}

// ---- login / logout ----

// LoginResult hasil login sukses: token mentah untuk cookie.
type LoginResult struct {
	Token   string
	Expires time.Time
	User    User
}

// Login memverifikasi kredensial dan membuat sesi baru. Pesan galat generik.
func (s *Service) Login(ctx context.Context, username, password, ip, ua string) (*LoginResult, error) {
	username = strings.TrimSpace(username)
	key := s.rateKey(ip, username)
	if s.limited(key) {
		s.audit(ctx, nil, "login_dibatasi", username, map[string]any{"ip": ip})
		return nil, ErrRateLimited
	}
	var (
		u    User
		hash string
	)
	err := s.DB.QueryRow(ctx, `SELECT id, username, display_name, role, password_hash, disabled
		FROM users WHERE username=$1`, username).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &hash, &u.Disabled)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("cari pengguna: %w", err)
	}
	found := err == nil
	if !found {
		hash = dummyHash
	}
	ok, verr := VerifyPassword(password, hash)
	if verr != nil {
		s.Log.Warn("hash pengguna tidak valid", "user_id", u.ID)
		ok = false
	}
	if !found || !ok || u.Disabled {
		s.recordFail(key)
		var uid *int64
		if found {
			uid = &u.ID
		}
		s.audit(ctx, uid, "login_gagal", username, map[string]any{"ip": ip})
		return nil, ErrInvalidCredentials
	}
	s.clearFails(key)

	tok, err := RandomToken(32)
	if err != nil {
		return nil, err
	}
	csrf, err := RandomToken(32)
	if err != nil {
		return nil, err
	}
	exp := s.now().Add(SessionTTL)
	if len(ua) > 512 {
		ua = ua[:512]
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("mulai transaksi login: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM web_sessions WHERE user_id=$1 AND expires_at < now()`, u.ID); err != nil {
		return nil, fmt.Errorf("hapus sesi kedaluwarsa: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO web_sessions (token_hash, user_id, csrf_token, expires_at, user_agent)
		VALUES ($1,$2,$3,$4,$5)`, hashToken(tok), u.ID, csrf, exp, ua); err != nil {
		return nil, fmt.Errorf("simpan sesi: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET last_login_at=now() WHERE id=$1`, u.ID); err != nil {
		return nil, fmt.Errorf("update last_login_at: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit login: %w", err)
	}
	s.audit(ctx, &u.ID, "login", u.Username, map[string]any{"ip": ip})
	return &LoginResult{Token: tok, Expires: exp, User: u}, nil
}

// Logout menghapus sesi berdasarkan token mentah.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	var uid int64
	err := s.DB.QueryRow(ctx, `DELETE FROM web_sessions WHERE token_hash=$1 RETURNING user_id`, hashToken(token)).Scan(&uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("hapus sesi: %w", err)
	}
	s.audit(ctx, &uid, "logout", "", nil)
	return nil
}

// Lookup mencari sesi aktif dari token mentah.
func (s *Service) Lookup(ctx context.Context, token string) (*Session, error) {
	if s.DB == nil || token == "" {
		return nil, pgx.ErrNoRows
	}
	var ss Session
	err := s.DB.QueryRow(ctx, `SELECT u.id, u.username, u.display_name, u.role, s.csrf_token
		FROM web_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash=$1 AND s.expires_at > now() AND NOT u.disabled`, hashToken(token)).
		Scan(&ss.User.ID, &ss.User.Username, &ss.User.DisplayName, &ss.User.Role, &ss.CSRF)
	if err != nil {
		return nil, err
	}
	return &ss, nil
}

// SessionFromRequest membaca cookie sesi dan mencari sesinya (nil bila tidak login).
func (s *Service) SessionFromRequest(r *http.Request) *Session {
	c, err := r.Cookie(SessionCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	ss, err := s.Lookup(r.Context(), c.Value)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			s.Log.Warn("lookup sesi gagal", "err", err)
		}
		return nil
	}
	return ss
}

// SetSessionCookie memasang cookie sesi.
func SetSessionCookie(w http.ResponseWriter, tok string, exp time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: tok, Path: "/", Expires: exp, MaxAge: int(SessionTTL / time.Second),
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: false,
	})
}

// ClearCookie menghapus cookie.
func ClearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

// ---- middleware ----

// SafeNext mengembalikan path relatif aman untuk redirect (default "/").
func SafeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") ||
		strings.HasPrefix(next, `/\`) || strings.ContainsAny(next, "\r\n\t\\") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	return next
}

// RequireLogin mewajibkan sesi. Tanpa sesi → 303 ke /login?next=..., htmx → header HX-Redirect.
func (s *Service) RequireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ss := s.SessionFromRequest(r); ss != nil {
			next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), ss)))
			return
		}
		target := r.URL.RequestURI()
		if r.Header.Get("HX-Request") == "true" {
			if cu, err := url.Parse(r.Header.Get("HX-Current-URL")); err == nil && cu.Path != "" {
				target = cu.RequestURI()
			}
			w.Header().Set("HX-Redirect", "/login?next="+url.QueryEscape(SafeNext(target)))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			target = "/"
		}
		http.Redirect(w, r, "/login?next="+url.QueryEscape(SafeNext(target)), http.StatusSeeOther)
	})
}

func (s *Service) forbid(w http.ResponseWriter, r *http.Request, msg string) {
	if s.Forbidden != nil {
		s.Forbidden(w, r, msg)
		return
	}
	http.Error(w, msg, http.StatusForbidden)
}

// RequireRole membatasi ke peran tertentu (dipasang SETELAH RequireLogin).
func (s *Service) RequireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := UserFrom(r.Context())
			if ok {
				for _, x := range roles {
					if u.Role == x {
						next.ServeHTTP(w, r)
						return
					}
				}
			}
			s.forbid(w, r, "Akses ditolak: peran Anda tidak diizinkan membuka halaman ini.")
		})
	}
}

// SafeMethod GET/HEAD/OPTIONS.
func SafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// TokenEqual perbandingan constant-time; string kosong tidak pernah cocok.
func TokenEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// CSRF mewajibkan header X-CSRF-Token atau field form `csrf` yang cocok dengan sesi untuk metode
// non-aman. Dipasang SETELAH RequireLogin.
func (s *Service) CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if SafeMethod(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		want := CSRFFrom(r.Context())
		got := r.Header.Get("X-CSRF-Token")
		if got == "" {
			r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
			got = r.PostFormValue("csrf")
		}
		if !TokenEqual(got, want) {
			s.Log.Warn("csrf ditolak", "path", r.URL.Path, "method", r.Method)
			s.forbid(w, r, "Token keamanan (CSRF) tidak valid. Muat ulang halaman lalu coba lagi.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- pengguna ----

// CreateUser membuat pengguna baru dengan hash argon2id.
func (s *Service) CreateUser(ctx context.Context, username, display, role, password string) (int64, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 64 || strings.ContainsAny(username, " \t\r\n") {
		return 0, errors.New("username tidak valid (1–64 karakter, tanpa spasi)")
	}
	if !validRole(role) {
		return 0, fmt.Errorf("peran tidak valid %q (admin|peneliti|coder)", role)
	}
	if len([]rune(password)) < MinPasswordLen {
		return 0, fmt.Errorf("kata sandi minimal %d karakter", MinPasswordLen)
	}
	h, err := HashPassword(password)
	if err != nil {
		return 0, err
	}
	if display == "" {
		display = username
	}
	var id int64
	if err := s.DB.QueryRow(ctx, `INSERT INTO users (username, display_name, role, password_hash)
		VALUES ($1,$2,$3,$4) RETURNING id`, username, display, role, h).Scan(&id); err != nil {
		return 0, fmt.Errorf("simpan pengguna: %w", err)
	}
	s.audit(ctx, nil, "user_add", username, map[string]any{"role": role})
	return id, nil
}

// ListUsers daftar semua pengguna (tanpa hash).
func (s *Service) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, username, display_name, role, disabled, created_at, last_login_at
		FROM users ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("daftar pengguna: %w", err)
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.Disabled, &u.CreatedAt, &u.LastLoginAt); err != nil {
			return nil, fmt.Errorf("scan pengguna: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

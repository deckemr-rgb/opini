package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/tiktokresearch"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/web/views"
	"github.com/opini-riset/opini/web/static"
)

// placeholderPages halaman yang belum dibangun: path → (judul, subjudul, kunci menu).
var placeholderPages = []struct{ Path, Title, Subtitle, Active string }{
	{"/peta", "Peta", "Sebaran geografis opini", "peta"},

	{"/validasi", "Validasi", "Validasi label oleh coder", "validasi"},
}

func (s *Server) routes() {
	s.registerRetention()
	s.mux.Handle("GET /survei", s.ProtectedFunc(s.listSurveys))
	m := s.mux
	m.HandleFunc("GET /healthz", s.handleHealthz)
	m.HandleFunc("GET /readyz", s.handleReadyz)
	m.Handle("GET /static/", static.Handler())
	m.HandleFunc("GET /login", s.handleLoginForm)
	m.HandleFunc("POST /login", s.handleLoginPost)
	m.Handle("POST /logout", s.Protected(http.HandlerFunc(s.handleLogout)))

	m.Handle("GET /{$}", s.Protected(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Render(w, r, views.Beranda(s.Page(r, "Beranda", "Ringkasan riset opini publik", "beranda")))
	})))
	m.Handle("GET /pencarian", s.Protected(http.HandlerFunc(s.handlePencarian)))
	m.Handle("GET /jaringan", s.ProtectedFunc(s.networkPage))
	m.Handle("GET /jaringan.gexf", s.Protected(s.Auth.RequireRole("admin", "peneliti")(http.HandlerFunc(s.networkDownload))))
	m.Handle("GET /ekspor", s.ProtectedFunc(s.exportPage))
	m.Handle("POST /ekspor/{id}/paket.zip", s.Protected(s.Auth.RequireRole("admin", "peneliti")(http.HandlerFunc(s.exportBundle))))
	for _, pg := range placeholderPages {
		pg := pg
		m.Handle("GET "+pg.Path, s.Protected(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.Render(w, r, views.Placeholder(s.Page(r, pg.Title, pg.Subtitle, pg.Active)))
		})))
	}
	if s.Cfg.Dev {
		m.Handle("GET /dev/komponen", s.Protected(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.Render(w, r, views.DevKomponen(s.Page(r, "Komponen", "Katalog komponen (mode dev)", "")))
		})))
	}
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	s.renderError(w, r, http.StatusNotFound, "Halaman tidak ditemukan.")
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("ok"))
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	type resp struct {
		Status    string `json:"status"`
		DB        bool   `json:"db"`
		Migration int64  `json:"migration"`
		Version   string `json:"version"`
		Error     string `json:"error,omitempty"`
	}
	out := resp{Status: "ok", Version: config.Version}
	code := http.StatusOK
	if s.DB == nil {
		out.Status, out.Error, code = "tidak_siap", "db belum dikonfigurasi", http.StatusServiceUnavailable
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.DB.Ping(ctx); err != nil {
			out.Status, out.Error, code = "tidak_siap", "ping db gagal", http.StatusServiceUnavailable
		} else {
			out.DB = true
			if err := s.DB.QueryRow(ctx, `SELECT COALESCE(max(version_id),0) FROM goose_db_version WHERE is_applied`).
				Scan(&out.Migration); err != nil {
				out.Status, out.Error, code = "tidak_siap", "versi migrasi tidak terbaca", http.StatusServiceUnavailable
			} else if out.Migration < 1 {
				out.Status, out.Error, code = "tidak_siap", "migrasi belum dijalankan", http.StatusServiceUnavailable
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(out)
}

// ---- login ----

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, code int, msg, next string) {
	tok, err := auth.RandomToken(32)
	if err != nil {
		s.Log.Error("token pra-login", "err", err)
		http.Error(w, "galat internal", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: auth.PreCSRFCookie, Value: tok, Path: "/", MaxAge: 3600,
		HttpOnly: true, SameSite: http.SameSiteStrictMode})
	s.RenderStatus(w, r, code, views.LoginPage(views.LoginVM{Error: msg, CSRF: tok, Next: next, Version: config.Version}))
}

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	next := auth.SafeNext(r.URL.Query().Get("next"))
	if ss := s.Auth.SessionFromRequest(r); ss != nil {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	s.renderLogin(w, r, http.StatusOK, "", next)
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, r, http.StatusBadRequest, "Formulir tidak valid.", "/")
		return
	}
	next := auth.SafeNext(r.PostForm.Get("next"))
	c, err := r.Cookie(auth.PreCSRFCookie)
	if err != nil || !auth.TokenEqual(r.PostForm.Get("csrf"), c.Value) {
		s.Log.Warn("csrf login ditolak", "ip", clientIP(r))
		s.renderLogin(w, r, http.StatusForbidden, "Sesi formulir kedaluwarsa. Silakan coba lagi.", next)
		return
	}
	if s.DB == nil {
		s.renderLogin(w, r, http.StatusServiceUnavailable, "Basis data tidak tersedia.", next)
		return
	}
	res, err := s.Auth.Login(r.Context(), r.PostForm.Get("username"), r.PostForm.Get("password"), clientIP(r), r.UserAgent())
	if err != nil {
		code := http.StatusUnauthorized
		switch {
		case errors.Is(err, auth.ErrRateLimited):
			code = http.StatusTooManyRequests
		case errors.Is(err, auth.ErrInvalidCredentials):
		default:
			s.Log.Error("login gagal (internal)", "err", err)
			code = http.StatusInternalServerError
		}
		s.renderLogin(w, r, code, auth.UserMessage(err), next)
		return
	}
	auth.SetSessionCookie(w, res.Token, res.Expires)
	auth.ClearCookie(w, auth.PreCSRFCookie)
	s.Log.Info("login berhasil", "user_id", res.User.ID)
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", next)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.SessionCookie); err == nil {
		if err := s.Auth.Logout(r.Context(), c.Value); err != nil {
			s.Log.Error("logout", "err", err)
		}
	}
	auth.ClearCookie(w, auth.SessionCookie)
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ---- pencarian ----

// DefaultChannels urutan & target default kanal pencarian.
func DefaultChannels() []views.ChannelOpt {
	workerOption := func(key, label, worker string) views.ChannelOpt {
		_, enabled := collect.Get(worker)
		return views.ChannelOpt{Key: key, Label: label, Enabled: enabled, Default: 10}
	}
	_, tiktokWorker := collect.Get("tiktokapi")
	_, tiktokResearch := collect.Get(tiktokresearch.Name)
	return []views.ChannelOpt{
		{Key: "news", Label: "Berita", Enabled: true, Checked: true, Default: 200},
		{Key: "youtube", Label: "YouTube", Enabled: true, Checked: true, Default: 50},
		{Key: "telegram", Label: "Telegram", Enabled: true, Checked: true, Default: 200},
		workerOption(collect.X, "X", "twscrape"),
		{Key: collect.TikTok, Label: "TikTok", Enabled: tiktokWorker || tiktokResearch, Default: 10},
		workerOption(collect.Instagram, "Instagram", "instagrapi"),
		workerOption(collect.Facebook, "Facebook", "fbgql"),
		workerOption(collect.Threads, "Threads", "threads"),
		{Key: "kaskus", Label: "Kaskus", Enabled: true, Default: 40},
		workerOption(collect.PlayStore, "Play Store", "gplay"),
	}
}

func (s *Server) handlePencarian(w http.ResponseWriter, r *http.Request) {
	f := views.SearchFormVM{Query: r.URL.Query().Get("q"), Channels: DefaultChannels()}
	if u, ok := auth.UserFrom(r.Context()); ok && s.DB != nil {
		rec, err := s.recentSearches(r.Context(), u.ID)
		if err != nil {
			s.Log.Warn("riwayat pencarian", "err", err)
		}
		f.Recent = rec
	}
	s.Render(w, r, views.PencarianForm(s.Page(r, "Pencarian", "Cari opini lintas kanal", "pencarian"), f))
}

func (s *Server) recentSearches(ctx context.Context, userID int64) ([]views.RecentSearchVM, error) {
	rows, err := s.DB.Query(ctx, `SELECT ss.id::text, ss.query, ss.created_at, ss.status,
		  (SELECT count(*) FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
		    WHERE cr.search_session_id = ss.id)
		FROM search_sessions ss WHERE ss.created_by = $1 ORDER BY ss.created_at DESC LIMIT 10`, userID)
	if err != nil {
		return nil, fmt.Errorf("query riwayat: %w", err)
	}
	defer rows.Close()
	var out []views.RecentSearchVM
	now := time.Now()
	for rows.Next() {
		var (
			v     views.RecentSearchVM
			at    time.Time
			total int64
		)
		if err := rows.Scan(&v.ID, &v.Query, &at, &v.Status, &total); err != nil {
			return nil, fmt.Errorf("scan riwayat: %w", err)
		}
		v.When = RelTime(now, at)
		v.Total = strconv.FormatInt(total, 10)
		out = append(out, v)
	}
	return out, rows.Err()
}

// RelTime waktu relatif Bahasa Indonesia ("baru saja", "5 menit lalu", "2 jam lalu", "3 hari lalu").
func RelTime(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "baru saja"
	case d < time.Hour:
		return fmt.Sprintf("%d menit lalu", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d jam lalu", int(d/time.Hour))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d hari lalu", int(d/(24*time.Hour)))
	default:
		return t.Local().Format("02 Jan 2006")
	}
}

// LoginURL /login?next=<path>.
func LoginURL(next string) string { return "/login?next=" + url.QueryEscape(auth.SafeNext(next)) }

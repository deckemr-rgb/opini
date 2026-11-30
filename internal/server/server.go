// Package server: HTTP Opini — rute, middleware (keamanan, gzip, log, recover, timeout), sesi.
package server

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/web/views"
)

// WorkerStarter diisi paket worker (gelombang 2) lewat init(); dipanggil oleh `serve --with-worker`.
var WorkerStarter func(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) error

// Extras pendaftar rute global; disalin ke setiap Server baru. Fitur lain menambah lewat init().
var Extras []func(*Server)

// Server aplikasi HTTP.
type Server struct {
	Cfg   *config.Config
	DB    *pgxpool.Pool
	Log   *slog.Logger
	Extra []func(*Server)
	Auth  *auth.Service

	mux     *http.ServeMux
	once    sync.Once
	handler http.Handler
}

// New membuat Server. Extras global ditambahkan ke s.Extra.
func New(cfg *config.Config, db *pgxpool.Pool, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	if cfg == nil {
		cfg = &config.Config{}
	}
	s := &Server{Cfg: cfg, DB: db, Log: log, mux: http.NewServeMux()}
	s.Extra = append(s.Extra, Extras...)
	s.Auth = auth.NewService(db, log)
	s.Auth.Forbidden = func(w http.ResponseWriter, r *http.Request, msg string) {
		s.renderError(w, r, http.StatusForbidden, msg)
	}
	return s
}

// Mux mux mentah untuk menambah rute (pola Go 1.22+, mis. "GET /path").
func (s *Server) Mux() *http.ServeMux { return s.mux }

// Protected membungkus handler dengan RequireLogin + CSRF.
func (s *Server) Protected(h http.Handler) http.Handler {
	return s.Auth.RequireLogin(s.Auth.CSRF(h))
}

// ProtectedFunc versi HandlerFunc dari Protected.
func (s *Server) ProtectedFunc(h http.HandlerFunc) http.Handler { return s.Protected(h) }

// Handler membangun handler lengkap (sekali): rute inti, Extra, lalu rantai middleware.
func (s *Server) Handler() http.Handler {
	s.once.Do(func() {
		s.routes()
		for _, f := range s.Extra {
			if f != nil {
				f(s)
			}
		}
		s.mux.Handle("/", s.Protected(http.HandlerFunc(s.handleNotFound)))
		var h http.Handler = s.mux
		h = timeout(h)
		h = gzipMW(h)
		h = s.recoverer(h)
		h = requestLog(s.Log, h)
		h = securityHeaders(h)
		s.handler = h
	})
	return s.handler
}

// HTTPServer http.Server dengan ReadHeaderTimeout 10s dan TANPA WriteTimeout global (SSE).
func (s *Server) HTTPServer(addr string) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

// dbOK ping DB singkat.
func (s *Server) dbOK(ctx context.Context) bool {
	if s.DB == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return s.DB.Ping(ctx) == nil
}

// sysStatus chip DB/GPU/WORKER di header: DB = ping; WORKER/GPU = detak worker_heartbeat < 45 s
// (ditulis jobs.RunHeartbeat oleh opini worker / serve --with-worker dan container opini-gpu).
func (s *Server) sysStatus(ctx context.Context) views.SystemStatusVM {
	st := views.SystemStatusVM{DB: s.dbOK(ctx)}
	if !st.DB {
		return st
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	rows, err := s.DB.Query(ctx, `SELECT name FROM worker_heartbeat WHERE seen_at > now() - interval '45 seconds'`)
	if err != nil {
		return st // tabel belum ada (migrasi lama) → anggap mati
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			switch n {
			case "worker":
				st.Worker = true
			case "gpu":
				st.GPU = true
			}
		}
	}
	return st
}

// Page mengisi PageVM bersama dari sesi request.
func (s *Server) Page(r *http.Request, title, subtitle, active string) views.PageVM {
	p := views.PageVM{
		Title: title, Subtitle: subtitle, Active: active,
		Dev: s.Cfg.Dev, Version: config.Version,
		Status: s.sysStatus(r.Context()),
	}
	if ss, ok := auth.SessionFrom(r.Context()); ok {
		p.User = views.UserVM{Username: ss.User.Username, DisplayName: ss.User.DisplayName, Role: ss.User.Role}
		p.CSRF = ss.CSRF
	}
	return p
}

// Render merender komponen templ dengan status 200.
func (s *Server) Render(w http.ResponseWriter, r *http.Request, comp templ.Component) {
	s.RenderStatus(w, r, http.StatusOK, comp)
}

// RenderStatus merender ke buffer dulu agar galat template menjadi 500 yang bersih.
func (s *Server) RenderStatus(w http.ResponseWriter, r *http.Request, code int, comp templ.Component) {
	var buf bytes.Buffer
	if err := comp.Render(r.Context(), &buf); err != nil {
		s.Log.Error("render template gagal", "path", r.URL.Path, "err", err)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("Terjadi galat saat merender halaman."))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, code int, msg string) {
	p := s.Page(r, "Galat", "", "")
	s.RenderStatus(w, r, code, views.ErrorPage(p, code, msg))
}

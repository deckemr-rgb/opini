package server

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/opini-riset/opini/web/static"
)

// CSP kebijakan keamanan konten (PROMPT §5.4C) — PERSIS.
const CSP = "default-src 'self'; img-src 'self' data:; frame-src https://www.youtube-nocookie.com; connect-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; object-src 'none'; base-uri 'self'"

// HandlerTimeout batas waktu per-handler non-SSE.
const HandlerTimeout = 30 * time.Second

// ExportTimeout batas waktu rute unduhan besar (ekspor CSV) yang dialirkan langsung tanpa
// http.TimeoutHandler. Lebih longgar dari HandlerTimeout karena body ditulis bertahap.
const ExportTimeout = 10 * time.Minute

// isStream path SSE (tanpa gzip, tanpa timeout).
func isStream(p string) bool { return strings.HasSuffix(p, "/stream") }

// isExport path unduhan besar (ekspor CSV): dialirkan langsung, tidak di-buffer TimeoutHandler.
func isExport(p string) bool {
	return strings.HasSuffix(p, ".csv") || (strings.HasPrefix(p, "/ekspor/") && strings.HasSuffix(p, "/paket.zip"))
}

// isStatic aset ter-embed: dilayani langsung (sudah pra-kompres sendiri), tanpa buffer/gzip ulang.
func isStatic(p string) bool { return strings.HasPrefix(p, "/static/") }

// securityHeaders memasang header keamanan sebelum handler berjalan; handler boleh menimpanya
// (mis. CSP khusus /img) karena Set dari handler terjadi setelahnya.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", CSP)
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// statusWriter mencatat status & ukuran untuk log.
type statusWriter struct {
	http.ResponseWriter
	status int
	n      int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.n += n
	return n, err
}

func (w *statusWriter) Flush() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// requestLog mencatat setiap request dengan slog (tanpa query string agar tidak membocorkan data).
func requestLog(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		lvl := slog.LevelInfo
		if sw.status >= 500 {
			lvl = slog.LevelError
		} else if r.URL.Path == "/healthz" || strings.HasPrefix(r.URL.Path, "/static/") {
			lvl = slog.LevelDebug
		}
		log.Log(r.Context(), lvl, "http", "method", r.Method, "path", r.URL.Path, "status", sw.status,
			"bytes", sw.n, "dur_ms", time.Since(start).Milliseconds())
	})
}

// recoverer menangkap panic, mencatatnya, dan merender 500.
func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p) // sinyal resmi net/http untuk memutus koneksi
				}
				s.Log.Error("panic di handler", "path", r.URL.Path, "panic", p, "stack", string(debug.Stack()))
				s.renderError(w, r, http.StatusInternalServerError, "Terjadi galat internal. Coba lagi beberapa saat.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// timeout membungkus handler biasa dengan http.TimeoutHandler. TimeoutHandler mem-buffer seluruh
// body di memori, jadi dikecualikan untuk SSE (`/stream`), aset statis, dan ekspor (`*.csv`).
// Ekspor tetap diberi batas waktu lewat context (ExportTimeout) tetapi body mengalir langsung.
func timeout(next http.Handler) http.Handler {
	th := http.TimeoutHandler(next, HandlerTimeout, "Permintaan melebihi batas waktu.")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case isStream(p) || isStatic(p):
			next.ServeHTTP(w, r)
		case isExport(p):
			ctx, cancel := context.WithTimeout(r.Context(), ExportTimeout)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		default:
			th.ServeHTTP(w, r)
		}
	})
}

// ---- gzip ----

var gzPool = sync.Pool{New: func() any {
	gz, _ := gzip.NewWriterLevel(nil, gzip.DefaultCompression)
	return gz
}}

func compressible(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "text/css") ||
		strings.HasPrefix(ct, "text/javascript") || strings.HasPrefix(ct, "application/javascript") ||
		strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "application/geo+json") ||
		strings.HasPrefix(ct, "image/svg+xml") || strings.HasPrefix(ct, "text/csv") ||
		strings.HasPrefix(ct, "text/plain")
}

type gzipWriter struct {
	http.ResponseWriter
	gz       *gzip.Writer
	decided  bool
	useGzip  bool
	hijacked bool
}

func (g *gzipWriter) decide(code int) {
	if g.decided {
		return
	}
	g.decided = true
	h := g.ResponseWriter.Header()
	if code >= 200 && code != http.StatusNoContent && code != http.StatusNotModified &&
		h.Get("Content-Encoding") == "" && compressible(h.Get("Content-Type")) {
		g.useGzip = true
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		g.gz = gzPool.Get().(*gzip.Writer)
		g.gz.Reset(g.ResponseWriter)
	}
	h.Add("Vary", "Accept-Encoding")
}

func (g *gzipWriter) WriteHeader(code int) {
	g.decide(code)
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.decided {
		if g.ResponseWriter.Header().Get("Content-Type") == "" {
			g.ResponseWriter.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.WriteHeader(http.StatusOK)
	}
	if g.useGzip {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzipWriter) Flush() {
	if g.useGzip {
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := g.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijack tidak didukung")
	}
	g.hijacked = true
	return hj.Hijack()
}

func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzipWriter) close() {
	if g.useGzip && g.gz != nil && !g.hijacked {
		_ = g.gz.Close()
		g.gz.Reset(nil)
		gzPool.Put(g.gz)
		g.gz = nil
	}
}

// gzipMW mengompres html/css/js/json/svg/csv kecuali path SSE (`/stream`), `/img/`, dan `/static/`
// (aset statis membawa varian gzip pra-kompres sendiri; lihat web/static).
func gzipMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isStream(r.URL.Path) || isStatic(r.URL.Path) || strings.HasPrefix(r.URL.Path, "/img/") ||
			r.Method == http.MethodHead || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipWriter{ResponseWriter: w}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}

// acceptsGzip mengikuti aturan yang sama dengan static.AcceptsGzip (q=0 berarti ditolak).
func acceptsGzip(ae string) bool { return static.AcceptsGzip(ae) }

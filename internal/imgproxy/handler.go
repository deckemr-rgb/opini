package imgproxy

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path"
	"time"
)

// MaxWait batas tunggu jaringan di jalur request (≤300 ms; 280 ms memberi ruang jitter timer Windows).
const MaxWait = 280 * time.Millisecond

const touchEvery = 10 * time.Minute

// ServeHTTP melayani GET /img/{hash}. Pemanggil wajib membungkus dengan middleware auth.
// Hanya kunci yang diterima; query apa pun selain cache-buster `v` → 400.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "metode tidak diizinkan", http.StatusMethodNotAllowed)
		return
	}
	key := r.PathValue("hash")
	if key == "" {
		key = path.Base(r.URL.Path)
	}
	if !validKey(key) {
		http.Error(w, "kunci gambar tidak valid", http.StatusBadRequest)
		return
	}
	q, err := parseQueryStrict(r.URL.RawQuery)
	if err != nil || !onlyV(q) {
		http.Error(w, "parameter tidak diizinkan", http.StatusBadRequest)
		return
	}

	deadline := start.Add(MaxWait)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	e, ok, err := s.store().get(ctx, key)
	if err != nil {
		s.log().Warn("imgproxy: baca img_cache di handler", "hash", key, "err", err)
		servePlaceholder(w, r, "")
		return
	}
	if !ok {
		servePlaceholder(w, r, "")
		return
	}
	if s.serveFile(w, r, key) {
		return
	}
	if e.Status == "failed" && !e.FetchedAt.IsZero() && s.clock().Sub(e.FetchedAt) < NegativeTTL {
		servePlaceholder(w, r, e.Platform)
		return
	}
	ch := s.fetchShared(key)
	t := time.NewTimer(time.Until(deadline))
	defer t.Stop()
	select {
	case res := <-ch:
		if _, live, err := s.store().get(ctx, key); res.Err == nil && err == nil && live && s.serveFile(w, r, key) {
			return
		}
	case <-t.C:
	case <-r.Context().Done():
		return
	}
	servePlaceholder(w, r, e.Platform)
}

// serveFile melayani file cache bila ada. Mengembalikan false bila belum ada.
func (s *Service) serveFile(w http.ResponseWriter, r *http.Request, key string) bool {
	f, err := os.Open(s.Path(key))
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return false
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", fi.ModTime(), f)
	s.touchAsync(key)
	return true
}

// touchAsync memperbarui last_access paling sering sekali per touchEvery per kunci, di latar.
func (s *Service) touchAsync(key string) {
	now := s.clock()
	s.touchMu.Lock()
	if s.touchedAt == nil || len(s.touchedAt) > 50_000 {
		s.touchedAt = make(map[string]time.Time)
	}
	if last, ok := s.touchedAt[key]; ok && now.Sub(last) < touchEvery {
		s.touchMu.Unlock()
		return
	}
	s.touchedAt[key] = now
	s.touchMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.store().touch(ctx, key, now); err != nil {
			s.log().Debug("imgproxy: touch last_access", "hash", key, "err", err)
		}
	}()
}

func servePlaceholder(w http.ResponseWriter, _ *http.Request, platform string) {
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(PlaceholderSVG(platform))
}

// parseQueryStrict seperti url.ParseQuery tetapi gagal untuk query rusak.
func parseQueryStrict(raw string) (map[string][]string, error) {
	if raw == "" {
		return nil, nil
	}
	return url.ParseQuery(raw)
}

func onlyV(q map[string][]string) bool {
	for k := range q {
		if k != "v" {
			return false
		}
	}
	return true
}

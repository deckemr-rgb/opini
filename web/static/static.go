// Package static menyajikan aset ter-embed dengan nama ber-hash (cache immutable).
// Isi: vendor/ (JS di-pin), fonts/, css/ (hasil tailwind), js/ (kode sendiri), geo/, img/.
package static

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
)

//go:embed all:vendor all:fonts all:css all:js all:img
var FS embed.FS

var (
	once     sync.Once
	byName   map[string]string // "js/live.js" -> "js/live.3f2a9c1d.js"
	byHashed map[string]string // kebalikan
)

func build() {
	byName, byHashed = map[string]string{}, map[string]string{}
	_ = fs.WalkDir(FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(p, ".go") {
			return nil
		}
		b, err := FS.ReadFile(p)
		if err != nil {
			return nil
		}
		sum := sha256.Sum256(b)
		ext := path.Ext(p)
		h := strings.TrimSuffix(p, ext) + "." + hex.EncodeToString(sum[:])[:10] + ext
		byName[p], byHashed[h] = h, p
		return nil
	})
}

// URL mengembalikan "/static/<nama-ber-hash>" untuk dipakai di template. Panik tidak pernah:
// nama yang tidak dikenal dikembalikan apa adanya (akan 404) agar terlihat di E2E.
func URL(name string) string {
	once.Do(build)
	if h, ok := byName[name]; ok {
		return "/static/" + h
	}
	return "/static/" + name
}

// Handler melayani /static/<nama-ber-hash> dengan Cache-Control immutable.
func Handler() http.Handler {
	once.Do(build)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/static/")
		orig, ok := byHashed[p]
		if !ok {
			http.NotFound(w, r)
			return
		}
		b, err := FS.ReadFile(orig)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		switch path.Ext(orig) {
		case ".js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		case ".css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		case ".woff2":
			w.Header().Set("Content-Type", "font/woff2")
		case ".json", ".geojson":
			w.Header().Set("Content-Type", "application/json")
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(b)
	})
}

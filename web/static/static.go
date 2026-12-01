// Package static menyajikan aset ter-embed dengan nama ber-hash (cache immutable).
// Isi: vendor/ (JS di-pin), fonts/, css/ (hasil tailwind), js/ (kode sendiri), geo/, img/.
//
// Aset teks (js/css/svg/json) berukuran > 1 KB dipra-kompres gzip SEKALI saat indeks dibangun
// (di memori) dan dilayani dengan `Content-Encoding: gzip` bila klien menerimanya, sehingga
// tidak ada kompresi ulang per permintaan.
package static

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
)

//go:embed all:vendor all:fonts all:css all:js all:img all:geo
var FS embed.FS

// MinGzipSize ambang ukuran aset yang dipra-kompres.
const MinGzipSize = 1024

// asset satu berkas ter-embed beserta varian gzip-nya (nil bila tidak dikompres).
type asset struct {
	ctype string
	raw   []byte
	gz    []byte
}

var (
	once     sync.Once
	byName   map[string]string // "js/live.js" -> "js/live.3f2a9c1d.js"
	byHashed map[string]*asset // nama ber-hash -> aset
)

// contentType tipe MIME berdasarkan ekstensi ("" = tebak dari isi).
func contentType(name string) string {
	switch path.Ext(name) {
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".woff2":
		return "font/woff2"
	case ".json", ".geojson":
		return "application/json"
	}
	return ""
}

// compressibleExt aset teks yang layak di-gzip (woff2/png/webp sudah terkompresi).
func compressibleExt(name string) bool {
	switch path.Ext(name) {
	case ".js", ".css", ".svg", ".json", ".geojson", ".txt", ".map":
		return true
	}
	return false
}

// gzipBytes mengompres b dengan level terbaik; nil bila gagal atau tidak menghemat.
func gzipBytes(b []byte) []byte {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil
	}
	if _, err := zw.Write(b); err != nil {
		return nil
	}
	if err := zw.Close(); err != nil {
		return nil
	}
	if buf.Len() >= len(b) {
		return nil
	}
	return buf.Bytes()
}

func build() {
	byName, byHashed = map[string]string{}, map[string]*asset{}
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
		a := &asset{ctype: contentType(p), raw: b}
		if a.ctype == "" {
			a.ctype = http.DetectContentType(b)
		}
		if len(b) > MinGzipSize && compressibleExt(p) {
			a.gz = gzipBytes(b)
		}
		byName[p], byHashed[h] = h, a
		return nil
	})
}

// Init membangun indeks aset beserta varian gzip-nya sekarang (idempoten). Pemanggilan pertama
// URL atau Handler juga membangunnya; Handler dipanggil saat server dirakit, jadi biaya kompresi
// jatuh saat start, bukan pada permintaan pertama.
func Init() { once.Do(build) }

// URL mengembalikan "/static/<nama-ber-hash>" untuk dipakai di template. Panik tidak pernah:
// nama yang tidak dikenal dikembalikan apa adanya (akan 404) agar terlihat di E2E.
func URL(name string) string {
	once.Do(build)
	if h, ok := byName[name]; ok {
		return "/static/" + h
	}
	return "/static/" + name
}

// AcceptsGzip true bila header Accept-Encoding menerima gzip (gzip/x-gzip atau "*" dengan q > 0).
// Pengodean yang disebut eksplisit mengalahkan wildcard "*".
func AcceptsGzip(ae string) bool {
	star := false
	for _, part := range strings.Split(ae, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		name = strings.ToLower(strings.TrimSpace(name))
		q := 1.0
		for _, prm := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(prm), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
				if err != nil {
					f = 0
				}
				q = f
			}
		}
		switch name {
		case "gzip", "x-gzip":
			return q > 0
		case "*":
			star = q > 0
		}
	}
	return star
}

// Handler melayani /static/<nama-ber-hash> dengan Cache-Control immutable. Varian gzip
// pra-kompres dikirim bila klien menerimanya; body ditulis langsung dari memori.
func Handler() http.Handler {
	once.Do(build)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "metode tidak diizinkan", http.StatusMethodNotAllowed)
			return
		}
		a, ok := byHashed[strings.TrimPrefix(r.URL.Path, "/static/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		hd := w.Header()
		hd.Set("Content-Type", a.ctype)
		hd.Set("Cache-Control", "public, max-age=31536000, immutable")
		hd.Set("X-Content-Type-Options", "nosniff")
		body := a.raw
		if a.gz != nil {
			hd.Add("Vary", "Accept-Encoding")
			if AcceptsGzip(r.Header.Get("Accept-Encoding")) {
				hd.Set("Content-Encoding", "gzip")
				body = a.gz
			}
		}
		hd.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(body)
	})
}

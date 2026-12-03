// Package imgproxy adalah pipeline gambar PROMPT §5.4C: unduh aman (netsafe), validasi tipe & dimensi,
// resize ke lebar 480 JPEG q=78, cache disk LRU, dan proksi GET /img/{hash} yang tidak pernah menunggu
// jaringan > 300 ms.
package imgproxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // decoder GIF
	"image/jpeg"
	_ "image/png" // decoder PNG
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decoder WebP (tanpa encoder, tanpa cgo)
	"golang.org/x/sync/singleflight"
)

// Batas pipeline (PROMPT §5.4C).
const (
	MaxBytes          = 2 << 20 // 2 MB
	MaxSide           = 6000
	MaxPixels         = 24_000_000
	OutWidth          = 480
	JPEGQuality       = 78
	NegativeTTL       = 24 * time.Hour
	DefaultQuotaBytes = int64(5) << 30 // 5 GB
	fetchTimeout      = 30 * time.Second
)

// Kesalahan pipeline.
var (
	ErrTooLarge      = errors.New("imgproxy: berkas melebihi 2 MB")
	ErrBadType       = errors.New("imgproxy: tipe konten tidak diizinkan")
	ErrTooManyPixels = errors.New("imgproxy: dimensi gambar terlalu besar")
	ErrNegative      = errors.New("imgproxy: gagal < 24 jam lalu (negative cache)")
	ErrUnknownKey    = errors.New("imgproxy: kunci tidak dikenal")
	ErrBadStatus     = errors.New("imgproxy: status HTTP upstream bukan 200")
	ErrNoDB          = errors.New("imgproxy: DB tidak dikonfigurasi")
)

var allowedTypes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true,
}

// Key = hex(sha256(url)), kunci img_cache dan nama file.
func Key(u string) string {
	h := sha256.Sum256([]byte(u))
	return hex.EncodeToString(h[:])
}

// Service mengelola cache gambar. Field publik diisi pemanggil; nilai nol aman kecuali DB/Dir/Client.
type Service struct {
	DB         *pgxpool.Pool
	Dir        string
	Client     *http.Client // wajib klien netsafe
	QuotaBytes int64
	Log        *slog.Logger
	OnReady    func(hash string)

	meta metaStore        // override untuk test; nil → Postgres via DB
	now  func() time.Time // override untuk test
	sf   singleflight.Group

	touchMu   sync.Mutex
	touchedAt map[string]time.Time
}

func (s *Service) store() metaStore {
	if s.meta != nil {
		return s.meta
	}
	if s.DB == nil {
		return noDB{}
	}
	return pgMeta{db: s.DB}
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Service) quota() int64 {
	if s.QuotaBytes > 0 {
		return s.QuotaBytes
	}
	return DefaultQuotaBytes
}

// Path lokasi file cache: Dir\<2 char>\<hash>.jpg.
func (s *Service) Path(key string) string {
	return filepath.Join(s.Dir, key[:2], key+".jpg")
}

// Enqueue mencatat URL di img_cache (status pending bila baru) dan mengembalikan kuncinya.
func (s *Service) Enqueue(ctx context.Context, rawURL, platform string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("enqueue %q: URL gambar tidak valid", rawURL)
	}
	key := Key(rawURL)
	if err := s.store().upsert(ctx, key, rawURL, platform); err != nil {
		return "", fmt.Errorf("enqueue %s: %w", key, err)
	}
	return key, nil
}

// Fetch mengunduh, memvalidasi, me-resize, dan menyimpan gambar untuk kunci tersebut.
func (s *Service) Fetch(ctx context.Context, key string) error {
	if !validKey(key) {
		return fmt.Errorf("fetch %q: %w", key, ErrUnknownKey)
	}
	st := s.store()
	e, ok, err := st.get(ctx, key)
	if err != nil {
		return fmt.Errorf("fetch %s: baca img_cache: %w", key, err)
	}
	if !ok {
		return fmt.Errorf("fetch %s: %w", key, ErrUnknownKey)
	}
	now := s.clock()
	if e.Status == "ok" {
		if _, err := os.Stat(s.Path(key)); err == nil {
			return nil
		}
	}
	if e.Status == "failed" && !e.FetchedAt.IsZero() && now.Sub(e.FetchedAt) < NegativeTTL {
		return fmt.Errorf("fetch %s: %w: %s", key, ErrNegative, e.Err)
	}
	out, ferr := s.downloadAndProcess(ctx, e.URL)
	if ferr == nil {
		ferr = s.writeLive(ctx, key, out)
	}
	if ferr != nil {
		if ctx.Err() != nil {
			// dibatalkan pemanggil: jangan jadikan negative cache
			return fmt.Errorf("fetch %s: %w", key, ferr)
		}
		if merr := st.markFailed(context.WithoutCancel(ctx), key, truncate(ferr.Error(), 500), s.clock()); merr != nil {
			s.log().Warn("imgproxy: tandai gagal", "hash", key, "err", merr)
		}
		return fmt.Errorf("fetch %s: %w", key, ferr)
	}
	if err := st.markOK(context.WithoutCancel(ctx), key, int64(len(out)), s.clock()); err != nil {
		return fmt.Errorf("fetch %s: tandai ok: %w", key, err)
	}
	if s.OnReady != nil {
		s.OnReady(key)
	}
	return nil
}

// fetchShared menjalankan Fetch sekali per kunci (singleflight) dengan context terpisah.
// Recheck existence under a row lock after the network fetch. A withdrawal
// removing this metadata either wins first, or enqueues the file after publication.
func (s *Service) writeLive(ctx context.Context, key string, out []byte) error {
	if s.DB == nil {
		return writeAtomic(s.Path(key), out)
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var live string
	if err = tx.QueryRow(ctx, "SELECT hash FROM img_cache WHERE hash=$1 FOR UPDATE", key).Scan(&live); err != nil {
		return err
	}
	if err = writeAtomic(s.Path(key), out); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s *Service) fetchShared(key string) <-chan singleflight.Result {
	return s.sf.DoChan(key, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		return nil, s.Fetch(ctx, key)
	})
}

func (s *Service) downloadAndProcess(ctx context.Context, rawURL string) ([]byte, error) {
	data, err := s.download(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	return Process(data)
}

func (s *Service) download(ctx context.Context, rawURL string) ([]byte, error) {
	if s.Client == nil {
		return nil, errors.New("imgproxy: Client (netsafe) belum diset")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("buat request: %w", err)
	}
	req.Header.Set("Accept", "image/jpeg,image/png,image/gif,image/webp;q=0.9,*/*;q=0.1")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("unduh: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %d", ErrBadStatus, resp.StatusCode)
	}
	if resp.ContentLength > MaxBytes {
		return nil, fmt.Errorf("%w (Content-Length %d)", ErrTooLarge, resp.ContentLength)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("baca body: %w", err)
	}
	if len(data) > MaxBytes {
		return nil, ErrTooLarge
	}
	return data, nil
}

// Process memvalidasi byte gambar dan menghasilkan JPEG q=78 lebar ≤480.
func Process(data []byte) ([]byte, error) {
	if len(data) > MaxBytes {
		return nil, ErrTooLarge
	}
	ct := http.DetectContentType(data)
	if !allowedTypes[ct] {
		return nil, fmt.Errorf("%w: %s", ErrBadType, ct)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSide || cfg.Height > MaxSide ||
		int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, fmt.Errorf("%w: %dx%d", ErrTooManyPixels, cfg.Width, cfg.Height)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("%w: kosong", ErrTooManyPixels)
	}
	nw, nh := w, h
	if w > OutWidth {
		nw = OutWidth
		nh = int((int64(h)*OutWidth + int64(w)/2) / int64(w))
		if nh < 1 {
			nh = 1
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	// latar putih agar transparansi PNG/GIF/WebP tidak menjadi hitam
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if nw == w && nh == h {
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	} else {
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: JPEGQuality}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("buat dir cache: %w", err)
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("buat file sementara: %w", err)
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("tulis file sementara: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("tutup file sementara: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename cache: %w", err)
	}
	return nil
}

// Evict menghapus file dengan last_access tertua sampai total ≤ QuotaBytes (LRU).
func (s *Service) Evict(ctx context.Context) error {
	st := s.store()
	cands, err := st.evictCandidates(ctx, s.quota())
	if err != nil {
		return fmt.Errorf("evict: daftar kandidat: %w", err)
	}
	n := 0
	for _, e := range cands {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("evict: %w", err)
		}
		if err := os.Remove(s.Path(e.Hash)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log().Warn("imgproxy: hapus file cache", "hash", e.Hash, "err", err)
			continue
		}
		if err := st.markEvicted(ctx, e.Hash); err != nil {
			return fmt.Errorf("evict %s: %w", e.Hash, err)
		}
		n++
	}
	if n > 0 {
		s.log().Info("imgproxy: evict LRU", "dihapus", n)
	}
	return nil
}

func validKey(k string) bool {
	if len(k) != 64 {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

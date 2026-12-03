package imgproxy

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/netsafe"
)

// ---------- memMeta: img_cache di memori untuk unit test ----------

type memMeta struct {
	mu sync.Mutex
	m  map[string]*entry
}

func newMem() *memMeta { return &memMeta{m: map[string]*entry{}} }

func (m *memMeta) upsert(_ context.Context, hash, url, platform string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.m[hash]; ok {
		if e.Platform == "" {
			e.Platform = platform
		}
		return nil
	}
	m.m[hash] = &entry{Hash: hash, URL: url, Status: "pending", Platform: platform, LastAccess: time.Now()}
	return nil
}
func (m *memMeta) get(_ context.Context, hash string) (entry, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.m[hash]
	if !ok {
		return entry{}, false, nil
	}
	return *e, true, nil
}
func (m *memMeta) markOK(_ context.Context, hash string, n int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.m[hash]
	e.Status, e.Bytes, e.Err, e.FetchedAt, e.LastAccess = "ok", n, "", at, at
	return nil
}
func (m *memMeta) markFailed(_ context.Context, hash, msg string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.m[hash]
	e.Status, e.Bytes, e.Err, e.FetchedAt = "failed", 0, msg, at
	return nil
}
func (m *memMeta) touch(_ context.Context, hash string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.m[hash]; ok && e.LastAccess.Before(at) {
		e.LastAccess = at
	}
	return nil
}
func (m *memMeta) evictCandidates(_ context.Context, quota int64) ([]entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ok []entry
	for _, e := range m.m {
		if e.Status == "ok" {
			ok = append(ok, *e)
		}
	}
	sort.Slice(ok, func(i, j int) bool { return ok[i].LastAccess.After(ok[j].LastAccess) })
	var cum int64
	var out []entry
	for _, e := range ok {
		cum += e.Bytes
		if cum > quota {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastAccess.Before(out[j].LastAccess) })
	return out, nil
}
func (m *memMeta) markEvicted(_ context.Context, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.m[hash]
	e.Status, e.Bytes, e.FetchedAt = "pending", 0, time.Time{}
	return nil
}

// ---------- helper ----------

func testService(t *testing.T) (*Service, *memMeta) {
	t.Helper()
	mm := newMem()
	return &Service{
		Dir:    t.TempDir(),
		Client: netsafe.NewClient(netsafe.Options{AllowLoopbackForTest: true}),
		meta:   mm,
	}, mm
}

func gradient(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	return img
}

func encJPEG(t *testing.T, w, h int) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, gradient(w, h), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encPNG(t *testing.T, w, h int) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, gradient(w, h)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encGIF(t *testing.T, w, h int) []byte {
	var b bytes.Buffer
	if err := gif.Encode(&b, gradient(w, h), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pngBomb: PNG kecil (signature + IHDR 20000×20000 + IEND) — harus ditolak sebelum decode.
func pngBomb() []byte {
	var b bytes.Buffer
	b.Write([]byte("\x89PNG\r\n\x1a\n"))
	chunk := func(typ string, data []byte) {
		_ = binary.Write(&b, binary.BigEndian, uint32(len(data)))
		b.WriteString(typ)
		b.Write(data)
		crc := crc32.NewIEEE()
		crc.Write([]byte(typ))
		crc.Write(data)
		_ = binary.Write(&b, binary.BigEndian, crc.Sum32())
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 20000)
	binary.BigEndian.PutUint32(ihdr[4:], 20000)
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	chunk("IHDR", ihdr)
	chunk("IEND", nil)
	return b.Bytes()
}

func jpegSize(t *testing.T, b []byte) (int, int) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "jpeg" {
		t.Fatalf("output bukan JPEG: %v %s", err, format)
	}
	return cfg.Width, cfg.Height
}

// ---------- Process ----------

func TestProcessValidFormats(t *testing.T) {
	webp, err := os.ReadFile(filepath.Join("..", "..", "testdata", "img", "sample.webp"))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"jpeg": encJPEG(t, 1000, 500),
		"png":  encPNG(t, 1000, 500),
		"gif":  encGIF(t, 1000, 500),
		"webp": webp,
	}
	for name, data := range cases {
		out, err := Process(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		w, h := jpegSize(t, out)
		if w > OutWidth {
			t.Fatalf("%s: lebar %d > 480", name, w)
		}
		if name != "webp" && (w != 480 || h != 240) {
			t.Fatalf("%s: ukuran %dx%d, mau 480x240", name, w, h)
		}
		t.Logf("%s → JPEG %dx%d (%d byte)", name, w, h, len(out))
	}
}

func TestProcessNoUpscale(t *testing.T) {
	out, err := Process(encPNG(t, 200, 100))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := jpegSize(t, out); w != 200 || h != 100 {
		t.Fatalf("tidak boleh upscale: %dx%d", w, h)
	}
}

func TestProcessRejectsSVG(t *testing.T) {
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><script>alert(1)</script></svg>`)
	if _, err := Process(svg); !errors.Is(err, ErrBadType) {
		t.Fatalf("SVG harus ditolak ErrBadType, dapat %v", err)
	}
	if _, err := Process([]byte("<html><body>hai</body></html>")); !errors.Is(err, ErrBadType) {
		t.Fatalf("HTML harus ditolak, dapat %v", err)
	}
}

func TestProcessRejectsPNGBombBeforeDecode(t *testing.T) {
	bomb := pngBomb()
	if len(bomb) > 100 {
		t.Fatalf("bomb seharusnya kecil, %d byte", len(bomb))
	}
	start := time.Now()
	_, err := Process(bomb)
	if !errors.Is(err, ErrTooManyPixels) {
		t.Fatalf("PNG 20000x20000 harus ditolak ErrTooManyPixels, dapat %v", err)
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("penolakan terlalu lama (%v) — indikasi decode penuh", d)
	}
}

func TestProcessRejectsOver24MP(t *testing.T) {
	// 5000x5000 = 25 MP (tiap sisi ≤ 6000 tetapi total > 24 MP); cukup header untuk DecodeConfig.
	bomb := pngBomb()
	binary.BigEndian.PutUint32(bomb[16:], 5000)
	binary.BigEndian.PutUint32(bomb[20:], 5000)
	crc := crc32.NewIEEE()
	crc.Write(bomb[12:29])
	binary.BigEndian.PutUint32(bomb[29:], crc.Sum32())
	if _, err := Process(bomb); !errors.Is(err, ErrTooManyPixels) {
		t.Fatalf("25 MP harus ditolak, dapat %v", err)
	}
}

// ---------- Fetch ----------

func TestFetchOKAndOnReady(t *testing.T) {
	img := encJPEG(t, 800, 600)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Referer() != "" || r.UserAgent() != netsafe.UserAgent {
			http.Error(w, "header salah", 400)
			return
		}
		_, _ = w.Write(img)
	}))
	defer srv.Close()
	s, mm := testService(t)
	var ready atomic.Value
	s.OnReady = func(h string) { ready.Store(h) }
	key, err := s.Enqueue(context.Background(), srv.URL+"/a.jpg", "news")
	if err != nil {
		t.Fatal(err)
	}
	if key != Key(srv.URL+"/a.jpg") || len(key) != 64 {
		t.Fatal("kunci salah")
	}
	if err := s.Fetch(context.Background(), key); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, key[:2], key+".jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := jpegSize(t, b); w != 480 {
		t.Fatalf("lebar %d", w)
	}
	e, _, _ := mm.get(context.Background(), key)
	if e.Status != "ok" || e.Bytes != int64(len(b)) || e.FetchedAt.IsZero() {
		t.Fatalf("entri %+v", e)
	}
	if ready.Load() != key {
		t.Fatal("OnReady tidak dipanggil")
	}
	// tidak ada file sementara tersisa
	files, _ := os.ReadDir(filepath.Join(s.Dir, key[:2]))
	if len(files) != 1 {
		t.Fatalf("file di dir cache: %d", len(files))
	}
}

func TestFetchRejects3MB(t *testing.T) {
	big := append([]byte("\xff\xd8\xff\xe0"), bytes.Repeat([]byte{0}, 3<<20)...)
	for _, chunked := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if chunked {
				w.Header().Set("Content-Type", "image/jpeg")
				w.WriteHeader(200)
				for i := 0; i < len(big); i += 64 << 10 {
					_, _ = w.Write(big[i:min(i+64<<10, len(big))])
					w.(http.Flusher).Flush()
				}
				return
			}
			_, _ = w.Write(big)
		}))
		s, mm := testService(t)
		key, _ := s.Enqueue(context.Background(), srv.URL+"/big.jpg", "news")
		err := s.Fetch(context.Background(), key)
		srv.Close()
		if !errors.Is(err, ErrTooLarge) {
			t.Fatalf("chunked=%v: file 3 MB harus ditolak ErrTooLarge, dapat %v", chunked, err)
		}
		if e, _, _ := mm.get(context.Background(), key); e.Status != "failed" {
			t.Fatalf("status %s", e.Status)
		}
	}
}

func TestFetchRejectsSVGFromUpstream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	}))
	defer srv.Close()
	s, _ := testService(t)
	key, _ := s.Enqueue(context.Background(), srv.URL+"/x.svg", "news")
	if err := s.Fetch(context.Background(), key); !errors.Is(err, ErrBadType) {
		t.Fatalf("SVG upstream harus ditolak, dapat %v", err)
	}
	if _, err := os.Stat(s.Path(key)); !os.IsNotExist(err) {
		t.Fatal("SVG tidak boleh tersimpan")
	}
}

func TestFetchRedirectToMetadataRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer srv.Close()
	s, _ := testService(t)
	key, _ := s.Enqueue(context.Background(), srv.URL+"/r", "news")
	if err := s.Fetch(context.Background(), key); !errors.Is(err, netsafe.ErrBlockedIP) {
		t.Fatalf("redirect ke metadata harus ditolak, dapat %v", err)
	}
}

func TestFetchProductionClientRejectsInternal(t *testing.T) {
	mm := newMem()
	s := &Service{Dir: t.TempDir(), Client: netsafe.NewClient(netsafe.Options{}), meta: mm}
	for _, u := range []string{"http://127.0.0.1/a.jpg", "http://10.0.0.1/a.jpg", "http://[::1]/a.jpg", "http://example.com:8080/a.jpg"} {
		key, _ := s.Enqueue(context.Background(), u, "news")
		if err := s.Fetch(context.Background(), key); err == nil {
			t.Fatalf("%s harus ditolak", u)
		}
	}
}

func TestNegativeCache24h(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	s, _ := testService(t)
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	key, _ := s.Enqueue(context.Background(), srv.URL+"/hilang.jpg", "news")
	if err := s.Fetch(context.Background(), key); !errors.Is(err, ErrBadStatus) {
		t.Fatalf("fetch pertama: %v", err)
	}
	now = now.Add(23 * time.Hour)
	if err := s.Fetch(context.Background(), key); !errors.Is(err, ErrNegative) {
		t.Fatalf("dalam 24 jam harus ErrNegative, dapat %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("negative cache tidak boleh menyentuh jaringan, hits=%d", hits.Load())
	}
	now = now.Add(2 * time.Hour) // 25 jam
	_ = s.Fetch(context.Background(), key)
	if hits.Load() != 2 {
		t.Fatalf("setelah 24 jam harus mencoba lagi, hits=%d", hits.Load())
	}
}

// ---------- Handler ----------

func TestHandlerRejectsBadKeyAndQuery(t *testing.T) {
	s, _ := testService(t)
	k := Key("https://example.com/a.jpg")
	cases := map[string]int{
		"/img/xyz":                                   400,
		"/img/" + strings.ToUpper(k):                 400,
		"/img/" + k[:63] + "g":                       400,
		"/img/" + k + "?url=http://169.254.169.254/": 400,
		"/img/" + k + "?v=1&url=x":                   400,
		"/img/" + k + "?v=1":                         200,
		"/img/" + k:                                  200,
		"/img/" + k + "?v=1;x=2":                     400,
		"/img/..%2f..%2fetc%2fpasswd":                400,
	}
	for p, want := range cases {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != want {
			t.Errorf("%s: kode %d, mau %d", p, rec.Code, want)
		}
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/img/"+k, nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", rec.Code)
	}
}

func TestHandlerUnknownHashGenericPlaceholder(t *testing.T) {
	s, _ := testService(t)
	// A file may outlive its revoked metadata while the removal queue is draining.
	if err := writeAtomic(s.Path(Key("tak-dikenal")), encJPEG(t, 10, 10)); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/img/"+Key("tak-dikenal"), nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("kode %d header %v", rec.Code, rec.Header())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("#94a3b8")) {
		t.Fatal("bukan placeholder generik")
	}
}

func TestHandlerSlowUpstreamPlaceholderUnder350ms(t *testing.T) {
	img := encJPEG(t, 640, 360)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-release:
		}
		_, _ = w.Write(img)
	}))
	defer srv.Close()
	s, _ := testService(t)
	readyCh := make(chan string, 1)
	s.OnReady = func(h string) { readyCh <- h }
	key, _ := s.Enqueue(context.Background(), srv.URL+"/lambat.jpg", "youtube")

	start := time.Now()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/img/"+key, nil))
	el := time.Since(start)
	t.Logf("placeholder dibalas dalam %v", el)
	if el >= 350*time.Millisecond {
		t.Fatalf("handler menunggu %v (≥350 ms)", el)
	}
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("bukan placeholder: %d %v", rec.Code, rec.Header())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("#ff0000")) {
		t.Fatal("placeholder bukan warna kanal YouTube")
	}
	// fetch latar tetap berjalan meski request selesai
	select {
	case h := <-readyCh:
		if h != key {
			t.Fatal("OnReady kunci salah")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fetch latar tidak selesai")
	}
	close(release)

	// sekarang file ada → JPEG dengan header keamanan
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/img/"+key+"?v=1", nil))
	h := rec.Header()
	if rec.Code != 200 || h.Get("Content-Type") != "image/jpeg" ||
		h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Content-Security-Policy") != "default-src 'none'" ||
		h.Get("Cache-Control") != "private, max-age=31536000, immutable" {
		t.Fatalf("header file: %d %v", rec.Code, h)
	}
	if w, _ := jpegSize(t, rec.Body.Bytes()); w != 480 {
		t.Fatalf("lebar %d", w)
	}
}

func TestHandlerFastUpstreamServesImage(t *testing.T) {
	img := encPNG(t, 300, 200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(img) }))
	defer srv.Close()
	s, _ := testService(t)
	key, _ := s.Enqueue(context.Background(), srv.URL+"/cepat.png", "news")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/img/"+key, nil))
	if rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("upstream cepat harus langsung dilayani JPEG, dapat %v", rec.Header())
	}
}

func TestHandlerUpdatesLastAccess(t *testing.T) {
	s, mm := testService(t)
	key, _ := s.Enqueue(context.Background(), "https://example.com/a.jpg", "news")
	if err := writeAtomic(s.Path(key), encJPEG(t, 10, 10)); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	mm.m[key].Status, mm.m[key].LastAccess = "ok", old
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/img/"+key, nil))
	if rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal("file harus dilayani")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if e, _, _ := mm.get(context.Background(), key); e.LastAccess.After(old) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("last_access tidak diperbarui")
}

func TestPlaceholderAllChannels(t *testing.T) {
	for p, st := range chanStyles {
		svg := string(PlaceholderSVG(p))
		if !strings.HasPrefix(svg, "<svg ") || strings.Contains(svg, "href") || strings.Contains(svg, "<script") {
			t.Fatalf("%s: svg tidak aman", p)
		}
		if st.fill != "ig" && !strings.Contains(svg, st.fill) {
			t.Fatalf("%s: warna %s tidak ada", p, st.fill)
		}
	}
	if !strings.Contains(string(PlaceholderSVG("instagram")), "#dd2a7b") {
		t.Fatal("gradien IG")
	}
	if !strings.Contains(string(PlaceholderSVG("tiktok")), "#25f4ee") {
		t.Fatal("aksen TikTok")
	}
}

// ---------- Prefetcher ----------

func TestPrefetcherPerHostAndPriority(t *testing.T) {
	p := NewPrefetcher(&Service{})
	var mu sync.Mutex
	inflight := map[string]int{}
	maxPerHost := map[string]int{}
	var order []string
	total := 0
	release := make(chan struct{})
	p.fetch = func(ctx context.Context, key string) error {
		host := strings.SplitN(key, "|", 2)[0]
		mu.Lock()
		inflight[host]++
		if inflight[host] > maxPerHost[host] {
			maxPerHost[host] = inflight[host]
		}
		order = append(order, key)
		total++
		mu.Unlock()
		<-release
		mu.Lock()
		inflight[host]--
		mu.Unlock()
		return nil
	}
	// 6 job normal di host a, lalu 1 job TikTok di host b (prioritas tinggi) dan 1 sesi aktif di host c.
	for i := 0; i < 6; i++ {
		k := "a|" + string(rune('0'+i))
		p.Add(Job{Key: k, URL: "https://a.example/" + k, Platform: "news"})
	}
	p.Add(Job{Key: "a|0", URL: "https://a.example/dup", Platform: "news"}) // duplikat diabaikan
	p.Add(Job{Key: "b|tt", URL: "https://b.example/x", Platform: "tiktok"})
	p.Add(Job{Key: "c|act", URL: "https://c.example/x", Platform: "news", Active: true})
	if p.Len() != 8 {
		t.Fatalf("antrean %d, mau 8", p.Len())
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	if len(order) < 2 || !(strings.HasPrefix(order[0], "b|") || strings.HasPrefix(order[0], "c|")) {
		t.Errorf("prioritas tinggi harus diambil dulu: %v", order)
	}
	if inflight["a"] != 2 {
		t.Errorf("host a inflight %d, mau tepat 2", inflight["a"])
	}
	mu.Unlock()
	close(release)
	deadline := time.Now().Add(3 * time.Second)
	for p.Len() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if total != 8 {
		t.Fatalf("total diproses %d", total)
	}
	if maxPerHost["a"] > 2 {
		t.Fatalf("maks per host %d > 2", maxPerHost["a"])
	}
}

func TestSingleflightPerURL(t *testing.T) {
	var hits atomic.Int32
	img := encJPEG(t, 100, 100)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write(img)
	}))
	defer srv.Close()
	s, _ := testService(t)
	key, _ := s.Enqueue(context.Background(), srv.URL+"/sf.jpg", "news")
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-s.fetchShared(key) }()
	}
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("singleflight gagal: %d unduhan", hits.Load())
	}
}

// ---------- Evict ----------

func TestEvictRemovesOldest(t *testing.T) {
	s, mm := testService(t)
	base := time.Now().Add(-time.Hour)
	var keys []string
	for i := 0; i < 4; i++ {
		u := "https://example.com/" + string(rune('a'+i)) + ".jpg"
		key, _ := s.Enqueue(context.Background(), u, "news")
		data := bytes.Repeat([]byte{1}, 1000)
		if err := writeAtomic(s.Path(key), data); err != nil {
			t.Fatal(err)
		}
		_ = mm.markOK(context.Background(), key, 1000, base)
		mm.m[key].LastAccess = base.Add(time.Duration(i) * time.Minute) // 0 tertua
		keys = append(keys, key)
	}
	s.QuotaBytes = 2500
	if err := s.Evict(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i, k := range keys {
		_, err := os.Stat(s.Path(k))
		exists := err == nil
		if i < 2 && exists {
			t.Errorf("file %d (tertua) seharusnya dihapus", i)
		}
		if i >= 2 && !exists {
			t.Errorf("file %d (terbaru) seharusnya tetap", i)
		}
	}
	if e, _, _ := mm.get(context.Background(), keys[0]); e.Status != "pending" {
		t.Fatalf("status setelah evict %s", e.Status)
	}
}

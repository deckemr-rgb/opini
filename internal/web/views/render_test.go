package views

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/chromedp/chromedp"

	"github.com/opini-riset/opini/web/static"
)

// cspUji header CSP persis PROMPT §5.4C.
const cspUji = "default-src 'self'; img-src 'self' data:; frame-src https://www.youtube-nocookie.com; connect-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; object-src 'none'; base-uri 'self'"

func contohPage(title, sub, active string) PageVM {
	return PageVM{
		Title: title, Subtitle: sub, Active: active,
		User: UserVM{Username: "peneliti", DisplayName: "Peneliti", Role: "admin"},
		CSRF: `tok"en<1>`, Dev: true, Version: "v0.1.0-m0a",
		Status: SystemStatusVM{DB: true, GPU: false, Worker: true}, Notif: 120,
	}
}

func contohForm() SearchFormVM {
	return SearchFormVM{
		Channels: []ChannelOpt{
			{Key: "news", Label: "Berita", Enabled: true, Checked: true, Default: 200},
			{Key: "youtube", Label: "YouTube", Enabled: true, Checked: true, Default: 100},
			{Key: "telegram", Label: "Telegram", Enabled: true, Default: 150},
			{Key: "x", Label: "X", Default: 200},
			{Key: "tiktok", Label: "TikTok", Default: 100},
			{Key: "instagram", Label: "Instagram", Default: 100},
		},
		Recent: []RecentSearchVM{
			{ID: "a1", Query: "kenaikan PPN 12%", When: "2 jam", Status: "selesai", Total: "1.834"},
			{ID: "a2", Query: "<script>alert(1)</script>", When: "kemarin", Status: "selesai", Total: "312"},
		},
	}
}

func halamanUji() map[string]templ.Component {
	return map[string]templ.Component{
		"komponen":       DevKomponen(contohPage("Komponen", "Etalase komponen UI (mode dev)", "")),
		"beranda":        Beranda(contohPage("Beranda", "Ringkasan riset opini publik", "beranda")),
		"pencarian":      PencarianForm(contohPage("Pencarian", "Cari isu lintas kanal secara langsung", "pencarian"), contohForm()),
		"login":          LoginPage(LoginVM{Error: "Nama pengguna atau kata sandi salah.", CSRF: "tok", Next: "/", Version: "v0.1.0-m0a"}),
		"placeholder":    Placeholder(contohPage("Survei", "Pemantauan berkala", "survei")),
		"error":          ErrorPage(contohPage("Tidak ditemukan", "", ""), 404, "Halaman tidak ditemukan"),
		"hasil-validasi": HasilPage(contohPage("Hasil pencarian", "“kenaikan PPN 12%” · mode cepat", "pencarian"), contohHasilValidasi()),
	}
}

// TestRenderSemua memastikan semua halaman ter-render tanpa error dan teks berbahaya ter-escape.
func TestRenderSemua(t *testing.T) {
	for name, c := range halamanUji() {
		var b bytes.Buffer
		if err := c.Render(context.Background(), &b); err != nil {
			t.Fatalf("render %s: %v", name, err)
		}
		s := b.String()
		if strings.Contains(s, "<script>alert(1)</script>") {
			t.Errorf("%s: teks tidak ter-escape", name)
		}
		if strings.Contains(s, " onclick=") || strings.Contains(s, "hx-on") {
			t.Errorf("%s: ada atribut event inline", name)
		}
		if strings.Contains(s, "<script>") {
			t.Errorf("%s: ada <script> inline", name)
		}
	}
}

func TestMediaCardKontrak(t *testing.T) {
	var b bytes.Buffer
	cards := devCards()
	for _, c := range cards {
		if err := MediaCard(c).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
	}
	s := b.String()
	for _, want := range []string{
		`id="card-9001"`, `<mark>kenaikan PPN 12%</mark>`, `loading="lazy"`, `width="480" height="270"`,
		`rel="noopener noreferrer"`, `(tab baru)`, `data-yt-id="dQw4w9WgXcQ"`, `Buka Sumber`, `Tonton`,
		`Sumber tidak tersedia`, `Arsip lokal`, `kecocokan lemah`, `sentimen menyusul`, `Simpan ke Koleksi`, `Catatan`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("MediaCard tidak memuat %q", want)
		}
	}
}

func TestBodyCSRFHeader(t *testing.T) {
	var b bytes.Buffer
	if err := Beranda(contohPage("Beranda", "", "beranda")).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	// JSON dibangun di Go lalu di-escape templ di atribut.
	if !strings.Contains(b.String(), `hx-headers="{&#34;X-CSRF-Token&#34;:&#34;tok\&#34;en\u003c1\u003e&#34;}"`) {
		t.Errorf("hx-headers tidak sesuai: %s", between(b.String(), "<body", ">"))
	}
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	j := strings.Index(s[i:], b)
	if j < 0 {
		return s[i:]
	}
	return s[i : i+j+1]
}

// TestScreenshotUI merender halaman, menyajikannya lewat httptest (CSP aktif) dan mengambil screenshot
// light & dark dengan chromedp. Hanya jalan bila OPINI_UI_SHOTS=1.
func TestScreenshotUI(t *testing.T) {
	if os.Getenv("OPINI_UI_SHOTS") != "1" {
		t.Skip("set OPINI_UI_SHOTS=1 untuk screenshot UI")
	}
	outHTML := `E:\opini-data\tmp\ui`
	outPNG := filepath.Join("..", "..", "..", "docs", "screenshots")
	for _, d := range []string{outHTML, outPNG} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pages := map[string][]byte{}
	for name, c := range halamanUji() {
		var b bytes.Buffer
		if err := c.Render(context.Background(), &b); err != nil {
			t.Fatalf("render %s: %v", name, err)
		}
		pages[name] = b.Bytes()
		if err := os.WriteFile(filepath.Join(outHTML, name+".html"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	mux.Handle("/static/", static.Handler())
	// API palsu: SSE dibiarkan terbuka tanpa event; endpoint htmx lain → 200 kosong (tanpa galat konsol).
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/stream") {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/p/", func(w http.ResponseWriter, r *http.Request) {
		b, ok := pages[strings.TrimPrefix(r.URL.Path, "/p/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", cspUji)
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		_, _ = w.Write(b)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(`C:\Program Files\Google\Chrome\Application\chrome.exe`),
		chromedp.UserDataDir(`E:\opini-data\tmp\chrome-ui`),
		chromedp.WindowSize(1536, 730),
		chromedp.Flag("hide-scrollbars", false),
	)
	actx, cancelA := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancelA()
	bctx, cancelB := chromedp.NewContext(actx)
	defer cancelB()
	if err := chromedp.Do(bctx); err != nil {
		t.Fatalf("mulai chrome: %v", err)
	}

	names := []string{"komponen", "beranda", "pencarian", "login", "placeholder", "hasil-validasi"}
	for _, tema := range []string{"light", "dark"} {
		for _, name := range names {
			shoot(t, bctx, srv.URL, name, tema, outPNG)
		}
	}
}

func shoot(t *testing.T, bctx context.Context, base, name, tema, outPNG string) {
	t.Helper()
	ctx, cancel := chromedp.NewContext(bctx)
	defer cancel()
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1536, 730)); err != nil {
		t.Fatalf("viewport: %v", err)
	}
	var mu sync.Mutex
	var msgs []string
	cctx, stop := context.WithCancel(ctx)
	defer stop()
	console := chromedp.Console(cctx)
	go func() {
		for m, err := range console {
			if err != nil {
				return
			}
			if m.Type == chromedp.ConsoleError || m.Type == chromedp.ConsoleException || m.Type == chromedp.ConsoleWarning {
				mu.Lock()
				msgs = append(msgs, m.String()+" ["+m.Source+" "+m.URL+"]")
				mu.Unlock()
			}
		}
	}()
	temaVal := "terang"
	if tema == "dark" {
		temaVal = "gelap"
	}
	url := base + "/p/" + name
	err := chromedp.Do(ctx,
		chromedp.Navigate(url),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('tema','`+temaVal+`');localStorage.setItem('kaca','penuh');localStorage.removeItem('sidebar');undefined`, chromedp.EvalIgnoreExceptions),
		chromedp.Reload(),
		chromedp.Sleep(1800*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("%s/%s: %v", name, tema, err)
	}
	png, err := chromedp.Run(ctx, chromedp.CaptureScreenshot())
	if err != nil {
		t.Fatalf("screenshot %s: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(outPNG, shotPrefix(name)+name+"-"+tema+".png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	if name == "komponen" {
		// Gulir tiap chart ke viewport agar IntersectionObserver menerapkan update tertunda.
		_, _ = chromedp.Run(ctx, chromedp.Evaluate[bool](`new Promise(function(ok){var els=[].slice.call(document.querySelectorAll('[data-chart]'));var i=0;(function step(){if(i>=els.length){window.scrollTo(0,0);setTimeout(function(){ok(true)},600);return}els[i++].scrollIntoView({block:'center'});setTimeout(step,250)})()})`, chromedp.EvalAwaitPromise))
		full, err := chromedp.Run(ctx, chromedp.FullScreenshot(100))
		if err == nil {
			_ = os.WriteFile(filepath.Join(outPNG, "m0a-ui-komponen-penuh-"+tema+".png"), full, 0o644)
		}
	}
	// axe-core: jumlah pelanggaran serius/kritis.
	axeURL := static.URL("vendor/axe-core-4.14.1.min.js")
	res, err := chromedp.Run(ctx, chromedp.Evaluate[string](`new Promise(function(ok){var s=document.createElement('script');s.src='`+axeURL+`';s.onload=function(){axe.run(document,{resultTypes:['violations']}).then(function(r){ok(r.violations.filter(function(v){return v.impact==='serious'||v.impact==='critical'}).map(function(v){return v.impact+':'+v.id+'('+v.nodes.length+') '+v.nodes.slice(0,3).map(function(n){return n.target.join(' ')}).join(' | ')}).join('\n'))})};s.onerror=function(){ok('axe gagal dimuat')};document.head.appendChild(s)})`, chromedp.EvalAwaitPromise))
	if err != nil {
		t.Logf("%s/%s axe: %v", name, tema, err)
	} else if res != "" {
		t.Errorf("%s/%s axe serius:\n%s", name, tema, res)
	}
	stop()
	mu.Lock()
	defer mu.Unlock()
	for _, m := range msgs {
		t.Errorf("%s/%s konsol: %s", name, tema, m)
	}
}

// shotPrefix awalan nama berkas screenshot per milestone halaman.
func shotPrefix(name string) string {
	if name == "hasil-validasi" {
		return "m4-ui-"
	}
	return "m0a-ui-"
}

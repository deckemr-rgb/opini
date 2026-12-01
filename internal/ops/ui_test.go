package ops

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/opini-riset/opini/internal/web/views"
	"github.com/opini-riset/opini/web/static"
)

// cspUji header CSP persis PROMPT §5.4C.
const cspUji = "default-src 'self'; img-src 'self' data:; frame-src https://www.youtube-nocookie.com; connect-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; object-src 'none'; base-uri 'self'"

const axeRunJS = `axe.run(document, {resultTypes: ['violations']}).then(function (r) {
  return r.violations.filter(function (v) { return v.impact === 'serious' || v.impact === 'critical'; })
    .map(function (v) { return v.impact + ':' + v.id + '(' + v.nodes.length + ') ' + v.nodes.slice(0, 3).map(function (n) { return n.target.join(' '); }).join(' | '); }); })`

// TestUIOperasional merender halaman Operasional (data contoh: admin + non-admin), menyajikannya dengan CSP aktif,
// lalu memeriksa axe-core (0 pelanggaran serius/kritis), 0 galat konsol, dan menyimpan screenshot light/dark ke
// docs/screenshots/m2-operasional-<tema>.png. Hanya jalan bila OPINI_UI_SHOTS=1 (butuh Chrome + CSS hasil build).
func TestUIOperasional(t *testing.T) {
	if os.Getenv("OPINI_UI_SHOTS") != "1" {
		t.Skip("set OPINI_UI_SHOTS=1 untuk uji UI Operasional")
	}
	p := views.PageVM{Title: "Operasional", Subtitle: "Status worker, kesehatan runner, dan pool akun pengumpul",
		Active: "operasional", CSRF: "tok", Version: "v0.2.0-m2",
		User:   views.UserVM{Username: "admin", DisplayName: "Admin", Role: "admin"},
		Status: views.SystemStatusVM{DB: true, Worker: true}}
	v := contohVM()
	v.Flash = "Akun x/riset1 ditambahkan dan siap dipakai."
	v.Warn = "Peringatan: cookie ct0 tidak ditemukan di isian."
	v.Live.Health = healthRows(t0, true, map[string]time.Time{"worker": t0}, nil, SysInfo{RAMTotal: 16 << 30, RAMAvail: 3 << 30,
		Disks: []DiskInfo{{Root: `C:\`, Free: 3 << 30, WarnBelow: 5 << 30, Readable: true}, {Root: `E:\`, Free: 200 << 30, WarnBelow: 20 << 30, Readable: true}}})
	v.Live.KPI = append(v.Live.KPI,
		views.KpiVM{ID: "k2", Icon: "users", Tone: "blue", Label: "Akun siap", Value: "1"},
		views.KpiVM{ID: "k3", Icon: "layers", Tone: "amber", Label: "Job menunggu", Value: "3"},
		views.KpiVM{ID: "k4", Icon: "circle-alert", Tone: "pink", Label: "Run gagal 24 jam", Value: "1"})
	vNon := v
	vNon.CanEdit, vNon.Flash, vNon.Warn, vNon.Error = false, "", "", ""
	pNon := p
	pNon.User.Role = "peneliti"
	pages := map[string][]byte{}
	for name, c := range map[string]struct {
		p views.PageVM
		v views.OpsVM
	}{"admin": {p, v}, "peneliti": {pNon, vNon}} {
		var b bytes.Buffer
		if err := views.Operasional(c.p, c.v).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		pages[name] = b.Bytes()
	}
	mux := http.NewServeMux()
	mux.Handle("/static/", static.Handler())
	mux.HandleFunc("/p/", func(w http.ResponseWriter, r *http.Request) {
		b, ok := pages[filepath.Base(r.URL.Path)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", cspUji)
		_, _ = w.Write(b)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	outPNG := filepath.Join("..", "..", "docs", "screenshots")
	if err := os.MkdirAll(outPNG, 0o755); err != nil {
		t.Fatal(err)
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(`C:\Program Files\Google\Chrome\Application\chrome.exe`),
		chromedp.UserDataDir(`E:\opini-data\tmp\chrome-ops`),
		chromedp.WindowSize(1536, 730),
	)
	actx, cancelA := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancelA()
	bctx, cancelB := chromedp.NewContext(actx)
	defer cancelB()
	if err := chromedp.Do(bctx); err != nil {
		t.Fatalf("mulai chrome: %v", err)
	}
	axeSrc, err := static.FS.ReadFile("vendor/axe-core-4.14.1.min.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"admin", "peneliti"} {
		for _, tema := range []string{"light", "dark"} {
			ctx, cancel := chromedp.NewContext(bctx)
			var mu sync.Mutex
			var msgs []string
			cctx, stop := context.WithCancel(ctx)
			go func() {
				for m, err := range chromedp.Console(cctx) {
					if err != nil {
						return
					}
					if m.Type == chromedp.ConsoleError || m.Type == chromedp.ConsoleException || m.Type == chromedp.ConsoleWarning {
						mu.Lock()
						msgs = append(msgs, m.String())
						mu.Unlock()
					}
				}
			}()
			val := map[string]string{"light": "terang", "dark": "gelap"}[tema]
			if err := chromedp.Do(ctx, chromedp.EmulateViewport(1536, 730), chromedp.Navigate(srv.URL+"/p/"+name),
				chromedp.Evaluate[chromedp.Void](`localStorage.setItem('tema','`+val+`');localStorage.setItem('kaca','penuh');undefined`, chromedp.EvalIgnoreExceptions),
				chromedp.Reload(), chromedp.Sleep(1500*time.Millisecond)); err != nil {
				t.Fatalf("%s/%s: %v", name, tema, err)
			}
			if name == "admin" {
				full, err := chromedp.Run(ctx, chromedp.FullScreenshot(90))
				if err != nil {
					t.Fatalf("screenshot: %v", err)
				}
				if err := os.WriteFile(filepath.Join(outPNG, "m2-operasional-"+tema+".png"), full, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := chromedp.Run(ctx, chromedp.Evaluate[*runtime.RemoteObject](string(axeSrc)+"\n;void 0")); err != nil {
				t.Fatalf("suntik axe: %v", err)
			}
			res, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](axeRunJS, chromedp.EvalAwaitPromise))
			if err != nil {
				t.Fatalf("axe: %v", err)
			}
			for _, r := range res {
				t.Errorf("%s/%s axe serius: %s", name, tema, r)
			}
			t.Logf("%s/%s: axe serius/kritis = %d", name, tema, len(res))
			stop()
			mu.Lock()
			for _, m := range msgs {
				t.Errorf("%s/%s konsol: %s", name, tema, m)
			}
			mu.Unlock()
			cancel()
		}
	}
}

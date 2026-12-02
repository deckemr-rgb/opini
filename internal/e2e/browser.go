package e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/opini-riset/opini/internal/collect/fixture"
	"github.com/opini-riset/opini/web/static"
)

// tab satu tab Chrome yang dipantau (konsol, dialog, CSP) per fase.
type tab struct {
	ctx     context.Context
	name    string
	mu      sync.Mutex
	phase   string
	console []string
	dialogs []string
	csp     []string
}

func (t *tab) setPhase(p string) {
	t.mu.Lock()
	t.phase = p
	t.mu.Unlock()
}

func (t *tab) record(dst *[]string, msg string) {
	t.mu.Lock()
	*dst = append(*dst, "["+t.name+"/"+t.phase+"] "+msg)
	t.mu.Unlock()
}

func (t *tab) snapshot() (console, dialogs, csp []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.console...), append([]string(nil), t.dialogs...), append([]string(nil), t.csp...)
}

// openTab menyiapkan tab: viewport, skrip pengukuran (CDP), listener konsol & dialog.
func openTab(ctx context.Context, name string) (*tab, error) {
	t := &tab{ctx: ctx, name: name, phase: "mulai"}
	err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1536, 730),
		chromedp.Func(func(c context.Context, tg *chromedp.Target) error {
			_, err := cdp.Call(c, tg, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{Source: injectJS})
			return err
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("siapkan tab %s: %w", name, err)
	}
	msgs := chromedp.Console(ctx)
	go func() {
		for m, err := range msgs {
			if err != nil {
				return
			}
			if m.Type == chromedp.ConsoleError || m.Type == chromedp.ConsoleException {
				s := m.String()
				if m.URL != "" {
					s += " (" + m.URL + ")"
				}
				t.record(&t.console, s)
			}
		}
	}()
	dialogs := chromedp.Events(ctx, page.JavascriptDialogOpening)
	go func() {
		for ev, err := range dialogs {
			if err != nil {
				return
			}
			t.record(&t.dialogs, string(ev.Type)+": "+ev.Message)
			// Tutup dialog agar halaman tidak macet (di goroutine terpisah, bukan di listener).
			go func() {
				_ = chromedp.Do(ctx, chromedp.Func(func(c context.Context, tg *chromedp.Target) error {
					_, err := cdp.Call(c, tg, page.HandleJavaScriptDialog, page.HandleJavaScriptDialogParams{Accept: false})
					return err
				}))
			}()
		}
	}()
	return t, nil
}

// eval menjalankan ekspresi dengan batas waktu.
func evalJS[T any](ctx context.Context, expr string, timeout time.Duration, await bool) (T, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if await {
		return chromedp.Run(cctx, chromedp.Evaluate[T](expr, chromedp.EvalAwaitPromise))
	}
	return chromedp.Run(cctx, chromedp.Evaluate[T](expr))
}

// waitJS menunggu ekspresi bernilai true (galat evaluasi saat navigasi diabaikan). Mengembalikan lama tunggu.
func waitJS(ctx context.Context, expr string, timeout time.Duration) (time.Duration, error) {
	start := time.Now()
	deadline := start.Add(timeout)
	for {
		ok, err := evalJS[bool](ctx, expr, 3*time.Second, false)
		if err == nil && ok {
			return time.Since(start), nil
		}
		if ctx.Err() != nil {
			return time.Since(start), ctx.Err()
		}
		if time.Now().After(deadline) {
			if err != nil {
				return time.Since(start), fmt.Errorf("menunggu %q: %w", expr, err)
			}
			return time.Since(start), fmt.Errorf("batas waktu %s menunggu %q", timeout, expr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// navigate membuka url, mengambil pelanggaran CSP halaman sebelumnya, dan mengembalikan status HTTP.
func (t *tab) navigate(url string) (int64, error) {
	t.drainCSP()
	cctx, cancel := context.WithTimeout(t.ctx, 30*time.Second)
	defer cancel()
	resp, err := chromedp.RunResponse(cctx, chromedp.Navigate(url))
	if err != nil {
		return 0, fmt.Errorf("buka %s: %w", url, err)
	}
	if resp == nil {
		return 0, nil
	}
	return resp.Status, nil
}

// drainCSP memindahkan pelanggaran CSP yang dicatat skrip halaman ke tab.
func (t *tab) drainCSP() {
	v, err := evalJS[[]string](t.ctx, `(window.__e2e ? window.__e2e.csp.splice(0) : [])`, 3*time.Second, false)
	if err != nil {
		return
	}
	for _, s := range v {
		t.record(&t.csp, s)
	}
}

// setTheme menyimpan tema ('terang'|'gelap') dan memuat ulang halaman.
func (t *tab) setTheme(tema string) error {
	t.drainCSP()
	if _, err := evalJS[bool](t.ctx, `localStorage.setItem('tema','`+tema+`');localStorage.setItem('kaca','penuh');true`, 3*time.Second, false); err != nil {
		return fmt.Errorf("set tema: %w", err)
	}
	// Buka ulang URL (GET) alih-alih Reload agar halaman hasil POST tidak dikirim ulang.
	href, err := evalJS[string](t.ctx, `location.href`, 3*time.Second, false)
	if err != nil {
		return fmt.Errorf("baca lokasi: %w", err)
	}
	if _, err := t.navigate(href); err != nil {
		return fmt.Errorf("muat ulang: %w", err)
	}
	return nil
}

func (t *tab) login(base string, c cred) error {
	if _, err := t.navigate(base + "/login"); err != nil {
		return err
	}
	if _, err := evalJS[bool](t.ctx, `localStorage.setItem('tema','terang');localStorage.setItem('kaca','penuh');true`, 3*time.Second, false); err != nil {
		return fmt.Errorf("set tema awal: %w", err)
	}
	cctx, cancel := context.WithTimeout(t.ctx, 20*time.Second)
	defer cancel()
	err := chromedp.Do(cctx,
		chromedp.SetValue(chromedp.CSS(`input[name="username"]`), c.User),
		chromedp.SetValue(chromedp.CSS(`input[name="password"]`), c.Pass),
		chromedp.Click(chromedp.CSS(`form[action="/login"] button[type="submit"]`)),
	)
	if err != nil {
		return fmt.Errorf("isi formulir login: %w", err)
	}
	if _, err := waitJS(t.ctx, `location.pathname !== '/login' && !!document.querySelector('.sidebar')`, 20*time.Second); err != nil {
		return fmt.Errorf("login %s tidak berhasil: %w", c.Role, err)
	}
	return nil
}

// screenshot menyimpan PNG viewport ke dir/name.
func (t *tab) screenshot(dir, name string, w, h int64) error {
	cctx, cancel := context.WithTimeout(t.ctx, 30*time.Second)
	defer cancel()
	if err := chromedp.Do(cctx, chromedp.EmulateViewport(w, h), chromedp.Sleep(900*time.Millisecond)); err != nil {
		return fmt.Errorf("viewport %dx%d: %w", w, h, err)
	}
	png, err := chromedp.Run(cctx, chromedp.CaptureScreenshot())
	if err != nil {
		return fmt.Errorf("screenshot %s: %w", name, err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), png, 0o644); err != nil {
		return fmt.Errorf("tulis %s: %w", name, err)
	}
	return nil
}

// axe menyuntik axe-core lewat Runtime.evaluate (CDP, tidak terkena CSP) lalu mengembalikan pelanggaran
// serius/kritis.
func (t *tab) axe() ([]string, error) {
	src, err := static.FS.ReadFile("vendor/axe-core-4.14.1.min.js")
	if err != nil {
		return nil, fmt.Errorf("baca axe-core: %w", err)
	}
	cctx, cancel := context.WithTimeout(t.ctx, 60*time.Second)
	defer cancel()
	if _, err := chromedp.Run(cctx, chromedp.Evaluate[*runtime.RemoteObject](string(src)+"\n;void 0")); err != nil {
		return nil, fmt.Errorf("suntik axe-core: %w", err)
	}
	return chromedp.Run(cctx, chromedp.Evaluate[[]string](axeRunJS, chromedp.EvalAwaitPromise))
}

type cardInfo struct {
	ID       string `json:"id"`
	Platform string `json:"platform"` // data-platform kartu
	Author   string `json:"author"`   // teks .author-name (nama sumber)
	Title    string `json:"title"`    // teks .mtitle
	Href     string `json:"href"`
	Label    string `json:"label"`
	Text     string `json:"text"`
	HTML     string `json:"html"`
}

func (c cardInfo) pk() (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimPrefix(c.ID, "card-"), 10, 64)
	return n, err == nil
}

type scrollResult struct {
	From   float64   `json:"from"`
	To     float64   `json:"to"`
	Frames []float64 `json:"frames"`
}

type chartInfo struct {
	ID string `json:"id"`
	N  int    `json:"n"`
	// Title judul keterangan yang tampil (chart status tanpa seri, mis. emosi "belum tersedia").
	Title string `json:"title"`
}

var sessionPath = regexp.MustCompile(`^/pencarian/([0-9a-fA-F-]{36})$`)

// browse menjalankan skenario lengkap dengan SATU proses Chrome.
func (e *env) browse(ctx context.Context) error {
	o := e.opt
	if err := os.MkdirAll(o.UserDataDir, 0o755); err != nil {
		return fmt.Errorf("buat UserDataDir: %w", err)
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(o.ChromePath),
		chromedp.UserDataDir(o.UserDataDir),
		chromedp.WindowSize(1536, 730),
		chromedp.Flag("hide-scrollbars", false),
		chromedp.Env("TEMP="+o.TmpRoot, "TMP="+o.TmpRoot),
	)
	if o.Headful {
		opts = append(opts, chromedp.VisibleWindow)
	}
	actx, cancelA := chromedp.NewExecAllocator(ctx, opts...)
	defer cancelA()
	bctx, cancelB := chromedp.NewContext(actx)
	defer cancelB()
	if err := chromedp.Do(bctx); err != nil {
		return fmt.Errorf("mulai chrome: %w", err)
	}
	adm, err := openTab(bctx, "admin")
	if err != nil {
		return err
	}
	r := e.report

	// --- login admin ---
	adm.setPhase("login")
	if err := adm.login(e.base, e.admin); err != nil {
		r.Add("login admin", false, "", "", err.Error())
		e.finishTabs(adm)
		return nil
	}
	r.Add("login admin", true, "ok", "", "")

	shots := []string{}
	resultsURL := e.searchFlow(ctx, adm, &shots)

	// --- semua halaman menu (gelap), lalu /pencarian gelap & terang untuk axe ---
	if err := adm.setTheme("gelap"); err != nil {
		e.log.Warn("tema gelap", "err", err)
	}
	e.checkMenu(adm)
	// M3: dasbor survei (peta + entitas) dari post sesi di atas
	sid := ""
	if m := sessionPath.FindStringSubmatch(strings.TrimPrefix(resultsURL, e.base)); m != nil {
		sid = m[1]
	}
	e.checkSurveiDasbor(ctx, adm, sid, &shots)
	for _, path := range []string{"/brief", "/ekspor"} {
		if _, err := adm.navigate(e.base + path); err != nil {
			r.Add("buka "+path, false, "", "", err.Error())
			continue
		}
		e.axeCheck(adm, "axe "+path+" (dark)")
	}
	adm.setPhase("pencarian-dark")
	if _, err := adm.navigate(e.base + "/pencarian"); err == nil {
		time.Sleep(700 * time.Millisecond)
		e.axeCheck(adm, "axe /pencarian (dark)")
		if err := adm.screenshot(o.OutDir, "m1-pencarian-1536-dark.png", 1536, 730); err == nil {
			shots = append(shots, "m1-pencarian-1536-dark.png")
		}
	}
	if err := adm.setTheme("terang"); err == nil {
		time.Sleep(700 * time.Millisecond)
		if err := adm.screenshot(o.OutDir, "m1-pencarian-1536-light.png", 1536, 730); err == nil {
			shots = append(shots, "m1-pencarian-1536-light.png")
		}
	}
	r.Add("screenshot ditulis", len(shots) >= 4, strconv.Itoa(len(shots)), "", strings.Join(shots, ", "))

	// --- coder ---
	cctxCoder, cancelCoder := chromedp.NewContext(bctx, chromedp.WithNewBrowserContext())
	defer cancelCoder()
	cod, err := openTab(cctxCoder, "coder")
	if err != nil {
		r.Add("coder: tab", false, "", "", err.Error())
	} else if resultsURL == "" {
		r.Add("coder: kartu tanpa source_url/nama asli", false, "", "", "tidak ada halaman hasil (pencarian admin gagal)")
	} else {
		e.checkCoder(ctx, cod, resultsURL)
	}

	if cod != nil {
		e.finishTabs(adm, cod)
	} else {
		e.finishTabs(adm)
	}
	return nil
}

// searchFlow formulir → submit → halaman hasil + seluruh pengukuran streaming. Mengembalikan URL hasil
// ("" bila gagal sebelum halaman hasil).
func (e *env) searchFlow(ctx context.Context, adm *tab, shots *[]string) string {
	o, r := e.opt, e.report
	// --- formulir pencarian ---
	adm.setPhase("pencarian")
	if code, err := adm.navigate(e.base + "/pencarian"); err != nil || code != 200 {
		r.Add("buka /pencarian", false, fmt.Sprint(code), "200", errStr(err))
		return ""
	}
	e.axeCheck(adm, "axe /pencarian (light)")
	cctx, cancel := context.WithTimeout(adm.ctx, 20*time.Second)
	err := chromedp.Do(cctx,
		chromedp.SetValue(chromedp.CSS(`#q`), o.Query),
		chromedp.Evaluate[chromedp.Void](`(function(){var m=document.querySelector('input[name="mode"][value="cepat"]');if(m)m.checked=true})()`),
	)
	cancel()
	if err != nil {
		r.Add("isi formulir pencarian", false, "", "", err.Error())
		return ""
	}
	e.say("submit pencarian %q (mode cepat)…", o.Query)
	t0 := time.Now()
	cctx, cancel = context.WithTimeout(adm.ctx, 20*time.Second)
	err = chromedp.Do(cctx, chromedp.Click(chromedp.CSS(`form[action="/api/search"] button[type="submit"]`)))
	cancel()
	if err != nil {
		r.Add("submit pencarian", false, "", "", err.Error())
		return ""
	}
	adm.setPhase("hasil")
	if _, err := waitJS(adm.ctx, `/^\/pencarian\/[0-9a-fA-F-]{36}$/.test(location.pathname)`, 20*time.Second); err != nil {
		loc, _ := evalJS[string](adm.ctx, `location.pathname`, 2*time.Second, false)
		r.Add("redirect ke /pencarian/{id}", false, loc, "", err.Error())
		return ""
	}
	resultsAt := time.Now()
	loc, _ := evalJS[string](adm.ctx, `location.pathname`, 2*time.Second, false)
	sid := ""
	if m := sessionPath.FindStringSubmatch(loc); m != nil {
		sid = m[1]
	}
	r.Add("redirect ke /pencarian/{id}", sid != "", loc, "", fmt.Sprintf("%.1f s setelah submit", time.Since(t0).Seconds()))
	resultsURL := e.base + loc

	// --- time-to-first-card ---
	// Batas sama untuk fixture & --live (collector nyata): hasil live dicatat apa adanya terhadap 5 s.
	var streamStart float64 // epoch ms kartu pertama (awal streaming), untuk cek sentimen live
	limit := MaxTTFC
	if _, err := waitJS(adm.ctx, `!!document.querySelector('article[id^="card-"]')`, 90*time.Second); err != nil {
		r.Add("time-to-first-card", false, "tidak ada kartu", "≤ "+limit.String(), err.Error())
	} else {
		ttfc := time.Since(t0)
		if fc, err := evalJS[float64](adm.ctx, `window.__e2e ? window.__e2e.firstCard : 0`, 2*time.Second, false); err == nil && fc > 0 {
			if d := time.Duration((fc - float64(t0.UnixNano())/1e6) * float64(time.Millisecond)); d > 0 && d < ttfc {
				ttfc = d
			}
		}
		r.Add("time-to-first-card", ttfc <= limit, fmt.Sprintf("%d ms", ttfc.Milliseconds()), "≤ "+limit.String(), "submit → elemen [id^=card-] pertama di DOM ("+boolStr(o.Live, "collector nyata", "fixture")+")")
		e.say("kartu pertama: %d ms", ttfc.Milliseconds())
		if o.GPU {
			streamStart = float64(t0.UnixNano())/1e6 + float64(ttfc.Milliseconds())
			if _, err := evalJS[bool](adm.ctx, sentPollJS, 3*time.Second, false); err != nil {
				e.log.Warn("pasang poller sentimen", "err", err)
			}
		}
	}

	// --- 10 s scroll + streaming: frame p95 & long task ---
	adm.setPhase("scroll")
	sr, err := evalJS[scrollResult](adm.ctx, fmt.Sprintf(scrollJS, o.ScrollFor.Milliseconds()), o.ScrollFor+20*time.Second, true)
	if err != nil {
		r.Add("frame p95 (scroll+streaming)", false, "", "≤ 20 ms", err.Error())
	} else {
		p95 := Percentile(sr.Frames, 95)
		ok := len(sr.Frames) >= frameSampleFloor && p95 <= MaxFrameP95Ms
		r.Add("frame p95 (scroll+streaming)", ok, fmtMs(p95), "≤ 20 ms", fmt.Sprintf("%d frame dalam %s", len(sr.Frames), o.ScrollFor))
		tasks, terr := evalJS[[]Task](adm.ctx, `window.__e2e.tasks`, 3*time.Second, false)
		lt := LongTaskTotal(tasks, sr.From, sr.To)
		r.Add("total long task (scroll+streaming)", terr == nil && lt < MaxLongTaskMs, fmtMs(lt), "< 500 ms", errStr(terr))
	}

	// --- chart punya ≥1 seri ---
	adm.setPhase("chart")
	if d, err := waitJS(adm.ctx, `(function(){var n=0;document.querySelectorAll('[data-chart]').forEach(function(el){var c=window.echarts&&echarts.getInstanceByDom(el);if(c){var o=c.getOption();if(o&&o.series&&o.series.length)n++}});return n>0})()`, 45*time.Second); err != nil {
		r.Add("chart live punya ≥1 seri", false, "", "", err.Error())
	} else {
		r.Add("chart live punya ≥1 seri", true, fmt.Sprintf("%.1f s setelah scroll", d.Seconds()), "", "")
	}
	if o.GPU {
		if streamStart > 0 {
			e.checkSentimentLive(adm, streamStart)
		} else {
			r.Add("sentimen live ≤ 15 s (chip ≥80%, KPI, chart)", false, "", "≤ 15 s", "tidak ada kartu")
		}
	}

	// --- sisa jendela streaming → CLS, DOM, heap ---
	adm.setPhase("streaming")
	if rest := o.StreamFor - time.Since(resultsAt); rest > 0 {
		e.say("streaming %s lagi untuk CLS…", rest.Round(time.Second))
		select {
		case <-ctx.Done():
			return resultsURL
		case <-time.After(rest):
		}
	}
	if shifts, err := evalJS[[]Shift](adm.ctx, `window.__e2e.shifts`, 3*time.Second, false); err != nil {
		r.Add("CLS (streaming)", false, "", "< 0,05", err.Error())
	} else {
		cls := CLS(shifts)
		for _, s := range shifts {
			if s.V >= 0.005 {
				e.log.Info("layout-shift", "t_ms", int(s.T), "nilai", s.V, "sumber", s.S)
			}
		}
		r.Add("CLS (streaming)", cls < MaxCLS, fmt.Sprintf("%.4f", cls), "< 0,05",
			fmt.Sprintf("jendela %s; total semua shift %.4f (%d entri)", o.StreamFor, SumShift(shifts), len(shifts)))
	}
	if n, err := evalJS[int](adm.ctx, `document.getElementsByTagName('*').length`, 3*time.Second, false); err != nil {
		r.Add("node DOM", false, "", "< 4000", err.Error())
	} else {
		r.Add("node DOM", n < MaxDOMNodes, strconv.Itoa(n), "< 4000", "halaman hasil setelah streaming")
	}
	heap, err := heapUsed(adm.ctx)
	if err != nil {
		r.Add("heap JS", false, "", "< 150 MB", err.Error())
	} else {
		r.Add("heap JS", heap < MaxHeapBytes, fmtMB(heap), "< 150 MB", "Runtime.getHeapUsage")
	}

	// --- semua ChartCard aktif punya ≥1 seri ---
	if _, err := evalJS[bool](adm.ctx, chartsVisitJS, 60*time.Second, true); err != nil {
		e.log.Warn("gulir chart", "err", err)
	}
	if charts, err := evalJS[[]chartInfo](adm.ctx, chartsJS, 5*time.Second, false); err != nil {
		r.Add("ChartCard aktif ≥1 seri", false, "", "", err.Error())
	} else {
		var bad []string
		for _, c := range charts {
			// Emosi tanpa model multihead (ADR-029) sengaja tanpa seri: kanvas menampilkan keterangan.
			if c.N < 1 && !(c.ID == "emosi" && c.Title != "") {
				bad = append(bad, fmt.Sprintf("%s=%d", c.ID, c.N))
			}
		}
		r.Add("ChartCard aktif ≥1 seri", len(charts) > 0 && len(bad) == 0, fmt.Sprintf("%d/%d", len(charts)-len(bad), len(charts)), "semua", strings.Join(bad, ", "))
	}

	// --- sesi selesai (DB) ---
	adm.setPhase("selesai")
	e.checkSession(ctx, sid)
	if o.GPU {
		e.checkSentimentDB(ctx)
	}

	// --- tautan kartu = URL asli DB, XSS ---
	e.checkAdminCards(ctx, adm)

	// --- M3: peta provinsi aktif + chart entitas ---
	e.checkPeta(ctx, adm, sid)
	e.petaShot(adm, "m3-peta-1536-light.png", shots)

	// --- screenshot & axe light ---
	adm.setPhase("screenshot-light")
	_, _ = evalJS[bool](adm.ctx, `(function(){window.scrollTo(0,0);var m=document.querySelector('main');if(m)m.scrollTop=0;return true})()`, 2*time.Second, false)
	e.axeCheck(adm, "axe hasil pencarian (light)")
	for _, s := range []struct {
		w, h int64
		name string
	}{{1536, 730, "m1-hasil-1536-light.png"}, {1280, 600, "m1-hasil-1280-light.png"}, {1920, 960, "m1-hasil-1920-light.png"}} {
		if err := adm.screenshot(o.OutDir, s.name, s.w, s.h); err != nil {
			r.Add("screenshot "+s.name, false, "", "", err.Error())
		} else {
			*shots = append(*shots, s.name)
		}
	}
	_ = chromedp.Do(adm.ctx, chromedp.EmulateViewport(1536, 730))

	// --- dark ---
	adm.setPhase("screenshot-dark")
	if err := adm.setTheme("gelap"); err != nil {
		r.Add("tema gelap", false, "", "", err.Error())
	} else {
		if _, err := waitJS(adm.ctx, `!!document.querySelector('article[id^="card-"]')`, 30*time.Second); err != nil {
			e.log.Warn("kartu tidak muncul setelah reload gelap", "err", err)
		}
		time.Sleep(1500 * time.Millisecond)
		e.axeCheck(adm, "axe hasil pencarian (dark)")
		for _, s := range []struct {
			w, h int64
			name string
		}{{1536, 730, "m1-hasil-1536-dark.png"}} {
			if err := adm.screenshot(o.OutDir, s.name, s.w, s.h); err != nil {
				r.Add("screenshot "+s.name, false, "", "", err.Error())
			} else {
				*shots = append(*shots, s.name)
			}
		}
		e.petaShot(adm, "m3-peta-1536-dark.png", shots)
	}

	return resultsURL
}

func heapUsed(ctx context.Context) (float64, error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var used float64
	err := chromedp.Do(cctx, chromedp.Func(func(c context.Context, tg *chromedp.Target) error {
		res, err := cdp.Call(c, tg, runtime.GetHeapUsage, cdp.Empty{})
		if err != nil {
			return err
		}
		used = res.UsedSize
		return nil
	}))
	return used, err
}

func (e *env) axeCheck(t *tab, name string) {
	v, err := t.axe()
	if err != nil {
		e.report.Add(name, false, "", "0 serius/kritis", err.Error())
		return
	}
	e.report.Add(name, len(v) == 0, strconv.Itoa(len(v)), "0 serius/kritis", strings.Join(v, "; "))
}

// checkSession menunggu sesi selesai (maks 90 s) dan mencatat ringkasan run per collector.
func (e *env) checkSession(ctx context.Context, sid string) {
	if sid == "" {
		return
	}
	deadline := time.Now().Add(90 * time.Second)
	status := ""
	for {
		err := e.pool.QueryRow(ctx, `SELECT status FROM search_sessions WHERE id=$1`, sid).Scan(&status)
		if err != nil {
			e.report.Add("sesi pencarian selesai", false, "", "", err.Error())
			return
		}
		if status != "berjalan" || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	rows, err := e.pool.Query(ctx, `SELECT collector, status, items_found, COALESCE(error_code,'') FROM collection_runs
		WHERE search_session_id=$1 ORDER BY platform, collector, id`, sid)
	var parts []string
	if err == nil {
		for rows.Next() {
			var c, st, ec string
			var n int
			if rows.Scan(&c, &st, &n, &ec) == nil {
				s := fmt.Sprintf("%s:%s(%d)", c, st, n)
				if ec != "" {
					s += "[" + ec + "]"
				}
				parts = append(parts, s)
			}
		}
		rows.Close()
	}
	e.report.Add("sesi pencarian selesai", status == "selesai", status, "selesai", strings.Join(parts, " "))
}

// postURLs source_url & url_public per post_pk dari DB.
func (e *env) postURLs(ctx context.Context, pks []int64) (map[int64][2]string, error) {
	rows, err := e.pool.Query(ctx, `SELECT post_pk, source_url, url_public FROM posts WHERE post_pk = ANY($1)`, pks)
	if err != nil {
		return nil, fmt.Errorf("query url post: %w", err)
	}
	defer rows.Close()
	out := map[int64][2]string{}
	for rows.Next() {
		var pk int64
		var s, u string
		if err := rows.Scan(&pk, &s, &u); err != nil {
			return nil, fmt.Errorf("scan url post: %w", err)
		}
		out[pk] = [2]string{s, u}
	}
	return out, rows.Err()
}

func (e *env) cards(t *tab) ([]cardInfo, map[int64][2]string, error) {
	cards, err := evalJS[[]cardInfo](t.ctx, cardsJS, 5*time.Second, false)
	if err != nil {
		return nil, nil, fmt.Errorf("baca kartu: %w", err)
	}
	var pks []int64
	for _, c := range cards {
		if pk, ok := c.pk(); ok {
			pks = append(pks, pk)
		}
	}
	urls, err := e.postURLs(t.ctx, pks)
	return cards, urls, err
}

func (e *env) checkAdminCards(ctx context.Context, t *tab) {
	r := e.report
	cards, urls, err := e.cards(t)
	if err != nil {
		r.Add("tautan Buka Sumber/Tonton = URL asli DB", false, "", "", err.Error())
		return
	}
	var checked int
	var bad []string
	for _, c := range cards {
		pk, ok := c.pk()
		if !ok || c.Href == "" {
			continue
		}
		checked++
		if u, ok := urls[pk]; !ok || c.Href != u[0] {
			bad = append(bad, fmt.Sprintf("%s href=%q db=%q", c.ID, c.Href, u[0]))
		}
	}
	r.Add("tautan Buka Sumber/Tonton = URL asli DB", checked > 0 && len(bad) == 0,
		fmt.Sprintf("%d/%d cocok", checked-len(bad), checked), "semua", strings.Join(first(bad, 3), "; "))
	// …dan terhadap URL mentah collector (sumber kebenaran; menangkap regresi upsert seperti R3).
	e.checkRawURLs(ctx, cards)

	// XSS: post XSS (fixture: satu-satunya item portal → prioritas & tanggal teratas) HARUS dirender di
	// DOM — kartu track (judul literal terlihat sebagai teks) dan rail "Baru masuk" — lalu dipastikan
	// tidak ada <img src=x> hasil injeksi dan tidak ada dialog JS. Tidak dirender = GAGAL (bukan lulus hampa).
	var xssPK int64
	_ = e.pool.QueryRow(ctx, `SELECT post_pk FROM posts WHERE native_id=$1`, fixture.XSSNativeID).Scan(&xssPK)
	injected, _ := evalJS[bool](t.ctx, `!!document.querySelector('img[src="x"]')`, 3*time.Second, false)
	inRail, _ := evalJS[bool](t.ctx, `(function(){var b=document.getElementById('baru-masuk');return !!b && (b.textContent||'').indexOf(`+
		strconv.Quote(fixture.XSSTitle)+`)>=0;})()`, 3*time.Second, false)
	_, dialogs, _ := t.snapshot()
	note, visible, literal := "post XSS tidak ada di DB", false, false
	if xssPK > 0 {
		note = fmt.Sprintf("post_pk %d TIDAK dirender di track", xssPK)
		for _, c := range cards {
			if c.ID == fmt.Sprintf("card-%d", xssPK) {
				visible = true
				literal = strings.Contains(c.Title, fixture.XSSTitle)
				note = boolStr(literal, "kartu tampil; judul literal sebagai teks", "kartu tampil tetapi judul literal tidak ditemukan")
			}
		}
		note += "; rail Baru masuk " + boolStr(inRail, "memuat judul literal", "tidak memuat judul")
	}
	pass := !injected && len(dialogs) == 0
	if e.opt.Live {
		note = "mode --live: post XSS tidak disuntikkan"
	} else {
		pass = pass && visible && literal
	}
	r.Add("XSS judul <img onerror> ter-escape", pass,
		fmt.Sprintf("%s, img[src=x]=%v, dialog=%d", boolStr(visible, "dirender", "tidak dirender"), injected, len(dialogs)),
		"dirender, tanpa img[src=x] & dialog", note)
}

func (e *env) checkMenu(t *tab) {
	t.setPhase("menu")
	hrefs, err := evalJS[[]string](t.ctx, `[].slice.call(document.querySelectorAll('nav.nav a.nav-item')).map(function(a){return a.getAttribute('href')})`, 3*time.Second, false)
	if err != nil || len(hrefs) == 0 {
		e.report.Add("halaman menu", false, "0", "", "menu tidak terbaca: "+errStr(err))
		return
	}
	var bad []string
	for _, h := range hrefs {
		if !strings.HasPrefix(h, "/") {
			continue
		}
		t.setPhase("menu " + h)
		code, err := t.navigate(e.base + h)
		if err != nil || code >= 400 {
			bad = append(bad, fmt.Sprintf("%s=%d %s", h, code, errStr(err)))
			continue
		}
		if _, err := waitJS(t.ctx, `!!document.querySelector('.sidebar')`, 10*time.Second); err != nil {
			bad = append(bad, h+": layout tidak lengkap")
		}
		time.Sleep(400 * time.Millisecond)
	}
	e.report.Add("halaman menu terbuka (200)", len(bad) == 0, fmt.Sprintf("%d/%d", len(hrefs)-len(bad), len(hrefs)), "semua", strings.Join(bad, "; "))
}

func (e *env) checkCoder(ctx context.Context, t *tab, resultsURL string) {
	r := e.report
	t.setPhase("login")
	if err := t.login(e.base, e.coder); err != nil {
		r.Add("coder: login", false, "", "", err.Error())
		return
	}
	t.setPhase("hasil")
	code, err := t.navigate(resultsURL)
	if err != nil || code != 200 {
		r.Add("coder: buka hasil pencarian", false, fmt.Sprint(code), "200", errStr(err))
		return
	}
	if _, err := waitJS(t.ctx, `!!document.querySelector('article[id^="card-"]')`, 30*time.Second); err != nil {
		r.Add("coder: kartu tampil", false, "", "", err.Error())
		return
	}
	time.Sleep(1500 * time.Millisecond)
	cards, urls, err := e.cards(t)
	if err != nil {
		r.Add("coder: tanpa source_url/nama asli", false, "", "", err.Error())
		return
	}
	names, err := e.realNames(ctx)
	if err != nil {
		e.log.Warn("nama asli tidak terbaca", "err", err)
	}
	var bad []string
	var differ, checkedNames int
	for _, c := range cards {
		pk, ok := c.pk()
		if !ok {
			continue
		}
		u := urls[pk]
		if c.Href != "" && c.Href != u[1] {
			bad = append(bad, fmt.Sprintf("%s href≠url_public (%q)", c.ID, c.Href))
		}
		if u[0] != "" && u[0] != u[1] {
			differ++
			if strings.Contains(c.HTML, u[0]) || strings.Contains(c.HTML, htmlEsc(u[0])) {
				ctxHTML := c.HTML
				if i := strings.Index(c.HTML, htmlEsc(u[0])); i >= 0 {
					ctxHTML = c.HTML[max(0, i-60):min(len(c.HTML), i+len(htmlEsc(u[0]))+20)]
				} else if i := strings.Index(c.HTML, u[0]); i >= 0 {
					ctxHTML = c.HTML[max(0, i-60):min(len(c.HTML), i+len(u[0])+20)]
				}
				bad = append(bad, fmt.Sprintf("%s memuat source_url %q (url_public %q) di: %q", c.ID, u[0], u[1], ctxHTML))
			}
		}
		// Nama asli hanya dicek pada elemen nama sumber (.author-name): judul/teks konten publik boleh
		// memuat nama lembaga (mis. "... | Liputan6"). Kartu berita dikecualikan: sumbernya outlet
		// (lembaga media publik, posts.outlet), bukan identitas pribadi.
		if c.Platform == "news" {
			continue
		}
		checkedNames++
		for _, n := range names {
			if strings.Contains(c.Author, n) {
				bad = append(bad, fmt.Sprintf("%s nama sumber memuat nama asli %q", c.ID, n))
				break
			}
		}
		if !strings.HasPrefix(c.Author, "Akun #") && c.Author != "Kanal YouTube" && c.Author != "Akun anonim" {
			bad = append(bad, fmt.Sprintf("%s nama sumber bukan pseudonim (%q)", c.ID, c.Author))
		}
	}
	r.Add("coder: kartu tanpa source_url/nama asli", len(cards) > 0 && len(bad) == 0,
		fmt.Sprintf("%d kartu (%d non-berita dicek nama sumbernya), %d dgn source_url≠url_public, %d nama asli dicari", len(cards), checkedNames, differ, len(names)),
		"0 bocor", strings.Join(first(bad, 3), "; "))
}

// realNames nama tampilan & handle asli penulis non-berita (dari fixture; berita memakai outlet).
func (e *env) realNames(ctx context.Context) ([]string, error) {
	if e.opt.Live {
		return nil, nil
	}
	dir := e.opt.TestdataDir
	if dir == "" {
		var err error
		if dir, err = fixture.FindDir("."); err != nil {
			return nil, err
		}
	}
	cols, err := fixture.Load(dir, time.Now(), 0)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	// Nama outlet berita (mis. channel YouTube "Liputan6" = outlet "Liputan6") adalah nama lembaga
	// media publik yang memang tampil di kartu berita — bukan identitas pribadi; dikecualikan.
	for _, c := range cols {
		if c.Platform() != "news" {
			continue
		}
		for _, it := range c.Items {
			for _, n := range []string{it.Outlet, it.Author.Name, it.Author.Handle} {
				if n = strings.TrimSpace(n); n != "" {
					seen[n] = true
					seen[strings.ToLower(n)] = true
				}
			}
		}
	}
	var out []string
	for _, c := range cols {
		if c.Platform() == "news" {
			continue
		}
		for _, it := range c.Items {
			for _, n := range []string{it.Author.Name, it.Author.Handle} {
				n = strings.TrimSpace(n)
				if len([]rune(n)) >= 4 && !seen[n] && !seen[strings.ToLower(n)] {
					seen[n] = true
					out = append(out, n)
				}
			}
		}
	}
	_ = ctx
	return out, nil
}

// finishTabs mencatat konsol, dialog, dan CSP semua tab.
func (e *env) finishTabs(tabs ...*tab) {
	var cons, dlg, csp []string
	for _, t := range tabs {
		t.drainCSP()
		time.Sleep(300 * time.Millisecond) // beri waktu event konsol terakhir terkirim
		c, d, p := t.snapshot()
		cons, dlg, csp = append(cons, c...), append(dlg, d...), append(csp, p...)
	}
	r := e.report
	r.Add("error konsol", len(cons) == 0, strconv.Itoa(len(cons)), "0", strings.Join(first(cons, 5), " ‖ "))
	r.Add("pelanggaran CSP", len(csp) == 0, strconv.Itoa(len(csp)), "0", strings.Join(first(csp, 5), " ‖ "))
	r.Add("dialog JavaScript", len(dlg) == 0, strconv.Itoa(len(dlg)), "0", strings.Join(first(dlg, 5), " ‖ "))
}

func first(xs []string, n int) []string {
	if len(xs) > n {
		return append(append([]string(nil), xs[:n]...), fmt.Sprintf("(+%d lagi)", len(xs)-n))
	}
	return xs
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func htmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&#34;").Replace(s)
}

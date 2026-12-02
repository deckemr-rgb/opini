package brief_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/brief"
	_ "github.com/opini-riset/opini/internal/briefweb"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/server"
)

func captureProof(t *testing.T, ctx context.Context, p *pgxpool.Pool, cfg *config.Config, d brief.Document, out string) {
	t.Helper()
	s := server.New(cfg, p, nil)
	routes := s.Handler()
	var secret [24]byte
	if _, e := rand.Read(secret[:]); e != nil {
		t.Fatal(e)
	}
	pw := hex.EncodeToString(secret[:])
	name := fmt.Sprintf("m5-bukti-%d-%s", d.ID, pw[:8])
	if _, e := s.Auth.CreateUser(ctx, name, "Peneliti fixture", "peneliti", pw); e != nil {
		t.Fatal(e)
	}
	login, e := s.Auth.Login(ctx, name, pw, "127.0.0.1", "brief acceptance")
	if e != nil {
		t.Fatal(e)
	}
	get := func(path string) string {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: login.Token})
		rr := httptest.NewRecorder()
		routes.ServeHTTP(rr, req)
		if rr.Code != 200 {
			t.Fatalf("%s: HTTP %d", path, rr.Code)
		}
		return rr.Body.String()
	}
	base := fmt.Sprintf("/brief/%d", d.ID)
	if _, err := s.Auth.CreateUser(ctx, name+"-coder", "Coder fixture", "coder", pw); err != nil {
		t.Fatal(err)
	}
	coder, err := s.Auth.Login(ctx, name+"-coder", pw, "127.0.0.1", "brief acceptance")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/brief", base, base + "/bukti/1", base + "/export/pdf"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: coder.Token})
		rr := httptest.NewRecorder()
		routes.ServeHTTP(rr, req)
		if path == "/brief" {
			if rr.Code != 200 || !strings.Contains(rr.Body.String(), "Brief hanya tersedia") || strings.Contains(rr.Body.String(), base+"/bukti") {
				t.Fatal("menu coder menampilkan brief")
			}
		} else if rr.Code != 403 {
			t.Fatalf("coder melihat %s: %d", path, rr.Code)
		}
	}
	page := get(base)
	for _, l := range d.Lines {
		link := fmt.Sprintf("%s/bukti/%d", base, l.Seq)
		if !strings.Contains(page, link) {
			t.Fatalf("tautan hilang: %s", link)
		}
		src := get(link)
		if !strings.Contains(src, l.Citation()) || !strings.Contains(src, d.SHA) {
			t.Fatalf("bukti tanpa sitasi/manifest: %s", link)
		}
	}
	srv := httptest.NewServer(routes)
	defer srv.Close()
	profile, err := os.MkdirTemp(cfg.TmpDir, "chrome-brief-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(profile)
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.UserDataDir(profile), chromedp.WindowSize(1536, 730), chromedp.Env("TEMP="+cfg.TmpDir, "TMP="+cfg.TmpDir))
	ac, done := chromedp.NewExecAllocator(ctx, opts...)
	defer done()
	bc, closeBrowser := chromedp.NewContext(ac)
	defer closeBrowser()
	if err := chromedp.Do(bc, chromedp.EmulateViewport(1536, 730), chromedp.Func(func(c context.Context, tg *chromedp.Target) error {
		_, err := cdp.Call(c, tg, network.SetCookie, network.SetCookieParams{Name: auth.SessionCookie, Value: login.Token, URL: srv.URL})
		return err
	}), chromedp.Navigate(srv.URL+base), chromedp.WaitVisible(chromedp.CSS("#konten section"))); err != nil {
		t.Fatal(err)
	}
	var before string
	for _, theme := range []string{"light", "dark"} {
		if _, err := chromedp.Run(bc, chromedp.Evaluate[bool](fmt.Sprintf("document.documentElement.classList.toggle('dark',%t)", theme == "dark"))); err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(bc, chromedp.Sleep(450*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		color, err := chromedp.Run(bc, chromedp.Evaluate[string]("getComputedStyle(document.body).backgroundColor"))
		if err != nil || color == before {
			t.Fatalf("tema %s gagal diterapkan: %s, %v", theme, color, err)
		}
		before = color
		png, err := chromedp.Run(bc, chromedp.CaptureScreenshot())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "brief-"+theme+".png"), png, 0644); err != nil {
			t.Fatal(err)
		}
	}
	const layout = `<!doctype html><html lang="id"><meta charset="utf-8"><title>Uji policy brief Opini</title><style>body{font:17px/1.55 system-ui;max-width:52em;margin:3em auto;padding:0 1em}section{border-top:1px solid #ccc;padding-top:1em}code{overflow-wrap:anywhere}</style><h1>Uji policy brief Opini</h1><p>Post, label dan persetujuan menggunakan fixture sintetis. Klaim dibuat oleh Ollama dan diperiksa dengan model ONNX. Dokumen kebijakan berasal dari JDIH BPK.</p><p>Brief {{.ID}} · Snapshot {{.Snapshot}} · {{.Status}}</p><ol>{{range .Lines}}<li>{{.Claim}} <a href="#bukti-{{.Seq}}">{{.Citation}}</a></li>{{end}}</ol><h2>Bukti per kalimat</h2>{{range .Lines}}<section id="bukti-{{.Seq}}"><h3>{{.Citation}}</h3><p>{{.Claim}}</p>{{if .Quote}}<blockquote>{{.Quote}}</blockquote>{{end}}{{if eq .Tag "d"}}<a href="{{.Detail}}">Dokumen sumber</a>{{else}}<p>{{.Detail}}</p>{{end}}<p>{{.Reason}}</p></section>{{end}}<p>SHA-256 <code>{{.SHA}}</code></p></html>`
	f, e := os.Create(filepath.Join(out, "bukti-brief.html"))
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if e := template.Must(template.New("proof").Parse(layout)).Execute(f, d); e != nil {
		t.Fatal(e)
	}
}

package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseLoadPlan(t *testing.T) {
	p, err := ParseLoadPlan(" cepat:7d, RISET:24h ,cepat", []string{"news", "youtube"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 3 || p[0].Mode != "cepat" || p[1].Mode != "riset" || p[1].Range != "24h" || p[2].Range != "7d" ||
		strings.Join(p[2].Channels, ",") != "news,youtube" {
		t.Fatalf("%+v", p)
	}
	p[0].Channels[0] = "x"
	if p[1].Channels[0] != "news" {
		t.Fatal("kanal tiap spesifikasi harus salinan")
	}
	for _, bad := range []string{"", "lambat:7d", "cepat:1y"} {
		if _, err := ParseLoadPlan(bad, nil); err == nil {
			t.Fatalf("%q harus ditolak", bad)
		}
	}
}

func TestErrorRate(t *testing.T) {
	if r := ErrorRate(map[string]int{"selesai": 6, "gagal": 1, "ratelimit": 1, "berjalan": 5, "antri": 3}); r != 0.25 {
		t.Fatalf("error rate = %v, mau 0,25 (run berjalan/antri tidak dihitung)", r)
	}
	if ErrorRate(map[string]int{"antri": 2}) != 0 {
		t.Fatal("tanpa run berakhir = 0")
	}
}

func TestReadSSE(t *testing.T) {
	in := ": heartbeat\n\nevent: snapshot-news\ndata: <div>\ndata: a</div>\n\nevent: items-news\ndata: x\n\n" +
		"data: tanpa-nama\n\nevent: done\ndata: {\"status\":\"selesai\",\"total\":3}\n\nevent: sesudah\ndata: y\n\n"
	var got []string
	if err := readSSE(strings.NewReader(in), func(ev sseEvent) bool {
		got = append(got, ev.Name+"="+ev.Data)
		return ev.Name != "done"
	}); err != nil {
		t.Fatal(err)
	}
	want := "snapshot-news=<div>\na</div>|items-news=x|message=tanpa-nama|done={\"status\":\"selesai\",\"total\":3}"
	if strings.Join(got, "|") != want {
		t.Fatalf("event = %q", strings.Join(got, "|"))
	}
}

func TestExtractCSRF(t *testing.T) {
	tok, err := extractCSRF(`<form><input type="hidden" name="csrf" value="ab&#43;c/d="/></form>`)
	if err != nil || tok != "ab+c/d=" {
		t.Fatalf("%q %v", tok, err)
	}
	if _, err := extractCSRF("<html></html>"); err == nil {
		t.Fatal("tanpa token harus galat")
	}
}

// fakeOpini server palsu: login (CSRF pra-login + cookie sesi), POST /api/search (CSRF header), SSE.
func fakeOpini(t *testing.T, doneAfter int) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "pre", Value: "PRE"})
		fmt.Fprint(w, `<input type="hidden" name="csrf" value="PRE"/>`)
	})
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("pre")
		if err != nil || r.PostFormValue("csrf") != c.Value || r.PostFormValue("username") != "u" || r.PostFormValue("password") != "p" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sesi", Value: "S"})
		http.Redirect(w, r, "/pencarian", http.StatusSeeOther)
	})
	authed := func(r *http.Request) bool { c, err := r.Cookie("sesi"); return err == nil && c.Value == "S" }
	mux.HandleFunc("GET /pencarian", func(w http.ResponseWriter, r *http.Request) {
		if !authed(r) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		fmt.Fprint(w, `<body><input type="hidden" name="csrf" value="TOK"/></body>`)
	})
	mux.HandleFunc("POST /api/search", func(w http.ResponseWriter, r *http.Request) {
		if !authed(r) || r.Header.Get("X-CSRF-Token") != "TOK" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var j map[string]any
		if err := json.NewDecoder(r.Body).Decode(&j); err != nil || j["mode"] != "riset" || j["range"] != "7d" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"session_id":"11111111-2222-3333-4444-555555555555"}`)
	})
	mux.HandleFunc("GET /api/search/{id}/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		fmt.Fprint(w, "event: snapshot-news\ndata: x\n\n")
		for i := range doneAfter {
			fmt.Fprintf(w, "event: items-news\ndata: %d\n\n", i)
			fl.Flush()
			time.Sleep(5 * time.Millisecond)
		}
		fmt.Fprint(w, "event: channel_error\ndata: {\"channel\":\"youtube\",\"message\":\"yt-dlp\\ngagal\"}\n\n")
		if doneAfter > 0 {
			fmt.Fprint(w, "event: done\ndata: {\"status\":\"selesai\",\"total\":42}\n\n")
		}
		fl.Flush()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestLoadClientAlurPenuh(t *testing.T) {
	srv := fakeOpini(t, 3)
	ctx := context.Background()
	if _, err := newLoadClient(ctx, srv.URL, "u", "salah"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("login salah harus ditolak: %v", err)
	}
	cl, err := newLoadClient(ctx, srv.URL+"/", "u", "p")
	if err != nil {
		t.Fatal(err)
	}
	if cl.csrf != "TOK" {
		t.Fatalf("csrf = %q", cl.csrf)
	}
	if _, err := cl.create(ctx, "banjir", LoadSpec{Mode: "cepat", Range: "7d"}); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("spesifikasi ditolak server harus galat: %v", err)
	}
	id, err := cl.create(ctx, "banjir", LoadSpec{Mode: "riset", Range: "7d", Channels: []string{"news"}})
	if err != nil || id != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("%q %v", id, err)
	}
	sr := SessionResult{ID: id}
	cl.stream(ctx, &sr, 5*time.Second, time.Now())
	if sr.Err != "" || sr.DoneStatus != "selesai" || sr.DoneTotal != 42 || sr.DoneS <= 0 || sr.FirstItemsS <= 0 ||
		sr.Events["items-news"] != 3 || sr.Events["snapshot-news"] != 1 || len(sr.ChannelError) != 1 || sr.ChannelError[0] != "youtube: yt-dlp gagal" {
		t.Fatalf("%+v", sr)
	}
	// stream tertutup tanpa done
	srv2 := fakeOpini(t, 0)
	cl2, err := newLoadClient(ctx, srv2.URL, "u", "p")
	if err != nil {
		t.Fatal(err)
	}
	sr2 := SessionResult{ID: id}
	cl2.stream(ctx, &sr2, 5*time.Second, time.Now())
	if sr2.DoneS != 0 || sr2.Err != "sse: stream ditutup sebelum done" {
		t.Fatalf("%+v", sr2)
	}
}

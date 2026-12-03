package search

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/kaskus"
	"github.com/opini-riset/opini/internal/jobs"
)

type kaskusTransport func(*http.Request) (*http.Response, error)

func (f kaskusTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestKaskusSessionPublicForum(t *testing.T) {
	e := setupDB(t)
	ctx := t.Context()
	const threadID = "1234567890abcdef12345678"
	const partialID = "0123456789abcdef12345678"
	hc := &http.Client{Transport: kaskusTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/robots.txt":
			body = "User-agent: *\nDisallow: /api/"
		case "/search":
			body = "<main>Hasil untuk pendidikan</main>"
		case "/forum":
			body = "<div class='jsThreadCard'><a href='/thread/" + threadID + "/sekolah'>Pendidikan kota</a></div><div class='jsThreadCard'><a href='/thread/" + partialID + "/kelas'>Pendidikan kelas</a></div>"
		case "/thread/" + threadID + "/sekolah":
			body = "<main><h1>Pendidikan kota</h1><article><p itemprop='articleBody'>Pendidikan di sekolah</p></article><div data-post-id='22'><p itemprop='text'>Tanggapan warga</p></div></main>"
		case "/thread/" + partialID + "/kelas":
			body = "<main></main>"
		default:
			t.Errorf("URL di luar fixture %s", r.URL)
		}
		typ := "text/html"
		if r.URL.Path == "/robots.txt" {
			typ = "text/plain"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {typ}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	original, ok := collect.Get("kaskus")
	if !ok {
		t.Fatal("belum terdaftar")
	}
	collect.Override("kaskus", kaskus.New(hc))
	t.Cleanup(func() { collect.Override("kaskus", nil); collect.Register(original) })
	rc, err := jobs.NewClientWith(&jobs.Deps{DB: e.pool, Keys: testKeys(t), Log: slog.New(slog.DiscardHandler)}, map[string]int{jobs.QueueCollect: 1})
	if err != nil {
		t.Fatal(err)
	}
	sid, err := CreateSession(ctx, e.pool, rc, 0, CreateReq{Query: "pendidikan", Channels: []string{"kaskus"}, Since: time.Now().Add(-24 * time.Hour), Until: time.Now(), Mode: ModeCepat})
	if err != nil {
		t.Fatal(err)
	}
	if err := rc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rc.Stop(c)
	}()
	waitForDB(t, 45*time.Second, "run Kaskus", func() bool {
		return count(t, e.pool, "SELECT count(*) FROM collection_runs WHERE search_session_id=$1 AND finished_at IS NOT NULL", sid) == 1
	})
	if n := count(t, e.pool, "SELECT count(*) FROM run_items WHERE run_id IN(SELECT id FROM collection_runs WHERE search_session_id=$1)", sid); n != 3 {
		t.Fatalf("hasil = %d", n)
	}
	if n := count(t, e.pool, "SELECT count(*) FROM posts c JOIN posts p ON p.post_pk=c.parent_pk WHERE c.text='Tanggapan warga' AND p.native_id=$1", threadID); n != 1 {
		t.Fatal("balasan kehilangan induknya")
	}
	if n := count(t, e.pool, "SELECT count(*) FROM posts WHERE native_id=$1 AND text='' AND collector='kaskus:judul'", partialID); n != 1 {
		t.Fatal("judul saja keliru menjadi isi")
	}
	if n := count(t, e.pool, "SELECT count(*) FROM collection_runs WHERE search_session_id=$1 AND coalesce(error_msg,'')<>''", sid); n != 1 {
		t.Fatal("cakupan parsial tidak dilaporkan")
	}
}

package retention

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/snapshot"
	"github.com/opini-riset/opini/internal/testpg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTakedownArchiveAndReplay(t *testing.T) {
	ctx := context.Background()
	p, err := pgxpool.New(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	dir := t.TempDir()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := p.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO surveys(id,title) VALUES(1,'fixture'),(2,'lain');INSERT INTO authors_private(author_pk,platform,handle_enc,handle_lookup) VALUES(1,'news','x',sha256('kunci'));
 INSERT INTO survey_authors VALUES('survey:1',1,sha256('hash')),('survey:2',1,sha256('hash2'));
 INSERT INTO posts(post_pk,platform,native_id,source_url,url_public,text,author_pk,raw_ref) VALUES(10,'news','10','https://example.org/a','https://example.org/a','Teks untuk uji dari uji@contoh.id',1,'raw10');
 INSERT INTO survey_posts(survey_id,post_pk) VALUES(1,10),(2,10)`)
	m, err := snapshot.Create(ctx, p, 1)
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO briefs(id,snapshot_id) VALUES(1,$1)", m.ID)
	exec("INSERT INTO brief_lines(brief_id,seq,section,tag,ref,claim,quote,detail) VALUES(1,1,'a','p','10','Klaim lama','Teks untuk uji','x')")
	if err := Capture(ctx, p, dir, 10); err != nil {
		t.Fatal(err)
	}
	warc, err := Archive(ctx, p, dir, 10)
	if err != nil || !bytes.Contains(warc, []byte("WARC/1.1")) || bytes.Contains(warc, []byte("uji@contoh.id")) {
		t.Fatalf("arsip %s %v", warc, err)
	}
	disk, err := os.ReadFile(filepath.Join(dir, "archive", archiveName(10)))
	if err != nil || bytes.Contains(disk, []byte("Teks untuk uji")) {
		t.Fatal("arsip tidak terenkripsi")
	}
	if err := os.MkdirAll(filepath.Join(dir, "raw"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "raw", "raw10"), []byte("raw"), 0600); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("hash"))
	n, err := DeleteAuthor(ctx, p, dir, "survey:1", hex.EncodeToString(hash[:]))
	if err != nil || n != 1 {
		t.Fatalf("takedown %d %v", n, err)
	}
	for _, query := range []string{"SELECT count(*) FROM posts", "SELECT count(*) FROM authors_private", "SELECT count(*) FROM survey_authors", "SELECT count(*) FROM archives", "SELECT count(*) FROM snapshot_records WHERE payload::text LIKE '%Teks untuk uji%'", "SELECT count(*) FROM brief_lines WHERE quote<>''"} {
		var n int
		if err := p.QueryRow(ctx, query).Scan(&n); err != nil || n != 0 {
			t.Fatalf("tersisa %s: %d %v", query, n, err)
		}
	}
	if err := snapshot.Walk(ctx, p, m.ID, func(r snapshot.Row) error {
		if !r.Withdrawn || r.AuthorHash != "" || r.Text != "" {
			t.Fatal("salinan snapshot belum ditarik")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := Drain(ctx, p, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "raw", "raw10")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("raw tersisa")
	}
	if _, err := Archive(ctx, p, dir, 10); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("arsip masih dapat dibuka")
	}
	exec("INSERT INTO authors_private(author_pk,platform,handle_enc,handle_lookup) VALUES(1,'news','x',sha256('kunci'))")
	exec("INSERT INTO posts(post_pk,platform,native_id,source_url,url_public,author_pk) VALUES(29,'news','lama','https://example.org/lama','',1)")
	exec("INSERT INTO posts(post_pk,platform,native_id,source_url,url_public) VALUES(10,'news','berbeda','https://example.org/lain',''),(31,'news','10','https://example.org/a','')")
	if err := Replay(ctx, p, dir); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := p.QueryRow(ctx, "SELECT count(*) FROM posts WHERE post_pk<>10").Scan(&left); err != nil || left != 0 {
		t.Fatalf("post lama lolos restore %d %v", left, err)
	}
	if err := Replay(ctx, p, dir); err != nil {
		t.Fatal(err)
	}
	var preserved bool
	if err := p.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM posts WHERE post_pk=10 AND native_id='berbeda')").Scan(&preserved); err != nil || !preserved {
		t.Fatal("restore menimpa ID yang sudah dipakai sumber lain", err)
	}
	// An empty but syntactically valid ledger is still truncated when the DB remembers events.
	if err := os.WriteFile(ledgerPath(dir), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := CheckLedger(ctx, p, dir); err == nil {
		t.Fatal("ledger terpotong diterima")
	}
	if err := Replay(ctx, p, t.TempDir()); err == nil {
		t.Fatal("restore tanpa ledger lolos")
	}
}
func TestLinkcheckAndExpiry(t *testing.T) {
	ctx := context.Background()
	p, err := pgxpool.New(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "HEAD" {
			t.Error("metode salah")
		}
		if r.URL.Path == "/a" {
			w.WriteHeader(410)
		} else {
			w.WriteHeader(429)
		}
	}))
	defer srv.Close()
	_, err = p.Exec(ctx, "INSERT INTO posts(post_pk,platform,native_id,source_url,url_public) VALUES(1,'news','a',$1,''),(2,'news','b',$2,'')", srv.URL+"/a", srv.URL+"/b")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckLinks(ctx, p, netsafe.NewClient(netsafe.Options{AllowLoopbackForTest: true}), 2); err != nil {
		t.Fatal(err)
	}
	var states string
	if err := p.QueryRow(ctx, "SELECT string_agg(availability,',' ORDER BY post_pk) FROM posts").Scan(&states); err != nil || states != "deleted,active" {
		t.Fatal(states, err)
	}
	_, err = p.Exec(ctx, `INSERT INTO surveys(id,title,retention_until) VALUES(1,'tua',current_date-1),(2,'aktif',current_date+30);
 INSERT INTO survey_posts(survey_id,post_pk) VALUES(1,1),(1,2),(2,2);
 INSERT INTO scope_keys(scope_id,key_enc) VALUES('survey:1','x'),('survey:2','y')`)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	n, err := Expire(ctx, p, dir)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	var check bool
	if err := p.QueryRow(ctx, `SELECT (SELECT count(*)=1 FROM posts) AND EXISTS(SELECT 1 FROM posts WHERE post_pk=2) AND EXISTS(SELECT 1 FROM scope_keys WHERE scope_id='survey:1' AND key_enc IS NULL) AND EXISTS(SELECT 1 FROM scope_keys WHERE scope_id='survey:2' AND key_enc IS NOT NULL)`).Scan(&check); err != nil || !check {
		t.Fatal(check, err)
	}
	if n, err := Expire(ctx, p, dir); err != nil || n != 0 {
		t.Fatal("tidak idempoten", n, err)
	}
	if err := Shred(ctx, p, dir, "survey:2"); err != nil {
		t.Fatal(err)
	}
	ledger, err := os.ReadFile(ledgerPath(dir))
	if err != nil || !strings.Contains(string(ledger), "shred") {
		t.Fatal("ledger shred hilang", err)
	}
}

func TestExportBarrierKeepsPoolSlot(t *testing.T) {
	cfg, err := pgxpool.ParseConfig(testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := WithLedgerLock(ctx, p, func() error { var n int; return p.QueryRow(ctx, "SELECT 1").Scan(&n) }); err != nil {
		t.Fatal(err)
	}
}
func TestCleanupRetriesAndSelectsLabelStudioTask(t *testing.T) {
	ctx := context.Background()
	p, err := pgxpool.New(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var deleted atomic.Int32
	var fail atomic.Bool
	fail.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token fixture-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/projects/7/export" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[{"id":111,"data":{"post_pk":13,"batch_id":"b1"}},{"id":112,"data":{"post_pk":13,"batch_id":"other"}}]`)
		case r.URL.Path == "/api/tasks/111/" && r.Method == http.MethodDelete:
			if fail.Load() {
				http.Error(w, "offline", http.StatusServiceUnavailable)
				return
			}
			deleted.Add(1)
			w.WriteHeader(204)
		default:
			t.Errorf("permintaan di luar tugas fixture: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("OPINI_LABELSTUDIO_URL", srv.URL)
	t.Setenv("OPINI_LABELSTUDIO_TOKEN", "fixture-token")
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "tetap")
	if err := os.WriteFile(outside, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exec(ctx, "INSERT INTO removal_queue VALUES('ls','7/b1/13'),('raw',$1)", outside); err != nil {
		t.Fatal(err)
	}
	if err := Drain(ctx, p, dir); err == nil {
		t.Fatal("pembersihan gagal dilaporkan selesai")
	}
	fail.Store(false)
	if err := Drain(ctx, p, dir); err == nil {
		t.Fatal("jalur luar tidak ditahan")
	}
	if deleted.Load() != 1 {
		t.Fatal("tugas yang tepat tidak dihapus")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("salinan di luar lingkup rusak")
	}
	var n int
	if err := p.QueryRow(ctx, "SELECT count(*) FROM removal_queue").Scan(&n); err != nil || n != 1 {
		t.Fatal("jumlah tertunda", n, err)
	}
}

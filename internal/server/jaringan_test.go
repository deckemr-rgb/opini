package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNetworkDownload(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dir := t.TempDir()
	err = os.WriteFile(filepath.Join(dir, "opini.env"), []byte("OPINI_INSTANCE_KEY="+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))), 0600)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(&config.Config{TmpDir: dir, SecretsDir: dir}, db, quietLog())
	_, err = db.Exec(ctx, `INSERT INTO surveys(id,title) VALUES(1,'Survei uji sintetis');
 INSERT INTO authors_private(author_pk,platform,handle_enc,handle_lookup) SELECT i,'x',decode('00','hex'),sha256(convert_to(i::text,'UTF8')) FROM generate_series(1,4) i;
 INSERT INTO survey_authors SELECT 'survey:1',author_pk,sha256(convert_to('uji/1/'||author_pk::text,'UTF8')) FROM authors_private;
 INSERT INTO posts(post_pk,platform,native_id,source_url,url_public,author_pk,text,text_norm,created_at,collector)
 SELECT i,'x',i::text,'https://example.org/private','https://example.org',i,'Mari periksa akses angkutan menuju sekolah. #angkutan','angkutan','2026-01-01'::timestamptz+i*interval '1 minute','fixture' FROM generate_series(1,4) i;
 UPDATE posts SET parent_pk=1 WHERE post_pk IN (2,3);
 INSERT INTO survey_posts(survey_id,post_pk) SELECT 1,post_pk FROM posts`)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"coder", "peneliti"} {
		name := "uji-" + role
		const pass = "uji-jaringan-sintetis"
		if _, err = srv.Auth.CreateUser(ctx, name, name, role, pass); err != nil {
			t.Fatal(err)
		}
		session, err := srv.Auth.Login(ctx, name, pass, "127.0.0.1", "uji")
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/jaringan.gexf?survei=1", nil)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session.Token})
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		if role == "coder" {
			if w.Code != http.StatusForbidden {
				t.Fatal(w.Code)
			}
			continue
		}
		body := w.Body.Bytes()
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || bytes.Contains(body, []byte("example.org")) {
			t.Fatalf("unduhan: %d", w.Code)
		}
		var g struct {
			Nodes []struct {
				ID string `xml:"id,attr"`
			} `xml:"graph>nodes>node"`
			Edges []struct {
				Weight int `xml:"weight,attr"`
			} `xml:"graph>edges>edge"`
		}
		if err = xml.Unmarshal(body, &g); err != nil || len(g.Nodes) != 5 || len(g.Edges) != 6 || !strings.Contains(string(body), `for="sinyal" value="true"`) {
			t.Fatalf("graf: %d simpul %d relasi %v", len(g.Nodes), len(g.Edges), err)
		}
		if out := os.Getenv("OPINI_TEST_NETWORK_GEXF"); out != "" {
			if err = os.WriteFile(out, body, 0644); err != nil {
				t.Fatal(fmt.Errorf("contoh GEXF: %w", err))
			}
		}
	}
}

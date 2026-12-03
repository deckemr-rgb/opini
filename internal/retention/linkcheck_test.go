package retention

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/testpg"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestLinkcheckCommentsAndCancellation(t *testing.T) {
	ctx := context.Background()
	p, err := pgxpool.New(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	var stop atomic.Bool
	stop.Store(true)
	var articleRequests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/article":
			articleRequests.Add(1)
			w.WriteHeader(410)
		case "/interrupt":
			if stop.Swap(false) {
				cancel()
				return
			}
			w.WriteHeader(200)
		default:
			w.WriteHeader(200)
		}
	}))
	defer srv.Close()
	_, err = p.Exec(ctx, `INSERT INTO posts(post_pk,platform,native_id,source_url,url_public,text_origin,parent_pk,availability) VALUES
 (1,'news','1',$1||'/article','','article',null,'active'),
 (2,'news','2',$1||'/article','','comment',1,'active'),
 (3,'news','3',$1||'/article#comment','','comment',1,'deleted'),
 (4,'news','4',$1||'/interrupt','','article',null,'active'),
 (5,'news','5',$1||'/following','','article',null,'active'),
 (6,'news','6',$1||'/comment/6','','comment',1,'deleted')`, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := netsafe.NewClient(netsafe.Options{AllowLoopbackForTest: true})
	if err := CheckLinks(work, p, client, 10); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	verify := func(afterRetry bool) {
		t.Helper()
		rows, err := p.Query(ctx, "SELECT post_pk,availability,availability_checked_at IS NOT NULL FROM posts ORDER BY post_pk")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var pk int
			var status string
			var checked bool
			if err := rows.Scan(&pk, &status, &checked); err != nil {
				t.Fatal(err)
			}
			expectedCheck := pk == 1 || afterRetry && pk >= 4
			expectedState := "active"
			if pk == 1 || pk == 3 || pk == 6 && !afterRetry {
				expectedState = "deleted"
			}
			if checked != expectedCheck || status != expectedState {
				t.Errorf("post %d status=%s diperiksa=%t, ingin %s/%t", pk, status, checked, expectedState, expectedCheck)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	verify(false)
	if err := CheckLinks(ctx, p, client, 10); err != nil {
		t.Fatal(err)
	}
	verify(true)
	if n := articleRequests.Load(); n != 1 {
		t.Fatalf("URL induk diperiksa %d kali", n)
	}
}

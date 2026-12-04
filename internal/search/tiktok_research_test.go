package search

import (
	"context"
	"encoding/json"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/tiktokresearch"
	"github.com/opini-riset/opini/internal/jobs"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTikTokResearchSession(t *testing.T) {
	e := setupDB(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("fixture-token"), 0600); err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{Transport: kaskusTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "open.tiktokapis.com" || r.URL.Path != "/v2/research/video/query/" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("research request contract")
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		if !strings.Contains(string(body["query"]), `"field_name":"keyword"`) || !strings.Contains(string(body["query"]), `"pendidikan"`) {
			t.Error("keyword missing")
		}
		payload := `{"data":{"videos":[{"id":7777777777777777771,"video_description":"pendidikan pertama","username":"fixture","create_time":1767225600}],"has_more":true,"cursor":1,"search_id":"fixture-search"},"error":{"code":"ok"}}`
		if len(body["cursor"]) > 0 {
			if string(body["cursor"]) != "1" || string(body["search_id"]) != `"fixture-search"` {
				t.Error("invalid pagination")
			}
			payload = `{"data":{"videos":[{"id":7777777777777777772,"video_description":"pendidikan kedua","username":"fixture","create_time":1767225610}],"has_more":false},"error":{"code":"ok"}}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}
	original, _ := collect.Get(tiktokresearch.Name)
	collect.Override(tiktokresearch.Name, tiktokresearch.New(path, hc))
	t.Cleanup(func() {
		collect.Override(tiktokresearch.Name, nil)
		if original != nil {
			collect.Register(original)
		}
	})
	rc, err := jobs.NewClientWith(&jobs.Deps{DB: e.pool, Keys: testKeys(t), Log: slog.New(slog.DiscardHandler)}, map[string]int{jobs.QueueCollect: 1})
	if err != nil {
		t.Fatal(err)
	}
	since := time.Unix(1767225600, 0)
	sid, err := CreateSession(ctx, e.pool, rc, 0, CreateReq{Query: "pendidikan", Channels: []string{"tiktok"}, Since: since, Until: since.Add(time.Hour), Mode: ModeCepat})
	if err != nil {
		t.Fatal(err)
	}
	if err = rc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = rc.Stop(c)
	}()
	waitForDB(t, 45*time.Second, "run TikTok Research", func() bool {
		return count(t, e.pool, "SELECT count(*) FROM collection_runs WHERE search_session_id=$1 AND finished_at IS NOT NULL", sid) == 1
	})
	if n := count(t, e.pool, "SELECT count(*) FROM posts WHERE platform='tiktok' AND collector='tiktok-research'"); n != 2 {
		t.Fatalf("posts = %d", n)
	}
	if n := count(t, e.pool, "SELECT count(*) FROM collection_runs WHERE search_session_id=$1 AND collector='tiktokapi'", sid); n != 0 {
		t.Fatal("worker cookie turut dipanggil")
	}
}

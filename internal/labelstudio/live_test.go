package labelstudio_test

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	ls "github.com/opini-riset/opini/internal/labelstudio"
)

// TestLiveLabelStudio memverifikasi klien terhadap Label Studio SUNGGUHAN (container uji opini-test-ls-*,
// image ter-pin). Dilewati kecuali OPINI_LS_LIVE_URL + OPINI_LS_LIVE_TOKEN diisi. Memeriksa asumsi API
// 1.23.2: token legacy, buat proyek dengan alias Choices, impor return_task_ids, ekspor JSON, users.
func TestLiveLabelStudio(t *testing.T) {
	u, tok := os.Getenv("OPINI_LS_LIVE_URL"), os.Getenv("OPINI_LS_LIVE_TOKEN")
	if u == "" || tok == "" {
		t.Skip("OPINI_LS_LIVE_URL/OPINI_LS_LIVE_TOKEN tidak diisi")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := ls.New(u, tok, ls.Options{})
	if err != nil {
		t.Fatal(err)
	}
	me, err := c.Whoami(ctx)
	if err != nil {
		t.Fatalf("whoami: %v", err)
	}
	cfg, err := ls.ChoicesConfig("Uji Opini", ls.SentimentChoices)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := c.CreateProject(ctx, ls.Project{Title: "opini-uji-live", LabelConfig: cfg, MaximumAnnotations: 2})
	if err != nil {
		t.Fatalf("buat proyek: %v", err)
	}
	p, err := c.GetProject(ctx, pid)
	if err != nil || p.MaximumAnnotations != 2 {
		t.Fatalf("proyek: %+v %v", p, err)
	}
	tasks := []ls.Task{
		{Data: map[string]any{"text": "harga naik terus", "meta": "news · id", "url_public": "https://contoh/1", "post_pk": 101}},
		{Data: map[string]any{"text": "mantap", "meta": "x · id", "url_public": "https://contoh/2", "post_pk": 102}},
	}
	ids, err := c.ImportTasks(ctx, pid, tasks)
	if err != nil || len(ids) != 2 {
		t.Fatalf("impor: %v %v", ids, err)
	}
	all, err := c.Export(ctx, pid, true)
	if err != nil || len(all) != 2 {
		t.Fatalf("ekspor semua: %d %v", len(all), err)
	}
	if v, _ := all[0].Data["post_pk"].(float64); v != 101 && v != 102 {
		t.Fatalf("data.post_pk tidak kembali: %+v", all[0].Data)
	}
	done, err := c.Export(ctx, pid, false)
	if err != nil || len(done) != 0 {
		t.Fatalf("ekspor hanya beranotasi harus kosong: %d %v", len(done), err)
	}
	// Anotasi lewat API (meniru coder) lalu ekspor: completed_by, alias Choices, lead_time.
	body := `{"result":[{"from_name":"label","to_name":"text","type":"choices","value":{"choices":["neg"]}}],"lead_time":3.5}`
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u+"/api/tasks/"+strconv.FormatInt(ids[0], 10)+"/annotations/", strings.NewReader(body))
	req.Header.Set("Authorization", "Token "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("buat anotasi: HTTP %d", resp.StatusCode)
	}
	done, err = c.Export(ctx, pid, false)
	if err != nil || len(done) != 1 || len(done[0].Annotations) != 1 {
		t.Fatalf("ekspor setelah anotasi: %+v %v", done, err)
	}
	a := done[0].Annotations[0]
	if a.CompletedBy.ID != me.ID || len(a.Result) != 1 || a.Result[0].Choices()[0] != "neg" || a.ID == 0 {
		t.Fatalf("anotasi ekspor: %+v", a)
	}
	us, err := c.Users(ctx)
	if err != nil || len(us) == 0 || us[0].ID == 0 {
		t.Fatalf("users: %+v %v", us, err)
	}
	t.Logf("whoami id=%d, proyek %d, tugas %v, users %d", me.ID, pid, ids, len(us))
}

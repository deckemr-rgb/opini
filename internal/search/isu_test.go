package search

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/pgvector/pgvector-go"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/isu"
)

func isuAxis(k int) []float32 {
	v := make([]float32, isu.Dim)
	v[10*k] = 1
	v[10*k+1] = 0.3
	return v
}

// TestKlasterIsuHalamanPencarian: run topik global aktif → stats.issues, chip di halaman hasil, dan
// GET /api/search/{id}/isu/{issue} hanya mengembalikan kartu post isu itu; isu tersembunyi → 404.
func TestKlasterIsuHalamanPencarian(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	// tanpa run aktif: kartu tidak aktif
	st, err := computeStats(ctx, e.pool, e.sid)
	if err != nil {
		t.Fatal(err)
	}
	if st.IssuesActive || len(st.Issues) != 0 {
		t.Fatalf("tanpa run: %+v", st.Issues)
	}

	const model = "intfloat/multilingual-e5-small"
	topik := map[int][]int64{}
	for k := 0; k < 2; k++ {
		for i := 0; i < 3+k; i++ { // topik 1 lebih banyak post
			pk := e.upsert(t, collect.RawItem{Platform: "news", NativeID: fmt.Sprintf("isu-%d-%d", k, i),
				URL: fmt.Sprintf("https://kompas.com/isu-%d-%d", k, i), Title: fmt.Sprintf("Banjir topik %d nomor %d", k, i),
				Text: "banjir", Outlet: "kompas.com", Collector: "gdelt"})
			if _, err := e.pool.Exec(ctx, `INSERT INTO embeddings (post_pk, model_id, vec) VALUES ($1,$2,$3)`,
				pk, model, pgvector.NewHalfVector(isuAxis(k))); err != nil {
				t.Fatal(err)
			}
			topik[k] = append(topik[k], pk)
		}
	}
	// satu post sesi tanpa embedding → issues_pending
	e.upsert(t, collect.RawItem{Platform: "news", NativeID: "isu-pending", URL: "https://kompas.com/isu-pending",
		Title: "Banjir tanpa embedding", Text: "banjir", Outlet: "kompas.com", Collector: "gdelt"})

	fo := &isu.FitOutput{Meta: isu.FitMeta{Seed: 7, SampleN: 7, InputN: 7}}
	for k := 0; k < 2; k++ {
		fo.Topics = append(fo.Topics, isu.FitTopic{TopicID: k, Label: fmt.Sprintf("Isu banjir %d", k),
			Keywords: []string{"banjir"}, Size: 3, Centroid: isuAxis(k), MinSim: 0.5})
	}
	runID, err := isu.ImportFit(ctx, e.pool, fo, isu.ImportOpts{ModelID: model, Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := isu.AssignAll(ctx, e.pool, runID, 0); err != nil || n != 7 {
		t.Fatalf("assign: %d %v", n, err)
	}
	var issue0, issue1 int64
	if err := e.pool.QueryRow(ctx, `SELECT i.id FROM issues i JOIN issue_topics it ON it.issue_id = i.id
WHERE it.topic_run_id = $1 AND it.topic_id = 0`, runID).Scan(&issue0); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT i.id FROM issues i JOIN issue_topics it ON it.issue_id = i.id
WHERE it.topic_run_id = $1 AND it.topic_id = 1`, runID).Scan(&issue1); err != nil {
		t.Fatal(err)
	}

	st, err = computeStats(ctx, e.pool, e.sid)
	if err != nil {
		t.Fatal(err)
	}
	if !st.IssuesActive || st.IssuesPending != 1 || len(st.Issues) != 2 {
		t.Fatalf("stats isu: aktif=%v pending=%d issues=%+v", st.IssuesActive, st.IssuesPending, st.Issues)
	}
	if st.Issues[0].ID != issue1 || st.Issues[0].N != 4 || st.Issues[1].ID != issue0 || st.Issues[1].N != 3 {
		t.Fatalf("urutan isu: %+v", st.Issues)
	}

	code, body := e.get(t, e.coder, "/pencarian/"+e.sid)
	if code != 200 || !strings.Contains(body, fmt.Sprintf(`data-isu-id="%d"`, issue1)) || !strings.Contains(body, "Isu banjir 1") {
		t.Fatalf("halaman hasil tanpa chip isu: %d", code)
	}

	code, body = e.get(t, e.coder, fmt.Sprintf("/api/search/%s/isu/%d", e.sid, issue0))
	if code != 200 || !strings.Contains(body, "Isu: Isu banjir 0") || !strings.Contains(body, "3 post di sesi ini") {
		t.Fatalf("filter isu 0: %d %s", code, body)
	}
	if !strings.Contains(body, "topik 0 nomor 0") || strings.Contains(body, "topik 1 nomor") {
		t.Fatal("filter isu memuat kartu isu lain")
	}

	if err := isu.SetHidden(ctx, e.pool, nil, issue0, true); err != nil {
		t.Fatal(err)
	}
	if code, _ = e.get(t, e.coder, fmt.Sprintf("/api/search/%s/isu/%d", e.sid, issue0)); code != 404 {
		t.Fatalf("isu tersembunyi: %d, mau 404", code)
	}
	if code, _ = e.get(t, e.coder, fmt.Sprintf("/api/search/%s/isu/abc", e.sid)); code != 400 {
		t.Fatalf("id isu tidak valid: %d, mau 400", code)
	}
	st, _ = computeStats(ctx, e.pool, e.sid)
	if len(st.Issues) != 1 || st.Issues[0].ID != issue1 {
		t.Fatalf("isu tersembunyi masih di stats: %+v", st.Issues)
	}
}

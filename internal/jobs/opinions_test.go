package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/llm"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOpinionBudgetSamplingAndWithdrawal(t *testing.T) {
	ctx := context.Background()
	db, e := store.Open(ctx, testpg.Start(t))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = MigrateRiver(ctx, db, nil); e != nil {
		t.Fatal(e)
	}
	sv, e := CreateBudgetSurvey(ctx, db, "Transportasi", "", 0.05)
	if e != nil {
		t.Fatal(e)
	}
	_, e = db.Exec(ctx, `WITH ins AS(INSERT INTO posts(platform,native_id,source_url,url_public,text,text_norm,availability)
 SELECT 'news',i::text,'https://test.invalid/p','https://test.invalid/p','Perbaiki bus '||i||' @pembaca. email99@example.com','bus',CASE WHEN i=205 THEN 'private' ELSE 'active' END FROM generate_series(1,205)i RETURNING post_pk,native_id)
 INSERT INTO survey_posts(survey_id,post_pk,inclusion_status) SELECT $1,post_pk,CASE WHEN native_id='204' THEN 'ragu' ELSE 'masuk' END FROM ins`, sv)
	if e != nil {
		t.Fatal(e)
	}
	rid, e := PlanOpinions(ctx, db, "", sv, "uji")
	if e != nil {
		t.Fatal(e)
	}
	again, e := PlanOpinions(ctx, db, "", sv, "uji")
	if e != nil || again != rid {
		t.Fatal("run ganda", again, e)
	}
	var n, cal, pop int
	e = db.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE reason='kalibrasi'),max(population) FROM llm_opinions JOIN llm_opinion_runs r ON r.id=run_id WHERE run_id=$1", rid).Scan(&n, &cal, &pop)
	if e != nil || n != 8 || cal != 3 || pop != 203 {
		t.Fatalf("n/cal/pop %d/%d/%d, %v", n, cal, pop, e)
	}
	var withdrawn int64
	if e = db.QueryRow(ctx, "SELECT min(post_pk) FROM llm_opinions WHERE run_id=$1", rid).Scan(&withdrawn); e != nil {
		t.Fatal(e)
	}
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.ChatRequest
		if e := json.NewDecoder(r.Body).Decode(&req); e != nil {
			t.Error(e)
			return
		}
		if strings.Contains(req.Messages[1].Content, "email99@") || strings.Contains(req.Messages[1].Content, "@pembaca") {
			t.Error("PII dalam prompt")
		}
		var data []struct{ ID int }
		if e := json.Unmarshal([]byte(req.Messages[1].Content), &data); e != nil {
			t.Error(e)
			return
		}
		if len(data) != 8 {
			t.Errorf("batch berisi %d", len(data))
		}
		var result []llm.Opinion
		for _, x := range data {
			result = append(result, llm.Opinion{ID: x.ID, Stance: "mendukung", Claim: "Bus perlu diperbaiki", Demand: "Perbaiki bus"})
		}
		body, _ := json.Marshal(map[string]any{"hasil": result})
		if _, e := db.Exec(ctx, "UPDATE posts SET availability='deleted' WHERE post_pk=$1", withdrawn); e != nil {
			t.Error(e)
		}
		called = true
		_ = json.NewEncoder(w).Encode(llm.ChatResponse{Done: true, DoneReason: "stop", Message: llm.Message{Role: "assistant", Content: string(body)}})
	}))
	defer srv.Close()
	gate := &gpuown.Coordinator{DB: db, Instance: "opini-test-llm", SessionActive: func(context.Context) (bool, error) { return false, nil }}
	worker := opinionWorker{db: db, client: llm.New(srv.URL, time.Minute), gate: gate}
	j := &river.Job[OpinionArgs]{JobRow: &rivertype.JobRow{ID: 1, Priority: 4}, Args: OpinionArgs{rid, 1}}
	if e = worker.Work(ctx, j); e != nil {
		t.Fatal(e)
	}
	if !called {
		t.Fatal("Ollama belum terpanggil")
	}
	var finished, hidden int
	var charge int64
	e = db.QueryRow(ctx, "SELECT count(completed_at),count(completed_at) FILTER(WHERE post_pk=$2),max(charged_ms) FROM llm_opinions JOIN llm_opinion_runs r ON r.id=run_id WHERE run_id=$1", rid, withdrawn).Scan(&finished, &hidden, &charge)
	if e != nil || finished != 7 || hidden != 0 || charge <= 0 || charge >= 90000 {
		t.Fatalf("hasil=%d withdrawn=%d biaya=%d err=%v", finished, hidden, charge, e)
	}
	called = false
	if e = worker.Work(ctx, j); e != nil || called {
		t.Fatal(fmt.Errorf("ulangan tidak idempoten: %v", e))
	}
	// Setelah sebuah judul diedit, POST ulang harus menjadwalkan hanya batch
	// yang terdampak, tanpa menggandakan pekerjaan pada klik berikutnya.
	if _, e = db.Exec(ctx, `UPDATE posts SET title='Judul revisi' WHERE post_pk=(SELECT min(post_pk) FROM llm_opinions WHERE run_id=$1 AND completed_at IS NOT NULL)`, rid); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `UPDATE river_job SET state='completed',finalized_at=now() WHERE kind='opinion_analysis'`); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if _, e = PlanOpinions(ctx, db, "", sv, "uji"); e != nil {
			t.Fatal(e)
		}
	}
	var waiting, unfinished int
	if e = db.QueryRow(ctx, `SELECT (SELECT count(*) FROM river_job WHERE kind='opinion_analysis' AND state='available'),(SELECT count(*) FROM llm_opinion_inputs WHERE run_id=$1 AND completed_at IS NULL)`, rid).Scan(&waiting, &unfinished); e != nil || waiting != 1 || unfinished != 1 {
		t.Fatalf("aktif=%d revisi=%d err=%v", waiting, unfinished, e)
	}

}

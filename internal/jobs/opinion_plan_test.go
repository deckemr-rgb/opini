package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestOpinionSurveyPromotionAndSampling10K(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = MigrateRiver(ctx, db, nil); err != nil {
		t.Fatal(err)
	}
	const sid = "33333333-3333-3333-3333-333333333333"
	var uid int64
	if err = db.QueryRow(ctx, "INSERT INTO users(username,role,password_hash) VALUES('uji','peneliti','uji') RETURNING id").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "INSERT INTO search_sessions(id,query,mode,status) VALUES($1,'angkutan','riset','selesai')", sid); err != nil {
		t.Fatal(err)
	}
	keys := &pseudo.Keys{Instance: make([]byte, pseudo.KeySize)}
	sv, err := PromoteOpinionSurvey(ctx, db, keys, sid, uid, 0.25)
	if err != nil {
		t.Fatal(err)
	}
	if next, err := PromoteOpinionSurvey(ctx, db, keys, sid, uid, 0.25); err != nil || next != sv {
		t.Fatalf("promosi ulang %d: %v", next, err)
	}
	if _, err = db.Exec(ctx, `WITH ins AS (INSERT INTO posts(platform,native_id,source_url,url_public,text,text_norm) SELECT 'news',i::text,'https://test.invalid','https://test.invalid','Perbaiki angkutan '||i,'angkutan' FROM generate_series(1,10000)i RETURNING post_pk) INSERT INTO survey_posts(survey_id,post_pk,inclusion_status) SELECT $1,post_pk,'masuk' FROM ins`, sv); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "ANALYZE posts; ANALYZE survey_posts"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	id, err := PlanOpinions(ctx, db, "", sv, "uji")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("10.000 post aktif tanpa label/topik, perencanaan sampel + River: %v", time.Since(start))
	var c, b, minBatch, maxBatch int
	if err = db.QueryRow(ctx, `SELECT sum(n)::int,count(*)::int,min(n),max(n) FROM (SELECT count(*)::int n FROM llm_opinions WHERE run_id=$1 AND reason='kalibrasi' GROUP BY batch_no)s`, id).Scan(&c, &b, &minBatch, &maxBatch); err != nil || c != 100 || b != 10 || minBatch != 10 || maxBatch != 10 {
		t.Fatalf("%d/%d/%d/%d: %v", c, b, minBatch, maxBatch, err)
	}
}

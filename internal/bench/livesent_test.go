package bench

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestLiveSentimentLatency(t *testing.T) {
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := jobs.MigrateRiver(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	var since time.Time
	if err := pool.QueryRow(ctx, `SELECT now() - interval '10 minutes'`).Scan(&since); err != nil {
		t.Fatal(err)
	}
	post := func(id, lng string, collectedAgo time.Duration) int64 {
		t.Helper()
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text, text_norm, lang, first_collected_at, collector)
			VALUES ('news', $1, $1, $1, 'teks uji', 'teks uji', NULLIF($2,''), now() - make_interval(secs => $3), 'uji') RETURNING post_pk`,
			"https://x.test/"+id, lng, collectedAgo.Seconds()).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		return pk
	}
	label := func(pk int64, afterCollect time.Duration) {
		t.Helper()
		exec(`INSERT INTO labels (post_pk, task, label, model_id, model_version, created_at)
			SELECT $1, 'sentiment', 'neu', 'm', 'v', first_collected_at + make_interval(secs => $2) FROM posts WHERE post_pk = $1`,
			pk, afterCollect.Seconds())
	}
	session := func(id, mode string, createdAgo time.Duration, pks ...int64) {
		t.Helper()
		exec(`INSERT INTO search_sessions (id, query, mode, created_at) VALUES ($1, 'uji', $2, now() - make_interval(secs => $3))`,
			id, mode, createdAgo.Seconds())
		var rid int64
		if err := pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector)
			VALUES ($1, 'uji', 'news', 'uji') RETURNING id`, id).Scan(&rid); err != nil {
			t.Fatal(err)
		}
		for _, pk := range pks {
			exec(`INSERT INTO run_items (run_id, post_pk) VALUES ($1, $2)`, rid, pk)
		}
	}
	cepat := []int64{post("a", "id", 5*time.Minute), post("b", "id", 4*time.Minute), post("c", "", 3*time.Minute)}
	label(cepat[0], 2*time.Second)
	label(cepat[1], 4*time.Second)
	label(cepat[2], 20*time.Second)
	inggris := post("en", "en", 3*time.Minute) // tidak layak sentimen: tidak dihitung
	lama := post("lama", "id", time.Hour)      // sudah ada sebelum jendela: tidak dihitung
	label(lama, 600*time.Second)
	riset := post("r", "id", 2*time.Minute) // sesi riset: bukan sentimen live
	label(riset, 900*time.Second)
	session("11111111-1111-1111-1111-111111111111", "cepat", 6*time.Minute, append(cepat, inggris, lama)...)
	session("22222222-2222-2222-2222-222222222222", "riset", 6*time.Minute, riset)
	session("33333333-3333-3333-3333-333333333333", "cepat", 2*time.Hour, post("x", "id", 2*time.Hour))

	if err := jobs.EnqueueSentiment(ctx, pool, "", []int64{lama, riset}, jobs.PriorityBackfill); err != nil {
		t.Fatal(err)
	}
	if err := jobs.EnqueueSentiment(ctx, pool, "s", cepat, jobs.PrioritySession); err != nil {
		t.Fatal(err)
	}

	exec(`UPDATE river_job SET created_at = now() - interval '7 minutes', attempted_at = now() - interval '6 minutes' WHERE priority >= 2`)
	r, err := LiveSentimentLatency(ctx, pool, since, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r.Sessions != 1 || r.NewPosts != 4 || r.Eligible != 3 || r.Labeled != 3 || r.Unlabeled != 0 || r.Within != 2 {
		t.Fatalf("hasil %+v", r)
	}
	if r.P50 < 3.99 || r.P50 > 4.01 || r.Max < 19.99 || r.Max > 20.01 || r.P95 < 18 || r.P95 > 20.01 {
		t.Fatalf("persentil p50 %.2f p95 %.2f max %.2f", r.P50, r.P95, r.Max)
	}
	if r.Pass() {
		t.Fatal("p95 > 15 s harus gagal")
	}
	if r.BatchJobs != 1 || r.LiveJobs != 1 {
		t.Fatalf("job batch %d live %d", r.BatchJobs, r.LiveJobs)
	}
	if r.BatchEnd != nil || r.DuringBatch != 3 || r.DuringBatchMax < 19.99 || !strings.Contains(r.Text(), "masih berjalan") {
		t.Fatalf("batch masih berjalan: %+v", r)
	}
	if !strings.Contains(r.Text(), "GAGAL") {
		t.Fatal(r.Text())
	}
	// post layak tanpa label → gagal walau p95 kecil
	exec(`DELETE FROM labels WHERE post_pk = $1`, cepat[2])
	if r, err = LiveSentimentLatency(ctx, pool, since, 15*time.Second); err != nil || r.Unlabeled != 1 || r.P95 > 4.01 || r.Pass() {
		t.Fatalf("tanpa label: %+v err %v", r, err)
	}
	label(cepat[2], 3*time.Second)
	if r, err = LiveSentimentLatency(ctx, pool, since, 15*time.Second); err != nil || !r.Pass() || !strings.Contains(r.Text(), "LULUS") {
		t.Fatalf("semua ≤ 15 s: %+v err %v", r, err)
	}
	// batch selesai 3,5 menit lalu: hanya post a (5 mnt) dan b (4 mnt) yang masuk selama batch
	exec(`UPDATE river_job SET state = 'completed', finalized_at = now() - interval '210 seconds' WHERE priority >= 2`)
	if r, err = LiveSentimentLatency(ctx, pool, since, 15*time.Second); err != nil || r.BatchEnd == nil || r.DuringBatch != 2 ||
		r.DuringBatchMax < 3.99 || r.DuringBatchMax > 4.01 || !strings.Contains(r.Text(), "selama batch (selesai") {
		t.Fatalf("batch selesai: %+v err %v", r, err)
	}
	exec(`DELETE FROM river_job WHERE priority >= 2`)
	if r, err = LiveSentimentLatency(ctx, pool, since, 15*time.Second); err != nil || r.DuringBatch != 0 || r.Pass() {
		t.Fatalf("pencarian tanpa batch tidak boleh lulus: %+v err %v", r, err)
	}
}

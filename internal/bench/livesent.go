package bench

// Latensi sentimen live saat batch berjalan (kriteria terima M3: "sentimen pencarian muncul ≤ 15 s saat
// batch berjalan"). Diukur dari DB uji setelah `opini bench beban` membuat sesi Cepat sementara antrean
// gpu berisi job batch survei: untuk setiap post yang PERTAMA KALI masuk DB lewat run sesi Cepat sejak
// `since`, latensi = label sentimen pertama − first_collected_at (jam DB, sama dengan `opini e2e --gpu`).
// Post yang bahasanya tidak dirutekan ke model Indonesia tidak dihitung (tidak pernah disentimen).
// Post layak yang belum berlabel dihitung terpisah (gagal ≤ 15 s).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/lang"
)

// LiveSentimentResult ringkasan latensi post→label sesi live.
type LiveSentimentResult struct {
	Since     time.Time `json:"since"`
	Sessions  int       `json:"sesi"`
	NewPosts  int       `json:"post_baru"`
	Eligible  int       `json:"layak_sentimen"`
	Labeled   int       `json:"berlabel"`
	Unlabeled int       `json:"belum_berlabel"`
	P50       float64   `json:"p50_s"`
	P95       float64   `json:"p95_s"`
	Max       float64   `json:"max_s"`
	Within    int       `json:"berlabel_le_batas"`
	LimitS    float64   `json:"batas_s"`
	// BatchJobsAtStart / BatchJobsDone: job gpu priority ≥ 2 (batch) yang ada / selesai sejak since —
	// bukti batch berjalan bersamaan.
	BatchJobs     int `json:"job_batch"`
	BatchFinished int `json:"job_batch_selesai"`
	LiveJobs      int `json:"job_live"`
	// BatchEnd: job batch gpu terakhir selesai (nil = masih ada yang berjalan/menunggu). DuringBatch* =
	// latensi post layak yang masuk DB sebelum BatchEnd (benar-benar bersamaan dengan batch).
	BatchEnd       *time.Time `json:"batch_selesai_pada,omitempty"`
	DuringBatch    int        `json:"layak_selama_batch"`
	DuringBatchP95 float64    `json:"p95_selama_batch_s"`
	DuringBatchMax float64    `json:"max_selama_batch_s"`
}

// Pass true bila semua post layak berlabel dan p95 ≤ batas.
func (r LiveSentimentResult) Pass() bool {
	return r.DuringBatch > 0 && r.Unlabeled == 0 && r.DuringBatchP95 <= r.LimitS && r.P95 <= r.LimitS
}

// LiveSentimentLatency menghitung latensi post→label sentimen post baru dari sesi Cepat sejak since.
func LiveSentimentLatency(ctx context.Context, pool *pgxpool.Pool, since time.Time, limit time.Duration) (LiveSentimentResult, error) {
	r := LiveSentimentResult{Since: since, LimitS: limit.Seconds()}
	var p50, p95, mx *float64
	err := pool.QueryRow(ctx, `
WITH s AS (SELECT id FROM search_sessions WHERE mode = 'cepat' AND created_at >= $1),
np AS (
  SELECT DISTINCT p.post_pk, p.first_collected_at, `+lang.SentimentEligibleSQL+` AS layak,
         (p.text <> '' OR coalesce(p.title,'') <> '') AS bertext
  FROM collection_runs cr JOIN run_items ri ON ri.run_id = cr.id JOIN posts p ON p.post_pk = ri.post_pk
  WHERE cr.search_session_id IN (SELECT id FROM s) AND p.first_collected_at >= $1),
lat AS (
  SELECT np.post_pk, np.layak, np.bertext,
         extract(epoch FROM (SELECT min(l.created_at) FROM labels l WHERE l.post_pk = np.post_pk AND l.task = 'sentiment')
                 - np.first_collected_at)::float8 AS lat
  FROM np)
SELECT (SELECT count(*) FROM s), count(*), count(*) FILTER (WHERE layak AND bertext),
  count(lat) FILTER (WHERE layak AND bertext), count(*) FILTER (WHERE layak AND bertext AND lat IS NULL),
  percentile_cont(0.5) WITHIN GROUP (ORDER BY lat) FILTER (WHERE layak AND bertext),
  percentile_cont(0.95) WITHIN GROUP (ORDER BY lat) FILTER (WHERE layak AND bertext),
  max(lat) FILTER (WHERE layak AND bertext),
  count(*) FILTER (WHERE layak AND bertext AND lat <= $2)
FROM lat`, since, limit.Seconds()).Scan(&r.Sessions, &r.NewPosts, &r.Eligible, &r.Labeled, &r.Unlabeled, &p50, &p95, &mx, &r.Within)
	if err != nil {
		return r, fmt.Errorf("latensi sentimen live: %w", err)
	}
	f := func(p *float64) float64 {
		if p == nil {
			return 0
		}
		return *p
	}
	r.P50, r.P95, r.Max = f(p50), f(p95), f(mx)
	if err := pool.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE priority >= 2), count(*) FILTER (WHERE priority >= 2 AND state = 'completed' AND finalized_at >= $1),
       count(*) FILTER (WHERE priority = 1)
FROM river_job WHERE queue = 'gpu' AND (created_at >= $1 OR state NOT IN ('completed','cancelled','discarded'))`, since).
		Scan(&r.BatchJobs, &r.BatchFinished, &r.LiveJobs); err != nil {
		return r, fmt.Errorf("job gpu: %w", err)
	}
	var pending int
	if err := pool.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE state NOT IN ('completed','cancelled','discarded')),
       max(finalized_at) FILTER (WHERE state = 'completed')
FROM river_job WHERE queue = 'gpu' AND priority >= 2 AND created_at >= $1`, since).Scan(&pending, &r.BatchEnd); err != nil {
		return r, fmt.Errorf("akhir batch: %w", err)
	}
	if pending > 0 {
		r.BatchEnd = nil
	}
	var dp95, dmx *float64
	if err := pool.QueryRow(ctx, `
WITH s AS (SELECT id FROM search_sessions WHERE mode = 'cepat' AND created_at >= $1),
np AS (
  SELECT DISTINCT p.post_pk, p.first_collected_at
  FROM collection_runs cr JOIN run_items ri ON ri.run_id = cr.id JOIN posts p ON p.post_pk = ri.post_pk
  WHERE cr.search_session_id IN (SELECT id FROM s) AND p.first_collected_at >= $1
    AND EXISTS (SELECT 1 FROM river_job j WHERE j.queue = 'gpu' AND j.priority >= 2
      AND coalesce(j.args->>'session_id','') = '' AND j.attempted_at IS NOT NULL
      AND j.created_at <= p.first_collected_at AND coalesce(j.finalized_at,now()) >= p.first_collected_at)
    AND `+lang.SentimentEligibleSQL+` AND (p.text <> '' OR coalesce(p.title,'') <> '')),
lat AS (
  SELECT extract(epoch FROM (SELECT min(l.created_at) FROM labels l WHERE l.post_pk = np.post_pk AND l.task = 'sentiment')
                 - np.first_collected_at)::float8 AS lat FROM np)
SELECT count(*), percentile_cont(0.95) WITHIN GROUP (ORDER BY lat), max(lat) FROM lat`, since).
		Scan(&r.DuringBatch, &dp95, &dmx); err != nil {
		return r, fmt.Errorf("latensi selama batch: %w", err)
	}
	r.DuringBatchP95, r.DuringBatchMax = f(dp95), f(dmx)
	return r, nil
}

// Text ringkasan satu baris + status.
func (r LiveSentimentResult) Text() string {
	var b strings.Builder
	status := "GAGAL"
	if r.Pass() {
		status = "LULUS"
	}
	fmt.Fprintf(&b, "sentimen live sejak %s: sesi cepat %d, post baru %d, layak %d, berlabel %d, belum %d\n",
		r.Since.Format(time.RFC3339), r.Sessions, r.NewPosts, r.Eligible, r.Labeled, r.Unlabeled)
	fmt.Fprintf(&b, "latensi post→label p50 %.2f s, p95 %.2f s, max %.2f s; ≤ %.0f s: %d/%d — %s\n",
		r.P50, r.P95, r.Max, r.LimitS, r.Within, r.Eligible, status)
	fmt.Fprintf(&b, "antrean gpu: job batch (priority ≥ 2) %d, selesai sejak awal %d; job live (priority 1) %d\n",
		r.BatchJobs, r.BatchFinished, r.LiveJobs)
	end := "masih berjalan"
	if r.BatchEnd != nil {
		end = "selesai " + r.BatchEnd.Format(time.RFC3339)
	}
	fmt.Fprintf(&b, "selama batch (%s): post layak %d, p95 %.2f s, max %.2f s\n", end, r.DuringBatch, r.DuringBatchP95, r.DuringBatchMax)
	return b.String()
}

package isu

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
)

// Run topic_runs yang aktif beserta assigner-nya.
type Run struct {
	ID       int64
	SurveyID *int64
	ModelID  string
	A        *Assigner
}

// LoadRun memuat centroid run dan membangun Assigner.
func LoadRun(ctx context.Context, q rowsQ, runID int64) (*Run, error) {
	r := &Run{ID: runID}
	if err := q.QueryRow(ctx, `SELECT survey_id, model_id FROM topic_runs WHERE id = $1`, runID).Scan(&r.SurveyID, &r.ModelID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: run %d", ErrNotFound, runID)
		}
		return nil, fmt.Errorf("baca run %d: %w", runID, err)
	}
	rows, err := q.Query(ctx, `SELECT topic_id, centroid, min_similarity FROM topics WHERE topic_run_id = $1 AND centroid IS NOT NULL`, runID)
	if err != nil {
		return nil, fmt.Errorf("baca centroid run %d: %w", runID, err)
	}
	defer rows.Close()
	var cs []Centroid
	for rows.Next() {
		var c Centroid
		var hv pgvector.HalfVector
		if err := rows.Scan(&c.TopicID, &hv, &c.MinSim); err != nil {
			return nil, fmt.Errorf("scan centroid: %w", err)
		}
		c.Vec = hv.Slice()
		cs = append(cs, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca centroid run %d: %w", runID, err)
	}
	a, err := NewAssigner(cs)
	if err != nil {
		return nil, fmt.Errorf("run %d: %w", runID, err)
	}
	r.A = a
	return r, nil
}

// ActiveRunIDs id run berstatus aktif (urut id).
func ActiveRunIDs(ctx context.Context, q rowsQ) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT id FROM topic_runs WHERE status = 'aktif' ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("daftar run aktif: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// assignRows menugaskan baris (post_pk, vec) dan menyimpan ke post_topics (ON CONFLICT DO NOTHING →
// idempoten; penugasan yang sudah ada tidak diubah).
func assignRows(ctx context.Context, tx pgx.Tx, r *Run, rows pgx.Rows) (n int, last int64, err error) {
	var pks []int64
	var tids []int32
	var sims []float32
	for rows.Next() {
		var pk int64
		var hv pgvector.HalfVector
		if err := rows.Scan(&pk, &hv); err != nil {
			rows.Close()
			return 0, last, fmt.Errorf("scan embedding: %w", err)
		}
		t, s := r.A.Assign(hv.Slice())
		pks = append(pks, pk)
		tids = append(tids, int32(t))
		sims = append(sims, s)
		if pk > last {
			last = pk
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, last, fmt.Errorf("baca embedding: %w", err)
	}
	if len(pks) == 0 {
		return 0, last, nil
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO post_topics (post_pk, topic_run_id, topic_id, similarity)
SELECT u.pk, $1, u.tid, u.sim FROM unnest($2::bigint[], $3::int[], $4::real[]) AS u(pk, tid, sim)
ON CONFLICT (post_pk, topic_run_id) DO NOTHING`, r.ID, pks, tids, sims); err != nil {
		return 0, last, fmt.Errorf("simpan post_topics run %d: %w", r.ID, err)
	}
	return len(pks), last, nil
}

// scopeFilter syarat cakupan run (survei → survey_posts; global → semua post).
// Post survei berstatus 'dikecualikan' dilewati, sama seperti sampel fit (ExportSample).
const scopeFilter = `($3::bigint IS NULL OR EXISTS (SELECT 1 FROM survey_posts sp WHERE sp.survey_id = $3 AND sp.post_pk = e.post_pk
  AND sp.inclusion_status <> 'dikecualikan'))`

// AssignRange menugaskan post ber-embedding (model run) dengan post_pk di (after, until] yang belum
// punya penugasan untuk run ini, maks limit. Mengembalikan jumlah & post_pk terbesar yang diproses.
func AssignRange(ctx context.Context, tx pgx.Tx, r *Run, after, until int64, limit int) (int, int64, error) {
	rows, err := tx.Query(ctx, `
SELECT e.post_pk, e.vec FROM embeddings e
WHERE e.model_id = $1 AND e.post_pk > $4 AND e.post_pk <= $5 AND `+scopeFilter+`
  AND NOT EXISTS (SELECT 1 FROM post_topics pt WHERE pt.post_pk = e.post_pk AND pt.topic_run_id = $2)
ORDER BY e.post_pk LIMIT $6`, r.ModelID, r.ID, r.SurveyID, after, until, limit)
	if err != nil {
		return 0, 0, fmt.Errorf("kueri embedding run %d: %w", r.ID, err)
	}
	return assignRows(ctx, tx, r, rows)
}

// AssignRecentSessions menugaskan post sesi pencarian ≤ 24 jam terakhir lebih dulu (halaman Pencarian
// menampilkan klaster isu saat hasil mengalir). Hanya untuk run global.
func AssignRecentSessions(ctx context.Context, tx pgx.Tx, r *Run, limit int) (int, error) {
	if r.SurveyID != nil {
		return 0, nil
	}
	rows, err := tx.Query(ctx, `
SELECT DISTINCT e.post_pk, e.vec FROM search_sessions s
JOIN collection_runs cr ON cr.search_session_id = s.id
JOIN run_items ri ON ri.run_id = cr.id
JOIN embeddings e ON e.post_pk = ri.post_pk AND e.model_id = $1
WHERE s.created_at > now() - interval '24 hours'
  AND NOT EXISTS (SELECT 1 FROM post_topics pt WHERE pt.post_pk = e.post_pk AND pt.topic_run_id = $2)
LIMIT $3`, r.ModelID, r.ID, limit)
	if err != nil {
		return 0, fmt.Errorf("kueri post sesi run %d: %w", r.ID, err)
	}
	n, _, err := assignRows(ctx, tx, r, rows)
	return n, err
}

// lockKey kunci advisory loop penugasan (satu pelaksana di antara proses worker).
const lockKey = 0x6f70_6973_7531 // "opisu1"

// Loop penugasan centroid latar. Satu tick: (1) post sesi pencarian terbaru, (2) sapuan bertahap seluruh
// embedding per rentang post_pk. Aman dijalankan di beberapa proses (advisory lock per tick).
type Loop struct {
	Pool     *pgxpool.Pool
	Log      *slog.Logger
	Interval time.Duration // default 15 dtk
	Span     int64         // lebar rentang post_pk per sapuan (default 50.000)
	Batch    int           // maks post per langkah (default 5.000)

	mu      sync.Mutex
	runs    map[int64]*Run
	cursors map[int64]int64
}

// Run menjalankan loop sampai ctx selesai.
func (l *Loop) Run(ctx context.Context) {
	if l.Interval <= 0 {
		l.Interval = 15 * time.Second
	}
	t := time.NewTicker(l.Interval)
	defer t.Stop()
	for {
		if _, err := l.Tick(ctx); err != nil && ctx.Err() == nil {
			l.log().Warn("penugasan isu gagal", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (l *Loop) log() *slog.Logger {
	if l.Log == nil {
		return slog.Default()
	}
	return l.Log
}

// Tick satu putaran penugasan; mengembalikan jumlah post yang ditugaskan.
func (l *Loop) Tick(ctx context.Context) (int, error) {
	if l.Span <= 0 {
		l.Span = 50_000
	}
	if l.Batch <= 0 {
		l.Batch = 5_000
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.runs == nil {
		l.runs, l.cursors = map[int64]*Run{}, map[int64]int64{}
	}
	tx, err := l.Pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("mulai transaksi penugasan: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var got bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, int64(lockKey)).Scan(&got); err != nil {
		return 0, fmt.Errorf("advisory lock penugasan: %w", err)
	}
	if !got {
		return 0, nil
	}
	ids, err := ActiveRunIDs(ctx, tx)
	if err != nil {
		return 0, err
	}
	active := map[int64]bool{}
	total := 0
	for _, id := range ids {
		active[id] = true
		r := l.runs[id]
		if r == nil {
			if r, err = LoadRun(ctx, tx, id); err != nil {
				return total, err
			}
			l.runs[id] = r
		}
		n, err := AssignRecentSessions(ctx, tx, r, l.Batch)
		if err != nil {
			return total, err
		}
		total += n
		var maxPK int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(post_pk), 0) FROM embeddings WHERE model_id = $1`, r.ModelID).Scan(&maxPK); err != nil {
			return total, fmt.Errorf("post_pk maksimum embedding: %w", err)
		}
		cur := l.cursors[id]
		if cur >= maxPK {
			cur = 0 // sapuan ulang: menangkap embedding yang ditulis belakangan untuk post lama
		}
		until := cur + l.Span
		m, last, err := AssignRange(ctx, tx, r, cur, until, l.Batch)
		if err != nil {
			return total, err
		}
		total += m
		if m == l.Batch {
			l.cursors[id] = last // rentang belum habis
		} else {
			l.cursors[id] = until
		}
	}
	for id := range l.runs { // run yang diarsipkan → buang cache
		if !active[id] {
			delete(l.runs, id)
			delete(l.cursors, id)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return total, fmt.Errorf("commit penugasan: %w", err)
	}
	if total > 0 {
		l.log().Info("post ditugaskan ke topik", "jumlah", total)
	}
	return total, nil
}

// AssignAll menugaskan semua post ber-embedding yang belum ditugaskan untuk run (CLI `opini isu assign`).
func AssignAll(ctx context.Context, pool *pgxpool.Pool, runID int64, batch int) (int, error) {
	if batch <= 0 {
		batch = 5_000
	}
	r, err := LoadRun(ctx, pool, runID)
	if err != nil {
		return 0, err
	}
	total := 0
	var after int64
	for {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return total, fmt.Errorf("mulai transaksi: %w", err)
		}
		n, last, err := AssignRange(ctx, tx, r, after, 1<<62, batch)
		if err == nil {
			err = tx.Commit(ctx)
		}
		_ = tx.Rollback(ctx)
		if err != nil {
			return total, err
		}
		total += n
		if n < batch {
			return total, nil
		}
		after = last
	}
}

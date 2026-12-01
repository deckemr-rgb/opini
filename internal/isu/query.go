package isu

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// IssueCount satu isu + jumlah post (untuk stats halaman Pencarian; JSON ke charts).
type IssueCount struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	N     int    `json:"n"`
}

// SessionIssues isu teratas (run global aktif, tidak tersembunyi/tergabung) untuk post sesi pencarian,
// plus jumlah post sesi yang belum ditugaskan (menunggu embedding/penugasan). Tanpa run aktif →
// (nil, 0, false, nil).
func SessionIssues(ctx context.Context, q rowsQ, sid string, limit int) (issues []IssueCount, pending int, active bool, err error) {
	var runID int64
	err = q.QueryRow(ctx, `SELECT id FROM topic_runs WHERE survey_id IS NULL AND status = 'aktif'`).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, fmt.Errorf("run isu aktif: %w", err)
	}
	const sp = `sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)`
	rows, err := q.Query(ctx, `WITH `+sp+`
SELECT i.id, i.judul, count(DISTINCT pt.post_pk)::int
FROM sp JOIN post_topics pt ON pt.post_pk = sp.post_pk AND pt.topic_run_id = $2
JOIN issue_topics it ON it.topic_run_id = pt.topic_run_id AND it.topic_id = pt.topic_id
JOIN issues i ON i.id = it.issue_id AND NOT i.hidden AND i.merged_into IS NULL
GROUP BY i.id, i.judul ORDER BY 3 DESC, 1 LIMIT $3`, sid, runID, limit)
	if err != nil {
		return nil, 0, true, fmt.Errorf("isu sesi: %w", err)
	}
	issues, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (IssueCount, error) {
		var c IssueCount
		return c, r.Scan(&c.ID, &c.Label, &c.N)
	})
	if err != nil {
		return nil, 0, true, fmt.Errorf("isu sesi: %w", err)
	}
	if err := q.QueryRow(ctx, `WITH `+sp+`
SELECT count(*)::int FROM sp WHERE NOT EXISTS (SELECT 1 FROM post_topics pt WHERE pt.post_pk = sp.post_pk AND pt.topic_run_id = $2)`,
		sid, runID).Scan(&pending); err != nil {
		return issues, 0, true, fmt.Errorf("isu sesi tertunda: %w", err)
	}
	return issues, pending, true, nil
}

// SessionIssuePKs post_pk sesi yang termasuk isu (run global aktif), terbaru dulu, maks limit.
func SessionIssuePKs(ctx context.Context, q rowsQ, sid string, issueID int64, limit int) ([]int64, error) {
	rows, err := q.Query(ctx, `
SELECT DISTINCT ri.post_pk FROM run_items ri
JOIN collection_runs cr ON cr.id = ri.run_id AND cr.search_session_id = $1::uuid
JOIN post_topics pt ON pt.post_pk = ri.post_pk
JOIN topic_runs tr ON tr.id = pt.topic_run_id AND tr.survey_id IS NULL AND tr.status = 'aktif'
JOIN issue_topics it ON it.topic_run_id = pt.topic_run_id AND it.topic_id = pt.topic_id AND it.issue_id = $2
ORDER BY ri.post_pk DESC LIMIT $3`, sid, issueID, limit)
	if err != nil {
		return nil, fmt.Errorf("post isu %d sesi: %w", issueID, err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// IssueTitle judul isu yang masih terlihat (tidak tersembunyi/tergabung) DAN milik run topik global
// aktif — satu-satunya run yang dipakai halaman Pencarian. Isu run survei/arsip → ErrNotFound (judul
// isu survei tidak bocor lewat /api/search/{id}/isu/{issue}).
func IssueTitle(ctx context.Context, q rowsQ, id int64) (string, error) {
	var j string
	err := q.QueryRow(ctx, `SELECT i.judul FROM issues i
JOIN topic_runs tr ON tr.id = i.topic_run_id AND tr.survey_id IS NULL AND tr.status = 'aktif'
WHERE i.id = $1 AND NOT i.hidden AND i.merged_into IS NULL`, id).Scan(&j)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("judul isu %d: %w", id, err)
	}
	return j, nil
}

// RunInfo ringkasan satu topic_runs untuk halaman Isu.
type RunInfo struct {
	ID        int64
	SurveyID  *int64
	Survey    string
	Status    string
	Seed      int64
	SampleN   int
	ModelID   string
	Method    string
	CreatedAt time.Time
	Topics    int
	Assigned  int
}

// Runs daftar run topik (terbaru dulu, maks 50).
func Runs(ctx context.Context, q rowsQ) ([]RunInfo, error) {
	rows, err := q.Query(ctx, `
SELECT tr.id, tr.survey_id, COALESCE(s.title, ''), tr.status, tr.seed, tr.sample_n, tr.model_id, tr.assign_method,
  tr.created_at, (SELECT count(*) FROM topics t WHERE t.topic_run_id = tr.id)::int,
  (SELECT count(*) FROM post_topics pt WHERE pt.topic_run_id = tr.id)::int
FROM topic_runs tr LEFT JOIN surveys s ON s.id = tr.survey_id
ORDER BY (tr.status = 'aktif') DESC, tr.id DESC LIMIT 50`)
	if err != nil {
		return nil, fmt.Errorf("daftar run topik: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunInfo, error) {
		var x RunInfo
		return x, r.Scan(&x.ID, &x.SurveyID, &x.Survey, &x.Status, &x.Seed, &x.SampleN, &x.ModelID, &x.Method,
			&x.CreatedAt, &x.Topics, &x.Assigned)
	})
}

// IssueRow satu isu di halaman kurasi.
type IssueRow struct {
	ID         int64
	Judul      string
	Hidden     bool
	MergedInto *int64
	Keywords   []string
	Topics     []int
	Posts      int
	UpdatedAt  time.Time
}

// Issues isu satu run (termasuk tersembunyi; tergabung bila withMerged), urut jumlah post menurun.
func Issues(ctx context.Context, q rowsQ, runID int64, withMerged bool) ([]IssueRow, error) {
	rows, err := q.Query(ctx, `
SELECT i.id, i.judul, i.hidden, i.merged_into,
  COALESCE((SELECT array_agg(k ORDER BY t.topic_id, o) FROM issue_topics it
    JOIN topics t ON t.topic_run_id = it.topic_run_id AND t.topic_id = it.topic_id
    CROSS JOIN LATERAL unnest(t.keywords[1:6]) WITH ORDINALITY AS kw(k, o)
    WHERE it.issue_id = i.id), '{}'),
  COALESCE((SELECT array_agg(it.topic_id ORDER BY it.topic_id) FROM issue_topics it WHERE it.issue_id = i.id), '{}'),
  (SELECT count(*) FROM issue_topics it JOIN post_topics pt
     ON pt.topic_run_id = it.topic_run_id AND pt.topic_id = it.topic_id WHERE it.issue_id = i.id)::int,
  i.updated_at
FROM issues i WHERE i.topic_run_id = $1 AND ($2 OR i.merged_into IS NULL)
ORDER BY 7 DESC, i.id`, runID, withMerged)
	if err != nil {
		return nil, fmt.Errorf("daftar isu run %d: %w", runID, err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (IssueRow, error) {
		var x IssueRow
		var tids []int32
		if err := r.Scan(&x.ID, &x.Judul, &x.Hidden, &x.MergedInto, &x.Keywords, &tids, &x.Posts, &x.UpdatedAt); err != nil {
			return x, err
		}
		for _, t := range tids {
			x.Topics = append(x.Topics, int(t))
		}
		return x, nil
	})
}

// AuditRow satu entri riwayat kurasi.
type AuditRow struct {
	At     time.Time
	User   string
	Action string
	Target string
	Detail map[string]any
}

// History riwayat kurasi isu satu run (audit_log), terbaru dulu.
func History(ctx context.Context, q rowsQ, runID int64, limit int) ([]AuditRow, error) {
	rows, err := q.Query(ctx, `
SELECT a.at, COALESCE(u.username, 'sistem'), a.action, COALESCE(a.target, ''), a.detail
FROM audit_log a LEFT JOIN users u ON u.id = a.user_id
WHERE a.action LIKE 'isu.%' AND (a.target = $3
   OR a.target IN (SELECT 'issue:' || i.id FROM issues i WHERE i.topic_run_id = $1))
ORDER BY a.at DESC, a.id DESC LIMIT $2`, runID, limit, fmt.Sprintf("topic_run:%d", runID))
	if err != nil {
		return nil, fmt.Errorf("riwayat kurasi run %d: %w", runID, err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AuditRow, error) {
		var x AuditRow
		return x, r.Scan(&x.At, &x.User, &x.Action, &x.Target, &x.Detail)
	})
}

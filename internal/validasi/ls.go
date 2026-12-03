package validasi

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	ls "github.com/opini-riset/opini/internal/labelstudio"
	"github.com/opini-riset/opini/internal/retention"
)

// tampilan label baku per task; task lain memakai nilai label apa adanya.
var tampilLabel = map[string]string{"pos": "Positif", "neu": "Netral", "neg": "Negatif"}

// PushStats ringkasan pengiriman batch ke Label Studio.
type PushStats struct {
	ProjectID   int64
	ProjectBaru bool
	Imported    int // tugas baru yang diimpor
	Existing    int // tugas yang sudah ada di proyek (dipetakan ulang, tidak diimpor ganda)
}

// Push mengirim sampel batch ke Label Studio: membuat proyek bila belum ada, lalu mengimpor post yang
// belum punya tugas. Idempoten: sebelum impor, tugas yang sudah ada di proyek dipetakan lewat data.post_pk,
// sehingga Push yang terputus di tengah lalu diulang tidak membuat tugas ganda. overlap = jumlah coder per tugas.
func Push(ctx context.Context, db *pgxpool.Pool, c *ls.Client, batchID string, overlap int) (*PushStats, error) {
	var stats *PushStats
	err := retention.WithLedgerLock(ctx, db, func() error { var err error; stats, err = pushLocked(ctx, db, c, batchID, overlap); return err })
	return stats, err
}
func pushLocked(ctx context.Context, db *pgxpool.Pool, c *ls.Client, batchID string, overlap int) (*PushStats, error) {
	b, err := GetBatch(ctx, db, batchID)
	if err != nil {
		return nil, err
	}
	if overlap < 1 {
		overlap = 2
	}
	st := &PushStats{}
	if b.LSProjectID == nil {
		choices := make([]ls.Choice, 0, len(b.Labels))
		for _, l := range b.Labels {
			choices = append(choices, ls.Choice{Value: l, Display: tampilLabel[l]})
		}
		cfg, err := ls.ChoicesConfig(fmt.Sprintf("Task %s · kodebuku %s · pilih satu label", b.Task, b.Guideline), choices)
		if err != nil {
			return nil, err
		}
		pid, err := c.CreateProject(ctx, ls.Project{
			Title:              "Opini validasi " + b.BatchID,
			Description:        fmt.Sprintf("Batch %s, survei %d, task %s, kodebuku %s. Teks dimasking; tanpa handle.", b.BatchID, b.SurveyID, b.Task, b.Guideline),
			LabelConfig:        cfg,
			MaximumAnnotations: overlap,
		})
		if err != nil {
			return nil, fmt.Errorf("buat proyek Label Studio: %w", err)
		}
		if _, err := db.Exec(ctx, `UPDATE validation_batches SET ls_project_id = $2 WHERE batch_id = $1`, batchID, pid); err != nil {
			return nil, fmt.Errorf("simpan ls_project_id (proyek %d sudah dibuat): %w", pid, err)
		}
		b.LSProjectID = &pid
		st.ProjectBaru = true
	}
	st.ProjectID = *b.LSProjectID

	samples, err := BatchSamples(ctx, db, batchID)
	if err != nil {
		return nil, err
	}
	// Peta tugas yang sudah ada di proyek (termasuk yang belum dianotasi).
	known := map[int64]int64{}
	if !st.ProjectBaru {
		exp, err := c.Export(ctx, st.ProjectID, true)
		if err != nil {
			return nil, fmt.Errorf("baca tugas proyek %d: %w", st.ProjectID, err)
		}
		for _, t := range exp {
			if pk, ok := postPK(t.Data); ok {
				known[pk] = t.ID
			}
		}
	}
	var todo []SampleRow
	var tasks []ls.Task
	setIDs := map[int64]int64{}
	for _, s := range samples {
		if id, ok := known[s.PostPK]; ok {
			setIDs[s.PostPK] = id
			st.Existing++
			continue
		}
		todo = append(todo, s)
		tasks = append(tasks, ls.Task{Data: map[string]any{
			"text":       s.Text,
			"meta":       s.Platform + " · " + langOrUnd(s.Lang),
			"url_public": s.URLPublic,
			"post_pk":    s.PostPK,
			"batch_id":   batchID,
		}})
	}
	ids, err := c.ImportTasks(ctx, st.ProjectID, tasks)
	for i, id := range ids {
		setIDs[todo[i].PostPK] = id
	}
	st.Imported = len(ids)
	if serr := saveTaskIDs(ctx, db, batchID, setIDs); serr != nil {
		return st, serr
	}
	if err != nil {
		return st, err
	}
	if _, err := db.Exec(ctx, `UPDATE validation_batches SET status = 'dikirim' WHERE batch_id = $1 AND status = 'dibuat'`, batchID); err != nil {
		return st, fmt.Errorf("status batch: %w", err)
	}
	return st, nil
}

func langOrUnd(l string) string {
	if l == "" {
		return BahasaTakDikenal
	}
	return l
}

func saveTaskIDs(ctx context.Context, db *pgxpool.Pool, batchID string, m map[int64]int64) error {
	if len(m) == 0 {
		return nil
	}
	pks := make([]int64, 0, len(m))
	tids := make([]int64, 0, len(m))
	for pk, id := range m {
		pks = append(pks, pk)
		tids = append(tids, id)
	}
	_, err := db.Exec(ctx, `
UPDATE validation_samples vs SET ls_task_id = u.tid
FROM unnest($2::bigint[], $3::bigint[]) AS u(pk, tid)
WHERE vs.batch_id = $1 AND vs.post_pk = u.pk`, batchID, pks, tids)
	if err != nil {
		return fmt.Errorf("simpan ls_task_id: %w", err)
	}
	return nil
}

// postPK membaca data.post_pk (JSON number atau string).
func postPK(d map[string]any) (int64, bool) {
	switch v := d["post_pk"].(type) {
	case float64:
		if v == float64(int64(v)) {
			return int64(v), true
		}
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		return n, err == nil
	}
	return 0, false
}

// PullStats ringkasan pengambilan anotasi.
type PullStats struct {
	Tasks          int
	Saved          int     // anotasi disimpan/diperbarui
	Cancelled      int     // dilewati (was_cancelled / skip)
	UnknownCoder   int     // completed_by belum dipetakan ke coders.ls_user_id
	UnknownCoderID []int64 // id pengguna LS yang belum dipetakan (unik)
	BadLabel       int     // label di luar daftar label batch
	ForeignTask    int     // tugas yang post_pk-nya bukan anggota batch
}

// Pull mengekspor anotasi proyek batch dan menyimpannya ke tabel annotations (source='labelstudio').
// Kunci anotasi mencakup batch, post, task, coder, dan peran. Impor ulang memperbarui label bila coder
// mengubah jawabannya. Coder adjudikator → is_adjudicated = true.
func Pull(ctx context.Context, db *pgxpool.Pool, c *ls.Client, batchID string) (*PullStats, error) {
	b, err := GetBatch(ctx, db, batchID)
	if err != nil {
		return nil, err
	}
	if b.LSProjectID == nil {
		return nil, fmt.Errorf("batch %s belum dikirim ke Label Studio (jalankan validasi kirim)", batchID)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var pid int64
	if err := tx.QueryRow(ctx, `SELECT ls_project_id FROM validation_batches WHERE batch_id=$1 FOR UPDATE`, batchID).Scan(&pid); err != nil {
		return nil, err
	}
	exp, err := c.Export(ctx, pid, true)
	if err != nil {
		return nil, fmt.Errorf("ekspor proyek %d: %w", *b.LSProjectID, err)
	}
	if exp == nil {
		return nil, fmt.Errorf("ekspor proyek %d tidak memuat daftar tugas", pid)
	}
	// anggota batch
	members := map[int64]bool{}
	rows, err := tx.Query(ctx, `SELECT DISTINCT post_pk FROM validation_samples WHERE batch_id = $1`, batchID)
	if err != nil {
		return nil, fmt.Errorf("anggota batch: %w", err)
	}
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan anggota: %w", err)
		}
		members[pk] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca anggota: %w", err)
	}
	// coder: ls_user_id → (user_id, adjudikator)
	type coderRef struct {
		userID int64
		adj    bool
	}
	coders := map[int64]coderRef{}
	crow, err := tx.Query(ctx, `SELECT ls_user_id, user_id, peran FROM coders WHERE ls_user_id IS NOT NULL AND aktif`)
	if err != nil {
		return nil, fmt.Errorf("muat coder: %w", err)
	}
	for crow.Next() {
		var lsID, uid int64
		var peran string
		if err := crow.Scan(&lsID, &uid, &peran); err != nil {
			crow.Close()
			return nil, fmt.Errorf("scan coder: %w", err)
		}
		coders[lsID] = coderRef{uid, peran == "adjudikator"}
	}
	crow.Close()
	if err := crow.Err(); err != nil {
		return nil, fmt.Errorf("baca coder: %w", err)
	}

	st := &PullStats{Tasks: len(exp)}
	unknown := map[int64]bool{}
	batch := &pgx.Batch{}
	activeIDs := []int64{}
	for _, t := range exp {
		pk, ok := postPK(t.Data)
		if !ok || !members[pk] {
			st.ForeignTask++
			continue
		}
		for _, a := range t.Annotations {
			label := choiceOf(a)
			if a.WasCancelled || label == "" {
				st.Cancelled++
				continue
			}
			if !slices.Contains(b.Labels, label) {
				st.BadLabel++
				continue
			}
			cr, ok := coders[a.CompletedBy.ID]
			if !ok {
				st.UnknownCoder++
				unknown[a.CompletedBy.ID] = true
				continue
			}
			// Satu anotasi LS = satu baris: bila kunci baris berubah (peran coder diganti coder<->adjudikator
			// atau ls_user_id dipetakan ulang), hapus baris lama ber-ls_annotation_id sama agar indeks unik
			// annotations_ls_idx tidak menggagalkan seluruh pull.
			batch.Queue(`
DELETE FROM annotations WHERE ls_annotation_id = $1
  AND (post_pk, task, coder_id, is_adjudicated) IS DISTINCT FROM ($2::bigint, $3::text, $4::bigint, $5::boolean)`,
				a.ID, pk, b.Task, cr.userID, cr.adj)
			batch.Queue(`
INSERT INTO annotations (post_pk, task, coder_id, label, guideline_versi, is_adjudicated, batch_id, source,
                         ls_annotation_id, lead_time_s, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'labelstudio', $8, $9, coalesce($10, now()), now())
ON CONFLICT (batch_id, post_pk, task, coder_id, is_adjudicated) DO UPDATE SET
  label = EXCLUDED.label, guideline_versi = EXCLUDED.guideline_versi, batch_id = EXCLUDED.batch_id,
  source = 'labelstudio', ls_annotation_id = EXCLUDED.ls_annotation_id, lead_time_s = EXCLUDED.lead_time_s,
  updated_at = now()`,
				pk, b.Task, cr.userID, label, b.Guideline, cr.adj, batchID, a.ID, float32(a.LeadTime), nullTime(a))
			activeIDs = append(activeIDs, a.ID)
			st.Saved++
		}
	}
	for id := range unknown {
		st.UnknownCoderID = append(st.UnknownCoderID, id)
	}
	slices.Sort(st.UnknownCoderID)
	// Rekonsiliasi hanya baris Label Studio milik batch dari ekspor lengkap yang berhasil.
	batch.Queue(`DELETE FROM annotations WHERE batch_id=$1 AND source='labelstudio'
		AND NOT (ls_annotation_id = ANY($2::bigint[]))`, batchID, activeIDs)
	batch.Queue(`UPDATE validation_batches SET status=CASE WHEN $2>0 THEN 'beranotasi' ELSE 'dikirim' END
		WHERE batch_id=$1 AND status <> 'selesai'`, batchID, st.Saved)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return st, fmt.Errorf("sinkronisasi anotasi: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return st, err
	}
	return st, nil
}

func nullTime(a ls.Annotation) any {
	if a.CreatedAt.IsZero() {
		return nil
	}
	return a.CreatedAt
}

// choiceOf label pilihan pertama dari hasil Choices bernama ls.FieldLabel.
func choiceOf(a ls.Annotation) string {
	for _, r := range a.Result {
		if r.Type != "choices" || (r.FromName != "" && r.FromName != ls.FieldLabel) {
			continue
		}
		if ch := r.Choices(); len(ch) > 0 {
			return strings.TrimSpace(ch[0])
		}
	}
	return ""
}

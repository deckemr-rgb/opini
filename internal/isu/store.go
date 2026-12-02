package isu

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"github.com/opini-riset/opini/internal/pseudo"
)

// MaxSample batas sampel fit BERTopic (PROMPT M4: ≤ 200 ribu).
const MaxSample = 200_000

// ErrNoEmbeddings belum ada embedding e5 (M3) untuk cakupan yang diminta.
var ErrNoEmbeddings = errors.New("isu: belum ada embedding e5 untuk cakupan ini (jalankan pengayaan M3 dulu)")

// ExportOpts parameter ekspor sampel untuk ml/bertopic_fit.py.
type ExportOpts struct {
	SurveyID *int64 // nil = semua post (run global, dipakai halaman Pencarian)
	ModelID  string // "" = model_id embedding terbanyak
	Seed     int64
	Max      int // ≤ MaxSample
}

// rowsQ antarmuka kueri minimal (pool atau tx).
type rowsQ interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// PickModel model_id embedding dengan baris terbanyak (seri → urutan nama).
func PickModel(ctx context.Context, q rowsQ) (string, error) {
	var m string
	err := q.QueryRow(ctx, `SELECT model_id FROM embeddings GROUP BY model_id ORDER BY count(*) DESC, model_id LIMIT 1`).Scan(&m)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoEmbeddings
	}
	if err != nil {
		return "", fmt.Errorf("pilih model embedding: %w", err)
	}
	return m, nil
}

// exportLine satu baris masukan bertopic_fit.py.
type exportLine struct {
	PostPK int64     `json:"post_pk"`
	Text   string    `json:"text"`
	Vec    []float32 `json:"vec"`
}

// ExportSample menulis sampel deterministik (urut md5(post_pk:seed), maks opt.Max) ke w sebagai JSONL.
// Teks dimasking (NIK/telepon/email/NPWP) sebelum keluar dari DB. Mengembalikan jumlah baris & model.
func ExportSample(ctx context.Context, db rowsQ, w io.Writer, opt ExportOpts) (int, string, error) {
	if opt.Max <= 0 || opt.Max > MaxSample {
		opt.Max = MaxSample
	}
	model := opt.ModelID
	if model == "" {
		m, err := PickModel(ctx, db)
		if err != nil {
			return 0, "", err
		}
		model = m
	}
	rows, err := db.Query(ctx, `
SELECT p.post_pk, left(btrim(COALESCE(p.title, '') || ' ' || p.text_norm), 2000), e.vec
FROM embeddings e JOIN posts p ON p.post_pk = e.post_pk
WHERE e.model_id = $1
  AND ($2::bigint IS NULL OR EXISTS (SELECT 1 FROM survey_posts sp WHERE sp.survey_id = $2 AND sp.post_pk = p.post_pk
                                      AND sp.inclusion_status <> 'dikecualikan'))
ORDER BY md5(p.post_pk::text || ':' || $3::text), p.post_pk
LIMIT $4`, model, opt.SurveyID, strconv.FormatInt(opt.Seed, 10), opt.Max)
	if err != nil {
		return 0, model, fmt.Errorf("kueri sampel: %w", err)
	}
	defer rows.Close()
	bw := bufio.NewWriterSize(w, 1<<16)
	enc := json.NewEncoder(bw)
	n := 0
	for rows.Next() {
		var l exportLine
		var hv pgvector.HalfVector
		if err := rows.Scan(&l.PostPK, &l.Text, &hv); err != nil {
			return n, model, fmt.Errorf("scan sampel: %w", err)
		}
		l.Text = pseudo.Mask(l.Text)
		l.Vec = hv.Slice()
		if err := enc.Encode(l); err != nil {
			return n, model, fmt.Errorf("tulis sampel: %w", err)
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return n, model, fmt.Errorf("baca sampel: %w", err)
	}
	if n == 0 {
		return 0, model, ErrNoEmbeddings
	}
	if err := bw.Flush(); err != nil {
		return n, model, fmt.Errorf("flush sampel: %w", err)
	}
	return n, model, nil
}

// ---------- impor hasil fit ----------

// FitMeta baris "meta" keluaran bertopic_fit.py.
type FitMeta struct {
	Seed     int64           `json:"seed"`
	SampleN  int             `json:"sample_n"`
	InputN   int             `json:"input_n"`
	Params   json.RawMessage `json:"params"`
	Versions json.RawMessage `json:"versions"`
}

// FitTopic baris "topic".
type FitTopic struct {
	TopicID  int       `json:"topic_id"`
	Label    string    `json:"label"`
	Keywords []string  `json:"keywords"`
	Size     int       `json:"size"`
	Centroid []float32 `json:"centroid"`
	MinSim   float32   `json:"min_similarity"`
}

// FitAssign baris "assign".
type FitAssign struct {
	PostPK     int64   `json:"post_pk"`
	TopicID    int     `json:"topic_id"`
	Similarity float32 `json:"similarity"`
}

// FitOutput keluaran lengkap bertopic_fit.py.
type FitOutput struct {
	Meta    FitMeta
	Topics  []FitTopic
	Assigns []FitAssign
}

// ParseFit membaca JSONL keluaran bertopic_fit.py dan memvalidasinya (meta + done wajib ada).
func ParseFit(r io.Reader, dim int) (*FitOutput, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	out := &FitOutput{}
	var haveMeta, done bool
	seen := map[int]bool{}
	line := 0
	for sc.Scan() {
		line++
		b := sc.Bytes()
		if len(strings.TrimSpace(string(b))) == 0 {
			continue
		}
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(b, &head); err != nil {
			return nil, fmt.Errorf("baris %d: JSON tidak valid: %w", line, err)
		}
		if done {
			return nil, fmt.Errorf("baris %d: data setelah done", line)
		}
		switch head.Type {
		case "meta":
			if err := json.Unmarshal(b, &out.Meta); err != nil {
				return nil, fmt.Errorf("baris %d meta: %w", line, err)
			}
			haveMeta = true
		case "topic":
			var t FitTopic
			if err := json.Unmarshal(b, &t); err != nil {
				return nil, fmt.Errorf("baris %d topic: %w", line, err)
			}
			if t.TopicID < 0 || seen[t.TopicID] {
				return nil, fmt.Errorf("baris %d: topic_id %d tidak valid/ganda", line, t.TopicID)
			}
			if len(t.Centroid) != dim {
				return nil, fmt.Errorf("baris %d: centroid %d dimensi, harus %d", line, len(t.Centroid), dim)
			}
			seen[t.TopicID] = true
			out.Topics = append(out.Topics, t)
		case "assign":
			var a FitAssign
			if err := json.Unmarshal(b, &a); err != nil {
				return nil, fmt.Errorf("baris %d assign: %w", line, err)
			}
			out.Assigns = append(out.Assigns, a)
		case "done":
			done = true
		default:
			return nil, fmt.Errorf("baris %d: tipe %q tidak dikenal", line, head.Type)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("baca keluaran fit: %w", err)
	}
	if !haveMeta || !done {
		return nil, errors.New("keluaran fit tidak lengkap (meta/done tidak ada)")
	}
	if len(out.Topics) == 0 {
		return nil, errors.New("fit tidak menghasilkan topik (coba sampel lebih besar atau --min-topic-size lebih kecil)")
	}
	for _, a := range out.Assigns {
		if a.TopicID != Outlier && !seen[a.TopicID] {
			return nil, fmt.Errorf("assign post %d ke topik %d yang tidak ada", a.PostPK, a.TopicID)
		}
	}
	return out, nil
}

// ImportOpts parameter impor run topik.
type ImportOpts struct {
	SurveyID *int64
	ModelID  string
	Actor    *int64 // users.id (nil = CLI tanpa pengguna)
	Activate bool   // jadikan run aktif untuk cakupannya (run aktif lama → arsip)
}

// ImportFit menyimpan hasil fit: topic_runs + topics + satu isu per topik + post_topics sampel, dalam
// satu transaksi, dan mencatat audit_log 'isu.fit_impor'.
func ImportFit(ctx context.Context, pool *pgxpool.Pool, fo *FitOutput, opt ImportOpts) (int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("mulai transaksi impor: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	params := map[string]any{}
	if len(fo.Meta.Params) > 0 {
		if err := json.Unmarshal(fo.Meta.Params, &params); err != nil {
			return 0, fmt.Errorf("params meta: %w", err)
		}
	}
	params["input_n"] = fo.Meta.InputN
	versions := fo.Meta.Versions
	if len(versions) == 0 {
		versions = json.RawMessage(`{}`)
	}
	var runID int64
	if err := tx.QueryRow(ctx, `
INSERT INTO topic_runs (survey_id, params, seed, sample_n, assign_method, model_id, status, tool_versions, created_by)
VALUES ($1, $2, $3, $4, $5, $6, 'arsip', $7, $8) RETURNING id`,
		opt.SurveyID, params, fo.Meta.Seed, fo.Meta.SampleN, AssignMethod, opt.ModelID, versions, opt.Actor).Scan(&runID); err != nil {
		return 0, fmt.Errorf("simpan topic_runs: %w", err)
	}
	for _, t := range fo.Topics {
		label := strings.TrimSpace(t.Label)
		if label == "" {
			label = fmt.Sprintf("Topik %d", t.TopicID)
		}
		kw := t.Keywords
		if kw == nil {
			kw = []string{}
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO topics (topic_run_id, topic_id, label, keywords, centroid, size, min_similarity) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			runID, t.TopicID, label, kw, pgvector.NewHalfVector(t.Centroid), t.Size, t.MinSim); err != nil {
			return 0, fmt.Errorf("simpan topik %d: %w", t.TopicID, err)
		}
		var issueID int64
		if err := tx.QueryRow(ctx, `
INSERT INTO issues (survey_id, judul, topic_run_id) VALUES ($1, $2, $3) RETURNING id`,
			opt.SurveyID, label, runID).Scan(&issueID); err != nil {
			return 0, fmt.Errorf("simpan isu topik %d: %w", t.TopicID, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO issue_topics (issue_id, topic_run_id, topic_id) VALUES ($1,$2,$3)`,
			issueID, runID, t.TopicID); err != nil {
			return 0, fmt.Errorf("simpan issue_topics %d: %w", t.TopicID, err)
		}
	}
	if len(fo.Assigns) > 0 {
		// hanya post yang masih ada (post bisa terhapus di antara ekspor dan impor)
		pks := make([]int64, len(fo.Assigns))
		tids := make([]int32, len(fo.Assigns))
		sims := make([]float32, len(fo.Assigns))
		for i, a := range fo.Assigns {
			pks[i], tids[i], sims[i] = a.PostPK, int32(a.TopicID), a.Similarity
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO post_topics (post_pk, topic_run_id, topic_id, similarity)
SELECT u.pk, $1, u.tid, u.sim FROM unnest($2::bigint[], $3::int[], $4::real[]) AS u(pk, tid, sim)
JOIN posts p ON p.post_pk = u.pk
ON CONFLICT (post_pk, topic_run_id) DO NOTHING`, runID, pks, tids, sims); err != nil {
			return 0, fmt.Errorf("simpan post_topics sampel: %w", err)
		}
	}
	if opt.Activate {
		if err := activate(ctx, tx, runID, opt.SurveyID); err != nil {
			return 0, err
		}
	}
	if err := audit(ctx, tx, opt.Actor, "isu.fit_impor", fmt.Sprintf("topic_run:%d", runID), map[string]any{
		"topik": len(fo.Topics), "sampel": fo.Meta.SampleN, "seed": fo.Meta.Seed, "model": opt.ModelID, "aktif": opt.Activate,
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit impor: %w", err)
	}
	return runID, nil
}

func activate(ctx context.Context, tx pgx.Tx, runID int64, surveyID *int64) error {
	if _, err := tx.Exec(ctx, `UPDATE topic_runs SET status = 'arsip'
WHERE status = 'aktif' AND COALESCE(survey_id, 0) = COALESCE($1::bigint, 0) AND id <> $2`, surveyID, runID); err != nil {
		return fmt.Errorf("arsipkan run lama: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE topic_runs SET status = 'aktif' WHERE id = $1`, runID); err != nil {
		return fmt.Errorf("aktifkan run %d: %w", runID, err)
	}
	return nil
}

// Activate menjadikan run aktif untuk cakupannya (audit 'isu.run_aktif').
func Activate(ctx context.Context, pool *pgxpool.Pool, actor *int64, runID int64) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("mulai transaksi: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var sid *int64
	if err := tx.QueryRow(ctx, `SELECT survey_id FROM topic_runs WHERE id = $1 FOR UPDATE`, runID).Scan(&sid); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("baca run %d: %w", runID, err)
	}
	if err := activate(ctx, tx, runID, sid); err != nil {
		return err
	}
	if err := audit(ctx, tx, actor, "isu.run_aktif", fmt.Sprintf("topic_run:%d", runID), map[string]any{}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// audit menulis satu baris audit_log di transaksi yang sama dengan perubahannya.
func audit(ctx context.Context, tx pgx.Tx, actor *int64, action, target string, detail map[string]any) error {
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log (user_id, action, target, detail) VALUES ($1, $2, $3, $4)`,
		actor, action, target, detail); err != nil {
		return fmt.Errorf("audit_log %s: %w", action, err)
	}
	return nil
}

package validasi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/pseudo"
)

// ErrBatchAda batch dengan id yang sama sudah ada (batch tidak pernah ditimpa: sampel = bukti metodologi).
var ErrBatchAda = errors.New("batch validasi sudah ada")

// ErrBatchTakAda batch tidak ditemukan.
var ErrBatchTakAda = errors.New("batch validasi tidak ditemukan")

var reBatchID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// LoadFrame memuat kerangka sampel survei: post survei berstatus 'masuk' yang punya teks, dengan kanal,
// bahasa, dan kelas = label model terbaru untuk task (opsional dibatasi model_id).
func LoadFrame(ctx context.Context, db *pgxpool.Pool, surveyID int64, task, modelID string) ([]Unit, error) {
	rows, err := db.Query(ctx, `
SELECT p.post_pk, p.platform, coalesce(p.lang, ''), coalesce(l.label, '')
FROM survey_posts sp
JOIN posts p ON p.post_pk = sp.post_pk
LEFT JOIN LATERAL (
  SELECT label FROM labels
  WHERE post_pk = p.post_pk AND task = $2 AND ($3 = '' OR model_id = $3)
  ORDER BY created_at DESC, model_version DESC
  LIMIT 1) l ON true
WHERE sp.survey_id = $1 AND sp.inclusion_status = 'masuk'
  AND (p.text <> '' OR coalesce(p.title, '') <> '')`, surveyID, task, modelID)
	if err != nil {
		return nil, fmt.Errorf("muat kerangka survei %d: %w", surveyID, err)
	}
	defer rows.Close()
	var out []Unit
	for rows.Next() {
		var u Unit
		if err := rows.Scan(&u.PostPK, &u.Channel, &u.Lang, &u.Class); err != nil {
			return nil, fmt.Errorf("scan kerangka: %w", err)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca kerangka: %w", err)
	}
	return out, nil
}

// BatchSpec permintaan pembuatan batch validasi.
type BatchSpec struct {
	BatchID   string
	SurveyID  int64
	Task      string // mis. "sentiment"
	ModelID   string // kosong = label terbaru dari model mana pun
	Guideline string // versi kodebuku, mis. "v1"
	Labels    []string
	CreatedBy *int64
	Design    Design
}

// batchDoc isi kolom validation_batches.design.
type batchDoc struct {
	Design
	Labels   []string      `json:"labels"`
	FrameN   int           `json:"frame_n"`
	AcakN    int           `json:"acak_n"`
	AcakProb float64       `json:"acak_prob"`
	Strata   []StratumInfo `json:"strata"`
}

// CreateBatch memuat kerangka, menarik sampel, dan menyimpan batch + validation_samples dalam satu transaksi.
func CreateBatch(ctx context.Context, db *pgxpool.Pool, spec BatchSpec) (*Result, error) {
	if !reBatchID.MatchString(spec.BatchID) {
		return nil, fmt.Errorf("batch id tidak sah %q (huruf/angka/._-, ≤ 64)", spec.BatchID)
	}
	if strings.TrimSpace(spec.Task) == "" {
		return nil, errors.New("task wajib")
	}
	if len(spec.Labels) < 2 {
		return nil, errors.New("butuh ≥ 2 label untuk anotasi")
	}
	if spec.Guideline == "" {
		spec.Guideline = "v1"
	}
	if err := spec.Design.Validate(); err != nil {
		return nil, err
	}
	var exists bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM validation_batches WHERE batch_id = $1)`, spec.BatchID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("cek batch: %w", err)
	}
	if exists {
		return nil, fmt.Errorf("%w: %s", ErrBatchAda, spec.BatchID)
	}
	units, err := LoadFrame(ctx, db, spec.SurveyID, spec.Task, spec.ModelID)
	if err != nil {
		return nil, err
	}
	if len(units) == 0 {
		return nil, fmt.Errorf("survei %d tidak punya post 'masuk' berteks untuk disampel", spec.SurveyID)
	}
	res, err := Draw(units, spec.Design)
	if err != nil {
		return nil, err
	}
	doc, err := json.Marshal(batchDoc{Design: spec.Design, Labels: spec.Labels, FrameN: res.FrameN, AcakN: res.AcakN,
		AcakProb: res.AcakProb, Strata: res.Strata})
	if err != nil {
		return nil, fmt.Errorf("encode desain: %w", err)
	}
	var model *string
	if spec.ModelID != "" {
		model = &spec.ModelID
	}
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
INSERT INTO validation_batches (batch_id, survey_id, task, model_id, seed, design, frame_n, guideline_versi, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			spec.BatchID, spec.SurveyID, spec.Task, model, int64(spec.Design.Seed), doc, res.FrameN, spec.Guideline, spec.CreatedBy); err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return fmt.Errorf("%w: %s", ErrBatchAda, spec.BatchID)
			}
			return fmt.Errorf("simpan batch: %w", err)
		}
		rows := make([][]any, len(res.Picks))
		for i, p := range res.Picks {
			rows[i] = []any{spec.BatchID, p.PostPK, p.Stratum, p.InclusionProb, p.Tujuan}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"validation_samples"},
			[]string{"batch_id", "post_pk", "stratum", "inclusion_prob", "tujuan"}, pgx.CopyFromRows(rows)); err != nil {
			return fmt.Errorf("simpan sampel: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// Batch metadata batch validasi.
type Batch struct {
	BatchID     string
	SurveyID    int64
	Task        string
	Guideline   string
	Labels      []string
	LSProjectID *int64
	Status      string
	FrameN      int
	Strata      []StratumInfo
}

// GetBatch membaca batch.
func GetBatch(ctx context.Context, db *pgxpool.Pool, batchID string) (*Batch, error) {
	var b Batch
	var doc []byte
	var survey *int64
	err := db.QueryRow(ctx, `SELECT batch_id, survey_id, task, guideline_versi, ls_project_id, status, frame_n, design
FROM validation_batches WHERE batch_id = $1`, batchID).Scan(&b.BatchID, &survey, &b.Task, &b.Guideline, &b.LSProjectID, &b.Status, &b.FrameN, &doc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", ErrBatchTakAda, batchID)
	}
	if err != nil {
		return nil, fmt.Errorf("baca batch %s: %w", batchID, err)
	}
	if survey != nil {
		b.SurveyID = *survey
	}
	var d batchDoc
	if err := json.Unmarshal(doc, &d); err != nil {
		return nil, fmt.Errorf("decode desain batch %s: %w", batchID, err)
	}
	b.Labels, b.Strata = d.Labels, d.Strata
	return &b, nil
}

// SampleRow satu post unik di batch (prevalensi dan strata digabung: satu tugas anotasi per post).
type SampleRow struct {
	PostPK    int64
	Platform  string
	Lang      string
	Text      string // sudah dimasking + dipotong
	URLPublic string
	Tujuan    []string
	LSTaskID  *int64
}

// maxTeks batas rune teks yang dikirim ke coder (artikel panjang dipotong).
const maxTeks = 4000

var reMention = regexp.MustCompile(`(^|[^\w@])@[A-Za-z0-9_.]{2,40}`)

// TeksCoder menyiapkan teks untuk coder: masking PII (NIK/telepon/email/NPWP), @mention → @[akun]
// (coder tidak melihat handle — PROMPT §2.6), lalu dipotong maxTeks rune.
func TeksCoder(title, text string) string {
	s := strings.TrimSpace(text)
	if t := strings.TrimSpace(title); t != "" && !strings.HasPrefix(s, t) {
		s = t + "\n\n" + s
	}
	s = pseudo.Mask(s)
	s = reMention.ReplaceAllString(s, "${1}@[akun]")
	if utf8.RuneCountInString(s) > maxTeks {
		r := []rune(s)
		s = string(r[:maxTeks]) + " …"
	}
	return s
}

// BatchSamples daftar post unik batch beserta teks siap-coder, urut post_pk.
func BatchSamples(ctx context.Context, db *pgxpool.Pool, batchID string) ([]SampleRow, error) {
	rows, err := db.Query(ctx, `
SELECT p.post_pk, p.platform, coalesce(p.lang, ''), coalesce(p.title, ''), p.text, p.url_public,
       array_agg(DISTINCT vs.tujuan ORDER BY vs.tujuan), max(vs.ls_task_id)
FROM validation_samples vs JOIN posts p ON p.post_pk = vs.post_pk
WHERE vs.batch_id = $1
GROUP BY p.post_pk
ORDER BY p.post_pk`, batchID)
	if err != nil {
		return nil, fmt.Errorf("muat sampel batch %s: %w", batchID, err)
	}
	defer rows.Close()
	var out []SampleRow
	for rows.Next() {
		var r SampleRow
		var title, text string
		if err := rows.Scan(&r.PostPK, &r.Platform, &r.Lang, &title, &text, &r.URLPublic, &r.Tujuan, &r.LSTaskID); err != nil {
			return nil, fmt.Errorf("scan sampel: %w", err)
		}
		r.Text = TeksCoder(title, text)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca sampel: %w", err)
	}
	return out, nil
}

// Coder satu coder terdaftar.
type Coder struct {
	UserID   int64
	Username string
	Peran    string // coder | adjudikator
	LSUserID *int64
	Aktif    bool
}

// UpsertCoder mendaftarkan/memperbarui pengguna sebagai coder (peran coder|adjudikator) dan memetakannya ke
// id pengguna Label Studio lokal (boleh nil bila belum dibuat).
func UpsertCoder(ctx context.Context, db *pgxpool.Pool, username, peran string, lsUserID *int64) (*Coder, error) {
	if peran != "coder" && peran != "adjudikator" {
		return nil, fmt.Errorf("peran tidak sah %q (coder|adjudikator)", peran)
	}
	var c Coder
	err := db.QueryRow(ctx, `
INSERT INTO coders (user_id, peran, ls_user_id)
SELECT id, $2, $3 FROM users WHERE username = $1 AND NOT disabled
ON CONFLICT (user_id) DO UPDATE SET peran = EXCLUDED.peran, ls_user_id = EXCLUDED.ls_user_id, aktif = true
RETURNING user_id, peran, ls_user_id, aktif`, username, peran, lsUserID).Scan(&c.UserID, &c.Peran, &c.LSUserID, &c.Aktif)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("pengguna %q tidak ada atau nonaktif", username)
	}
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return nil, fmt.Errorf("ls_user_id %v sudah dipetakan ke coder lain", *lsUserID)
		}
		return nil, fmt.Errorf("simpan coder: %w", err)
	}
	c.Username = username
	return &c, nil
}

// ListCoders daftar coder.
func ListCoders(ctx context.Context, db *pgxpool.Pool) ([]Coder, error) {
	rows, err := db.Query(ctx, `SELECT c.user_id, u.username, c.peran, c.ls_user_id, c.aktif
FROM coders c JOIN users u ON u.id = c.user_id ORDER BY u.username`)
	if err != nil {
		return nil, fmt.Errorf("daftar coder: %w", err)
	}
	defer rows.Close()
	var out []Coder
	for rows.Next() {
		var c Coder
		if err := rows.Scan(&c.UserID, &c.Username, &c.Peran, &c.LSUserID, &c.Aktif); err != nil {
			return nil, fmt.Errorf("scan coder: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

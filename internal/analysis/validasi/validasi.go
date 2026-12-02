// Package validasi menghitung ringkasan validasi akademik sebuah scope (sesi pencarian atau survei)
// dari tabel annotations + labels: α Krippendorff antar-coder, macro-F1 model per kanal/bahasa,
// proporsi sentimen terkoreksi ACC + CI bootstrap per penulis, dan status gerbang publikasi.
// Analisis hanya memakai author_hash scope (ADR-001), tidak pernah author_pk.
package validasi

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/opini-riset/opini/internal/analysis"
)

// Querier subset pgxpool.Pool / pgx.Tx yang dipakai.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Scope sesi pencarian (SessionID uuid) atau survei (SurveyID > 0). Tepat satu terisi.
type Scope struct {
	SessionID string
	SurveyID  int64
}

// scopeID kunci survey_authors.scope_id.
func (s Scope) scopeID() string {
	if s.SurveyID > 0 {
		return "survey:" + strconv.FormatInt(s.SurveyID, 10)
	}
	return "session:" + s.SessionID
}

// cte himpunan post scope sebagai CTE "sp" dengan parameter $1 (teks).
func (s Scope) cte() (string, any) {
	if s.SurveyID > 0 {
		return `sp AS (SELECT post_pk FROM survey_posts WHERE survey_id = $1::bigint AND inclusion_status = 'masuk')`, s.SurveyID
	}
	return `sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
  WHERE cr.search_session_id = $1::uuid)`, s.SessionID
}

// KelasSentimen urutan kelas sentimen (juga urutan ordinal neg < neu < pos).
var KelasSentimen = []string{"neg", "neu", "pos"}

// NormSentimen menyeragamkan label sentimen model/coder ke neg|neu|pos ("" bila di luar kelas).
// Sama dengan pemetaan kartu/statistik pencarian.
func NormSentimen(label string) string {
	l := strings.ToLower(strings.TrimSpace(label))
	switch {
	case strings.HasPrefix(l, "pos"):
		return "pos"
	case strings.HasPrefix(l, "neg"):
		return "neg"
	case strings.HasPrefix(l, "neu"), strings.HasPrefix(l, "net"):
		return "neu"
	}
	return ""
}

// Opsi parameter perhitungan.
type Opsi struct {
	Task     string  // "" → sentiment
	B        int     // replikasi bootstrap; 0 → analysis.DefaultB; <0 → tanpa CI
	Seed     uint64  // 0 → analysis.DefaultSeed
	F1Target float64 // 0 → analysis.F1TargetBaku
}

// Ringkasan hasil validasi scope.
type Ringkasan struct {
	Task       string
	Kelas      []string
	Annotated  int // post beranotasi (task)
	Coders     int // coder unik
	Gold       int // post dengan label emas (adjudikasi atau mayoritas tunggal)
	Alpha      float64
	AlphaUnits int
	AlphaLevel string
	Eval       []analysis.GroupEval // F1 per kanal/bahasa ("*" = semua)
	MacroF1    float64              // kelompok */* (NaN bila tidak ada pasangan)
	Prev       *analysis.Prevalence // nil bila koreksi belum dapat dihitung
	PrevErr    string
	Gate       analysis.GateResult
}

// Hitung menyusun Ringkasan. Bila belum ada anotasi sama sekali untuk task itu, kembali cepat dengan
// status "belum" (satu kueri EXISTS) — aman dipanggil setiap render halaman.
func Hitung(ctx context.Context, db Querier, sc Scope, o Opsi) (Ringkasan, error) {
	if o.Task == "" {
		o.Task = "sentiment"
	}
	if o.B == 0 {
		o.B = analysis.DefaultB
	}
	if o.B < 0 {
		o.B = 0
	}
	if o.Seed == 0 {
		o.Seed = analysis.DefaultSeed
	}
	r := Ringkasan{Task: o.Task, Kelas: KelasSentimen, Alpha: math.NaN(), MacroF1: math.NaN(), AlphaLevel: analysis.Nominal.String()}
	cte, arg := sc.cte()
	survey := "(SELECT promoted_survey_id FROM search_sessions WHERE id = $1::uuid)"
	if sc.SurveyID > 0 {
		survey = "$1::bigint"
	}
	// Baris manual lama bersifat global. Anotasi batch hanya berlaku pada survei pemilik.
	// Gunakan satu suara terbaru per coder bila post yang sama disampel berulang.
	scopeAnnotations := cte + `, scoped_annotations AS (
 SELECT DISTINCT ON (a.post_pk, a.coder_id, a.is_adjudicated) a.*
 FROM annotations a JOIN sp USING (post_pk)
 LEFT JOIN validation_batches b ON b.batch_id = a.batch_id
 WHERE a.task = $2 AND (a.batch_id IS NULL OR b.survey_id = ` + survey + `)
 ORDER BY a.post_pk, a.coder_id, a.is_adjudicated, a.updated_at DESC, a.batch_id NULLS LAST)`
	// Cek cepat per scope (bukan global): anotasi di sesi/survei lain tidak memicu perhitungan
	// penuh + bootstrap di setiap render halaman scope yang belum dianotasi.
	var ada bool
	if err := db.QueryRow(ctx, `WITH `+cte+`
SELECT EXISTS (SELECT 1 FROM annotations a JOIN sp USING (post_pk) LEFT JOIN validation_batches b USING (batch_id) WHERE a.task = $2 AND (a.batch_id IS NULL OR b.survey_id = `+survey+`))`, arg, o.Task).Scan(&ada); err != nil {
		return r, fmt.Errorf("cek anotasi: %w", err)
	}
	if !ada {
		r.Gate = analysis.Gate(analysis.GateInput{Alpha: math.NaN(), MacroF1: math.NaN()})
		return r, nil
	}
	// anotasi + prediksi model terbaru + kanal/bahasa + author_hash scope
	rows, err := db.Query(ctx, `WITH `+scopeAnnotations+`,
lab AS (SELECT DISTINCT ON (l.post_pk) l.post_pk, l.label FROM labels l JOIN sp USING (post_pk)
        WHERE l.task = $2 ORDER BY l.post_pk, l.created_at DESC)
SELECT a.post_pk, a.coder_id, a.label, a.is_adjudicated, p.platform, COALESCE(p.lang, ''),
  COALESCE(encode(sa.author_hash, 'hex'), ''), COALESCE(lab.label, ''),
  EXISTS (SELECT 1 FROM validation_samples vs JOIN validation_batches vb USING (batch_id)
          WHERE vs.post_pk = a.post_pk AND vb.task = $2 AND vs.tujuan = 'prevalensi' AND vb.survey_id = `+survey+`)
FROM scoped_annotations a JOIN posts p ON p.post_pk = a.post_pk
LEFT JOIN lab ON lab.post_pk = a.post_pk
LEFT JOIN survey_authors sa ON sa.scope_id = $3 AND sa.author_pk = p.author_pk
WHERE a.task = $2
ORDER BY a.post_pk, a.coder_id`, arg, o.Task, sc.scopeID())
	if err != nil {
		return r, fmt.Errorf("kueri anotasi: %w", err)
	}
	type postAnn struct {
		ch, lang, author, pred string
		coders                 []string // label non-adjudikasi
		adj                    string
		random                 bool
	}
	posts := map[int64]*postAnn{}
	var order []int64
	coders := map[int64]bool{}
	for rows.Next() {
		var pk, coder int64
		var label, ch, lang, author, pred string
		var adj, random bool
		if err := rows.Scan(&pk, &coder, &label, &adj, &ch, &lang, &author, &pred, &random); err != nil {
			rows.Close()
			return r, fmt.Errorf("scan anotasi: %w", err)
		}
		pa := posts[pk]
		if pa == nil {
			pa = &postAnn{ch: ch, lang: lang, author: author, pred: NormSentimen(pred), random: random}
			posts[pk] = pa
			order = append(order, pk)
		}
		l := NormSentimen(label)
		if l == "" {
			continue
		}
		if adj {
			pa.adj = l
		} else {
			pa.coders = append(pa.coders, l)
			coders[coder] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return r, fmt.Errorf("baris anotasi: %w", err)
	}
	r.Annotated, r.Coders = len(order), len(coders)

	// α: unit = post, nilai = label coder non-adjudikasi
	units := make([][]string, 0, len(order))
	for _, pk := range order {
		units = append(units, posts[pk].coders)
	}
	if a, err := analysis.KrippendorffAlpha(units, analysis.Nominal, KelasSentimen); err == nil {
		r.Alpha, r.AlphaUnits = a.Alpha, a.Units
	} else {
		r.AlphaUnits = a.Units
	}

	// label emas + pasangan evaluasi
	var pairs []analysis.Pair
	var val []analysis.ValItem
	perStratum := map[string]int{}
	for _, pk := range order {
		pa := posts[pk]
		g := pa.adj
		if g == "" {
			g = mayoritas(pa.coders)
		}
		if g == "" {
			continue
		}
		r.Gold++
		perStratum[pa.ch]++
		if pa.pred == "" {
			continue
		}
		author := pa.author
		if author == "" {
			author = "post:" + strconv.FormatInt(pk, 10)
		}
		pairs = append(pairs, analysis.Pair{Gold: g, Pred: pa.pred, Channel: pa.ch, Lang: pa.lang, Author: author})
		if pa.random {
			val = append(val, analysis.ValItem{Gold: g, Pred: pa.pred, Author: author})
		}
	}
	f1Kanal := map[string]float64{}
	if len(pairs) > 0 {
		r.Eval = analysis.EvalByGroup(pairs, KelasSentimen, o.B, o.Seed)
		for _, g := range r.Eval {
			switch {
			case g.Channel == "*" && g.Lang == "*":
				r.MacroF1 = g.MacroF1
			case g.Lang == "*":
				f1Kanal[g.Channel] = g.MacroF1
			}
		}
	}

	// koreksi kuantifikasi ACC atas seluruh post scope yang berlabel model
	test, kanalPop, err := populasi(ctx, db, sc, o.Task)
	if err != nil {
		return r, err
	}
	// KONSEP §8: sampel validasi ≥ minimum per strata kanal. Kanal yang ada di populasi berlabel
	// tetapi tanpa satu pun label emas wajib ikut dinilai (0 sampel), bukan dilewati diam-diam.
	for ch := range kanalPop {
		if _, ok := perStratum[ch]; !ok {
			perStratum[ch] = 0
		}
	}
	if len(val) > 0 {
		p, err := analysis.Quantify(test, val, KelasSentimen, analysis.ACC, o.B, o.Seed)
		if err != nil {
			r.PrevErr = err.Error()
		} else {
			r.Prev = &p
		}
	} else {
		r.PrevErr = "sampel acak prevalensi belum memiliki pasangan label emas dan prediksi model"
	}
	r.Gate = analysis.Gate(analysis.GateInput{
		Annotated: r.Annotated, Alpha: r.Alpha, MacroF1: r.MacroF1, F1Target: o.F1Target,
		F1PerKanal: f1Kanal, PerStratum: perStratum,
	})
	if len(val) == 0 && r.Gate.Status == analysis.GateTerbit {
		r.Gate.Status = analysis.GateTentatif
		r.Gate.Reasons = append(r.Gate.Reasons, r.PrevErr)
	}
	return r, nil
}

// populasi label model terbaru per post scope, diagregasi per (penulis, label, kanal) di SQL lalu
// diekspansi. Juga mengembalikan himpunan kanal yang punya post berlabel (untuk syarat per strata).
func populasi(ctx context.Context, db Querier, sc Scope, task string) ([]analysis.TestItem, map[string]bool, error) {
	cte, arg := sc.cte()
	rows, err := db.Query(ctx, `WITH `+cte+`,
lab AS (SELECT DISTINCT ON (l.post_pk) l.post_pk, l.label FROM labels l JOIN sp USING (post_pk)
        WHERE l.task = $2 ORDER BY l.post_pk, l.created_at DESC)
SELECT COALESCE(encode(sa.author_hash, 'hex'), 'post:' || p.post_pk::text) AS a, lab.label, p.platform, count(*)
FROM lab JOIN posts p ON p.post_pk = lab.post_pk
LEFT JOIN survey_authors sa ON sa.scope_id = $3 AND sa.author_pk = p.author_pk
GROUP BY 1, 2, 3`, arg, task, sc.scopeID())
	if err != nil {
		return nil, nil, fmt.Errorf("kueri populasi: %w", err)
	}
	defer rows.Close()
	var out []analysis.TestItem
	kanal := map[string]bool{}
	for rows.Next() {
		var a, label, ch string
		var n int
		if err := rows.Scan(&a, &label, &ch, &n); err != nil {
			return nil, nil, fmt.Errorf("scan populasi: %w", err)
		}
		l := NormSentimen(label)
		if l == "" {
			continue
		}
		kanal[ch] = true
		for i := 0; i < n; i++ {
			out = append(out, analysis.TestItem{Pred: l, Author: a})
		}
	}
	return out, kanal, rows.Err()
}

// mayoritas label dengan suara terbanyak tunggal; seri → "" (perlu adjudikasi).
func mayoritas(ls []string) string {
	if len(ls) == 0 {
		return ""
	}
	c := map[string]int{}
	for _, l := range ls {
		c[l]++
	}
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	best, bn, tie := "", 0, false
	for _, k := range keys {
		switch {
		case c[k] > bn:
			best, bn, tie = k, c[k], false
		case c[k] == bn:
			tie = true
		}
	}
	if tie {
		return ""
	}
	return best
}

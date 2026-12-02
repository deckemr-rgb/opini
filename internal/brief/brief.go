// Package brief manages versioned policy briefs based on frozen snapshot records.
package brief

import (
	"context"
	"errors"
	"fmt"

	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/analysis"
	av "github.com/opini-riset/opini/internal/analysis/validasi"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/snapshot"
)

const PromptVersion = "brief-id-v1"
const MaxAttempts = 3

type Line struct {
	Seq                                             int
	Section, Tag, Ref, Claim, Quote, Detail, Reason string
	Checked                                         *bool
	Attempts                                        int
}

func (l Line) Citation() string {
	if l.Tag == "r" {
		return "[r]"
	}
	return "[" + l.Tag + ":" + l.Ref + "]"
}

type Method struct {
	Prompt, Model, NLI, Gate string
	Alpha, F1                *float64
}
type Document struct {
	ID, Snapshot             int64
	SurveyTitle, SHA, Status string
	Method                   Method
	Lines                    []Line
}

func (d Document) Rejected() (failed, attempts int) {
	for _, l := range d.Lines {
		if l.Tag == "p" {
			attempts += l.Attempts
			failed += l.Attempts
			if l.Checked != nil && *l.Checked {
				failed--
			}
		}
	}
	return
}

type Enqueue func(context.Context, pgx.Tx, int64) error

func Yes(b bool) *bool { return &b }
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
func publicLine(l Line) Line {
	if l.Tag == "d" {
		l.Claim = pseudo.Mask(l.Claim)
		l.Detail = pseudo.ExportURL(l.Detail)
	}
	return l
}
func (m Method) ValidationSummary() string {
	if m.Alpha == nil || m.F1 == nil {
		return "Metrik validasi tidak tersedia pada snapshot ini."
	}
	return fmt.Sprintf("Gerbang %s. Alpha %.3f. Macro-F1 %.3f.", m.Gate, *m.Alpha, *m.F1)
}
func Create(ctx context.Context, pool *pgxpool.Pool, snap, doc int64, options []string, model string, enqueue Enqueue) (int64, error) {
	if len(options) < 2 || len(options) > 4 {
		return 0, errors.New("isi dua sampai empat opsi kebijakan beserta trade-off")
	}
	m, err := snapshot.Get(ctx, pool, snap)
	if err != nil {
		return 0, err
	}
	counts := map[string]int{}
	classes := map[string]map[string]int{}
	var examples []snapshot.Row
	seen := map[string]bool{}
	err = snapshot.Walk(ctx, pool, snap, func(r snapshot.Row) error {
		counts[r.Channel]++
		if classes[r.Channel] == nil {
			classes[r.Channel] = map[string]int{}
		}
		if label := av.NormSentimen(r.Sentiment); label != "" {
			classes[r.Channel][label]++
		}
		if !r.Withdrawn && len(examples) < 8 && !seen[r.Channel] && strings.TrimSpace(r.Text) != "" {
			examples = append(examples, r)
			seen[r.Channel] = true
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if len(examples) == 0 {
		return 0, errors.New("snapshot tidak memiliki teks bukti yang tersedia")
	}
	var lines []Line
	chans := make([]string, 0, len(counts))
	for ch := range counts {
		chans = append(chans, ch)
	}
	sort.Strings(chans)
	for _, ch := range chans {
		lines = append(lines, Line{Section: "Ringkasan isu", Tag: "s", Ref: fmt.Sprintf("jumlah.%s@%d", ch, snap), Claim: fmt.Sprintf("Kanal %s memuat %d post dalam snapshot.", ch, counts[ch]), Detail: fmt.Sprintf("Jumlah baris kanal %s dalam manifest %s", ch, m.SHA256), Checked: Yes(true)})
	}
	for _, r := range examples {
		lines = append(lines, Line{Section: "Peta klaim", Tag: "p", Ref: strconv.FormatInt(r.PostID, 10), Detail: r.Channel})
	}
	for _, ch := range chans {
		c := classes[ch]
		if len(c) == 0 {
			continue
		}
		lines = append(lines, Line{Section: "Kelompok opini", Tag: "s", Ref: fmt.Sprintf("sentimen.%s@%d", ch, snap), Claim: fmt.Sprintf("Label model pada kanal %s mencakup %d post positif, %d netral, dan %d negatif.", ch, c["pos"], c["neu"], c["neg"]), Detail: "Agregasi label model yang dibekukan per kanal. Angka ini menggambarkan sebaran post, bukan kesepakatan warga.", Checked: Yes(true)})
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if doc > 0 {
		var title, link string
		if err := tx.QueryRow(ctx, "SELECT judul,coalesce(url,'') FROM policy_docs WHERE id=$1", doc).Scan(&title, &link); err != nil {
			return 0, err
		}
		link = pseudo.ExportURL(link)
		if link == "" {
			return 0, errors.New("dokumen kebijakan memerlukan URL sumber")
		}
		lines = append(lines, Line{Section: "Konteks kebijakan", Tag: "d", Ref: strconv.FormatInt(doc, 10), Claim: pseudo.Mask(title), Detail: link, Checked: Yes(true)})
	}
	for _, o := range options {
		o = strings.TrimSpace(o)
		if o == "" || len([]rune(o)) > 1000 {
			return 0, errors.New("opsi kosong atau melebihi 1.000 karakter")
		}
		lines = append(lines, Line{Section: "Opsi kebijakan", Tag: "r", Ref: "tim", Claim: pseudo.Mask(o), Reason: "Menunggu persetujuan peneliti"})
	}
	method := Method{Prompt: PromptVersion, Model: model, NLI: "mDeBERTa XNLI b5113eb3", Gate: m.Gate, Alpha: m.ValidationAlpha, F1: m.ValidationF1}
	var id int64
	if _, err := tx.Exec(ctx, "SELECT id FROM snapshots WHERE id=$1 FOR UPDATE", snap); err != nil {
		return 0, err
	}
	if err := tx.QueryRow(ctx, "INSERT INTO briefs(snapshot_id,method,versi) SELECT $1,$2,coalesce(max(versi),0)+1 FROM briefs WHERE snapshot_id=$1 RETURNING id", snap, method).Scan(&id); err != nil {
		return 0, err
	}
	for i, l := range lines {
		_, err := tx.Exec(ctx, "INSERT INTO brief_lines(brief_id,seq,section,tag,ref,claim,quote,detail,checked,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)", id, i+1, l.Section, l.Tag, l.Ref, l.Claim, l.Quote, l.Detail, l.Checked, l.Reason)
		if err != nil {
			return 0, err
		}
	}
	if err := enqueue(ctx, tx, id); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

func Load(ctx context.Context, pool *pgxpool.Pool, id int64) (Document, error) {
	var d Document
	if err := pool.QueryRow(ctx, "SELECT b.id,b.snapshot_id,b.status,b.method,s.manifest_sha256,su.title,coalesce(s.filter_spec->>'gate',''),(s.filter_spec->>'validation_alpha')::float8,(s.filter_spec->>'validation_f1')::float8 FROM briefs b JOIN snapshots s ON s.id=b.snapshot_id JOIN surveys su ON su.id=s.survey_id WHERE b.id=$1", id).Scan(&d.ID, &d.Snapshot, &d.Status, &d.Method, &d.SHA, &d.SurveyTitle, &d.Method.Gate, &d.Method.Alpha, &d.Method.F1); err != nil {
		return d, err
	}
	rows, err := pool.Query(ctx, `SELECT l.seq,l.section,l.tag,l.ref,l.claim,l.quote,l.detail,l.checked,l.reason,l.attempts,
 CASE WHEN l.tag='p' THEN EXISTS(SELECT 1 FROM posts p JOIN snapshot_records sr ON sr.post_pk=p.post_pk
 WHERE sr.snapshot_id=$2 AND p.post_pk::text=l.ref AND p.availability='active' AND NOT coalesce((sr.payload->>'withdrawn')::bool,false)) ELSE true END
 FROM brief_lines l WHERE brief_id=$1 ORDER BY seq`, id, d.Snapshot)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var l Line
		var visible bool
		if err := rows.Scan(&l.Seq, &l.Section, &l.Tag, &l.Ref, &l.Claim, &l.Quote, &l.Detail, &l.Checked, &l.Reason, &l.Attempts, &visible); err != nil {
			return d, err
		}
		if !visible {
			l.Claim = "Bukti ditarik dari sumber."
			l.Quote = ""
			l.Detail = ""
			l.Checked = Yes(false)
			l.Reason = "Kutipan disembunyikan"
		}
		d.Lines = append(d.Lines, publicLine(l))
	}
	return d, rows.Err()
}
func Evidence(ctx context.Context, pool *pgxpool.Pool, snap int64, refs map[string]bool) (map[string]snapshot.Row, error) {
	out := map[string]snapshot.Row{}
	for ref, wanted := range refs {
		if !wanted {
			continue
		}
		id, err := strconv.ParseInt(ref, 10, 64)
		if err != nil {
			return nil, err
		}
		row, err := snapshot.Lookup(ctx, pool, snap, id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !row.Withdrawn {
			out[ref] = row
		}
	}
	return out, nil
}
func Review(ctx context.Context, pool *pgxpool.Pool, id, user int64, final bool) error {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var status string
	var survey, snap int64
	var method Method
	if err := tx.QueryRow(ctx, "SELECT b.status,s.survey_id,s.id,b.method FROM briefs b JOIN snapshots s ON s.id=b.snapshot_id WHERE b.id=$1 FOR UPDATE OF b", id).Scan(&status, &survey, &snap, &method); err != nil {
		return err
	}
	next := "tinjau"
	if final {
		next = "final"
		if status != "tinjau" {
			return errors.New("brief harus melalui tinjauan")
		}
	} else if status != "draf" {
		return errors.New("hanya draf dapat ditinjau")
	}
	var invalid bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM brief_lines l WHERE l.brief_id=$1 AND l.tag<>'r' AND (l.checked IS DISTINCT FROM true OR l.tag='p' AND NOT EXISTS(SELECT 1 FROM posts p WHERE p.post_pk::text=l.ref AND p.availability='active')))`, id).Scan(&invalid); err != nil {
		return err
	}
	if invalid {
		return errors.New("terdapat klaim yang belum lolos atau bukti yang ditarik")
	}
	if final {
		var researcher bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND role='peneliti' AND NOT disabled)", user).Scan(&researcher); err != nil {
			return err
		}
		if !researcher {
			return errors.New("persetujuan final memerlukan peneliti")
		}
		var frozen string
		if err := tx.QueryRow(ctx, "SELECT coalesce(filter_spec->>'gate',''),(filter_spec->>'validation_alpha')::float8,(filter_spec->>'validation_f1')::float8 FROM snapshots WHERE id=$1", snap).Scan(&frozen, &method.Alpha, &method.F1); err != nil {
			return err
		}
		if frozen != string(analysis.GateTerbit) {
			return errors.New("gerbang snapshot belum terbit")
		}
		var changed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS((SELECT post_pk FROM survey_posts WHERE survey_id=$1 AND inclusion_status='masuk' EXCEPT SELECT post_pk FROM snapshot_records WHERE snapshot_id=$2) UNION ALL (SELECT post_pk FROM snapshot_records WHERE snapshot_id=$2 EXCEPT SELECT post_pk FROM survey_posts WHERE survey_id=$1 AND inclusion_status='masuk'))`, survey, snap).Scan(&changed); err != nil {
			return err
		}
		if changed {
			return errors.New("anggota survei berubah sejak snapshot")
		}
		v, err := av.Hitung(ctx, tx, av.Scope{SurveyID: survey}, av.Opsi{})
		if err != nil {
			return err
		}
		if v.Gate.Status != analysis.GateTerbit {
			return fmt.Errorf("gerbang publikasi %s: %s", v.Gate.Status, strings.Join(v.Gate.Reasons, " "))
		}
		method.Gate = frozen
		if _, err = tx.Exec(ctx, "UPDATE brief_lines SET checked=true,reason='Disetujui peneliti' WHERE brief_id=$1 AND tag='r'", id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO brief_citations(brief_id,kalimat_no,tag,ref,lulus,alasan) SELECT brief_id,seq,tag,ref,checked,reason FROM brief_lines WHERE brief_id=$1 ON CONFLICT (brief_id,kalimat_no,tag,ref) DO UPDATE SET lulus=excluded.lulus,alasan=excluded.alasan`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE briefs SET status=$2,method=$3,markdown=(SELECT string_agg(format('[%s](/brief/%s/bukti/%s)',tag,brief_id,seq),chr(10) ORDER BY seq) FROM brief_lines WHERE brief_id=$1) WHERE id=$1`, id, next, method); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO audit_log(user_id,action,target) VALUES($1,$2,$3)", user, "brief."+next, strconv.FormatInt(id, 10)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

package search

import (
	"context"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/retention"
)

// ExportColumns kolom CSV ekspor cepat (tanpa handle/identitas asli; URL = url_public).
var ExportColumns = []string{"post_pk", "kanal", "collector", "url_public", "outlet", "judul", "teks",
	"dibuat_wib", "presisi_waktu", "bahasa", "author_hash", "like", "komentar", "tayang", "bagikan",
	"jenis_cocok", "varian", "pertama_terlihat_wib"}

func fmtWIB(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.In(WIB).Format("2006-01-02 15:04:05")
}

func i64s(p *int64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatInt(*p, 10)
}

// ExportCSV menulis post sesi sebagai CSV UTF-8 (BOM). Judul & teks dimasking (pseudo.Mask),
// URL memakai url_public, penulis hanya author_hash scope sesi (hex).
func ExportCSV(ctx context.Context, db *pgxpool.Pool, sid string, w io.Writer) error {
	return retention.WithLedgerLock(ctx, db, func() error { return writeCSV(ctx, db, sid, w) })
}
func writeCSV(ctx context.Context, db *pgxpool.Pool, sid string, w io.Writer) error {
	rows, err := db.Query(ctx, `
WITH s AS (
  SELECT ri.post_pk, min(ri.first_seen_at) AS seen,
    (array_agg(ri.match_type ORDER BY ri.first_seen_at))[1] AS mt,
    (array_agg(ri.matched_variant ORDER BY ri.first_seen_at))[1] AS mv
  FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
  WHERE cr.search_session_id = $1::uuid GROUP BY ri.post_pk)
SELECT p.post_pk, p.platform, p.collector, CASE WHEN p.availability='active' THEN p.url_public ELSE '' END,
  COALESCE(p.outlet, ''), CASE WHEN p.availability='active' THEN COALESCE(p.title, '') ELSE '' END,
  CASE WHEN p.availability='active' THEN p.text ELSE '' END,
  p.created_at, p.created_at_precision, COALESCE(p.lang, ''), CASE WHEN p.availability='active' THEN sa.author_hash END,
  (p.metrics->>'like')::bigint, (p.metrics->>'comment')::bigint, (p.metrics->>'view')::bigint,
  (p.metrics->>'share')::bigint, s.mt, COALESCE(s.mv, ''), s.seen
FROM s JOIN posts p USING (post_pk)
LEFT JOIN survey_authors sa ON sa.author_pk = p.author_pk AND sa.scope_id = 'session:' || $1
ORDER BY p.created_at DESC NULLS LAST, p.post_pk`, sid)
	if err != nil {
		return fmt.Errorf("ekspor sesi %s: %w", sid, err)
	}
	defer rows.Close()
	if _, err := io.WriteString(w, utf8BOM); err != nil {
		return fmt.Errorf("tulis BOM: %w", err)
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(ExportColumns); err != nil {
		return fmt.Errorf("tulis header: %w", err)
	}
	for rows.Next() {
		var (
			pk                               int64
			platform, collector, url, outlet string
			title, text, prec, lang, mt, mv  string
			created                          *time.Time
			seen                             time.Time
			ahash                            []byte
			like, comment, view, share       *int64
		)
		if err := rows.Scan(&pk, &platform, &collector, &url, &outlet, &title, &text, &created, &prec, &lang, &ahash,
			&like, &comment, &view, &share, &mt, &mv, &seen); err != nil {
			return fmt.Errorf("scan ekspor: %w", err)
		}
		rec := []string{strconv.FormatInt(pk, 10), platform, collector, pseudo.ExportURL(url), pseudo.Mask(outlet),
			pseudo.Mask(title), pseudo.Mask(text), fmtWIB(created), prec, lang, hex.EncodeToString(ahash),
			i64s(like), i64s(comment), i64s(view), i64s(share), mt, pseudo.Mask(mv), fmtWIB(&seen)}
		for i, v := range rec {
			rec[i] = pseudo.CSVCell(v)
		}
		if err := cw.Write(rec); err != nil {
			return fmt.Errorf("tulis baris: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("baca ekspor: %w", err)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("flush csv: %w", err)
	}
	return nil
}

// utf8BOM agar Excel membaca CSV sebagai UTF-8.
const utf8BOM = "\uFEFF"

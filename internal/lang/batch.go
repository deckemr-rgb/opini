package lang

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DB antarmuka minimal (pgxpool.Pool / pgx.Tx).
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// RouteChange perubahan jalur sentimen akibat penetapan bahasa satu batch.
//   - ToIndonesian: post yang SEBELUMNYA tidak layak sentimen Indonesia dan kini layak (mis. "ms" ragu → "id").
//   - NotIndonesian: semua post yang kini final tidak layak (bahasa asing/daerah): label sentimen
//     Indonesia-nya (bila ada, mis. dilabeli sementara saat ingest) harus dihapus.
type RouteChange struct {
	ToIndonesian  []int64
	NotIndonesian []int64
}

// OnRoute dipanggil setelah tiap batch ter-commit (mis. jobs.ApplyLangRoute). Galat menghentikan batch.
type OnRoute func(ctx context.Context, c RouteChange) error

// BatchOptions mengatur RunGlotLID / RunBackfill.
type BatchOptions struct {
	Batch   int // post per batch (0 = 2000)
	Limit   int // maks post diproses (0 = semua)
	Log     *slog.Logger
	OnRoute OnRoute
}

// BatchStats ringkasan satu perintah batch.
type BatchStats struct {
	Read    int
	Updated int
	Skipped int // galat per baris dari worker / tanpa teks
	ByLang  map[string]int
	ToID    int
	NotID   int
}

func (o *BatchOptions) norm() {
	if o.Batch <= 0 {
		o.Batch = 2000
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
}

type pendingRow struct {
	pk          int64
	title, text string
	lang        *string
	hash        []byte
}

func (o BatchOptions) take(read int) int {
	n := o.Batch
	if o.Limit > 0 && o.Limit-read < n {
		n = o.Limit - read
	}
	return n
}

func scanRows(rows pgx.Rows) ([]pendingRow, error) {
	defer rows.Close()
	var out []pendingRow
	for rows.Next() {
		var r pendingRow
		if err := rows.Scan(&r.pk, &r.title, &r.text, &r.lang, &r.hash); err != nil {
			return nil, fmt.Errorf("scan post: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca post: %w", err)
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type update struct {
	pk   int64
	old  *string
	res  Result
	hash []byte
}

// apply menulis hasil (dengan penjaga content_hash: post yang teksnya berubah sejak dibaca dilewati),
// lalu menghitung perubahan jalur untuk baris yang benar-benar diperbarui.
func apply(ctx context.Context, db DB, ups []update, where string, st *BatchStats, o BatchOptions) error {
	if len(ups) == 0 {
		return nil
	}
	pks := make([]int64, len(ups))
	langs := make([]*string, len(ups))
	confs := make([]*float32, len(ups))
	methods := make([]*string, len(ups))
	pend := make([]bool, len(ups))
	hashes := make([][]byte, len(ups))
	for i, u := range ups {
		pks[i] = u.pk
		if u.res.Lang != "" {
			l, m := u.res.Lang, u.res.Method
			langs[i], methods[i] = &l, &m
			if u.res.Conf > 0 {
				c := u.res.Conf
				confs[i] = &c
			}
		}
		pend[i] = u.res.Pending
		hashes[i] = u.hash
	}
	rows, err := db.Query(ctx, `
UPDATE posts p SET lang = COALESCE(u.lang, p.lang), lang_conf = CASE WHEN u.lang IS NULL THEN p.lang_conf ELSE u.conf END,
  lang_method = u.method, lang_pending = u.pend
FROM unnest($1::bigint[], $2::text[], $3::real[], $4::text[], $5::boolean[], $6::bytea[]) AS u(pk, lang, conf, method, pend, ch)
WHERE p.post_pk = u.pk AND p.content_hash IS NOT DISTINCT FROM u.ch AND `+where+`
RETURNING p.post_pk`, pks, langs, confs, methods, pend, hashes)
	if err != nil {
		return fmt.Errorf("update bahasa post (%d): %w", len(ups), err)
	}
	done := map[int64]bool{}
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			rows.Close()
			return fmt.Errorf("scan post diperbarui: %w", err)
		}
		done[pk] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("update bahasa post: %w", err)
	}
	var rc RouteChange
	for _, u := range ups {
		if !done[u.pk] {
			continue
		}
		st.Updated++
		newLang := u.res.Lang
		if newLang == "" {
			newLang = deref(u.old)
		}
		st.ByLang[newLang]++
		if u.res.Pending {
			continue // belum final: jalur ditentukan GlotLID
		}
		switch {
		case !SentimentEligible(newLang):
			rc.NotIndonesian = append(rc.NotIndonesian, u.pk)
		case !SentimentEligible(deref(u.old)):
			rc.ToIndonesian = append(rc.ToIndonesian, u.pk)
		}
	}
	st.ToID += len(rc.ToIndonesian)
	st.NotID += len(rc.NotIndonesian)
	if o.OnRoute != nil && (len(rc.ToIndonesian) > 0 || len(rc.NotIndonesian) > 0) {
		if err := o.OnRoute(ctx, rc); err != nil {
			return fmt.Errorf("terapkan jalur bahasa: %w", err)
		}
	}
	return nil
}

// RunGlotLID memproses post lang_pending lewat pred, batch demi batch (keyset post_pk), sampai habis
// atau Limit tercapai. Idempoten: post yang sudah diputuskan tidak lagi pending.
func RunGlotLID(ctx context.Context, db DB, pred Predictor, o BatchOptions) (BatchStats, error) {
	o.norm()
	st := BatchStats{ByLang: map[string]int{}}
	if pred == nil {
		return st, errors.New("predictor nil")
	}
	var cursor int64
	for {
		n := o.take(st.Read)
		if n <= 0 {
			return st, nil
		}
		rows, err := db.Query(ctx, `SELECT post_pk, COALESCE(title,''), text, lang, content_hash FROM posts
WHERE lang_pending AND post_pk > $1 ORDER BY post_pk LIMIT $2`, cursor, n)
		if err != nil {
			return st, fmt.Errorf("muat post ragu bahasa: %w", err)
		}
		batch, err := scanRows(rows)
		if err != nil {
			return st, err
		}
		if len(batch) == 0 {
			return st, nil
		}
		cursor = batch[len(batch)-1].pk
		st.Read += len(batch)
		items := make([]GlotItem, 0, len(batch))
		byPK := make(map[int64]pendingRow, len(batch))
		for _, r := range batch {
			byPK[r.pk] = r
			items = append(items, GlotItem{ID: r.pk, Text: GlotText(r.title, r.text)})
		}
		res, err := pred.Predict(ctx, items)
		if err != nil {
			return st, err
		}
		if len(res) != len(items) {
			return st, fmt.Errorf("glotlid: %d hasil untuk %d post", len(res), len(items))
		}
		ups := make([]update, 0, len(res))
		for _, r := range res {
			row := byPK[r.ID]
			if r.Err != "" {
				o.Log.Warn("glotlid: baris gagal, post dilewati", "post", r.ID, "err", r.Err)
				st.Skipped++
				continue
			}
			ups = append(ups, update{pk: r.ID, old: row.lang, res: DecideGlotLID(r.Labels, deref(row.lang)), hash: row.hash})
		}
		if err := apply(ctx, db, ups, "p.lang_pending", &st, o); err != nil {
			return st, err
		}
		o.Log.Info("glotlid: batch selesai", "dibaca", st.Read, "diperbarui", st.Updated, "kursor", cursor)
	}
}

// RunBackfill menjalankan prefilter lingua untuk post lama yang belum punya lang_method (data sebelum
// migrasi M3). Post tanpa teks dan tanpa bahasa sumber tetap NULL.
func RunBackfill(ctx context.Context, db DB, o BatchOptions) (BatchStats, error) {
	o.norm()
	st := BatchStats{ByLang: map[string]int{}}
	var cursor int64
	for {
		n := o.take(st.Read)
		if n <= 0 {
			return st, nil
		}
		rows, err := db.Query(ctx, `SELECT post_pk, COALESCE(title,''), text, lang, content_hash FROM posts
WHERE lang_method IS NULL AND post_pk > $1 ORDER BY post_pk LIMIT $2`, cursor, n)
		if err != nil {
			return st, fmt.Errorf("muat post tanpa bahasa: %w", err)
		}
		batch, err := scanRows(rows)
		if err != nil {
			return st, err
		}
		if len(batch) == 0 {
			return st, nil
		}
		cursor = batch[len(batch)-1].pk
		st.Read += len(batch)
		ups := make([]update, 0, len(batch))
		for _, r := range batch {
			res := Detect(r.title, r.text, deref(r.lang))
			if res.Method == "" {
				st.Skipped++
				continue
			}
			ups = append(ups, update{pk: r.pk, old: r.lang, res: res, hash: r.hash})
		}
		if err := apply(ctx, db, ups, "p.lang_method IS NULL", &st, o); err != nil {
			return st, err
		}
		o.Log.Info("lingua: batch selesai", "dibaca", st.Read, "diperbarui", st.Updated, "kursor", cursor)
	}
}

package fourcat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/pseudo"
)

// ImportOptions tujuan impor ke DB.
type ImportOptions struct {
	Options
	// Query teks yang dicatat di sesi/run (dan dipakai menandai weak_match). Kosong = label berkas.
	Query string
	// Label nama berkas untuk query bawaan ("impor zeeschuimer: tiktok.ndjson").
	Label string
	// SessionID sesi pencarian yang sudah ada; SurveyID survei. Keduanya kosong = sesi baru (mode riset).
	SessionID string
	SurveyID  int64
	// Batch ukuran transaksi upsert (bawaan 200).
	Batch int
	// Tee (opsional) dipanggil untuk setiap item sebelum di-ingest (mis. menulis salinan kontrak JSONL).
	Tee func(Item) error
}

// ImportResult ringkasan impor.
type ImportResult struct {
	Stats
	SessionID string
	SurveyID  int64
	Runs      map[string]int64 // platform → collection_runs.id
	Ingested  int              // item yang masuk (termasuk yang sudah ada)
	New       int              // post baru
	Invalid   int              // ditolak ingest (ErrInvalidItem)
}

type importer struct {
	db      *pgxpool.Pool
	keys    *pseudo.Keys
	opt     ImportOptions
	scope   string
	terms   []string
	res     *ImportResult
	pending map[string][]Item
	rank    map[string]int
}

// Import membaca NDJSON 4CAT/Zeeschuimer dan meng-ingest setiap item lewat ingest.Upsert (jalur yang sama
// dengan worker): satu collection_run per platform (collector "4cat"/"zeeschuimer") di bawah sesi/survei.
func Import(ctx context.Context, db *pgxpool.Pool, keys *pseudo.Keys, r io.Reader, opt ImportOptions) (ImportResult, error) {
	res := ImportResult{Runs: map[string]int64{}, SessionID: opt.SessionID, SurveyID: opt.SurveyID}
	if keys == nil {
		return res, errors.New("kunci instans belum dimuat")
	}
	if opt.SessionID != "" && opt.SurveyID != 0 {
		return res, errors.New("pilih salah satu: --session atau --survey")
	}
	if opt.Batch <= 0 {
		opt.Batch = 200
	}
	userQuery := strings.TrimSpace(opt.Query) != ""
	if !userQuery {
		opt.Query = "impor " + string(opt.Format)
		if opt.Label != "" {
			opt.Query += ": " + opt.Label
		}
	}
	newSession := opt.SessionID == "" && opt.SurveyID == 0
	switch {
	case newSession:
		if err := db.QueryRow(ctx, `INSERT INTO search_sessions (id, query, mode, status)
			VALUES (gen_random_uuid(), $1, 'riset', 'berjalan') RETURNING id::text`, opt.Query).Scan(&res.SessionID); err != nil {
			return res, fmt.Errorf("buat sesi impor: %w", err)
		}
	case opt.SessionID != "":
		var ok bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM search_sessions WHERE id::text = $1)`, opt.SessionID).Scan(&ok); err != nil {
			return res, fmt.Errorf("cek sesi: %w", err)
		}
		if !ok {
			return res, fmt.Errorf("sesi %s tidak ada", opt.SessionID)
		}
	default:
		var ok bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM surveys WHERE id = $1)`, opt.SurveyID).Scan(&ok); err != nil {
			return res, fmt.Errorf("cek survei: %w", err)
		}
		if !ok {
			return res, fmt.Errorf("survei %d tidak ada", opt.SurveyID)
		}
	}
	im := &importer{db: db, keys: keys, opt: opt, res: &res, pending: map[string][]Item{}, rank: map[string]int{}}
	if res.SessionID != "" {
		im.scope = "session:" + res.SessionID
	} else {
		im.scope = fmt.Sprintf("survey:%d", res.SurveyID)
	}
	if userQuery {
		// query label berkas bawaan bukan kata kunci: hanya query pengguna yang dipakai menandai weak_match
		im.terms = []string{opt.Query}
	}

	st, rerr := Read(r, opt.Options, func(it Item) error {
		if opt.Tee != nil {
			if err := opt.Tee(it); err != nil {
				return err
			}
		}
		im.pending[it.Platform] = append(im.pending[it.Platform], it)
		if len(im.pending[it.Platform]) >= opt.Batch {
			return im.flush(ctx, it.Platform)
		}
		return nil
	})
	res.Stats = st
	var ferr error
	if rerr == nil {
		for _, pf := range SortedKeys(countPending(im.pending)) {
			if err := im.flush(ctx, pf); err != nil {
				ferr = err
				break
			}
		}
	}
	// tutup run & sesi walau gagal di tengah (item yang sudah masuk tetap tersimpan)
	cerr := im.close(context.WithoutCancel(ctx), newSession, errors.Join(rerr, ferr))
	return res, errors.Join(rerr, ferr, cerr)
}

func countPending(p map[string][]Item) map[string]int {
	m := map[string]int{}
	for k, v := range p {
		if len(v) > 0 {
			m[k] = len(v)
		}
	}
	return m
}

func (im *importer) run(ctx context.Context, platform string, collector string) (int64, error) {
	if id, ok := im.res.Runs[platform]; ok {
		return id, nil
	}
	var sess, survey any
	if im.res.SessionID != "" {
		sess = im.res.SessionID
	} else {
		survey = im.res.SurveyID
	}
	var id int64
	if err := im.db.QueryRow(ctx, `INSERT INTO collection_runs (survey_id, search_session_id, query_text, platform,
		collector, date_filter_supported, status, started_at)
		VALUES ($1, $2::uuid, $3, $4, $5, false, 'berjalan', now()) RETURNING id`,
		survey, sess, im.opt.Query, platform, collector).Scan(&id); err != nil {
		return 0, fmt.Errorf("buat run impor %s: %w", platform, err)
	}
	im.res.Runs[platform] = id
	return id, nil
}

func (im *importer) flush(ctx context.Context, platform string) error {
	items := im.pending[platform]
	if len(items) == 0 {
		return nil
	}
	im.pending[platform] = nil
	runID, err := im.run(ctx, platform, items[0].Collector)
	if err != nil {
		return err
	}
	tx, err := im.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	newN, okN := 0, 0
	for _, it := range items {
		im.rank[platform]++
		r, err := ingest.Upsert(ctx, tx, im.keys, im.scope, it, runID, im.rank[platform], "", im.terms)
		if errors.Is(err, ingest.ErrInvalidItem) {
			im.res.Invalid++
			continue
		}
		if err != nil {
			return fmt.Errorf("ingest %s/%s: %w", platform, it.NativeID, err)
		}
		okN++
		if r.IsNew {
			newN++
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE collection_runs SET
		items_found = (SELECT count(*) FROM run_items WHERE run_id = $1),
		items_new = items_new + $2 WHERE id = $1`, runID, newN); err != nil {
		return fmt.Errorf("update hitungan run: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit batch impor: %w", err)
	}
	im.res.Ingested += okN
	im.res.New += newN
	return nil
}

func (im *importer) close(ctx context.Context, newSession bool, failed error) error {
	var errs []error
	status, code, msg := "selesai", any(nil), any(nil)
	if failed != nil {
		status, code, msg = "gagal", "impor", truncate(failed.Error(), 500)
	}
	platforms := make([]string, 0, len(im.res.Runs))
	for pf, id := range im.res.Runs {
		platforms = append(platforms, pf)
		if _, err := im.db.Exec(ctx, `UPDATE collection_runs SET status = $2, error_code = $3, error_msg = $4,
			finished_at = now() WHERE id = $1`, id, status, code, msg); err != nil {
			errs = append(errs, fmt.Errorf("tutup run %d: %w", id, err))
		}
	}
	sort.Strings(platforms)
	if newSession {
		sstatus := "selesai"
		if failed != nil {
			sstatus = "gagal"
		}
		if _, err := im.db.Exec(ctx, `UPDATE search_sessions SET status = $2, channels = $3, finished_at = now()
			WHERE id = $1::uuid`, im.res.SessionID, sstatus, platforms); err != nil {
			errs = append(errs, fmt.Errorf("tutup sesi impor: %w", err))
		}
	}
	return errors.Join(errs...)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

package imgproxy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// entry satu baris img_cache.
type entry struct {
	Hash       string
	URL        string
	Status     string
	Platform   string
	Err        string
	Bytes      int64
	FetchedAt  time.Time // nol bila NULL
	LastAccess time.Time
}

// metaStore abstraksi tabel img_cache (Postgres di produksi, memori di unit test).
type metaStore interface {
	upsert(ctx context.Context, hash, url, platform string) error
	get(ctx context.Context, hash string) (entry, bool, error)
	markOK(ctx context.Context, hash string, n int64, at time.Time) error
	markFailed(ctx context.Context, hash, msg string, at time.Time) error
	touch(ctx context.Context, hash string, at time.Time) error
	// evictCandidates: entri status ok, urut last_access naik, yang harus dihapus agar total ≤ quota.
	evictCandidates(ctx context.Context, quota int64) ([]entry, error)
	markEvicted(ctx context.Context, hash string) error
}

type pgMeta struct{ db *pgxpool.Pool }

func (m pgMeta) upsert(ctx context.Context, hash, url, platform string) error {
	_, err := m.db.Exec(ctx, `
INSERT INTO img_cache (hash, url, status, platform) VALUES ($1, $2, 'pending', NULLIF($3, ''))
ON CONFLICT (hash) DO UPDATE SET platform = COALESCE(img_cache.platform, EXCLUDED.platform)`,
		hash, url, platform)
	if err != nil {
		return fmt.Errorf("upsert img_cache: %w", err)
	}
	return nil
}

func (m pgMeta) get(ctx context.Context, hash string) (entry, bool, error) {
	var e entry
	var platform, errMsg *string
	var bytes *int32
	var fetched *time.Time
	err := m.db.QueryRow(ctx, `
SELECT hash, url, status, platform, error, bytes, fetched_at, last_access FROM img_cache WHERE hash = $1`,
		hash).Scan(&e.Hash, &e.URL, &e.Status, &platform, &errMsg, &bytes, &fetched, &e.LastAccess)
	if errors.Is(err, pgx.ErrNoRows) {
		return entry{}, false, nil
	}
	if err != nil {
		return entry{}, false, fmt.Errorf("select img_cache: %w", err)
	}
	if platform != nil {
		e.Platform = *platform
	}
	if errMsg != nil {
		e.Err = *errMsg
	}
	if bytes != nil {
		e.Bytes = int64(*bytes)
	}
	if fetched != nil {
		e.FetchedAt = *fetched
	}
	return e, true, nil
}

func (m pgMeta) markOK(ctx context.Context, hash string, n int64, at time.Time) error {
	_, err := m.db.Exec(ctx, `
UPDATE img_cache SET status='ok', bytes=$2, error=NULL, fetched_at=$3, last_access=$3 WHERE hash=$1`,
		hash, n, at)
	if err != nil {
		return fmt.Errorf("update img_cache ok: %w", err)
	}
	return nil
}

func (m pgMeta) markFailed(ctx context.Context, hash, msg string, at time.Time) error {
	_, err := m.db.Exec(ctx, `
UPDATE img_cache SET status='failed', bytes=NULL, error=$2, fetched_at=$3 WHERE hash=$1`, hash, msg, at)
	if err != nil {
		return fmt.Errorf("update img_cache failed: %w", err)
	}
	return nil
}

func (m pgMeta) touch(ctx context.Context, hash string, at time.Time) error {
	_, err := m.db.Exec(ctx, `UPDATE img_cache SET last_access=$2 WHERE hash=$1 AND last_access < $2`, hash, at)
	if err != nil {
		return fmt.Errorf("update last_access: %w", err)
	}
	return nil
}

func (m pgMeta) evictCandidates(ctx context.Context, quota int64) ([]entry, error) {
	// Simpan yang terbaru selama kumulatifnya ≤ quota; sisanya (tertua) dihapus.
	rows, err := m.db.Query(ctx, `
SELECT hash, bytes FROM (
  SELECT hash, coalesce(bytes,0)::bigint AS bytes, last_access,
         sum(coalesce(bytes,0)::bigint) OVER (ORDER BY last_access DESC, hash DESC) AS keep_cum
  FROM img_cache WHERE status='ok'
) t WHERE keep_cum > $1 ORDER BY last_access ASC, hash ASC`, quota)
	if err != nil {
		return nil, fmt.Errorf("query kandidat evict: %w", err)
	}
	defer rows.Close()
	var out []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.Hash, &e.Bytes); err != nil {
			return nil, fmt.Errorf("scan kandidat evict: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterasi kandidat evict: %w", err)
	}
	return out, nil
}

func (m pgMeta) markEvicted(ctx context.Context, hash string) error {
	_, err := m.db.Exec(ctx, `
UPDATE img_cache SET status='pending', bytes=NULL, fetched_at=NULL WHERE hash=$1 AND status='ok'`, hash)
	if err != nil {
		return fmt.Errorf("update img_cache evicted: %w", err)
	}
	return nil
}

// noDB dipakai bila Service.DB nil: semua operasi gagal dengan ErrNoDB.
type noDB struct{}

func (noDB) upsert(context.Context, string, string, string) error        { return ErrNoDB }
func (noDB) get(context.Context, string) (entry, bool, error)            { return entry{}, false, ErrNoDB }
func (noDB) markOK(context.Context, string, int64, time.Time) error      { return ErrNoDB }
func (noDB) markFailed(context.Context, string, string, time.Time) error { return ErrNoDB }
func (noDB) touch(context.Context, string, time.Time) error              { return ErrNoDB }
func (noDB) evictCandidates(context.Context, int64) ([]entry, error)     { return nil, ErrNoDB }
func (noDB) markEvicted(context.Context, string) error                   { return ErrNoDB }

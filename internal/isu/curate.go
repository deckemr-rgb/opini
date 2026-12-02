package isu

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Galat kurasi (dipetakan ke 404/400 oleh handler).
var (
	ErrNotFound = errors.New("isu tidak ditemukan")
	ErrInvalid  = errors.New("permintaan kurasi tidak valid")
)

// MaxJudul panjang maksimum nama isu (rune).
const MaxJudul = 120

// Aksi audit_log kurasi isu.
const (
	ActRename = "isu.ubah_nama"
	ActHide   = "isu.sembunyikan"
	ActShow   = "isu.tampilkan"
	ActMerge  = "isu.gabung"
)

func target(id int64) string { return fmt.Sprintf("issue:%d", id) }

func cleanJudul(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || utf8.RuneCountInString(s) > MaxJudul {
		return "", fmt.Errorf("%w: nama isu wajib 1–%d karakter", ErrInvalid, MaxJudul)
	}
	return s, nil
}

func withTx(ctx context.Context, pool *pgxpool.Pool, f func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("mulai transaksi kurasi: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := f(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit kurasi: %w", err)
	}
	return nil
}

type issueLock struct {
	judul    string
	hidden   bool
	merged   *int64
	runID    *int64
	surveyID *int64
}

func lockIssue(ctx context.Context, tx pgx.Tx, id int64) (issueLock, error) {
	var l issueLock
	err := tx.QueryRow(ctx, `SELECT judul, hidden, merged_into, topic_run_id, survey_id FROM issues WHERE id = $1 FOR UPDATE`, id).
		Scan(&l.judul, &l.hidden, &l.merged, &l.runID, &l.surveyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, fmt.Errorf("%w: %d", ErrNotFound, id)
	}
	if err != nil {
		return l, fmt.Errorf("kunci isu %d: %w", id, err)
	}
	return l, nil
}

// Rename mengubah nama isu; audit_log mencatat nama lama dan baru. Nama sama → tanpa perubahan/audit.
func Rename(ctx context.Context, pool *pgxpool.Pool, actor *int64, id int64, judul string) error {
	j, err := cleanJudul(judul)
	if err != nil {
		return err
	}
	return withTx(ctx, pool, func(tx pgx.Tx) error {
		l, err := lockIssue(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.merged != nil {
			return fmt.Errorf("%w: isu %d sudah digabung ke %d", ErrInvalid, id, *l.merged)
		}
		if l.judul == j {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET judul = $2, updated_at = now() WHERE id = $1`, id, j); err != nil {
			return fmt.Errorf("ubah nama isu %d: %w", id, err)
		}
		return audit(ctx, tx, actor, ActRename, target(id), map[string]any{"lama": l.judul, "baru": j})
	})
}

// SetHidden menyembunyikan/menampilkan isu (tidak tampil di Pencarian/daftar default). Idempoten.
func SetHidden(ctx context.Context, pool *pgxpool.Pool, actor *int64, id int64, hidden bool) error {
	return withTx(ctx, pool, func(tx pgx.Tx) error {
		l, err := lockIssue(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.merged != nil {
			return fmt.Errorf("%w: isu %d sudah digabung ke %d", ErrInvalid, id, *l.merged)
		}
		if l.hidden == hidden {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET hidden = $2, updated_at = now() WHERE id = $1`, id, hidden); err != nil {
			return fmt.Errorf("ubah visibilitas isu %d: %w", id, err)
		}
		act := ActShow
		if hidden {
			act = ActHide
		}
		return audit(ctx, tx, actor, act, target(id), map[string]any{"judul": l.judul})
	})
}

// Merge menggabungkan isu sources ke into: semua topik (issue_topics) sources dipindah ke into, sources
// ditandai merged_into + hidden. Semua isu harus satu topic_run dan belum digabung. audit_log mencatat
// asal, tujuan, dan topik yang dipindah (cukup untuk membatalkan secara manual).
func Merge(ctx context.Context, pool *pgxpool.Pool, actor *int64, into int64, sources []int64) error {
	src := slices.Clone(sources)
	slices.Sort(src)
	src = slices.Compact(src)
	if len(src) == 0 || slices.Contains(src, into) {
		return fmt.Errorf("%w: pilih isu lain untuk digabung (bukan isu tujuan)", ErrInvalid)
	}
	return withTx(ctx, pool, func(tx pgx.Tx) error {
		// kunci berurutan id naik agar dua penggabungan bersamaan tidak deadlock
		ids := append(slices.Clone(src), into)
		slices.Sort(ids)
		locks := map[int64]issueLock{}
		for _, id := range ids {
			l, err := lockIssue(ctx, tx, id)
			if err != nil {
				return err
			}
			if l.merged != nil {
				return fmt.Errorf("%w: isu %d sudah digabung ke %d", ErrInvalid, id, *l.merged)
			}
			locks[id] = l
		}
		dst := locks[into]
		judulAsal := make([]string, 0, len(src))
		for _, id := range src {
			l := locks[id]
			if !sameRun(l.runID, dst.runID) || !sameRun(l.surveyID, dst.surveyID) {
				return fmt.Errorf("%w: isu %d dan %d berasal dari run topik/survei berbeda", ErrInvalid, id, into)
			}
			judulAsal = append(judulAsal, l.judul)
		}
		var moved [][2]int64
		rows, err := tx.Query(ctx, `SELECT topic_run_id, topic_id FROM issue_topics WHERE issue_id = ANY($1) ORDER BY 1, 2`, src)
		if err != nil {
			return fmt.Errorf("baca topik isu asal: %w", err)
		}
		for rows.Next() {
			var r, t int64
			if err := rows.Scan(&r, &t); err != nil {
				rows.Close()
				return fmt.Errorf("scan topik isu asal: %w", err)
			}
			moved = append(moved, [2]int64{r, t})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("baca topik isu asal: %w", err)
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO issue_topics (issue_id, topic_run_id, topic_id)
SELECT $1, topic_run_id, topic_id FROM issue_topics WHERE issue_id = ANY($2)
ON CONFLICT DO NOTHING`, into, src); err != nil {
			return fmt.Errorf("pindah topik ke isu %d: %w", into, err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM issue_topics WHERE issue_id = ANY($1)`, src); err != nil {
			return fmt.Errorf("hapus topik isu asal: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET merged_into = $1, hidden = true, updated_at = now() WHERE id = ANY($2)`, into, src); err != nil {
			return fmt.Errorf("tandai isu asal: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE issues SET updated_at = now() WHERE id = $1`, into); err != nil {
			return fmt.Errorf("perbarui isu tujuan: %w", err)
		}
		return audit(ctx, tx, actor, ActMerge, target(into), map[string]any{
			"ke": into, "judul_ke": dst.judul, "dari": src, "judul_dari": judulAsal, "topik_dipindah": moved,
		})
	})
}

func sameRun(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

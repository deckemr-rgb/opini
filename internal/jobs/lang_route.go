package jobs

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/lang"
)

// DeleteNonIndonesianSentiment menghapus label sentimen & emosi model Indonesia untuk post yang bahasanya kini
// final non-Indonesia (KONSEP §7: post non-Indonesia tidak masuk sentimen Indonesia). Post yang dilabeli
// sementara saat ingest (prefilter ragu, mis. teks Jawa terbaca "id") dikoreksi di sini. Idempoten.
func DeleteNonIndonesianSentiment(ctx context.Context, db GPUDB, pks []int64) (int, error) {
	if len(pks) == 0 {
		return 0, nil
	}
	// semua model sentimen/emosi Indonesia: baseline w11wo dan multihead fine-tune (model_id dari heads.json).
	tag, err := db.Exec(ctx, `DELETE FROM labels l USING posts p
WHERE l.post_pk = ANY($1) AND l.task = ANY($2) AND p.post_pk = l.post_pk
  AND NOT `+lang.SentimentEligibleSQL, pks, []string{SentimentTask, EmotionTask})
	if err != nil {
		return 0, fmt.Errorf("hapus label sentimen post non-Indonesia (%d): %w", len(pks), err)
	}
	return int(tag.RowsAffected()), nil
}

// LangRouter menerapkan perubahan jalur bahasa (lang.OnRoute) untuk `opini lang glotlid|lingua`:
// hapus label sentimen post non-Indonesia, dan enqueue sentimen (prioritas batch) untuk post yang baru
// layak (mis. "ms" ragu → "id"). Embedding tidak terpengaruh (e5 multibahasa).
func LangRouter(pool *pgxpool.Pool) lang.OnRoute {
	return func(ctx context.Context, c lang.RouteChange) error {
		if _, err := DeleteNonIndonesianSentiment(ctx, pool, c.NotIndonesian); err != nil {
			return err
		}
		todo, err := UnlabeledSentiment(ctx, pool, c.ToIndonesian)
		if err != nil {
			return err
		}
		return EnqueueSentiment(ctx, pool, "", todo, PriorityBackfill)
	}
}

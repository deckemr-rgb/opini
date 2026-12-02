package jobs

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"time"
)

const briefTimeout = 4 * time.Minute

type BriefArgs struct {
	ID      int64 `json:"brief_id"`
	Seq     int   `json:"line"`
	Attempt int   `json:"attempt"`
	Check   bool  `json:"check"`
}

func (BriefArgs) Kind() string { return "brief_ground" }
func (BriefArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueGPU, Priority: 4, MaxAttempts: 6}
}
func EnqueueBrief(pool *pgxpool.Pool) func(context.Context, pgx.Tx, int64) error {
	return func(ctx context.Context, tx pgx.Tx, id int64) error {
		rows, err := tx.Query(ctx, "SELECT seq FROM brief_lines WHERE brief_id=$1 AND tag='p' ORDER BY seq", id)
		if err != nil {
			return err
		}
		seqs, err := pgx.CollectRows(rows, pgx.RowTo[int])
		if err != nil {
			return err
		}
		c, err := gpuInserter(pool)
		if err != nil {
			return err
		}
		for _, seq := range seqs {
			if _, err := c.InsertTx(ctx, tx, BriefArgs{ID: id, Seq: seq, Attempt: 1}, nil); err != nil {
				return err
			}
		}
		return nil
	}
}

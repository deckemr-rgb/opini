//go:build gpu

package jobs

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/brief"
	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/nlp"
	"github.com/riverqueue/river"
	"log/slog"
	"time"
)

type briefWorker struct {
	river.WorkerDefaults[BriefArgs]
	pool            *pgxpool.Pool
	owner           *gpuown.Coordinator
	slot            *ORTSlot
	log             *slog.Logger
	opts            nlp.Options
	endpoint, model string
}

func (w *briefWorker) Timeout(*river.Job[BriefArgs]) time.Duration { return briefTimeout }
func (w *briefWorker) Work(ctx context.Context, j *river.Job[BriefArgs]) error {
	a := j.Args
	if w.owner == nil {
		return errors.New("koordinator GPU wajib untuk brief")
	}
	var snap int64
	var ref, reason, claim, quote string
	var attempts int
	var checked *bool
	err := w.pool.QueryRow(ctx, `SELECT b.snapshot_id,l.ref,l.reason,l.claim,l.quote,l.attempts,l.checked FROM briefs b JOIN brief_lines l ON l.brief_id=b.id WHERE b.id=$1 AND l.seq=$2 AND l.tag='p' AND b.status='draf'`, a.ID, a.Seq).Scan(&snap, &ref, &reason, &claim, &quote, &attempts, &checked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if attempts != a.Attempt-1 || checked != nil && *checked {
		return nil
	}
	records, err := brief.Evidence(ctx, w.pool, snap, map[string]bool{ref: true})
	if err != nil {
		return err
	}
	r, ok := records[ref]
	verdict := false
	next := a
	sendNext := false
	if !ok {
		reason = "Post sudah ditarik"
		claim = ""
		quote = ""
	} else {
		kind, need := gpuown.KindLLM, 1800
		if a.Check {
			kind, need = gpuown.KindEncoder, 1700
		}
		lease, err := w.owner.Acquire(ctx, gpuown.Request{Kind: kind, Priority: 4, NeedMB: need})
		if err != nil {
			if d, ok := gpuown.SnoozeFor(err, jobSnoozes(j.Metadata)); ok {
				return river.JobSnooze(d)
			}
			return err
		}
		defer lease.End()
		work, cancel := lease.Context(ctx)
		defer cancel()
		if !a.Check {
			c, err := brief.Generate(work, w.endpoint, w.model, r.Text, reason)
			if err != nil {
				return err
			}
			claim, quote = c.Claim, c.Quote
			if err := brief.CheckText(c, r.Text); err != nil {
				reason = err.Error()
			} else {
				reason = "Menunggu cek entailment ONNX"
				sendNext = true
				next.Check = true
			}
		} else {
			unlock := w.slot.Acquire("nli", func() error { return nil })
			defer unlock()
			var vramErr error
			if w.opts.Device == nlp.DeviceCUDA {
				vramErr = sessionVRAM(work, w.slot, "nli", nvidiaFreeMB, need, w.log, true)
			}
			if err := vramErr; err != nil {
				if d, ok := SentimentSnooze(err, jobSnoozes(j.Metadata)); ok {
					return river.JobSnooze(d)
				}
				return err
			}
			scores, err := nlp.Entailment(work, w.opts, [][2]string{{quote, claim}})
			if err != nil {
				return err
			}
			verdict = scores[0] >= 0.70
			reason = fmt.Sprintf("Entailment ONNX %.3f (ambang 0.70)", scores[0])
		}
	}
	var result *bool
	newAttempts := attempts
	if !sendNext {
		newAttempts++
		result = &verdict
		if ok && !verdict && newAttempts < brief.MaxAttempts {
			next.Attempt++
			next.Check = false
			sendNext = true
		}
	}
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(641067301)"); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE brief_lines SET claim=$3,quote=$4,checked=$5,reason=$6,attempts=$7 WHERE brief_id=$1 AND seq=$2 AND attempts=$8 AND checked IS NOT TRUE AND EXISTS(SELECT 1 FROM briefs b JOIN snapshot_records s ON s.snapshot_id=b.snapshot_id JOIN posts p ON p.post_pk=s.post_pk WHERE b.id=$1 AND b.status='draf' AND s.post_pk::text=brief_lines.ref AND p.availability='active' AND s.public_sha256 IS NULL)`, a.ID, a.Seq, claim, quote, result, reason, newAttempts, attempts)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	if sendNext {
		c, err := gpuInserter(w.pool)
		if err != nil {
			return err
		}
		if _, err := c.InsertTx(ctx, tx, next, nil); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

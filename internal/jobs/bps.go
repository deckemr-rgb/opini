package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/bps"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

func init() { collect.Register(bps.Collector{}) }

type BPSArgs struct {
	Output string `json:"output"`
}

func (BPSArgs) Kind() string { return "bps_statistik" }

type bpsWorker struct{ river.WorkerDefaults[BPSArgs] }

func (w *bpsWorker) Timeout(*river.Job[BPSArgs]) time.Duration { return 6 * time.Minute }
func (w *bpsWorker) NextRetry(job *river.Job[BPSArgs]) time.Time {
	return time.Now().Add(2 * time.Second)
}
func (w *bpsWorker) Work(ctx context.Context, job *river.Job[BPSArgs]) error {
	c, ok := collect.Get(bps.Name)
	if !ok {
		return fmt.Errorf("collector %s belum terdaftar", bps.Name)
	}
	// A statistics package is published atomically by the collector. Only the receipt
	// enters River. Numeric cells never enter media posts or prose enrichment.
	out := make(chan collect.RawItem, 1)
	_, err := c.Collect(ctx, collect.Request{RunID: job.ID, Query: job.Args.Output}, out)
	if err != nil {
		return err
	}
	select {
	case receipt := <-out:
		var result map[string]any
		if err := json.Unmarshal(receipt.Raw, &result); err != nil {
			return err
		}
		return river.RecordOutput(ctx, result)
	default:
		return fmt.Errorf("collector BPS tidak menerbitkan paket")
	}
}

// StartBPS processes exclusively its private queue through the same River instance and registry.
func StartBPS(ctx context.Context, pool *pgxpool.Pool, output, queue string) (int64, error) {
	ws := river.NewWorkers()
	river.AddWorker(ws, &bpsWorker{})
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Workers: ws, LeaderElectionDisabled: true, Queues: map[string]river.QueueConfig{queue: {MaxWorkers: 1}}, FetchPollInterval: 200 * time.Millisecond})
	if err != nil {
		return 0, err
	}
	job, err := c.Insert(ctx, BPSArgs{Output: output}, &river.InsertOpts{Queue: queue, MaxAttempts: 3})
	if err != nil {
		return 0, err
	}
	if err = c.Start(ctx); err != nil {
		return job.Job.ID, err
	}
	defer c.Stop(context.Background())
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return job.Job.ID, ctx.Err()
		case <-ticker.C:
		}
		row, err := c.JobGet(ctx, job.Job.ID)
		if err != nil {
			return job.Job.ID, err
		}
		switch row.State {
		case "completed":
			return row.ID, nil
		case "cancelled", "discarded":
			return row.ID, fmt.Errorf("job BPS %d %s: %v", row.ID, row.State, row.Errors)
		}
	}
}

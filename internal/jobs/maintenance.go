package jobs

import (
	"context"
	"github.com/opini-riset/opini/internal/retention"
	"github.com/riverqueue/river"
	"time"
)

type RetentionArgs struct{}

func (RetentionArgs) Kind() string { return "retention" }

type LinkcheckArgs struct{}

func (LinkcheckArgs) Kind() string { return "linkcheck" }

type retentionWorker struct {
	river.WorkerDefaults[RetentionArgs]
	d *Deps
}

func (w *retentionWorker) Work(ctx context.Context, j *river.Job[RetentionArgs]) error {
	if _, err := retention.Expire(ctx, w.d.DB, w.d.DataDir); err != nil {
		return err
	}
	return retention.Drain(ctx, w.d.DB, w.d.DataDir)
}

type linkcheckWorker struct {
	river.WorkerDefaults[LinkcheckArgs]
	d *Deps
}

func (w *linkcheckWorker) Work(ctx context.Context, j *river.Job[LinkcheckArgs]) error {
	if err := retention.CaptureCited(ctx, w.d.DB, w.d.DataDir); err != nil {
		return err
	}
	return retention.CheckLinks(ctx, w.d.DB, w.d.HTTP, 25)
}
func maintenanceSchedule(d *Deps) []*river.PeriodicJob {
	if d.TeamCollector || d.DataDir == "" {
		return nil
	}
	makeJob := func(id string, args river.JobArgs, period time.Duration) *river.PeriodicJob {
		return river.NewPeriodicJob(river.PeriodicInterval(period), func() (river.JobArgs, *river.InsertOpts) {
			return args, &river.InsertOpts{Queue: QueueLinkResolve, UniqueOpts: river.UniqueOpts{ByPeriod: period}}
		}, &river.PeriodicJobOpts{ID: id, RunOnStart: true})
	}
	return []*river.PeriodicJob{makeJob("opini-retention", RetentionArgs{}, time.Hour), makeJob("opini-linkcheck", LinkcheckArgs{}, 10*time.Minute)}
}

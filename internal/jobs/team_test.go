package jobs

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/testpg"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTeamConsumesCollectionOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = MigrateRiver(ctx, db, nil); err != nil {
		t.Fatal(err)
	}
	producer, err := river.NewClient(riverpgxv5.New(db), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var jobs []int64
	for _, q := range []string{QueueCollect, QueueCollectRiset, QueueGPU} {
		j, err := producer.Insert(ctx, CollectArgs{RunID: -100}, &river.InsertOpts{Queue: q})
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, j.Job.ID)
	}
	dir := t.TempDir()
	key := make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "opini.env"), []byte("OPINI_INSTANCE_KEY="+base64.StdEncoding.EncodeToString(key)), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{DataDir: dir, TmpDir: dir, SecretsDir: dir, ThumbsDir: dir, ModelsDir: dir}
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- StartTeamCollector(workerCtx, cfg, db, slog.New(slog.DiscardHandler)) }()
	defer func() { stop(); <-done }()
	for ctx.Err() == nil {
		var finished, idle int
		err = db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE queue IN ('collect','collect_riset') AND state='cancelled' AND attempt=1),count(*) FILTER (WHERE queue='gpu' AND state='available' AND attempt=0) FROM river_job WHERE id=ANY($1)`, jobs).Scan(&finished, &idle)
		if err != nil {
			t.Fatal(err)
		}
		if finished == 2 && idle == 1 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal(fmt.Errorf("antrean tim tidak diproses: %w", ctx.Err()))
}

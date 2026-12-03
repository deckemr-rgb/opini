package jobs

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// fakeSentimentWorker pengganti sentimentWorker (build tag gpu) untuk uji di Windows.
type fakeSentimentWorker struct {
	river.WorkerDefaults[SentimentArgs]
}

func (fakeSentimentWorker) Timeout(*river.Job[SentimentArgs]) time.Duration { return sentimentTimeout }
func (fakeSentimentWorker) Work(context.Context, *river.Job[SentimentArgs]) error {
	return nil
}

// fakeEmbedWorker pengganti embedWorker (build tag gpu) untuk uji di Windows.
type fakeEmbedWorker struct {
	river.WorkerDefaults[EmbedArgs]
}

func (fakeEmbedWorker) Timeout(*river.Job[EmbedArgs]) time.Duration { return embedTimeout }
func (fakeEmbedWorker) Work(context.Context, *river.Job[EmbedArgs]) error {
	return nil
}

// fakeNERWorker pengganti nerWorker (build tag gpu).
type fakeNERWorker struct {
	river.WorkerDefaults[NERArgs]
}

func (fakeNERWorker) Timeout(*river.Job[NERArgs]) time.Duration       { return nerTimeout }
func (fakeNERWorker) Work(context.Context, *river.Job[NERArgs]) error { return nil }

// registered: true bila kind sudah terdaftar (AddWorkerSafely menolak pendaftaran ganda).
func registered[T river.JobArgs](ws *river.Workers) bool {
	return river.AddWorkerSafely(ws, &stubWorker[T]{}) != nil
}

func coversAll(t *testing.T, name string, mk func() *river.Workers) {
	t.Helper()
	checks := map[string]func(*river.Workers) bool{
		RetentionArgs{}.Kind():     registered[RetentionArgs],
		LinkcheckArgs{}.Kind():     registered[LinkcheckArgs],
		OpinionArgs{}.Kind():       registered[OpinionArgs],
		BriefArgs{}.Kind():         registered[BriefArgs],
		CollectArgs{}.Kind():       registered[CollectArgs],
		ThumbsArgs{}.Kind():        registered[ThumbsArgs],
		EnrichArticleArgs{}.Kind(): registered[EnrichArticleArgs],
		LinkResolveArgs{}.Kind():   registered[LinkResolveArgs],
		SentimentArgs{}.Kind():     registered[SentimentArgs],
		EmbedArgs{}.Kind():         registered[EmbedArgs],
		NERArgs{}.Kind():           registered[NERArgs],
		TranscriptArgs{}.Kind():    registered[TranscriptArgs],
	}
	if len(checks) != len(allJobKinds) {
		t.Fatalf("daftar cek %d kind, allJobKinds %d — kind baru belum diuji", len(checks), len(allJobKinds))
	}
	for _, k := range allJobKinds {
		c, ok := checks[k]
		if !ok {
			t.Fatalf("kind %q tanpa cek", k)
		}
		if !c(mk()) {
			t.Errorf("%s: kind %q tidak terdaftar — rescuer leader akan membuang job macet kind ini", name, k)
		}
	}
}

func TestWorkerSetsCoverAllKinds(t *testing.T) {
	d := &Deps{Log: slog.New(slog.DiscardHandler)}
	coversAll(t, "opini.exe", func() *river.Workers { return mainWorkers(d) })
	coversAll(t, "opini-gpu", func() *river.Workers {
		return gpuWorkers(fakeSentimentWorker{}, fakeEmbedWorker{}, fakeNERWorker{}, d.Log, nil, nil)
	})
	// model NER belum ada: kind ner tetap terdaftar (stub) agar job macet tidak dibuang
	coversAll(t, "opini-gpu tanpa NER", func() *river.Workers {
		return gpuWorkers(fakeSentimentWorker{}, fakeEmbedWorker{}, nil, d.Log, nil, nil)
	})
	// kind ner terdaftar (worker asli; stub tidak menimpanya)
	ws := gpuWorkers(fakeSentimentWorker{}, fakeEmbedWorker{}, fakeNERWorker{}, d.Log, nil, nil)
	if river.AddWorkerSafely(ws, fakeNERWorker{}) == nil {
		t.Fatal("kind ner belum terdaftar")
	}

	// timeout stub = timeout worker asli (keputusan rescuer sama di kedua proses)
	if (&thumbsWorker{}).Timeout(nil) != thumbsTimeout || (&enrichWorker{}).Timeout(nil) != enrichTimeout ||
		(&linkResolveWorker{}).Timeout(nil) != linkResolveTimeout || (&collectWorker{}).Timeout(nil) != collectTimeout ||
		(&transcriptWorker{}).Timeout(nil) != transcriptTimeout {
		t.Fatal("konstanta timeout stub tidak sama dengan Timeout worker asli")
	}

	// stub yang sempat menerima job: snooze, bukan galat/kerja
	err := (&stubWorker[SentimentArgs]{log: d.Log}).Work(context.Background(),
		&river.Job[SentimentArgs]{JobRow: &rivertype.JobRow{ID: 1, Kind: "sentiment", Queue: QueueGPU}})
	var se *river.JobSnoozeError
	if !asSnooze(err, &se) || se.Duration != stubSnooze {
		t.Fatalf("stub mestinya snooze %v, dapat %v", stubSnooze, err)
	}
}

func asSnooze(err error, out **river.JobSnoozeError) bool {
	se, ok := err.(*river.JobSnoozeError)
	if ok {
		*out = se
	}
	return ok
}

// stuckJob mengubah job menjadi 'running' dengan attempted_at 1 jam lalu (proses pemilik mati di
// tengah job: OOM-kill / docker stop).
func stuckJob(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id int64) {
	t.Helper()
	if _, err := pool.Exec(ctx, `UPDATE river_job SET state = 'running', attempt = 1,
		attempted_at = now() - interval '1 hour', attempted_by = ARRAY['mati'] WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

func waitNotRunning(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id int64) string {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for {
		var st string
		if err := pool.QueryRow(ctx, `SELECT state::text FROM river_job WHERE id = $1`, id).Scan(&st); err != nil {
			t.Fatal(err)
		}
		if st != "running" || time.Now().After(deadline) {
			return st
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// TestRescuerTidakMembuangKindProsesLain (P/K-02): klien opini.exe (leader) menyelamatkan job
// sentiment macet menjadi retryable, dan klien opini-gpu (leader) menyelamatkan job collect macet —
// sebelumnya keduanya di-discard River karena kind tidak terdaftar di leader.
func TestRescuerTidakMembuangKindProsesLain(t *testing.T) {
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := MigrateRiver(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	ins, err := gpuInserter(pool)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)

	run := func(t *testing.T, c *river.Client[pgx.Tx], id int64) {
		t.Helper()
		stuckJob(t, ctx, pool, id)
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		if err := c.Start(cctx); err != nil {
			t.Fatal(err)
		}
		defer func() {
			sc, c2 := context.WithTimeout(context.Background(), 10*time.Second)
			defer c2()
			_ = c.Stop(sc)
		}()
		// retryable → (scheduler) available: keduanya berarti diselamatkan; discarded = hilang.
		st := waitNotRunning(t, ctx, pool, id)
		var nerr int
		if err := pool.QueryRow(ctx, `SELECT COALESCE(cardinality(errors), 0) FROM river_job WHERE id = $1`, id).Scan(&nerr); err != nil {
			t.Fatal(err)
		}
		if (st != "retryable" && st != "available") || nerr == 0 {
			t.Fatalf("job %d macet berstatus %q (galat rescue %d) setelah rescuer, ingin retryable/available (bukan discarded)", id, st, nerr)
		}
	}

	t.Run("opini.exe menyelamatkan sentiment", func(t *testing.T) {
		r, err := ins.Insert(ctx, SentimentArgs{PostPKs: []int64{1, 2}, SessionID: "s"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		d := &Deps{DB: pool, Log: log}
		// antrean thumbs saja: klien punya Queues → elector + maintenance (rescuer) berjalan.
		c, err := NewClientWith(d, map[string]int{QueueThumbs: 1})
		if err != nil {
			t.Fatal(err)
		}
		run(t, c, r.Job.ID)
	})

	t.Run("opini-gpu menyelamatkan collect", func(t *testing.T) {
		r, err := ins.Insert(ctx, CollectArgs{RunID: 1}, &river.InsertOpts{Queue: QueueCollect})
		if err != nil {
			t.Fatal(err)
		}
		// konfigurasi sama dengan startGPU (gpu_worker_gpu.go)
		c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
			Logger:               riverLogger(log),
			Workers:              gpuWorkers(fakeSentimentWorker{}, fakeEmbedWorker{}, fakeNERWorker{}, log, nil, nil),
			Queues:               map[string]river.QueueConfig{QueueGPU: {MaxWorkers: 1}},
			JobTimeout:           sentimentTimeout,
			RescueStuckJobsAfter: 15 * time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		run(t, c, r.Job.ID)
	})
}

// opini-gpu tanpa model NER: job ner baru ditunda (tidak dibuang), job yang melewati NERJobTTL
// diselesaikan agar tidak menumpuk tanpa batas di antrean gpu.
func TestNERUnavailableWorker(t *testing.T) {
	w := &nerUnavailableWorker{log: slog.New(slog.DiscardHandler)}
	if w.Timeout(nil) != nerTimeout {
		t.Fatal("timeout harus sama dengan worker ner asli")
	}
	job := func(age time.Duration) *river.Job[NERArgs] {
		return &river.Job[NERArgs]{JobRow: &rivertype.JobRow{ID: 1, CreatedAt: time.Now().Add(-age)}, Args: NERArgs{PostPKs: []int64{1}}}
	}
	var snooze *river.JobSnoozeError
	if err := w.Work(context.Background(), job(time.Minute)); !errors.As(err, &snooze) || snooze.Duration != nerUnavailableSnooze {
		t.Fatalf("job baru harus ditunda %v: %v", nerUnavailableSnooze, err)
	}
	if err := w.Work(context.Background(), job(NERJobTTL+time.Minute)); err != nil {
		t.Fatalf("job kedaluwarsa harus selesai tanpa galat: %v", err)
	}
	// gpuWorkers(…, nil, …) memakai worker ini (bukan stub generik yang menunda tanpa batas)
	ws := gpuWorkers(fakeSentimentWorker{}, fakeEmbedWorker{}, nil, slog.New(slog.DiscardHandler), nil, nil)
	if river.AddWorkerSafely(ws, &nerUnavailableWorker{}) == nil {
		t.Fatal("kind ner tidak terdaftar")
	}
}

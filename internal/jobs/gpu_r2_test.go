package jobs

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// P/K-09: nvidia-smi gagal → job ditunda (fail-closed), sesi ORT tidak dibuat, batch tidak dijalankan.
func TestCheckVRAMGagalMenunda(t *testing.T) {
	ctx := context.Background()
	fc := &fakeClassifier{}
	created := 0
	fail := true
	p := &SentimentProcessor{
		Log:           slog.New(slog.DiscardHandler),
		NewClassifier: func(context.Context) (nlp.Classifier, error) { created++; return fc, nil },
		FreeVRAM: func(context.Context) (int, error) {
			if fail {
				return 0, errors.New("nvidia-smi: exit status 9")
			}
			return 8000, nil
		},
		NeedSessionMB: 1500, NeedBatchMB: 300,
	}
	err := p.Warm(ctx)
	if !errors.Is(err, ErrVRAMTakDiketahui) || created != 0 {
		t.Fatalf("sebelum sesi: ingin ErrVRAMTakDiketahui tanpa sesi, dapat err=%v sesi=%d", err, created)
	}
	if d, ok := SentimentSnooze(err, 0); !ok || d != vramSnooze {
		t.Fatalf("galat VRAM tak diketahui mestinya di-snooze, dapat %v %v", d, ok)
	}
	// sesi sudah ada: cek per batch juga menunda
	fail = false
	if err := p.Warm(ctx); err != nil || created != 1 {
		t.Fatalf("warm: %v sesi %d", err, created)
	}
	fail = true
	p.mu.Lock()
	_, err = p.classifier(ctx)
	p.mu.Unlock()
	if !errors.Is(err, ErrVRAMTakDiketahui) {
		t.Fatalf("batch dengan VRAM tak diketahui mestinya ditunda, dapat %v", err)
	}
}

func TestSentimentSnoozeDanKedaluwarsa(t *testing.T) {
	unk := errors.Join(ErrVRAMTakDiketahui, errors.New("timeout"))
	if _, ok := SentimentSnooze(unk, VRAMUnknownMaxSnoozes-1); !ok {
		t.Fatal("di bawah batas mestinya snooze")
	}
	if _, ok := SentimentSnooze(unk, VRAMUnknownMaxSnoozes); ok {
		t.Fatal("lewat batas snooze mestinya galat biasa (memakai attempt), bukan snooze selamanya")
	}
	if _, ok := SentimentSnooze(ErrVRAMKurang, 1000); !ok {
		t.Fatal("VRAM kurang selalu snooze")
	}
	if _, ok := SentimentSnooze(errors.New("lain"), 0); ok {
		t.Fatal("galat lain tidak di-snooze")
	}
	now := time.Now()
	if SentimentExpired(now.Add(-time.Minute), now) || !SentimentExpired(now.Add(-SentimentJobTTL-time.Second), now) ||
		SentimentExpired(time.Time{}, now) {
		t.Fatal("aturan kedaluwarsa")
	}
}

// F/P-3: enqueue sentimen hanya untuk post yang belum berlabel (model kini) dan belum menunggu di
// job sentiment yang masih berlaku.
func TestEnqueueSentimentHanyaBelumBerlabel(t *testing.T) {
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
	ins := func(id string) int64 {
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, title, text, text_norm, collector)
			VALUES ('news', $1, $1, $1, 'judul', 'teks', 'teks', 'gdelt') RETURNING post_pk`, "https://x.test/"+id).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		return pk
	}
	label := func(pk int64, version string) {
		if _, err := pool.Exec(ctx, `INSERT INTO labels (post_pk, task, label, score, model_id, model_version)
			VALUES ($1, $2, 'neu', 0.5, $3, $4)`, pk, SentimentTask, SentimentModelID, version); err != nil {
			t.Fatal(err)
		}
	}
	pBerlabel := ins("berlabel")
	pVersiLama := ins("versi-lama")
	pBaru := ins("baru")
	pTertunda := ins("tertunda")
	pBacklog := ins("backlog")
	label(pBerlabel, SentimentModelVersion)
	label(pVersiLama, "versi-lama")

	// job tertunda yang masih berlaku (run varian lain) dan job backlog yang sudah kedaluwarsa
	if err := EnqueueSentiment(ctx, pool, "", []int64{pTertunda}, PrioritySession); err != nil {
		t.Fatal(err)
	}
	if err := EnqueueSentiment(ctx, pool, "", []int64{pBacklog}, PrioritySession); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE river_job SET created_at = now() - interval '2 hours'
		WHERE kind = 'sentiment' AND args->'post_pks' @> to_jsonb($1::bigint)`, pBacklog); err != nil {
		t.Fatal(err)
	}
	var before int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'sentiment'`).Scan(&before); err != nil {
		t.Fatal(err)
	}

	d := &Deps{DB: pool, Log: slog.New(slog.DiscardHandler)}
	d.enqueueSentiment(ctx, "11111111-1111-1111-1111-111111111111",
		[]int64{pBerlabel, pVersiLama, pBaru, pTertunda, pBacklog})

	rows, err := pool.Query(ctx, `SELECT pk FROM river_job j, jsonb_array_elements_text(j.args->'post_pks') AS pk
		WHERE j.kind = 'sentiment' AND j.args->>'session_id' = '11111111-1111-1111-1111-111111111111'`)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		var pk int64
		for _, c := range s {
			pk = pk*10 + int64(c-'0')
		}
		got = append(got, pk)
	}
	rows.Close()
	slices.Sort(got)
	want := []int64{pVersiLama, pBaru, pBacklog}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("pk ter-enqueue %v, ingin %v (berlabel=%d tertunda=%d tidak boleh)", got, want, pBerlabel, pTertunda)
	}

	// semua sudah berlabel/tertunda → tidak ada job baru sama sekali
	var after1 int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'sentiment'`).Scan(&after1)
	d.enqueueSentiment(ctx, "11111111-1111-1111-1111-111111111111", []int64{pBerlabel, pBaru, pTertunda})
	var after2 int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'sentiment'`).Scan(&after2)
	if after1 != before+1 || after2 != after1 {
		t.Fatalf("jumlah job: awal %d, setelah enqueue %d, setelah enqueue ulang %d", before, after1, after2)
	}
}

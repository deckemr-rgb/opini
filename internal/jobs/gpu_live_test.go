package jobs_test

// Uji end-to-end NYATA sentimen live: collector nyata (internet) + container opini-gpu (CUDA) yang memakai
// DB uji yang SAMA (opini-test-pg-*, dijangkau container lewat host.docker.internal). Terpisah dari
// gpu_test.go (package jobs) karena butuh paket search (search -> jobs: siklus impor bila package jobs).
//
// Jalankan (Windows, Docker Desktop + GPU, image opini-gpu:dev sudah ada):
//   OPINI_LIVE_GPU=1 go test -run TestLiveGPUSentimen -v -timeout 15m ./internal/jobs/
// Container opini-gpu utama sebaiknya dihentikan dulu (pemilik tunggal GPU): docker stop opini-gpu

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/search"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func vramUsedMB() (int, error) {
	out, err := exec.Command("nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits", "-i", "0").Output()
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]))
}

func TestLiveGPUSentimen(t *testing.T) {
	if os.Getenv("OPINI_LIVE_GPU") != "1" {
		t.Skip("set OPINI_LIVE_GPU=1 untuk uji live GPU")
	}
	image := os.Getenv("OPINI_GPU_IMAGE")
	if image == "" {
		image = "opini-gpu:dev"
	}
	models := os.Getenv("OPINI_MODELS_HOST")
	if models == "" {
		models = `E:/opini-data/models`
	}
	u := testpg.Start(t)
	pu, err := url.Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	// skema River lebih dulu (container juga memigrasi; hindari balapan)
	{
		p0, err := store.Open(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		err = jobs.MigrateRiver(ctx, p0, nil)
		p0.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	vBase, _ := vramUsedMB()
	// --- container opini-gpu uji pada DB uji yang sama ---
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	name := "opini-test-gpu-" + hex.EncodeToString(b)
	dbInContainer := fmt.Sprintf("postgres://opini:test@host.docker.internal:%s/opini?sslmode=disable", pu.Port())
	out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "--gpus", "all",
		"--add-host", "host.docker.internal:host-gateway", "--memory", "4g",
		"-e", "OPINI_DB_URL="+dbInContainer, "-e", "OPINI_DATA=/data", "-e", "OPINI_MODELS_DIR=/models",
		"-e", "OPINI_OLLAMA_URL=http://host.docker.internal:11434",
		"-v", models+":/models:ro", image, "worker", "--queues", "gpu").CombinedOutput()
	if err != nil {
		t.Fatalf("docker run %s: %v: %s", name, err, out)
	}
	t.Cleanup(func() {
		logs, _ := exec.Command("docker", "logs", "--tail", "40", name).CombinedOutput()
		t.Logf("--- log %s (ekor) ---\n%s", name, logs)
		_ = exec.Command("docker", "rm", "-f", name).Run()
	})

	// pantau VRAM puncak selama uji
	var vmu sync.Mutex
	vPeak := vBase
	vctx, vstop := context.WithCancel(ctx)
	defer vstop()
	go func() {
		tk := time.NewTicker(300 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-vctx.Done():
				return
			case <-tk.C:
				if v, err := vramUsedMB(); err == nil {
					vmu.Lock()
					vPeak = max(vPeak, v)
					vmu.Unlock()
				}
			}
		}
	}()

	tWarm := time.Now()
	for {
		logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
		if strings.Contains(string(logs), "worker gpu berjalan") {
			break
		}
		if time.Since(tWarm) > 3*time.Minute || ctx.Err() != nil {
			t.Fatalf("opini-gpu uji tidak siap:\n%s", logs)
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Logf("opini-gpu uji siap (sesi ORT dibuat) dalam %s", time.Since(tWarm).Round(100*time.Millisecond))
	vWarm, _ := vramUsedMB()

	// --- worker collect opini.exe (kode sama dengan serve --with-worker) ---
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	keys, _ := pseudo.NewKeys(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	deps := &jobs.Deps{DB: pool, Keys: keys, HTTP: netsafe.NewClient(netsafe.Options{}), Log: log}
	rc, err := jobs.NewClientWith(deps, map[string]int{jobs.QueueCollect: 6})
	if err != nil {
		t.Fatal(err)
	}
	if err := rc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { sc, c := context.WithTimeout(context.Background(), 10*time.Second); defer c(); _ = rc.Stop(sc) }()

	// LISTEN post_updates: hitung notifikasi yang memicu chip/donut live
	lc, err := pgx.Connect(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer lc.Close(context.Background())
	if _, err := lc.Exec(ctx, "LISTEN "+jobs.ChanPostUpdates); err != nil {
		t.Fatal(err)
	}
	var nmu sync.Mutex
	notifPKs := 0
	go func() {
		for {
			n, err := lc.WaitForNotification(vctx)
			if err != nil {
				return
			}
			var p struct {
				PKs []int64 `json:"pks"`
			}
			if json.Unmarshal([]byte(n.Payload), &p) == nil {
				nmu.Lock()
				notifPKs += len(p.PKs)
				nmu.Unlock()
			}
		}
	}()

	// teks sangat panjang (≈2.000 token) harus terpotong 128 token oleh tokenizer, bukan galat ORT
	var longPK int64
	long := strings.Repeat("Banjir kembali merendam permukiman warga di Jakarta Timur dan pemerintah dinilai lamban menangani pengungsi. ", 120)
	if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, title, text, text_norm, collector)
		VALUES ('news', 'uji-panjang', 'https://x.test/panjang', 'https://x.test/panjang', 'Uji teks panjang', $1, lower($1), 'uji') RETURNING post_pk`, long).Scan(&longPK); err != nil {
		t.Fatal(err)
	}
	if err := jobs.EnqueueSentiment(ctx, pool, "", []int64{longPK}, 3); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		var lab string
		if pool.QueryRow(ctx, `SELECT label FROM labels WHERE post_pk=$1`, longPK).Scan(&lab) == nil {
			t.Logf("HASIL teks panjang (%d byte) berlabel %s", len(long), lab)
			break
		}
		if i > 120 {
			t.Fatal("teks panjang tidak berlabel dalam 30 s (lihat log container)")
		}
		time.Sleep(250 * time.Millisecond)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM posts WHERE post_pk=$1`, longPK); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	start := time.Now()
	sid, err := search.CreateSession(ctx, pool, rc, 0, search.CreateReq{Query: "banjir Jakarta", Channels: []string{"news", "youtube"},
		Since: now.Add(-7 * 24 * time.Hour), Until: now, Mode: search.ModeCepat})
	if err != nil {
		t.Fatal(err)
	}
	// latensi per post = (now() DB saat label pertama kali terlihat) - posts.first_collected_at (jam DB sama)
	seen := map[int64]float64{}
	var firstLabel time.Duration
	var doneAt time.Time
	for ctx.Err() == nil {
		rows, err := pool.Query(ctx, `SELECT l.post_pk, extract(epoch FROM now() - p.first_collected_at)
			FROM labels l JOIN posts p USING (post_pk) WHERE l.task = 'sentiment'`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var pk int64
			var lat float64
			if err := rows.Scan(&pk, &lat); err != nil {
				t.Fatal(err)
			}
			if _, ok := seen[pk]; !ok {
				seen[pk] = lat
				if firstLabel == 0 {
					firstLabel = time.Since(start)
				}
			}
		}
		rows.Close()
		var st string
		var nPosts, nPending int
		_ = pool.QueryRow(ctx, `SELECT status FROM search_sessions WHERE id=$1::uuid`, sid).Scan(&st)
		_ = pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE NOT EXISTS (SELECT 1 FROM labels l WHERE l.post_pk = p.post_pk
			AND l.task='sentiment') AND (coalesce(p.title,'') <> '' OR p.text <> '')) FROM posts p`).Scan(&nPosts, &nPending)
		if st == "selesai" && doneAt.IsZero() {
			doneAt = time.Now()
		}
		// selesai: sesi tutup dan semua post bertekst sudah berlabel (atau 60 s setelah sesi tutup)
		if !doneAt.IsZero() && (nPending == 0 || time.Since(doneAt) > 60*time.Second) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	vstop()

	lats := make([]float64, 0, len(seen))
	for _, l := range seen {
		lats = append(lats, l)
	}
	sort.Float64s(lats)
	pct := func(p float64) float64 {
		if len(lats) == 0 {
			return 0
		}
		return lats[min(len(lats)-1, int(p*float64(len(lats)-1)+0.5))]
	}
	within := 0
	for _, l := range lats {
		if l <= 15 {
			within++
		}
	}
	var nPosts, nNoText int
	_ = pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE coalesce(title,'') = '' AND text = '') FROM posts`).Scan(&nPosts, &nNoText)
	dist := map[string]int{}
	rows, err := pool.Query(context.Background(), `SELECT label, count(*) FROM labels WHERE task='sentiment' GROUP BY label`)
	if err == nil {
		for rows.Next() {
			var l string
			var n int
			_ = rows.Scan(&l, &n)
			dist[l] = n
		}
		rows.Close()
	}
	var mid, mv string
	_ = pool.QueryRow(context.Background(), `SELECT min(model_id), min(model_version) FROM labels`).Scan(&mid, &mv)
	var nJobs, nDone int
	_ = pool.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE state='completed') FROM river_job WHERE kind='sentiment'`).Scan(&nJobs, &nDone)
	var jobMS []float64
	jr, err := pool.Query(context.Background(), `SELECT extract(epoch FROM finalized_at - created_at)*1000 FROM river_job WHERE kind='sentiment' AND state='completed'`)
	if err == nil {
		for jr.Next() {
			var ms float64
			_ = jr.Scan(&ms)
			jobMS = append(jobMS, ms)
		}
		jr.Close()
	}
	sort.Float64s(jobMS)
	st, err := search.ComputeStats(context.Background(), pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	nmu.Lock()
	np := notifPKs
	nmu.Unlock()
	vmu.Lock()
	peak := vPeak
	vmu.Unlock()

	t.Logf("HASIL sesi=%s post=%d (tanpa teks %d) berlabel=%d post_updates_pks=%d", sid, nPosts, nNoText, len(seen), np)
	t.Logf("HASIL label pertama %.1fs setelah submit; latensi post->label p50=%.2fs p95=%.2fs max=%.2fs; <=15s: %d/%d",
		firstLabel.Seconds(), pct(0.5), pct(0.95), pct(1), within, len(lats))
	if len(jobMS) > 0 {
		t.Logf("HASIL job sentiment %d (completed %d), insert->selesai p50=%.0fms max=%.0fms", nJobs, nDone, jobMS[len(jobMS)/2], jobMS[len(jobMS)-1])
	}
	t.Logf("HASIL distribusi %v; model %s @ %s", dist, mid, mv)
	t.Logf("HASIL stats sesi: total=%d sentiment=%+v by_channel=%v", st.Total, st.Sentiment, st.SentimentByChannel)
	t.Logf("HASIL VRAM (host nvidia-smi): sebelum=%d MB, setelah sesi ORT=%d MB, puncak=%d MB", vBase, vWarm, peak)

	if len(seen) == 0 {
		t.Fatal("tidak ada post berlabel")
	}
	if len(seen) < nPosts-nNoText {
		t.Errorf("post bertekst belum berlabel: %d dari %d", nPosts-nNoText-len(seen), nPosts-nNoText)
	}
	if pct(0.95) > 15 {
		t.Errorf("p95 latensi %.2fs > 15s", pct(0.95))
	}
	if st.Sentiment.Pending != 0 && len(seen) == nPosts-nNoText {
		t.Errorf("stats masih pending %d", st.Sentiment.Pending)
	}
}

package jobs

import (
	"context"
	"fmt"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Jalankan dengan image opini-gpu dari worktree ini dan Ollama khusus pengujian di host.
func TestOpinionRiverOllamaLive(t *testing.T) {
	image := os.Getenv("OPINI_TEST_OPINION_IMAGE")
	endpoint := os.Getenv("OPINI_TEST_OPINION_OLLAMA")
	if image == "" || endpoint == "" {
		t.Skip("memerlukan image worker dan Ollama pengujian")
	}
	server, e := url.Parse(endpoint)
	if e != nil || server.Scheme != "http" || server.Hostname() != "host.docker.internal" {
		t.Fatal("Ollama uji harus berada di host.docker.internal")
	}
	raw := testpg.Start(t)
	db, e := store.Open(context.Background(), raw)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	if e = MigrateRiver(ctx, db, nil); e != nil {
		t.Fatal(e)
	}
	sv, e := CreateBudgetSurvey(ctx, db, "Transportasi kota", "Fixture analisis opini", 0.15)
	if e != nil {
		t.Fatal(e)
	}
	posts := []string{"Bus sering terlambat. Tambah armada pada jam sibuk.", "Saya mendukung jalur bus agar penumpang cepat sampai.", "Jadwal bus perlu diumumkan di halte.", "Hebat sekali, menunggu bus satu jam lagi!", "Tarif pelajar murah membantu anak sekolah.", "Trotoar berlubang, tolong perbaiki sebelum hujan."}
	for i, body := range posts {
		_, e = db.Exec(ctx, `WITH p AS(INSERT INTO posts(platform,native_id,source_url,url_public,text,text_norm) VALUES('news',$1,'https://example.test','https://example.test',$2,$2) RETURNING post_pk) INSERT INTO survey_posts(survey_id,post_pk) SELECT $3,post_pk FROM p`, fmt.Sprint(i), body, sv)
		if e != nil {
			t.Fatal(e)
		}
	}
	id, e := PlanOpinions(ctx, db, "", sv, config.DefaultLLMModel)
	if e != nil {
		t.Fatal(e)
	}
	name := fmt.Sprintf("opini-test-llm-%d", time.Now().UnixNano())
	addr := strings.Replace(raw, "127.0.0.1", "host.docker.internal", 1)
	device := "cpu"
	args := []string{"run", "-d", "--name", name, "--add-host", "host.docker.internal:host-gateway", "--memory", "2g"}
	if os.Getenv("OPINI_TEST_PHYSICAL_GPU") == "1" {
		device = "cuda"
		args = append(args, "--gpus", "all")
	}
	args = append(args, "-e", "OPINI_DB_URL", "-e", "OPINI_GPU_WARM=0", "-e", "OPINI_GPU_DEVICE="+device, "-e", "OPINI_OLLAMA_URL="+endpoint, image, "worker", "--queues", "gpu")
	start := exec.CommandContext(ctx, "docker", args...)
	start.Env = append(os.Environ(), "OPINI_DB_URL="+addr)
	if out, e := start.CombinedOutput(); e != nil {
		t.Fatalf("start worker uji: %v %s", e, out)
	}
	defer exec.Command("docker", "rm", "-f", name).Run()
	for ctx.Err() == nil {
		var n, cal int
		var charge int64
		e = db.QueryRow(ctx, `SELECT count(completed_at),count(*) FILTER(WHERE reason='kalibrasi'),max(charged_ms) FROM llm_opinions o JOIN llm_opinion_runs r ON r.id=o.run_id WHERE run_id=$1`, id).Scan(&n, &cal, &charge)
		if e != nil {
			t.Fatal(e)
		}
		if n == len(posts) {
			t.Logf("worker River → Ollama %s: %d/%d post lengkap; kalibrasi %d; biaya %.2f detik", config.DefaultLLMModel, n, len(posts), cal, float64(charge)/1000)
			return
		}
		var state string
		var attempts int
		if e = db.QueryRow(ctx, "SELECT state,attempt FROM river_job WHERE kind='opinion_analysis' AND args->>'run'=$1", fmt.Sprint(id)).Scan(&state, &attempts); e != nil {
			t.Fatal(e)
		}
		if state == "discarded" || state == "cancelled" || state == "completed" {
			t.Fatalf("status %s percobaan %d hasil %d", state, attempts, n)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	t.Fatal("batas waktu menunggu Ollama/worker")
}

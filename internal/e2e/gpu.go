package e2e

// `opini e2e --gpu`: container opini-test-gpu-<acak> (image opini-gpu:dev, worker antrean gpu) yang memakai
// DB uji yang SAMA (dijangkau lewat host.docker.internal:<port>). Selama E2E container opini-gpu utama
// dihentikan sementara (GPU satu pemilik, CLAUDE.md §3) lalu dinyalakan kembali di Close.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

// mainGPUContainer container worker GPU produksi (deploy/docker-compose.yml).
const mainGPUContainer = "opini-gpu"

// gpuReadyLog baris log worker gpu saat sesi ORT siap dan River berjalan.
const gpuReadyLog = "worker gpu berjalan"

// GPUWorker container worker gpu uji.
type GPUWorker struct {
	Name        string
	Ready       time.Duration // dari docker run sampai gpuReadyLog
	stoppedMain bool
}

// StartGPU menghentikan opini-gpu utama (bila berjalan) lalu menyalakan container uji pada DB pgURL.
// Selalu panggil Close (juga saat galat: Close menyalakan kembali opini-gpu utama).
func StartGPU(ctx context.Context, pgURL, image, modelsHost string) (*GPUWorker, error) {
	g := &GPUWorker{}
	u, err := url.Parse(pgURL)
	if err != nil {
		return g, fmt.Errorf("url db uji: %w", err)
	}
	q := u.Query()
	q.Set("sslmode", "disable")
	u.Host = "host.docker.internal:" + u.Port()
	u.RawQuery = q.Encode()

	out, _ := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.State.Running}}", mainGPUContainer).Output()
	if strings.TrimSpace(string(out)) == "true" {
		if out, err := exec.CommandContext(ctx, "docker", "stop", mainGPUContainer).CombinedOutput(); err != nil {
			return g, fmt.Errorf("hentikan %s: %w: %s", mainGPUContainer, err, strings.TrimSpace(string(out)))
		}
		g.stoppedMain = true
	}

	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return g, fmt.Errorf("acak nama container: %w", err)
	}
	g.Name = "opini-test-gpu-" + hex.EncodeToString(b)
	start := time.Now()
	out, err = exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--name", g.Name, "--gpus", "all",
		"--add-host", "host.docker.internal:host-gateway", "--memory", "4g",
		"-e", "OPINI_DB_URL="+u.String(), "-e", "OPINI_DATA=/data", "-e", "OPINI_MODELS_DIR=/models",
		"-e", "OPINI_OLLAMA_URL=http://host.docker.internal:11434",
		"-v", modelsHost+":/models:ro", image, "worker", "--queues", "gpu").CombinedOutput()
	if err != nil {
		name := g.Name
		g.Name = ""
		return g, fmt.Errorf("docker run %s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	deadline := time.Now().Add(3 * time.Minute)
	for {
		logs, _ := exec.Command("docker", "logs", g.Name).CombinedOutput()
		if strings.Contains(string(logs), gpuReadyLog) {
			g.Ready = time.Since(start)
			return g, nil
		}
		running, _ := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", g.Name).Output()
		if strings.TrimSpace(string(running)) != "true" || time.Now().After(deadline) {
			return g, fmt.Errorf("worker gpu uji %s tidak siap: %s", g.Name, tail(string(logs), 1500))
		}
		select {
		case <-ctx.Done():
			return g, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// Logs ekor log container uji (untuk diagnosis).
func (g *GPUWorker) Logs(n int) string {
	if g == nil || g.Name == "" {
		return ""
	}
	out, _ := exec.Command("docker", "logs", "--tail", fmt.Sprint(n), g.Name).CombinedOutput()
	return string(out)
}

// Close menghapus container uji dan menyalakan kembali opini-gpu utama bila tadi dihentikan.
func (g *GPUWorker) Close() error {
	if g == nil {
		return nil
	}
	if g.Name != "" {
		_ = exec.Command("docker", "rm", "-f", g.Name).Run()
		g.Name = ""
	}
	if g.stoppedMain {
		g.stoppedMain = false
		if out, err := exec.Command("docker", "start", mainGPUContainer).CombinedOutput(); err != nil {
			return fmt.Errorf("nyalakan kembali %s: %w: %s", mainGPUContainer, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// MaxSentimentLive target sentimen terisi live setelah streaming dimulai (kartu pertama), PROMPT §5.4C.
const MaxSentimentLive = 15 * time.Second

// checkSentimentLive (mode --gpu): dalam ≤ 15 s setelah kartu pertama, ≥80% kartu tampil berchip sentimen
// (bukan "sentimen menyusul"), KPI "Sentimen bersih" terisi, dan chart sentimen punya seri bernilai > 0.
func (e *env) checkSentimentLive(t *tab, streamStart float64) {
	r := e.report
	const name = "sentimen live ≤ 15 s (chip ≥80%, KPI, chart)"
	deadline := streamStart + float64(MaxSentimentLive.Milliseconds())
	// chart tak terlihat tidak di-update (IntersectionObserver): tampilkan agar update tertunda diterapkan
	if _, err := evalJS[bool](t.ctx, sentShowJS, 2*time.Second, false); err != nil {
		e.log.Warn("gulir chart sentimen", "err", err)
	}
	now, _ := evalJS[float64](t.ctx, `Date.now()`, 2*time.Second, false)
	wait := time.Duration(deadline-now) * time.Millisecond
	if wait < 2*time.Second {
		wait = 2 * time.Second // beri waktu update chart tertunda diterapkan; tenggat tetap dinilai dari stempel waktu
	}
	_, _ = waitJS(t.ctx, `(function(){var S=window.__e2e&&window.__e2e.sent;return !!(S&&S.chips&&S.kpi&&S.chart)})()`, wait)
	st, err := evalJS[sentState](t.ctx, `window.__e2e.sent`, 2*time.Second, false)
	_, _ = evalJS[bool](t.ctx, `(function(){window.scrollTo(0,0);var m=document.querySelector('main');if(m)m.scrollTop=0;return true})()`, 2*time.Second, false)
	if err != nil {
		r.Add(name, false, "", "≤ 15 s", err.Error())
		return
	}
	rel := func(x float64) string {
		if x <= 0 {
			return "belum"
		}
		return fmt.Sprintf("%.1f s", (x-streamStart)/1000)
	}
	ok := func(x float64) bool { return x > 0 && x <= deadline }
	pass := ok(st.Chips) && ok(st.KPI) && ok(st.Chart)
	last := max(st.Chips, st.KPI, st.Chart)
	val := "belum lengkap"
	if st.Chips > 0 && st.KPI > 0 && st.Chart > 0 {
		val = rel(last)
	}
	note := fmt.Sprintf("setelah kartu pertama: chip ≥80%% %s (%d/%d kartu), KPI %s (%q), chart %s; kini %d/%d kartu berchip",
		rel(st.Chips), st.ChipsAt[0], st.ChipsAt[1], rel(st.KPI), st.KPIText, rel(st.Chart), st.OK, st.N)
	r.Add(name, pass, val, "≤ 15 s", note)
	e.say("sentimen live: %s — %s", val, note)
}

// checkSentimentDB (mode --gpu) ringkasan label di DB uji setelah sesi selesai: jumlah berlabel, latensi
// post masuk → label (jam DB), distribusi.
func (e *env) checkSentimentDB(ctx context.Context) {
	r := e.report
	var posts, labeled int
	var p50, p95, mx *float64
	err := e.pool.QueryRow(ctx, `
SELECT (SELECT count(*) FROM posts WHERE coalesce(title,'') <> '' OR text <> ''),
  count(*),
  percentile_cont(0.5) WITHIN GROUP (ORDER BY lat), percentile_cont(0.95) WITHIN GROUP (ORDER BY lat), max(lat)
FROM (SELECT extract(epoch FROM min(l.created_at) - p.first_collected_at)::float8 AS lat
      FROM labels l JOIN posts p USING (post_pk) WHERE l.task = 'sentiment' GROUP BY p.post_pk, p.first_collected_at) x`).
		Scan(&posts, &labeled, &p50, &p95, &mx)
	if err != nil {
		r.Add("sentimen: post berlabel (DB)", false, "", "", err.Error())
		return
	}
	dist := map[string]int{}
	rows, err := e.pool.Query(ctx, `SELECT label, count(*) FROM labels WHERE task = 'sentiment' GROUP BY label`)
	if err == nil {
		for rows.Next() {
			var l string
			var n int
			if rows.Scan(&l, &n) == nil {
				dist[l] = n
			}
		}
		rows.Close()
	}
	f := func(p *float64) float64 {
		if p == nil {
			return 0
		}
		return *p
	}
	note := fmt.Sprintf("latensi post→label p50 %.2f s, p95 %.2f s, max %.2f s; distribusi pos %d · neu %d · neg %d",
		f(p50), f(p95), f(mx), dist["pos"], dist["neu"], dist["neg"])
	r.Add("sentimen: post berlabel (DB)", posts > 0 && labeled == posts, fmt.Sprintf("%d/%d", labeled, posts), "semua", note)
	e.say("sentimen DB: %d/%d berlabel; %s", labeled, posts, note)
}

package brief_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/brief"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/snapshot"
	"github.com/opini-riset/opini/internal/store"
)

// Optional real-model acceptance, isolated test DB and synthetic coder annotations.
// Outputs remain in the requested directory for inspection of document navigation.
func TestBriefRealModels(t *testing.T) {
	out := os.Getenv("OPINI_BRIEF_ACCEPT_OUT")
	if out == "" {
		t.Skip("uji GPU/Quarto memerlukan DB terisolasi dan worker opini-test-m5")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(cfg.DBURL)
	if err != nil || u.Host != "127.0.0.1:61827" || filepath.Base(cfg.DataDir) != "m5-acceptance" {
		t.Fatal("uji ini hanya berjalan pada DB fixture m5-acceptance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 13*time.Minute)
	defer cancel()
	if err := store.MigrateUp(ctx, cfg.DBURL); err != nil {
		t.Fatal(err)
	}
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		t.Fatal("koneksi DB uji gagal")
	}
	defer pool.Close()
	if existing := os.Getenv("OPINI_BRIEF_EXISTING"); existing != "" {
		id, err := strconv.ParseInt(existing, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		d, err := brief.Load(ctx, pool, id)
		if err != nil {
			t.Fatal(err)
		}
		captureProof(t, ctx, pool, cfg, d, out)
		return
	}
	if err := jobs.MigrateRiver(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var survey, doc int64
	var users [3]int64
	if err := tx.QueryRow(ctx, "INSERT INTO surveys(title) VALUES('Fixture sintetis M5 – keluhan perbaikan jalan') RETURNING id").Scan(&survey); err != nil {
		t.Fatal(err)
	}
	for i, role := range []string{"coder", "coder", "peneliti"} {
		if err := tx.QueryRow(ctx, "INSERT INTO users(username,role,password_hash) VALUES($1,$2,'fixture-no-login') RETURNING id", fmt.Sprintf("m5-fixture-%d-%d", survey, i), role).Scan(&users[i]); err != nil {
			t.Fatal(err)
		}
	}
	batch := fmt.Sprintf("fixture-prevalensi-%d", survey)
	if _, err := tx.Exec(ctx, "INSERT INTO validation_batches(batch_id,survey_id,task,seed,design,frame_n) VALUES($1,$2,'sentiment',42,'{}',120)", batch, survey); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, "INSERT INTO policy_docs(judul,jenis,url) VALUES('Undang-Undang Nomor 38 Tahun 2004 tentang Jalan','regulasi','https://peraturan.bpk.go.id/Details/40785/uu-no-38-tahun-2004') RETURNING id").Scan(&doc); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 120; i++ {
		var pk int64
		label := []string{"pos", "neg", "neu"}[i%3]
		txt := []string{"Warga meminta perbaikan jalan yang rusak.", "Perbaikan jalan belum selesai.", "Pekerjaan perbaikan jalan sedang berlangsung."}[i%3]
		if err := tx.QueryRow(ctx, "INSERT INTO posts(platform,native_id,source_url,url_public,text,text_norm,lang,collector) VALUES('news',$1,'https://example.invalid/post','https://example.invalid/post',$2,$2,'id','fixture-sintetis') RETURNING post_pk", fmt.Sprintf("m5-%d-%d", survey, i), txt).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"INSERT INTO survey_posts(survey_id,post_pk) VALUES($1,$2)", []any{survey, pk}},
			{"INSERT INTO labels(post_pk,task,label,model_id,model_version) VALUES($1,'sentiment',$2,'model-uji','1')", []any{pk, label}},
			{"INSERT INTO validation_samples(batch_id,post_pk,stratum,inclusion_prob,tujuan) VALUES($1,$2,'news',1,'prevalensi')", []any{batch, pk}},
			{"INSERT INTO annotations(post_pk,task,coder_id,label,guideline_versi,batch_id) VALUES($1,'sentiment',$2,$4,'fixture',$5),($1,'sentiment',$3,$4,'fixture',$5)", []any{pk, users[0], users[1], label, batch}},
		} {
			if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	m, err := snapshot.Create(ctx, pool, survey)
	if err != nil {
		t.Fatal(err)
	}
	if m.Gate != "terbit" {
		t.Fatalf("gerbang fixture %s", m.Gate)
	}
	id, err := brief.Create(ctx, pool, m.ID, doc, []string{"Uji sintetis: prioritaskan ruas rusak dengan konsekuensi penjadwalan ulang ruas lain.", "Uji sintetis: bagi pekerjaan per segmen sehingga durasi pengerjaan bertambah."}, cfg.LLMModel, jobs.EnqueueBrief(pool))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("fixture survei=%d snapshot=%d brief=%d; menunggu GPU", survey, m.ID, id)
	for {
		d, err := brief.Load(ctx, pool, id)
		if err != nil {
			t.Fatal(err)
		}
		done := true
		for _, l := range d.Lines {
			if l.Tag == "p" && (l.Checked == nil || !*l.Checked) {
				done = false
				if l.Attempts >= brief.MaxAttempts {
					t.Fatalf("klaim ditolak setelah %d percobaan: %s", l.Attempts, l.Reason)
				}
			}
		}
		if done {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Second):
		}
	}
	for _, final := range []bool{false, true} {
		if final {
			if err := brief.Review(ctx, pool, id, users[0], true); err == nil {
				t.Fatal("coder menyetujui rekomendasi")
			}
		}
		if err := brief.Review(ctx, pool, id, users[2], final); err != nil {
			t.Fatal(err)
		}
	}
	d, err := brief.Load(ctx, pool, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.TmpDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"pdf", "docx"} {
		b, err := brief.Export(ctx, d, format, cfg.TmpDir)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "brief-uji-sintetis."+format), b, 0644); err != nil {
			t.Fatal(err)
		}
	}
	captureProof(t, ctx, pool, cfg, d, out)
	var citations int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM brief_citations WHERE brief_id=$1 AND lulus", id).Scan(&citations); err != nil || citations != len(d.Lines) {
		t.Fatalf("sitasi terverifikasi=%d baris=%d err=%v", citations, len(d.Lines), err)
	}
	t.Logf("status %s, %d sitasi, sha %s", d.Status, citations, d.SHA)
}

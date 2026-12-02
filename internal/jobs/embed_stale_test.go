package jobs

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

const englishArticleHTML = `<!doctype html><html><head><title>Floods</title></head><body><article><h1>Floods in Jakarta</h1>
<p>Floods once again submerged several districts of East Jakarta on Monday morning after heavy rain fell throughout the night.</p>
<p>Residents living along the Ciliwung river were evacuated to the nearest shelters while the disaster agency prepared rubber boats.</p>
<p>The governor asked residents to remain alert because rainfall is predicted to stay high until the end of the week.</p>
</article></body></html>`

// hookEmbedder menjalankan hook sebelum embedding (mensimulasikan teks post berganti selama job embed).
type hookEmbedder struct {
	fakeEmbedder
	hook func()
}

func (h *hookEmbedder) EmbedBatch(texts []string) ([][]float32, error) {
	if h.hook != nil {
		h.hook()
	}
	return h.fakeEmbedder.EmbedBatch(texts)
}

// Review M3 embed-lang: embedding cuplikan berita basi setelah enrich artikel mengganti teks; enrich juga
// harus mendeteksi ulang bahasa walau GlotLID sudah memutuskan untuk cuplikan, dan menghapus label sentimen
// bila teks artikel ternyata non-Indonesia; job embed yang sedang berjalan tidak boleh menulis vektor teks lama.
func TestEmbeddingBasiSetelahTeksBerganti(t *testing.T) {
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
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(englishArticleHTML))
	}))
	defer ts.Close()
	d := &Deps{DB: pool, HTTP: netsafe.NewClient(netsafe.Options{AllowLoopbackForTest: true}), Log: slog.New(slog.DiscardHandler)}

	var pk int64
	if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, url_resolved, title, text, text_norm,
		content_hash, lang, lang_method, collector)
		VALUES ('news', $1, $1, $1, true, 'Banjir', 'Banjir lagi', 'banjir lagi', '\x01', 'id', 'glotlid', 'gdelt') RETURNING post_pk`,
		ts.URL+"/artikel/floods").Scan(&pk); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO embeddings (post_pk, model_id, model_version, vec)
		SELECT $1, $2, $3, array_fill(0.1::real, ARRAY[384])::vector::halfvec(384)`, pk, EmbedModelID, EmbedModelVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO labels (post_pk, task, label, score, model_id, model_version)
		VALUES ($1, $2, 'negative', 0.9, $3, 'x')`, pk, SentimentTask, SentimentModelID); err != nil {
		t.Fatal(err)
	}
	ew := &enrichWorker{d: d}
	job := &river.Job[EnrichArticleArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 2}, Args: EnrichArticleArgs{PostPK: pk}}
	if err := ew.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	var lng, method string
	var nEmb, nLab, nJob int
	if err := pool.QueryRow(ctx, `SELECT lang, lang_method,
		(SELECT count(*) FROM embeddings WHERE post_pk = $1), (SELECT count(*) FROM labels WHERE post_pk = $1),
		(SELECT count(*) FROM river_job WHERE kind = 'embed' AND args->'post_pks' @> to_jsonb($1::bigint))
		FROM posts WHERE post_pk = $1`, pk).Scan(&lng, &method, &nEmb, &nLab, &nJob); err != nil {
		t.Fatal(err)
	}
	if lng != "en" || method != "lingua" {
		t.Fatalf("bahasa teks artikel tidak dideteksi ulang: %s/%s", lng, method)
	}
	if nEmb != 0 || nJob != 1 {
		t.Fatalf("embedding basi %d (mestinya 0), job embed %d (mestinya 1)", nEmb, nJob)
	}
	if nLab != 0 {
		t.Fatalf("label sentimen post non-Indonesia tidak dihapus: %d", nLab)
	}

	// job embed yang memuat teks sebelum teks berganti tidak menulis vektornya
	he := &hookEmbedder{hook: func() {
		if _, err := pool.Exec(ctx, `UPDATE posts SET text = 'teks baru lagi', content_hash = '\x02' WHERE post_pk = $1`, pk); err != nil {
			t.Error(err)
		}
	}}
	ep := &EmbedProcessor{DB: pool, Log: slog.New(slog.DiscardHandler),
		NewEmbedder: func(context.Context) (nlp.Embedder, error) { return he, nil }}
	res, err := ep.Process(ctx, EmbedArgs{PostPKs: []int64{pk}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Embedded != 0 {
		t.Fatalf("vektor teks lama ditulis: %+v", res)
	}
	he.hook = nil
	if res, err = ep.Process(ctx, EmbedArgs{PostPKs: []int64{pk}}); err != nil || res.Embedded != 1 {
		t.Fatalf("embed teks baru: %+v %v", res, err)
	}
}

const indonesianArticleHTML = `<!doctype html><html><head><title>Banjir</title></head><body><article><h1>Banjir di Jakarta Timur</h1>
<p>Banjir kembali merendam sejumlah kelurahan di Jakarta Timur pada Senin pagi setelah hujan deras mengguyur sepanjang malam.</p>
<p>Warga yang tinggal di bantaran Sungai Ciliwung dievakuasi ke posko pengungsian terdekat, sementara petugas menyiapkan perahu karet.</p>
<p>Gubernur meminta warga tetap waspada karena curah hujan diperkirakan masih tinggi hingga akhir pekan.</p>
</article></body></html>`

// Uji terima M3: cuplikan berita terdeteksi non-Indonesia (tidak disentimen saat collect), lalu teks
// artikel lengkap ternyata Indonesia → enrich wajib meng-enqueue sentimen (priority sesi), bukan hanya
// embedding; tanpa ini post layak di kartu sesi live tidak pernah berlabel.
func TestEnrichTeksIndonesiaEnqueueSentimen(t *testing.T) {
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
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(indonesianArticleHTML))
	}))
	defer ts.Close()
	d := &Deps{DB: pool, HTTP: netsafe.NewClient(netsafe.Options{AllowLoopbackForTest: true}), Log: slog.New(slog.DiscardHandler)}
	var pk int64
	if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, url_resolved, title, text, text_norm,
		content_hash, lang, lang_method, collector)
		VALUES ('news', $1, $1, $1, true, 'Banjir', 'Banjir lagi', 'banjir lagi', '\x01', 'ms', 'lingua', 'gdelt') RETURNING post_pk`,
		ts.URL+"/artikel/banjir").Scan(&pk); err != nil {
		t.Fatal(err)
	}
	ew := &enrichWorker{d: d}
	job := &river.Job[EnrichArticleArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 2}, Args: EnrichArticleArgs{PostPK: pk}}
	if err := ew.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	var lng string
	var nJob, prio int
	if err := pool.QueryRow(ctx, `SELECT lang,
		(SELECT count(*) FROM river_job WHERE kind = 'sentiment' AND args->'post_pks' @> to_jsonb($1::bigint)),
		(SELECT coalesce(min(priority), 0) FROM river_job WHERE kind = 'sentiment' AND args->'post_pks' @> to_jsonb($1::bigint))
		FROM posts WHERE post_pk = $1`, pk).Scan(&lng, &nJob, &prio); err != nil {
		t.Fatal(err)
	}
	if lng != "id" || nJob != 1 || prio != PrioritySession {
		t.Fatalf("bahasa %s, job sentimen %d (priority %d); ingin id, 1 job priority %d", lng, nJob, prio, PrioritySession)
	}
}

package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/opini-riset/opini/internal/imgproxy"
	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestParseQueues(t *testing.T) {
	q, err := ParseQueues("collect, thumbs")
	// collect juga mengonsumsi collect_riset (run Riset panjang, F/P-2)
	if err != nil || len(q) != 3 || q["collect"] != 6 || q["thumbs"] != 8 || q[QueueCollectRiset] != 2 {
		t.Fatalf("%v %v", q, err)
	}
	// F/P-2: run Deep di antrean terpisah berkapasitas kecil; run lain di collect
	if o := (CollectArgs{RunID: 1, Deep: true}).InsertOpts(); o.Queue != QueueCollectRiset {
		t.Fatalf("deep → %q", o.Queue)
	}
	if o := (CollectArgs{RunID: 1}).InsertOpts(); o.Queue != QueueCollect {
		t.Fatalf("cepat → %q", o.Queue)
	}
	if DefaultQueues[QueueCollectRiset] >= DefaultQueues[QueueCollect] {
		t.Fatal("collect_riset harus lebih kecil dari collect")
	}
	if _, err := ParseQueues("gpu"); err == nil {
		t.Fatal("gpu mestinya ditolak")
	}
	if _, err := ParseQueues("entah"); err == nil {
		t.Fatal("antrean tak dikenal mestinya ditolak")
	}
	all, _ := ParseQueues("")
	if len(all) != len(DefaultQueues) {
		t.Fatal("default")
	}
}

func TestNotifyChunk(t *testing.T) {
	pks := make([]int64, 1000)
	for i := range pks {
		pks[i] = int64(1_000_000_000_000 + i)
	}
	ev := SearchEvent{SID: "123e4567-e89b-12d3-a456-426614174000", Ch: "news", PKs: pks[:notifyChunk]}
	b, _ := json.Marshal(ev)
	if len(b) >= 8000 {
		t.Fatalf("payload %d byte", len(b))
	}
}

const articleHTML = `<!doctype html><html><head><title>Banjir Jakarta</title>
<meta property="og:image" content="%s/og.png">
<link rel="canonical" href="%s/artikel/banjir?utm_source=x">
</head><body><article><h1>Banjir Jakarta</h1>
<p>Banjir kembali merendam sejumlah wilayah di Jakarta Timur pada Senin pagi setelah hujan deras mengguyur sejak malam.</p>
<p>Warga di bantaran Kali Ciliwung mengungsi ke posko terdekat. Petugas BPBD DKI Jakarta menyiagakan perahu karet dan pompa air.</p>
<p>Gubernur meminta warga tetap waspada karena curah hujan diprediksi masih tinggi hingga akhir pekan ini menurut BMKG.</p>
</article></body></html>`

func pngBytes() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for x := range 40 {
		for y := range 30 {
			img.Set(x, y, color.RGBA{uint8(x * 6), 100, uint8(y * 8), 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestEnrichAndThumbs(t *testing.T) {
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
	var base string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/og.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes())
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprintf(w, articleHTML, base, base)
		}
	}))
	defer ts.Close()
	base = ts.URL
	hc := netsafe.NewClient(netsafe.Options{AllowLoopbackForTest: true})
	dir := t.TempDir()
	img := &imgproxy.Service{DB: pool, Dir: dir, Client: hc}
	d := &Deps{DB: pool, Images: img, HTTP: hc, Log: slog.New(slog.DiscardHandler)}
	if _, err := NewClientWith(d, map[string]int{QueueThumbs: 1}); err != nil {
		t.Fatal(err)
	}
	var pk int64
	if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, title, text, text_norm, collector)
		VALUES ('news', $1, $1, $1, 'Banjir Jakarta', 'Banjir', 'banjir', 'gdelt') RETURNING post_pk`, ts.URL+"/artikel/banjir").Scan(&pk); err != nil {
		t.Fatal(err)
	}
	ew := &enrichWorker{d: d}
	job := &river.Job[EnrichArticleArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 2}, Args: EnrichArticleArgs{PostPK: pk}}
	if err := ew.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	var text, origin string
	var imgURL, imgHash, canon *string
	if err := pool.QueryRow(ctx, `SELECT text, text_origin, image_url, image_hash, canonical_url FROM posts WHERE post_pk=$1`, pk).
		Scan(&text, &origin, &imgURL, &imgHash, &canon); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Kali Ciliwung") || origin != "article" {
		t.Fatalf("teks tidak diperkaya: %q %s", text, origin)
	}
	if imgURL == nil || *imgURL != ts.URL+"/og.png" || imgHash == nil {
		t.Fatalf("og:image: %v", imgURL)
	}
	if canon == nil || strings.Contains(*canon, "utm_source") {
		t.Fatalf("canonical: %v", canon)
	}
	var nThumbs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind='thumbs' AND args->>'hash' = $1`, *imgHash).Scan(&nThumbs); err != nil || nThumbs != 1 {
		t.Fatalf("job thumbs = %d (%v)", nThumbs, err)
	}
	// idempoten: enrich ulang tidak menggandakan versi
	if err := ew.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	var nv int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM post_versions WHERE post_pk=$1`, pk).Scan(&nv)
	if nv != 1 {
		t.Fatalf("post_versions = %d", nv)
	}

	tw := &thumbsWorker{d: d}
	if err := tw.Work(ctx, &river.Job[ThumbsArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 2}, Args: ThumbsArgs{Hash: *imgHash}}); err != nil {
		t.Fatal(err)
	}
	var st string
	if err := pool.QueryRow(ctx, `SELECT status FROM img_cache WHERE hash=$1`, *imgHash).Scan(&st); err != nil || st != "ok" {
		t.Fatalf("img_cache status %q (%v)", st, err)
	}
}

// Regresi: dua post dengan gambar sama dalam satu batch tidak boleh membuat InsertMany gagal total
// (SQLSTATE 21000) sehingga job enrich/linkresolve batch itu ikut hilang.
func TestEnqueueFollowupsGambarGanda(t *testing.T) {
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
	hc := netsafe.NewClient(netsafe.Options{AllowLoopbackForTest: true})
	img := &imgproxy.Service{DB: pool, Dir: t.TempDir(), Client: hc}
	d := &Deps{DB: pool, Images: img, HTTP: hc, Log: slog.New(slog.DiscardHandler)}
	if _, err := NewClientWith(d, map[string]int{QueueThumbs: 1}); err != nil {
		t.Fatal(err)
	}
	const gambar = "https://contoh.example/sama.jpg"
	d.enqueueFollowups(ctx, []postAfter{
		{pk: 101, platform: "news", imgURL: gambar, isNew: true, resolved: true},
		{pk: 102, platform: "news", imgURL: gambar, isNew: true, resolved: false},
	})
	var nThumbs, nEnrich, nResolve int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind='thumbs'),
		count(*) FILTER (WHERE kind='enrich_article'), count(*) FILTER (WHERE kind='linkresolve') FROM river_job`).
		Scan(&nThumbs, &nEnrich, &nResolve); err != nil {
		t.Fatal(err)
	}
	if nThumbs != 1 || nEnrich != 1 || nResolve != 1 {
		t.Fatalf("thumbs=%d enrich=%d linkresolve=%d, mau 1/1/1", nThumbs, nEnrich, nResolve)
	}
}

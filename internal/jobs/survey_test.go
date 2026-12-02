package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestSurveyAnalisisDanCakupan(t *testing.T) {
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	ins := func(platform, id, text, lng string) int64 {
		t.Helper()
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text, text_norm, lang, lang_method, collector)
			VALUES ($1, $2, $3, $3, $4, lower($4), NULLIF($5,''), 'lingua', 'uji') RETURNING post_pk`,
			platform, id, "https://x.test/"+platform+"/"+id, text, lng).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		return pk
	}
	keys := &pseudo.Keys{Instance: make([]byte, pseudo.KeySize)}
	const s1, s2 = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	for _, s := range []string{s1, s2} {
		exec(`INSERT INTO search_sessions (id, query, mode, status) VALUES ($1, 'banjir', 'riset', 'selesai')`, s)
	}
	run := func(sid, platform string, pks ...int64) {
		t.Helper()
		var rid int64
		if err := pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector)
			VALUES ($1, 'banjir', $2, 'uji') RETURNING id`, sid, platform).Scan(&rid); err != nil {
			t.Fatal(err)
		}
		for _, pk := range pks {
			exec(`INSERT INTO run_items (run_id, post_pk) VALUES ($1, $2)`, rid, pk)
		}
	}
	berita := ins("news", "b1", "Banjir merendam Jakarta Utara", "id")
	inggris := ins("news", "b2", "Flooding hits the city", "en")
	video := ins("youtube", "v1", "Liputan banjir Bekasi", "id")
	sintetisVideo := ins("youtube", "v2", "Video sintetis", "id")
	luar := ins("news", "b3", "Berita lain di luar survei", "id")
	run(s1, "news", berita, inggris)
	run(s1, "youtube", video)
	run(s2, "youtube", sintetisVideo)
	run(s2, "news", berita) // duplikat lintas sesi

	if _, err := CreateSurvey(ctx, pool, "  ", ""); err == nil {
		t.Fatal("judul kosong harus ditolak")
	}
	sv, err := CreateSurvey(ctx, pool, "Survei banjir", "uji")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddSessionsToSurvey(ctx, pool, keys, sv, []string{"33333333-3333-3333-3333-333333333333"}, nil); err == nil {
		t.Fatal("sesi tak dikenal harus ditolak")
	}
	handle, err := keys.SealString("penduduk")
	if err != nil {
		t.Fatal(err)
	}
	exec(`with a as (insert into authors_private (platform,handle_enc,handle_lookup) values ('news',$1,$2) returning author_pk)
	update posts set author_pk = (select author_pk from a) where post_pk=$3`, handle, keys.Lookup("news", "penduduk"), berita)
	n, err := AddSessionsToSurvey(ctx, pool, keys, sv, []string{s1}, nil)
	if err != nil || n != 3 {
		t.Fatalf("tambah s1: n=%d err=%v", n, err)
	}
	scope := fmt.Sprintf("survey:%d", sv)
	key, err := keys.ScopeKey(ctx, pool, scope)
	if err != nil {
		t.Fatal(err)
	}
	var hash []byte
	if err := pool.QueryRow(ctx, `select author_hash from survey_authors where scope_id=$1`, scope).Scan(&hash); err != nil || !bytes.Equal(hash, pseudo.AuthorHash(key, "news", "penduduk")) {
		t.Fatalf("hash survei tidak cocok: %v", err)
	}
	if _, err := keys.ScopeKey(ctx, pool, "session:"+s1); !errors.Is(err, pseudo.ErrScopeDestroyed) {
		t.Fatalf("scope sesi masih aktif: %v", err)
	}
	other, err := CreateSurvey(ctx, pool, "Survei lain", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddSessionsToSurvey(ctx, pool, keys, other, []string{s1}, nil); err == nil {
		t.Fatal("sesi dipindah ke survei lain")
	}
	// filter platform: video sintetis s2 tidak masuk, berita duplikat tidak dihitung dua kali
	if n, err = AddSessionsToSurvey(ctx, pool, keys, sv, []string{s2}, []string{"news"}); err != nil || n != 0 {
		t.Fatalf("tambah s2 news: n=%d err=%v", n, err)
	}
	var promoted int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM search_sessions WHERE promoted_survey_id = $1`, sv).Scan(&promoted); err != nil || promoted != 2 {
		t.Fatalf("sesi dipromosikan %d err %v", promoted, err)
	}

	res, err := EnqueueSurveyAnalysis(ctx, pool, sv, 0, false, true)
	if err != nil {
		t.Fatal(err)
	}
	// sentimen hanya post bahasa id (berita + video); NER & embed semua anggota; transkrip hanya video
	if res.Members != 3 || res.Sentiment != 2 || res.NER != 3 || res.Embed != 3 || res.Transcripts != 1 {
		t.Fatalf("enqueue %+v", res)
	}
	var bad int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE queue = $1 AND priority <> $2`, QueueGPU, PriorityBackfill).Scan(&bad); err != nil || bad != 0 {
		t.Fatalf("job gpu dengan priority selain batch: %d err %v", bad, err)
	}
	var luarJobs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE args->'post_pks' @> to_jsonb($1::bigint) OR (args->>'post_pk')::bigint = $1`, luar).Scan(&luarJobs); err != nil || luarJobs != 0 {
		t.Fatalf("post di luar survei ikut di-enqueue: %d err %v", luarJobs, err)
	}
	// idempoten: job tertunda yang masih berlaku tidak diduplikasi
	again, err := EnqueueSurveyAnalysis(ctx, pool, sv, 0, false, true)
	if err != nil || again.Sentiment != 0 || again.NER != 0 || again.Embed != 0 || again.Transcripts != 0 {
		t.Fatalf("enqueue ulang %+v err %v", again, err)
	}

	c, err := SurveyCoverageOf(ctx, pool, sv)
	if err != nil {
		t.Fatal(err)
	}
	if c.Members != 3 || c.WithText != 3 || c.LangFinal != 3 || c.SentEligible != 2 || c.SentLabeled != 0 || c.Videos != 1 || c.Full != 0 ||
		c.ByPlatform["news"] != 2 || c.ByPlatform["youtube"] != 1 {
		t.Fatalf("cakupan awal %+v", c)
	}
	// hasil pengayaan selesai
	for _, pk := range []int64{berita, video} {
		exec(`INSERT INTO labels (post_pk, task, label, score, model_id, model_version) VALUES ($1, $2, 'neg', 0.9, $3, $4)`,
			pk, SentimentTask, SentimentModelID, SentimentModelVersion)
	}
	for _, pk := range []int64{berita, inggris, video} {
		exec(`INSERT INTO entity_runs (post_pk, model_version, n_entities) VALUES ($1, $2, 0)`, pk, nlp.NERModelVersion)
		exec(`INSERT INTO embeddings (post_pk, model_id, model_version, vec) VALUES ($1, $2, $3, array_fill(0.05, ARRAY[384])::halfvec(384))`,
			pk, EmbedModelID, EmbedModelVersion)
	}
	exec(`INSERT INTO post_regions (post_pk, region_code, metode, confidence) VALUES ($1, '31', 'teks', 0.9)`, berita)
	c, err = SurveyCoverageOf(ctx, pool, sv)
	if err != nil {
		t.Fatal(err)
	}
	// video belum punya transkrip final → belum penuh
	if c.SentLabeled != 2 || c.NERDone != 3 || c.Embedded != 3 || c.WithRegion != 1 || c.Full != 2 {
		t.Fatalf("cakupan setelah pengayaan %+v", c)
	}
	// transkrip 'gagal' belum final; 'ok' dengan post anak → final dan anak ikut survei
	exec(`INSERT INTO transcripts (post_pk, status, error) VALUES ($1, 'gagal', 'uji')`, video)
	if c, _ = SurveyCoverageOf(ctx, pool, sv); c.TranscriptFinal != 0 || c.Full != 2 {
		t.Fatalf("transkrip gagal dihitung final: %+v", c)
	}
	anak := ins("youtube", "v1"+TranscriptNativeSuffix, "isi transkrip banjir", "id")
	exec(`UPDATE transcripts SET status = 'ok', source = 'whisper', transcript_post_pk = $2 WHERE post_pk = $1`, video, anak)
	exec(`UPDATE survey_posts SET inclusion_status='dikecualikan' WHERE survey_id=$1 AND post_pk=$2`, sv, video)
	if k, err := addTranscriptChildren(ctx, pool, sv); err != nil || k != 0 {
		t.Fatalf("anak video yang dikecualikan ditambahkan: %d %v", k, err)
	}
	exec(`UPDATE survey_posts SET inclusion_status='masuk' WHERE survey_id=$1 AND post_pk=$2`, sv, video)
	res, err = EnqueueSurveyAnalysis(ctx, pool, sv, 3, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.TranscriptChildren != 1 || res.Members != 4 || res.Transcripts != 0 || res.Sentiment != 1 || res.NER != 1 || res.Embed != 1 {
		t.Fatalf("enqueue setelah transkrip %+v", res)
	}
	c, err = SurveyCoverageOf(ctx, pool, sv)
	if err != nil {
		t.Fatal(err)
	}
	// post transkrip anak bukan video (tidak butuh transkrip), tapi belum berlabel → penuh 3 dari 4
	if c.Members != 4 || c.Videos != 1 || c.TranscriptFinal != 1 || c.TranscriptWhisper != 1 || c.Full != 3 {
		t.Fatalf("cakupan akhir %+v", c)
	}
	// dikecualikan tidak dihitung
	exec(`UPDATE survey_posts SET inclusion_status = 'dikecualikan' WHERE survey_id = $1 AND post_pk = $2`, sv, inggris)
	if c, _ = SurveyCoverageOf(ctx, pool, sv); c.Members != 3 || c.Full != 2 {
		t.Fatalf("cakupan tanpa yang dikecualikan %+v", c)
	}
}

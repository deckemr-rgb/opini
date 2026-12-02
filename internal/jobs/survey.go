package jobs

// Analisis batch satu survei (M3): anggota survei diambil dari sesi pencarian/riset yang dipromosikan,
// lalu setiap pengayaan yang belum ada di-enqueue dengan priority batch (di belakang sentimen sesi live,
// PROMPT §5.4): sentimen (routing bahasa), NER, embedding e5, dan transkrip video. Bahasa (lingua) dan
// wilayah (geoparse) dihitung sinkron saat ingest; GlotLID untuk post ragu lewat `opini lang glotlid`.
// SurveyCoverageOf melaporkan cakupan per pengayaan sebagai bukti "teranalisis penuh".

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/lang"
	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/pseudo"
)

// TranscriptFinalStatuses status transkrip yang final (tidak dicoba ulang): ada transkrip, atau alasan
// sah tidak ada (terlalu panjang, tidak tersedia/privat, audio kosong).
var TranscriptFinalStatuses = []string{"ok", "terlalu_panjang", "tidak_tersedia", "kosong"}

// CreateSurvey membuat survei berstatus aktif dan mengembalikan id-nya.
func CreateSurvey(ctx context.Context, pool *pgxpool.Pool, title, description string) (int64, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return 0, errors.New("judul survei wajib")
	}
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO surveys (title, description, status) VALUES ($1, $2, 'aktif') RETURNING id`,
		title, description).Scan(&id); err != nil {
		return 0, fmt.Errorf("buat survei: %w", err)
	}
	return id, nil
}

// AddSessionsToSurvey memasukkan semua post hasil run sesi pencarian sids ke survei (survey_posts,
// idempoten) dan menandai sesi itu dipromosikan. platforms kosong = semua platform; selain itu hanya
// post platform tersebut. Post transkrip anak dari video anggota ikut dimasukkan. Mengembalikan jumlah
// baris survey_posts baru.
func AddSessionsToSurvey(ctx context.Context, pool *pgxpool.Pool, keys *pseudo.Keys, surveyID int64, sids, platforms []string) (int64, error) {
	if len(sids) == 0 {
		return 0, errors.New("minimal satu sesi")
	}
	if platforms == nil {
		platforms = []string{}
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("mulai transaksi: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Lock each finished session in a stable order before transferring its scope.
	rows, err := tx.Query(ctx, `SELECT id::text FROM search_sessions WHERE id = ANY($1::uuid[])
AND status <> 'berjalan' AND (promoted_survey_id IS NULL OR promoted_survey_id = $2)
ORDER BY id FOR UPDATE`, sids, surveyID)
	if err != nil {
		return 0, fmt.Errorf("kunci sesi: %w", err)
	}
	locked, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, fmt.Errorf("baca sesi: %w", err)
	}
	if len(locked) != len(sids) {
		return 0, errors.New("sesi tidak ditemukan, duplikat, masih berjalan, atau sudah dipromosikan ke survei lain")
	}
	tag, err := tx.Exec(ctx, `
INSERT INTO survey_posts (survey_id, post_pk)
SELECT DISTINCT $1::bigint, ri.post_pk
FROM collection_runs cr JOIN run_items ri ON ri.run_id = cr.id JOIN posts p ON p.post_pk = ri.post_pk
WHERE cr.search_session_id = ANY($2::uuid[]) AND (cardinality($3::text[]) = 0 OR p.platform = ANY($3::text[]))
ON CONFLICT (survey_id, post_pk) DO NOTHING`, surveyID, sids, platforms)
	if err != nil {
		return 0, fmt.Errorf("isi survey_posts: %w", err)
	}
	n := tag.RowsAffected()
	k, err := addTranscriptChildren(ctx, tx, surveyID)
	if err != nil {
		return 0, err
	}
	scope := fmt.Sprintf("survey:%d", surveyID)
	sk, err := keys.ScopeKey(ctx, tx, scope)
	if err != nil {
		return 0, err
	}
	// Page through authors so only one batch of encrypted handles is resident at a time.
	var cursor int64
	for {
		rows, err := tx.Query(ctx, `SELECT a.author_pk, a.platform, a.handle_enc FROM authors_private a
WHERE a.author_pk > $1 AND EXISTS (SELECT 1 FROM posts p JOIN survey_posts sp USING (post_pk)
WHERE sp.survey_id = $2 AND p.author_pk = a.author_pk)
AND NOT EXISTS (SELECT 1 FROM survey_authors sa WHERE sa.scope_id = $3 AND sa.author_pk = a.author_pk)
ORDER BY a.author_pk LIMIT 512`, cursor, surveyID, scope)
		if err != nil {
			return 0, fmt.Errorf("penulis survei: %w", err)
		}
		var ids []int64
		var hashes [][]byte
		for rows.Next() {
			var platform string
			var enc []byte
			if err := rows.Scan(&cursor, &platform, &enc); err != nil {
				rows.Close()
				return 0, err
			}
			handle, err := keys.Open(enc)
			if err != nil {
				rows.Close()
				return 0, fmt.Errorf("buka identitas penulis: %w", err)
			}
			ids = append(ids, cursor)
			hashes = append(hashes, pseudo.AuthorHash(sk, platform, string(handle)))
		}
		if err := rows.Err(); err != nil {
			return 0, err
		}
		if len(ids) == 0 {
			break
		}
		if _, err := tx.Exec(ctx, `INSERT INTO survey_authors (scope_id, author_pk, author_hash)
SELECT $1, pk, hash FROM unnest($2::bigint[], $3::bytea[]) AS v(pk,hash) ON CONFLICT DO NOTHING`, scope, ids, hashes); err != nil {
			return 0, fmt.Errorf("pseudonim survei: %w", err)
		}
	}
	for _, sid := range locked {
		if err := pseudo.DestroyScope(ctx, tx, "session:"+sid); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE search_sessions SET promoted_survey_id = $1 WHERE id = ANY($2::uuid[])`, surveyID, sids); err != nil {
		return 0, fmt.Errorf("tandai sesi dipromosikan: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	return n + k, nil
}

// addTranscriptChildren memasukkan post transkrip anak dari video anggota survei.
func addTranscriptChildren(ctx context.Context, db GPUDB, surveyID int64) (int64, error) {
	tag, err := db.Exec(ctx, `
INSERT INTO survey_posts (survey_id, post_pk)
SELECT $1::bigint, t.transcript_post_pk
FROM survey_posts sp JOIN transcripts t ON t.post_pk = sp.post_pk
WHERE sp.survey_id = $1 AND sp.inclusion_status <> 'dikecualikan' AND t.transcript_post_pk IS NOT NULL
ON CONFLICT (survey_id, post_pk) DO NOTHING`, surveyID)
	if err != nil {
		return 0, fmt.Errorf("tambah post transkrip ke survei: %w", err)
	}
	return tag.RowsAffected(), nil
}

// SurveyEnqueued jumlah post yang di-enqueue per pengayaan oleh EnqueueSurveyAnalysis.
type SurveyEnqueued struct {
	Members            int   `json:"anggota"`
	TranscriptChildren int64 `json:"post_transkrip_baru"`
	Sentiment          int   `json:"sentimen"`
	NER                int   `json:"ner"`
	Embed              int   `json:"embed"`
	Transcripts        int   `json:"transkrip"`
}

// EnqueueSurveyAnalysis meng-enqueue pengayaan yang belum ada untuk semua anggota survei (kecuali yang
// dikecualikan) dengan priority (bawaan PriorityBackfill). Idempoten: post yang sudah berlabel/diproses
// atau sudah menunggu di job yang masih berlaku tidak di-enqueue ulang. multihead mengikuti model
// sentimen yang terpasang (lihat UnlabeledSentimentFor). transcripts=false melewati job transkrip.
func EnqueueSurveyAnalysis(ctx context.Context, pool *pgxpool.Pool, surveyID int64, priority int, multihead, transcripts bool) (SurveyEnqueued, error) {
	var out SurveyEnqueued
	if priority <= 0 {
		priority = PriorityBackfill
	}
	k, err := addTranscriptChildren(ctx, pool, surveyID)
	if err != nil {
		return out, err
	}
	out.TranscriptChildren = k
	pks, err := surveyMembers(ctx, pool, surveyID)
	if err != nil {
		return out, err
	}
	out.Members = len(pks)
	sid := ""
	todo, err := UnlabeledSentimentFor(ctx, pool, pks, multihead)
	if err != nil {
		return out, err
	}
	if err := EnqueueSentiment(ctx, pool, sid, todo, priority); err != nil {
		return out, err
	}
	out.Sentiment = len(todo)
	if todo, err = UnprocessedNER(ctx, pool, pks); err != nil {
		return out, err
	}
	if err := EnqueueNER(ctx, pool, sid, todo, priority); err != nil {
		return out, err
	}
	out.NER = len(todo)
	if todo, err = Unembedded(ctx, pool, pks); err != nil {
		return out, err
	}
	if err := EnqueueEmbed(ctx, pool, sid, todo, priority); err != nil {
		return out, err
	}
	out.Embed = len(todo)
	if transcripts {
		vids, err := surveyVideosPendingTranscript(ctx, pool, surveyID)
		if err != nil {
			return out, err
		}
		n, err := EnqueueTranscripts(ctx, pool, vids)
		if err != nil {
			return out, err
		}
		out.Transcripts = n
	}
	return out, nil
}

func surveyMembers(ctx context.Context, pool *pgxpool.Pool, surveyID int64) ([]int64, error) {
	rows, err := pool.Query(ctx, `SELECT post_pk FROM survey_posts WHERE survey_id = $1 AND inclusion_status <> 'dikecualikan'
ORDER BY post_pk`, surveyID)
	if err != nil {
		return nil, fmt.Errorf("anggota survei: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			return nil, fmt.Errorf("scan anggota survei: %w", err)
		}
		out = append(out, pk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca anggota survei: %w", err)
	}
	return out, nil
}

// surveyVideosPendingTranscript video anggota survei (YouTube/TikTok aktif, bukan post transkrip) yang
// belum punya transkrip final.
func surveyVideosPendingTranscript(ctx context.Context, pool *pgxpool.Pool, surveyID int64) ([]int64, error) {
	rows, err := pool.Query(ctx, `
SELECT p.post_pk FROM survey_posts sp JOIN posts p ON p.post_pk = sp.post_pk
LEFT JOIN transcripts tr ON tr.post_pk = p.post_pk
WHERE sp.survey_id = $1 AND sp.inclusion_status <> 'dikecualikan'
  AND p.platform IN ('youtube','tiktok') AND p.native_id NOT LIKE '%' || $2 AND p.availability = 'active'
  AND (tr.post_pk IS NULL OR tr.status <> ALL($3::text[]))
ORDER BY p.post_pk`, surveyID, TranscriptNativeSuffix, TranscriptFinalStatuses)
	if err != nil {
		return nil, fmt.Errorf("video survei tanpa transkrip: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			return nil, fmt.Errorf("scan video survei: %w", err)
		}
		out = append(out, pk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca video survei: %w", err)
	}
	return out, nil
}

// SurveyCoverage cakupan pengayaan anggota survei (kecuali yang dikecualikan).
type SurveyCoverage struct {
	SurveyID int64 `json:"survey_id"`
	Members  int64 `json:"anggota"`
	WithText int64 `json:"bertext"`
	// Bahasa: sudah final (lang_method terisi dan tidak menunggu GlotLID).
	LangFinal   int64 `json:"bahasa_final"`
	LangPending int64 `json:"bahasa_ragu"`
	// Sentimen: SentEligible = post bertext yang dirutekan ke model Indonesia; SentLabeled = di antaranya
	// yang punya label sentimen (model apa pun).
	SentEligible int64 `json:"sentimen_layak"`
	SentLabeled  int64 `json:"sentimen_berlabel"`
	NERDone      int64 `json:"ner_selesai"`
	Embedded     int64 `json:"embedding"`
	// Wilayah: post dengan ≥1 wilayah hasil geoparse/profil/outlet (geoparse berjalan saat ingest untuk
	// semua post; post tanpa sebutan tempat memang tidak punya baris).
	WithRegion        int64 `json:"berwilayah"`
	Videos            int64 `json:"video"`
	TranscriptFinal   int64 `json:"transkrip_final"`
	TranscriptOK      int64 `json:"transkrip_ok"`
	TranscriptWhisper int64 `json:"transkrip_whisper"`
	TranscriptTooLong int64 `json:"transkrip_terlalu_panjang"`
	// Full = post bertext dengan bahasa final, sentimen (bila layak), NER, embedding, dan (untuk video)
	// transkrip final.
	Full       int64            `json:"teranalisis_penuh"`
	ByPlatform map[string]int64 `json:"per_platform"`
}

// SurveyCoverageOf menghitung cakupan pengayaan survei.
func SurveyCoverageOf(ctx context.Context, pool *pgxpool.Pool, surveyID int64) (SurveyCoverage, error) {
	c := SurveyCoverage{SurveyID: surveyID, ByPlatform: map[string]int64{}}
	err := pool.QueryRow(ctx, `
WITH m AS (
  SELECT p.post_pk, p.platform, p.native_id,
    (p.text <> '' OR coalesce(p.title,'') <> '') AS bertext,
    (p.lang_method IS NOT NULL AND NOT p.lang_pending) AS lang_final,
    p.lang_pending,
    `+lang.SentimentEligibleSQL+` AS layak,
    EXISTS (SELECT 1 FROM labels l WHERE l.post_pk = p.post_pk AND l.task = $2) AS berlabel,
    EXISTS (SELECT 1 FROM entity_runs r WHERE r.post_pk = p.post_pk AND r.model_version = $3) AS ner,
    EXISTS (SELECT 1 FROM embeddings e WHERE e.post_pk = p.post_pk AND e.model_id = $4 AND e.model_version = $5) AS emb,
    EXISTS (SELECT 1 FROM post_regions r WHERE r.post_pk = p.post_pk) AS wilayah,
    (p.platform IN ('youtube','tiktok') AND p.native_id NOT LIKE '%' || $6 AND p.availability = 'active') AS video,
    tr.status AS tstatus, tr.source AS tsource
  FROM survey_posts sp JOIN posts p ON p.post_pk = sp.post_pk
  LEFT JOIN transcripts tr ON tr.post_pk = p.post_pk
  WHERE sp.survey_id = $1 AND sp.inclusion_status <> 'dikecualikan')
SELECT count(*), count(*) FILTER (WHERE bertext),
  count(*) FILTER (WHERE lang_final), count(*) FILTER (WHERE lang_pending),
  count(*) FILTER (WHERE bertext AND layak), count(*) FILTER (WHERE bertext AND layak AND berlabel),
  count(*) FILTER (WHERE ner), count(*) FILTER (WHERE emb), count(*) FILTER (WHERE wilayah),
  count(*) FILTER (WHERE video), count(*) FILTER (WHERE video AND tstatus = ANY($7::text[])),
  count(*) FILTER (WHERE video AND tstatus = 'ok'), count(*) FILTER (WHERE video AND tsource = 'whisper'),
  count(*) FILTER (WHERE video AND tstatus = 'terlalu_panjang'),
  count(*) FILTER (WHERE bertext AND lang_final AND (NOT layak OR berlabel) AND ner AND emb
                    AND (NOT video OR tstatus = ANY($7::text[])))
FROM m`, surveyID, SentimentTask, nlp.NERModelVersion, EmbedModelID, EmbedModelVersion, TranscriptNativeSuffix,
		TranscriptFinalStatuses).Scan(&c.Members, &c.WithText, &c.LangFinal, &c.LangPending, &c.SentEligible, &c.SentLabeled,
		&c.NERDone, &c.Embedded, &c.WithRegion, &c.Videos, &c.TranscriptFinal, &c.TranscriptOK, &c.TranscriptWhisper,
		&c.TranscriptTooLong, &c.Full)
	if err != nil {
		return c, fmt.Errorf("cakupan survei %d: %w", surveyID, err)
	}
	rows, err := pool.Query(ctx, `SELECT p.platform, count(*) FROM survey_posts sp JOIN posts p ON p.post_pk = sp.post_pk
WHERE sp.survey_id = $1 AND sp.inclusion_status <> 'dikecualikan' GROUP BY 1`, surveyID)
	if err != nil {
		return c, fmt.Errorf("cakupan per platform: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var n int64
		if err := rows.Scan(&p, &n); err != nil {
			return c, fmt.Errorf("scan per platform: %w", err)
		}
		c.ByPlatform[p] = n
	}
	return c, rows.Err()
}

// MultiheadInstalled true bila model sentimen multihead terpasang di modelsDir (untuk CLI).
func MultiheadInstalled(modelsDir string) bool { return multiheadInstalled(modelsDir) }

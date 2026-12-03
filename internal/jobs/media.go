package jobs

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/opini-riset/opini/internal/collect/news"
	"github.com/opini-riset/opini/internal/imgproxy"
	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/lang"
)

// ---- thumbs ----

type thumbsWorker struct {
	river.WorkerDefaults[ThumbsArgs]
	d *Deps
}

func (w *thumbsWorker) Timeout(*river.Job[ThumbsArgs]) time.Duration { return time.Minute }

func (w *thumbsWorker) Work(ctx context.Context, job *river.Job[ThumbsArgs]) error {
	d := w.d
	if d.Images == nil {
		return river.JobCancel(errors.New("imgproxy tidak dikonfigurasi"))
	}
	err := d.Images.Fetch(ctx, job.Args.Hash)
	switch {
	case err == nil:
	case errors.Is(err, imgproxy.ErrNegative), errors.Is(err, imgproxy.ErrUnknownKey),
		errors.Is(err, imgproxy.ErrBadType), errors.Is(err, imgproxy.ErrTooLarge),
		errors.Is(err, imgproxy.ErrTooManyPixels), errors.Is(err, imgproxy.ErrBadStatus):
		// permanen (sudah ditandai failed di img_cache) — jangan diulang
		return river.JobCancel(err)
	default:
		return err
	}
	rows, err := d.DB.Query(ctx, `SELECT post_pk FROM posts WHERE image_hash = $1 LIMIT 500`, job.Args.Hash)
	if err != nil {
		return fmt.Errorf("post untuk gambar: %w", err)
	}
	pks, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return fmt.Errorf("post untuk gambar: %w", err)
	}
	if len(pks) > 0 {
		if err := NotifyPostUpdates(ctx, d.DB, pks); err != nil {
			d.Log.Warn("notify post_updates", "err", err)
		}
	}
	return nil
}

// ---- enrich_article ----

type enrichWorker struct {
	river.WorkerDefaults[EnrichArticleArgs]
	d *Deps
}

func (w *enrichWorker) Timeout(*river.Job[EnrichArticleArgs]) time.Duration { return 45 * time.Second }

func (w *enrichWorker) Work(ctx context.Context, job *river.Job[EnrichArticleArgs]) error {
	d := w.d
	var (
		platform, srcURL, text, origin string
		img, canon                     *string
		resolved                       bool
		created                        *time.Time
	)
	err := d.DB.QueryRow(ctx, `SELECT platform, source_url, text, image_url, canonical_url, url_resolved, created_at, text_origin
		FROM posts WHERE post_pk = $1`, job.Args.PostPK).Scan(&platform, &srcURL, &text, &img, &canon, &resolved, &created, &origin)
	if errors.Is(err, pgx.ErrNoRows) {
		return river.JobCancel(fmt.Errorf("post %d tidak ada", job.Args.PostPK))
	}
	if err != nil {
		return fmt.Errorf("muat post %d: %w", job.Args.PostPK, err)
	}
	if platform != "news" || origin == "comment" {
		return river.JobCancel(fmt.Errorf("post %d bukan berita", job.Args.PostPK))
	}
	if !resolved {
		// linkresolve akan meng-enqueue ulang setelah URL asli diketahui
		return nil
	}
	info, err := news.EnrichArticle(ctx, d.HTTP, srcURL)
	if err != nil {
		if job.Attempt >= job.MaxAttempts || strings.Contains(err.Error(), "HTTP 4") || strings.Contains(err.Error(), "content-type") {
			return river.JobCancel(fmt.Errorf("enrich post %d: %w", job.Args.PostPK, err))
		}
		return fmt.Errorf("enrich post %d: %w", job.Args.PostPK, err)
	}
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	changed, textChanged := false, false
	newText := strings.TrimSpace(info.Text)
	if len([]rune(newText)) > len([]rune(text)) {
		norm := ingest.NormalizeText(newText)
		var ch []byte
		var mh []int64
		if norm != "" {
			h := sha256.Sum256([]byte(norm))
			ch = h[:]
			mh = ingest.Signature(norm)
		}
		// bahasa dideteksi ulang dari teks penuh (prefilter lingua). Teksnya berganti, jadi keputusan GlotLID
		// lama (untuk cuplikan) ikut diganti — sama dengan aturan ingest.Upsert (teks berganti → deteksi ulang).
		ld := lang.Detect("", newText, "")
		if _, err := tx.Exec(ctx, `UPDATE posts SET text = $2, text_norm = $3, content_hash = $4, minhash = $5,
			text_origin = 'article',
			lang = CASE WHEN $6::text IS NOT NULL THEN $6 ELSE lang END,
			lang_conf = CASE WHEN $6::text IS NOT NULL THEN $7 ELSE lang_conf END,
			lang_pending = CASE WHEN $6::text IS NOT NULL THEN $9 ELSE lang_pending END,
			lang_method = CASE WHEN $6::text IS NOT NULL THEN $8 ELSE lang_method END
			WHERE post_pk = $1`, job.Args.PostPK, newText, norm, ch, mh,
			nullIfEmpty(ld.Lang), nullIfZero(ld.Conf), nullIfEmpty(ld.Method), ld.Pending); err != nil {
			return fmt.Errorf("update teks post: %w", err)
		}
		// embedding cuplikan basi: dihapus, dibuat ulang dari teks artikel setelah commit.
		if _, err := tx.Exec(ctx, `DELETE FROM embeddings WHERE post_pk = $1`, job.Args.PostPK); err != nil {
			return fmt.Errorf("hapus embedding basi: %w", err)
		}
		textChanged = true
		th := sha256.Sum256([]byte(newText))
		if _, err := tx.Exec(ctx, `INSERT INTO post_versions (post_pk, text_hash, text) VALUES ($1,$2,$3)
			ON CONFLICT (post_pk, text_hash) DO NOTHING`, job.Args.PostPK, th[:], newText); err != nil {
			return fmt.Errorf("post_versions: %w", err)
		}
		if err := ingest.RefreshRegions(ctx, tx, job.Args.PostPK); err != nil {
			return err
		}
		changed = true
	}
	var newImg string
	if (img == nil || *img == "") && info.Image != "" {
		newImg = info.Image
		if _, err := tx.Exec(ctx, `UPDATE posts SET image_url = $2, image_hash = $3 WHERE post_pk = $1 AND image_url IS NULL`,
			job.Args.PostPK, newImg, ingest.ImageHash(newImg)); err != nil {
			return fmt.Errorf("update gambar post: %w", err)
		}
		changed = true
	}
	if info.Canonical != "" {
		c := ingest.Canonicalize(info.Canonical)
		if c != "" && (canon == nil || *canon != c) {
			if _, err := tx.Exec(ctx, `UPDATE posts SET canonical_url = $2 WHERE post_pk = $1`, job.Args.PostPK, c); err != nil {
				return fmt.Errorf("update canonical: %w", err)
			}
			changed = true
		}
	}
	if created == nil && !info.Published.IsZero() {
		if _, err := tx.Exec(ctx, `UPDATE posts SET created_at = $2, created_at_precision = 'exact'
			WHERE post_pk = $1 AND created_at IS NULL`, job.Args.PostPK, info.Published); err != nil {
			return fmt.Errorf("update tanggal: %w", err)
		}
		changed = true
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit enrich: %w", err)
	}
	if textChanged {
		pks := []int64{job.Args.PostPK}
		// teks artikel ternyata non-Indonesia → label sentimen cuplikan dihapus (KONSEP §7).
		if _, err := DeleteNonIndonesianSentiment(ctx, d.DB, pks); err != nil {
			d.Log.Warn("hapus label sentimen non-id", "post", job.Args.PostPK, "err", err)
		}
		d.enqueueEmbed(ctx, "", pks)
		// teks artikel ternyata Indonesia padahal cuplikannya tidak (mis. "ms"/ragu): post belum pernah
		// disentimen. Priority sesi: post berita ini umumnya kartu sesi live (uji terima M3: 6 post layak
		// tanpa label).
		if todo, err := UnlabeledSentiment(ctx, d.DB, pks); err != nil {
			d.Log.Warn("saring sentimen setelah enrich", "post", job.Args.PostPK, "err", err)
		} else if err := EnqueueSentiment(ctx, d.DB, "", todo, PrioritySession); err != nil {
			d.Log.Warn("enqueue sentimen setelah enrich", "post", job.Args.PostPK, "err", err)
		}
	}
	if newImg != "" && d.Images != nil && d.river != nil {
		if key, err := d.Images.Enqueue(ctx, newImg, "news"); err == nil {
			if _, err := d.river.Insert(ctx, ThumbsArgs{Hash: key}, &river.InsertOpts{Priority: 1}); err != nil {
				d.Log.Warn("enqueue thumbs", "err", err)
			}
		}
	}
	if changed {
		if err := NotifyPostUpdates(ctx, d.DB, []int64{job.Args.PostPK}); err != nil {
			d.Log.Warn("notify post_updates", "err", err)
		}
	}
	return nil
}

// ---- linkresolve ----

type linkResolveWorker struct {
	river.WorkerDefaults[LinkResolveArgs]
	d *Deps
}

func (w *linkResolveWorker) Timeout(*river.Job[LinkResolveArgs]) time.Duration {
	return 30 * time.Second
}

// linkResolveRetryDelay jeda sebelum percobaan ulang (galat sementara: jaringan atau 429 Google). Lebih panjang
// dari penalti limiter gnews (1 menit) agar percobaan kedua tidak langsung habis menunggu jatah laju.
const linkResolveRetryDelay = 2 * time.Minute

// NextRetry menggantikan backoff bawaan River (±1 detik untuk percobaan pertama).
func (w *linkResolveWorker) NextRetry(*river.Job[LinkResolveArgs]) time.Time {
	return time.Now().Add(linkResolveRetryDelay)
}

// linkResolveOutcome memetakan galat resolusi ke hasil job: gagal permanen (news.ErrNotResolved) atau
// percobaan terakhir → batal dengan pesan jelas (kartu tetap memakai URL perantara); selain itu ulangi.
func linkResolveOutcome(postPK int64, attempt, maxAttempts int, err error) error {
	if errors.Is(err, news.ErrNotResolved) || attempt >= maxAttempts {
		return river.JobCancel(fmt.Errorf("resolve post %d (percobaan %d/%d, kartu tetap memakai URL perantara): %w",
			postPK, attempt, maxAttempts, err))
	}
	return fmt.Errorf("resolve post %d (percobaan %d/%d, diulang): %w", postPK, attempt, maxAttempts, err)
}

func (w *linkResolveWorker) Work(ctx context.Context, job *river.Job[LinkResolveArgs]) error {
	d := w.d
	var src string
	var resolved bool
	err := d.DB.QueryRow(ctx, `SELECT source_url, url_resolved FROM posts WHERE post_pk = $1`, job.Args.PostPK).Scan(&src, &resolved)
	if errors.Is(err, pgx.ErrNoRows) {
		return river.JobCancel(fmt.Errorf("post %d tidak ada", job.Args.PostPK))
	}
	if err != nil {
		return fmt.Errorf("muat post %d: %w", job.Args.PostPK, err)
	}
	if resolved {
		return nil
	}
	u, err := news.ResolveGoogleNews(ctx, d.HTTP, src)
	if err != nil {
		return linkResolveOutcome(job.Args.PostPK, job.Attempt, job.MaxAttempts, err)
	}
	canon := ingest.Canonicalize(u)
	// native_id TIDAK diubah (kunci dedup tetap).
	if _, err := d.DB.Exec(ctx, `UPDATE posts SET source_url = $2, url_public = $3, canonical_url = $3, url_resolved = true,
		outlet = COALESCE(NULLIF(outlet, ''), $4) WHERE post_pk = $1`, job.Args.PostPK, u, canon, ingest.DomainOf(u)); err != nil {
		return fmt.Errorf("update url post: %w", err)
	}
	if d.river != nil {
		if _, err := d.river.Insert(ctx, EnrichArticleArgs{PostPK: job.Args.PostPK}, nil); err != nil {
			d.Log.Warn("enqueue enrich", "err", err)
		}
	}
	if err := NotifyPostUpdates(ctx, d.DB, []int64{job.Args.PostPK}); err != nil {
		d.Log.Warn("notify post_updates", "err", err)
	}
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullIfZero(f float32) any {
	if f == 0 {
		return nil
	}
	return f
}

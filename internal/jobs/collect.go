package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/external"
	"github.com/opini-riset/opini/internal/collect/telegram"
	"github.com/opini-riset/opini/internal/ingest"
)

const (
	batchSize       = 25
	batchMaxWait    = 1500 * time.Millisecond
	rateLimitSnz    = 90 * time.Second
	rateLimitGiveUp = 10 * time.Minute
	// busyGiveUp batas usia sesi untuk snooze 'collector sibuk' (di bawah sweep macet 30 menit).
	busyGiveUp = 20 * time.Minute
	// finalWriteWait batas waktu tulis akhir (flush sisa batch, status run) setelah ctx job berakhir.
	finalWriteWait = 20 * time.Second
)

// collectTimeout batas waktu satu eksekusi job collect (variabel agar test bisa memendekkan).
var collectTimeout = 8 * time.Minute

// runClosed status run yang sudah final: job untuknya tidak boleh menghidupkannya kembali.
func runClosed(status string) bool { return status == "selesai" || status == "gagal" }

// MsgTelegram pesan kanal Telegram yang belum aktif (langkah aktivasi).
const MsgTelegram = accounts.MsgTelegramNoAccount

type collectWorker struct {
	river.WorkerDefaults[CollectArgs]
	d *Deps
}

// Timeout job collect: yt-dlp & GDELT bisa lambat.
func (w *collectWorker) Timeout(*river.Job[CollectArgs]) time.Duration { return collectTimeout }

type runInfo struct {
	ID         int64
	SID        string
	Query      string
	Variant    string
	Platform   string
	Collector  string
	Since      *time.Time
	Until      *time.Time
	SortMode   string
	Status     string
	Target     int
	Variants   []string
	CreatedAt  time.Time
	StartedAt  *time.Time
	FoundSoFar int
	// offline: collector run ini adalah fixture/uji (offlineCollector) → item tidak memicu job lanjutan
	// yang mengambil halaman/gambar asli (thumbs, enrich_article, linkresolve). Tidak disimpan di DB.
	offline bool
}

// offlineCollector ditanam collector fixture E2E (fixture.Collector): item-nya berasal dari testdata,
// sehingga pengayaan/thumbnail/resolve dari situs asli dilewati agar E2E fixture tetap hermetis dan
// deterministik. Sentimen (antrean gpu, tanpa jaringan) tetap di-enqueue.
type offlineCollector interface{ Offline() bool }

func loadRun(ctx context.Context, db DB, id int64) (runInfo, error) {
	var r runInfo
	var variant, sort *string
	var target *int
	err := db.QueryRow(ctx, `
SELECT cr.id, cr.search_session_id::text, cr.query_text, cr.variant, cr.platform, cr.collector, cr.since, cr.until,
  cr.sort_mode, cr.status, (ss.targets ->> cr.platform)::int, ss.variants, ss.created_at, cr.started_at, cr.items_found
FROM collection_runs cr JOIN search_sessions ss ON ss.id = cr.search_session_id
WHERE cr.id = $1`, id).Scan(&r.ID, &r.SID, &r.Query, &variant, &r.Platform, &r.Collector, &r.Since, &r.Until,
		&sort, &r.Status, &target, &r.Variants, &r.CreatedAt, &r.StartedAt, &r.FoundSoFar)
	if err != nil {
		return r, fmt.Errorf("muat run %d: %w", id, err)
	}
	if variant != nil {
		r.Variant = *variant
	}
	if sort != nil {
		r.SortMode = *sort
	}
	if target != nil {
		r.Target = *target
	}
	return r, nil
}

// errorCode memetakan galat collector ke error_code run.
func errorCode(err error) (code string, kind collect.ErrKind) {
	var ce *collect.Error
	if errors.As(err, &ce) {
		switch ce.Kind {
		case collect.ErrRateLimit:
			return "ratelimit", ce.Kind
		case collect.ErrBanned:
			return "diblokir", ce.Kind
		case collect.ErrPlatformChanged:
			return "platform_berubah", ce.Kind
		case collect.ErrEmptyResponse:
			return "respons_kosong", ce.Kind
		case collect.ErrPermanent:
			return "permanen", ce.Kind
		default:
			return "galat", ce.Kind
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", collect.ErrRetry
	}
	return "galat", collect.ErrRetry
}

// msgBusyGiveUp pesan final run yang menyerah setelah collector terus sibuk melewati busyGiveUp.
func msgBusyGiveUp(platform string) string {
	name := "Collector " + platform
	if platform == collect.Telegram {
		name = "Telegram"
	}
	return fmt.Sprintf("%s sibuk lebih dari %d menit (sesi lain terus berjalan); run dihentikan — jalankan pencarian lagi nanti",
		name, int(busyGiveUp/time.Minute))
}

func truncMsg(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// failRun menandai run gagal + notify channel_error & progress, lalu cek sesi selesai.
func (d *Deps) failRun(ctx context.Context, r runInfo, code, msg string) error {
	if _, err := d.DB.Exec(ctx, `UPDATE collection_runs SET status = 'gagal', error_code = $2, error_msg = $3,
		finished_at = now(), started_at = COALESCE(started_at, now()) WHERE id = $1`, r.ID, code, truncMsg(msg, 500)); err != nil {
		return fmt.Errorf("tandai run gagal: %w", err)
	}
	d.Log.Warn("run gagal", "run", r.ID, "collector", r.Collector, "kode", code, "pesan", truncMsg(msg, 200))
	_ = NotifyType(ctx, d.DB, r.SID, "channel_error", r.Platform)
	_ = NotifyType(ctx, d.DB, r.SID, "progress", r.Platform)
	_, err := FinishSessionIfDone(ctx, d.DB, r.SID)
	return err
}

func (w *collectWorker) Work(ctx context.Context, job *river.Job[CollectArgs]) error {
	d := w.d
	r, err := loadRun(ctx, d.DB, job.Args.RunID)
	if errors.Is(err, pgx.ErrNoRows) {
		return river.JobCancel(fmt.Errorf("run %d tidak ada", job.Args.RunID))
	}
	if err != nil {
		return err
	}
	if r.SID == "" {
		return river.JobCancel(fmt.Errorf("run %d bukan run sesi pencarian", r.ID))
	}
	if runClosed(r.Status) {
		// mis. sweep sudah menandai 'gagal/macet' atau job duplikat: jangan koleksi ulang
		return river.JobCancel(fmt.Errorf("run %d sudah berstatus %s", r.ID, r.Status))
	}
	c, ok := d.collectorFor(r.Collector)
	if !ok {
		code, msg := "belum_tersedia", "collector "+r.Collector+" belum tersedia"
		if r.Platform == collect.Telegram {
			msg = MsgTelegram
		}
		return d.failRun(ctx, r, code, msg)
	}
	if oc, ok := c.(offlineCollector); ok && oc.Offline() {
		r.offline = true
	}
	if d.Keys == nil {
		return errors.New("kunci instans belum dimuat")
	}

	tag, err := d.DB.Exec(ctx, `UPDATE collection_runs SET status = 'berjalan', started_at = COALESCE(started_at, now()),
		collector_version = $2, error_code = NULL, error_msg = NULL WHERE id = $1 AND status NOT IN ('selesai','gagal')`, r.ID, c.Name())
	if err != nil {
		return fmt.Errorf("tandai run berjalan: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return river.JobCancel(fmt.Errorf("run %d sudah ditutup sebelum mulai", r.ID))
	}
	_ = NotifyType(ctx, d.DB, r.SID, "progress", r.Platform)

	limit := r.Target
	if limit <= 0 {
		limit = 100
	}
	req := collect.Request{RunID: r.ID, SessionID: r.SID, Query: r.Query, Variant: r.Variant, SortMode: r.SortMode, Limit: limit,
		Deep: job.Args.Deep}
	if r.Since != nil {
		req.Since = *r.Since
	}
	if r.Until != nil {
		req.Until = *r.Until
	}
	terms := append([]string{r.Query}, r.Variants...)
	scope := "session:" + r.SID

	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := make(chan collect.RawItem, batchSize*2)
	type result struct {
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer close(out)
		_, err := c.Collect(cctx, req, out)
		done <- result{err: err}
	}()

	var (
		batch     []collect.RawItem
		found     int
		newCount  int
		rank      int
		firstAt   time.Time
		start     = time.Now()
		ingestErr error
	)
	timer := time.NewTimer(batchMaxWait)
	defer timer.Stop()
	// flush meng-ingest batch; batch hanya dikosongkan bila transaksi sukses (gagal → item tetap ada
	// untuk flush akhir dengan ctx terlepas bila ctx job berakhir di tengah).
	flush := func(fctx context.Context) error {
		if len(batch) == 0 {
			return nil
		}
		n, nn, err := d.ingestBatch(fctx, r, scope, terms, batch, rank)
		if err != nil {
			return err
		}
		rank += len(batch)
		batch = batch[:0]
		if found == 0 && n > 0 {
			firstAt = time.Now()
		}
		found += n
		newCount += nn
		return nil
	}
loop:
	for {
		select {
		case it, ok := <-out:
			if !ok {
				break loop
			}
			if it.Platform == "" {
				it.Platform = r.Platform
			}
			if it.Collector == "" {
				it.Collector = c.Name()
			}
			batch = append(batch, it)
			if len(batch) >= batchSize {
				if ingestErr = flush(ctx); ingestErr != nil {
					cancel()
					break loop
				}
			}
		case <-timer.C:
			if ingestErr = flush(ctx); ingestErr != nil {
				cancel()
				break loop
			}
			timer.Reset(batchMaxWait)
		}
	}
	// kuras sisa agar goroutine collector tidak macet. Bila ctx job sudah berakhir, sisa item (dibatasi)
	// tetap disimpan untuk flush akhir.
	for it := range out {
		if (ingestErr == nil || ctx.Err() != nil) && len(batch) < batchSize*4 {
			if it.Platform == "" {
				it.Platform = r.Platform
			}
			if it.Collector == "" {
				it.Collector = c.Name()
			}
			batch = append(batch, it)
		}
	}
	res := <-done

	// Bedakan akhir ctx job: timeout job (DeadlineExceeded dari Timeout()) vs shutdown worker (Canceled).
	jobTimedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	shutdown := ctx.Err() != nil && !jobTimedOut
	// wctx dipakai untuk semua tulis setelah titik ini: bila ctx job sudah berakhir, pakai ctx terlepas
	// berbatas waktu agar status run tetap tercatat (tidak menggantung 'berjalan' sampai sweep).
	wctx := ctx
	if ctx.Err() != nil {
		var wcancel context.CancelFunc
		wctx, wcancel = context.WithTimeout(context.WithoutCancel(ctx), finalWriteWait)
		defer wcancel()
		// galat ingest saat ctx job sudah berakhir dianggap akibat ctx (pgx tidak selalu membungkus
		// context.Canceled/DeadlineExceeded); batch masih utuh → flush ulang di bawah. Galat DB yang nyata
		// akan muncul lagi dari flush ulang itu.
		ingestErr = nil
	}
	if ingestErr == nil {
		ingestErr = flush(wctx)
	}
	if ingestErr != nil {
		if shutdown {
			return river.JobSnooze(0)
		}
		err := fmt.Errorf("ingest run %d: %w", r.ID, ingestErr)
		if jobTimedOut || job.Attempt >= job.MaxAttempts {
			// attempt terakhir (atau timeout): tutup run agar sesi bisa mengirim 'done'
			if ferr := d.failRun(wctx, r, "ingest", err.Error()); ferr != nil {
				return errors.Join(err, ferr)
			}
			return river.JobCancel(err)
		}
		return err
	}
	if firstAt.IsZero() {
		d.Log.Info("run selesai tanpa item", "run", r.ID, "collector", r.Collector, "durasi", time.Since(start).Round(time.Millisecond))
	} else {
		d.Log.Info("run: item pertama ter-upsert", "run", r.ID, "collector", r.Collector, "detik", firstAt.Sub(start).Seconds())
	}

	if res.err != nil && !(errors.Is(res.err, context.Canceled) && ctx.Err() == nil) {
		code, kind := errorCode(res.err)
		if shutdown {
			// worker dimatikan: coba lagi segera saat start berikutnya (snooze tidak memakai jatah attempt)
			return river.JobSnooze(0)
		}
		if jobTimedOut {
			// timeout job: JANGAN snooze (akan berulang tanpa batas). Ada item → selesai sebagian; tidak ada → gagal.
			code = "timeout"
			if found == 0 {
				return d.failRun(wctx, r, code, fmt.Sprintf("collector %s melewati batas waktu job %s: %v", r.Collector, collectTimeout, res.err))
			}
		} else if found == 0 {
			// collector sibuk (mis. sesi Telegram lain berjalan): kembali antre & snooze tanpa memegang slot.
			var sz interface{ SnoozeFor() time.Duration }
			if errors.As(res.err, &sz) && sz.SnoozeFor() > 0 {
				if time.Since(r.CreatedAt) < busyGiveUp {
					if _, err := d.DB.Exec(ctx, `UPDATE collection_runs SET status = 'antri' WHERE id = $1 AND status = 'berjalan'`,
						r.ID); err != nil {
						return fmt.Errorf("tandai antri: %w", err)
					}
					_ = NotifyType(ctx, d.DB, r.SID, "progress", r.Platform)
					return river.JobSnooze(sz.SnoozeFor())
				}
				// pesan BusyError ("dicoba lagi dalam Ns") menyesatkan di sini: run sudah final
				return d.failRun(ctx, r, "sibuk", msgBusyGiveUp(r.Platform))
			}
			// rate limit: snooze sampai jeda platform usai bila diketahui (RetryAfter, mis. FLOOD_WAIT Telegram),
			// selama masih dalam batas rateLimitGiveUp; selebihnya gagal 'ratelimit' dengan sisa jeda di pesan.
			snz, giveUpOK := rateLimitSnz, time.Since(r.CreatedAt) < rateLimitGiveUp
			var ra interface{ RetryAfter() time.Duration }
			if errors.As(res.err, &ra) && ra.RetryAfter() > 0 {
				snz = ra.RetryAfter() + time.Second
				giveUpOK = time.Since(r.CreatedAt)+snz <= rateLimitGiveUp
			}
			if kind == collect.ErrRateLimit && giveUpOK {
				if _, err := d.DB.Exec(ctx, `UPDATE collection_runs SET status = 'ratelimit', error_code = 'ratelimit',
					error_msg = $2 WHERE id = $1`, r.ID, truncMsg(res.err.Error(), 500)); err != nil {
					return fmt.Errorf("tandai ratelimit: %w", err)
				}
				_ = NotifyType(ctx, d.DB, r.SID, "progress", r.Platform)
				return river.JobSnooze(snz)
			}
			if kind == collect.ErrRetry && job.Attempt < job.MaxAttempts {
				return fmt.Errorf("collector %s: %w", r.Collector, res.err)
			}
			return d.failRun(ctx, r, code, res.err.Error())
		}
		// sebagian item sudah masuk: anggap selesai sebagian, catat galat
		d.Log.Warn("collector berhenti dengan galat setelah sebagian item", "run", r.ID, "collector", r.Collector, "err", res.err)
		if _, err := d.DB.Exec(wctx, `UPDATE collection_runs SET error_code = $2, error_msg = $3 WHERE id = $1`,
			r.ID, code, truncMsg(res.err.Error(), 500)); err != nil {
			return fmt.Errorf("catat galat run: %w", err)
		}
	}
	if _, err := d.DB.Exec(wctx, `UPDATE collection_runs SET status = 'selesai', finished_at = now(),
		truncated = (items_found >= $2) WHERE id = $1`, r.ID, limit); err != nil {
		return fmt.Errorf("tandai run selesai: %w", err)
	}
	_ = NotifyType(wctx, d.DB, r.SID, "progress", r.Platform)
	_, err = FinishSessionIfDone(wctx, d.DB, r.SID)
	return err
}

type postAfter struct {
	pk       int64
	isNew    bool
	imgURL   string
	imgHash  string
	resolved bool
	platform string
	origin   string
}

// ingestBatch meng-upsert satu batch dalam satu transaksi, memperbarui hitungan run, notify, lalu
// meng-enqueue job lanjutan (thumbs/enrich/linkresolve). Mengembalikan (jumlah item valid, jumlah baru).
func (d *Deps) ingestBatch(ctx context.Context, r runInfo, scope string, terms []string, items []collect.RawItem, rank0 int) (int, int, error) {
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var pks []int64
	newN := 0
	seen := map[int64]bool{}
	var after []postAfter
	for i, it := range items {
		res, err := ingest.Upsert(ctx, tx, d.Keys, scope, it, r.ID, rank0+i+1, r.Variant, terms)
		if errors.Is(err, ingest.ErrInvalidItem) {
			d.Log.Debug("item tidak valid dilewati", "run", r.ID, "err", err)
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		if seen[res.PostPK] {
			continue
		}
		seen[res.PostPK] = true
		pks = append(pks, res.PostPK)
		if res.IsNew {
			newN++
		}
		after = append(after, postAfter{pk: res.PostPK, isNew: res.IsNew})
	}
	if len(pks) > 0 {
		// hitungan run = jumlah run_items (idempoten bila job diulang)
		if _, err := tx.Exec(ctx, `UPDATE collection_runs SET
			items_found = (SELECT count(*) FROM run_items WHERE run_id = $1),
			items_new = items_new + $2 WHERE id = $1`, r.ID, newN); err != nil {
			return 0, 0, fmt.Errorf("update hitungan run: %w", err)
		}
		// info lanjutan untuk enqueue
		rows, err := tx.Query(ctx, `SELECT post_pk, COALESCE(image_url,''), COALESCE(image_hash,''), url_resolved, platform, text_origin
			FROM posts WHERE post_pk = ANY($1)`, pks)
		if err != nil {
			return 0, 0, fmt.Errorf("baca post batch: %w", err)
		}
		info := map[int64]postAfter{}
		for rows.Next() {
			var p postAfter
			if err := rows.Scan(&p.pk, &p.imgURL, &p.imgHash, &p.resolved, &p.platform, &p.origin); err != nil {
				rows.Close()
				return 0, 0, fmt.Errorf("scan post batch: %w", err)
			}
			info[p.pk] = p
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, 0, fmt.Errorf("baca post batch: %w", err)
		}
		for i := range after {
			p := info[after[i].pk]
			p.isNew = after[i].isNew
			after[i] = p
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, fmt.Errorf("commit batch: %w", err)
	}
	if len(pks) == 0 {
		return 0, 0, nil
	}
	if err := NotifyItems(ctx, d.DB, r.SID, r.Platform, pks); err != nil {
		d.Log.Warn("notify items", "err", err)
	}
	_ = NotifyType(ctx, d.DB, r.SID, "progress", r.Platform)
	if !r.offline {
		d.enqueueFollowups(ctx, after)
	}
	d.enqueueSentiment(ctx, r.SID, pks) // antrean gpu (opini-gpu), priority 1
	d.enqueueNER(ctx, r.SID, pks)       // antrean gpu (opini-gpu), priority 2
	d.enqueueEmbed(ctx, r.SID, pks)     // antrean gpu, priority 3 (di belakang sentimen live)
	return len(pks), newN, nil
}

// enqueueFollowups: thumbs untuk gambar (priority 1 — sesi aktif), enrich_article untuk berita baru,
// linkresolve untuk tautan berita yang belum ter-resolve. Galat hanya di-log (tidak menggagalkan run).
func (d *Deps) enqueueFollowups(ctx context.Context, ps []postAfter) {
	if d.river == nil {
		return
	}
	var params []river.InsertManyParams
	// ThumbsArgs unik ByArgs: hash yang sama dua kali dalam satu InsertMany membuat Postgres menolak seluruh batch
	// ("ON CONFLICT DO UPDATE command cannot affect row a second time"), sehingga thumbs/enrich/linkresolve batch
	// itu hilang. Dedup per hash di sini.
	seenThumb := make(map[string]bool)
	for _, p := range ps {
		if p.imgURL != "" && d.Images != nil {
			key, err := d.Images.Enqueue(ctx, p.imgURL, p.platform)
			switch {
			case err != nil:
				d.Log.Debug("enqueue gambar", "post", p.pk, "err", err)
			case !seenThumb[key]:
				seenThumb[key] = true
				params = append(params, river.InsertManyParams{Args: ThumbsArgs{Hash: key},
					InsertOpts: &river.InsertOpts{Priority: 1}})
			}
		}
		if p.platform == collect.News && p.origin != "comment" && p.isNew {
			if p.resolved {
				params = append(params, river.InsertManyParams{Args: EnrichArticleArgs{PostPK: p.pk}})
			} else {
				params = append(params, river.InsertManyParams{Args: LinkResolveArgs{PostPK: p.pk}})
			}
		}
		// video baru → transkrip (subtitle dulu, whisper bila perlu; antrean transcript, priority 4)
		if transcribable(p.platform) && p.isNew && TranscriptEnabled() {
			params = append(params, river.InsertManyParams{Args: TranscriptArgs{PostPK: p.pk}})
		}
	}
	if len(params) == 0 {
		return
	}
	if _, err := d.river.InsertMany(ctx, params); err != nil {
		d.Log.Warn("enqueue job lanjutan", "jumlah", len(params), "err", err)
	}
}

// collectorFor mengambil collector terdaftar; collector telegram dibangun dari Deps (butuh DB + kunci instans
// untuk sesi akun terenkripsi) bila tidak di-Override fixture.
func (d *Deps) collectorFor(name string) (collect.Collector, bool) {
	if c, ok := collect.Get(name); ok {
		// worker eksternal: pasang logger worker dan (bila butuh akun) pool akun generik per eksekusi.
		if ec, ok := c.(*external.Collector); ok {
			var pool external.AccountPool
			if ec.NeedsPool() && d.DB != nil && d.Keys != nil {
				pool = accounts.New(d.DB, d.Keys)
			}
			return ec.WithPool(pool, d.Log).WithPauseDB(d.DB).WithTikTokBrowser(d.tiktokBrowser), true
		}
		return c, true
	}
	if name == telegram.Name && d.DB != nil && d.Keys != nil {
		return telegram.New(accounts.New(d.DB, d.Keys), d.Log), true
	}
	return nil, false
}

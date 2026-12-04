// Package search: sesi pencarian live (w2-kontrak) — pembuatan sesi & run, progres, stats, ekspor.
package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/tiktokresearch"
	"github.com/opini-riset/opini/internal/jobs"
)

// Mode pencarian.
const (
	ModeCepat = "cepat"
	ModeRiset = "riset"
)

// Batas masukan.
const (
	MaxQueryLen   = 200
	MaxVariants   = 8
	MaxTarget     = 2000
	MinTarget     = 10
	MaxRisetDays  = 31
	gdeltPerDayMx = 250
)

// DefaultTargets target default mode cepat per kanal.
var DefaultTargets = map[string]int{collect.News: 200, collect.YouTube: 50, collect.Telegram: 200}

// RisetTargets target MINIMUM per kanal pada mode Riset. Collector membaca target sebagai Limit run:
// news 2000 → portal ≈400/portal (paging dalam sampai keluar rentang tanggal), youtube 1500 (beberapa
// pencarian YouTube berfilter tanggal upload, dipartisi per durasi). Kedalaman itu hanya dipakai run
// Deep (mode Riset, query utama, portal/ytdlp — ADR-013); kedalaman TIDAK dipicu besarnya target, jadi
// mode Cepat dengan target besar tetap dangkal.
var RisetTargets = map[string]int{collect.News: MaxTarget, collect.YouTube: 1500}

// applyRisetTargets menaikkan target kanal ke RisetTargets (bila mode Riset).
func applyRisetTargets(mode string, targets map[string]int) {
	if mode != ModeRiset {
		return
	}
	for c, t := range targets {
		if m := RisetTargets[c]; t < m {
			targets[c] = m
		}
	}
}

// ChannelCollectors pemetaan kanal → collector (urutan = prioritas tampilan).
// `portal` (agen PORTAL) dilewati bila belum terdaftar di registry.
var ChannelCollectors = map[string][]string{
	collect.News:     {"portal", "gdelt", "gnews"},
	collect.YouTube:  {"ytdlp"},
	collect.Kaskus:   {"kaskus"},
	collect.Telegram: {"telegram"},
	// worker eksternal M2 (internal/collect/external): terdaftar hanya bila terpasang di disk.
	collect.X:         {"twscrape"},
	collect.TikTok:    {"tiktokapi"},
	collect.Instagram: {"instagrapi"},
	collect.Facebook:  {"fbgql"},
	collect.Threads:   {"threads"},
	collect.PlayStore: {"gplay"},
}

// externalCollectors collector worker eksternal: bila belum terdaftar (worker belum terpasang), run langsung
// ditandai gagal 'belum_tersedia' dengan langkah pemasangan (tanpa job yang pasti gagal).
var externalCollectors = map[string]bool{"twscrape": true, "tiktokapi": true, "instagrapi": true, "fbgql": true,
	"threads": true, "gplay": true}

// optionalCollectors collector yang dilewati (bukan gagal) bila tidak terdaftar.
var optionalCollectors = map[string]bool{"portal": true}

var knownChannels = []string{collect.News, collect.YouTube, collect.Telegram, collect.X, collect.TikTok,
	collect.Instagram, collect.Facebook, collect.Threads, collect.Kaskus, collect.PlayStore}

// WIB zona waktu tampilan/rentang tanggal.
var WIB = time.FixedZone("WIB", 7*3600)

// CreateReq permintaan pencarian.
type CreateReq struct {
	Query              string
	Variants, Channels []string
	Since, Until       time.Time
	Mode               string
	Targets            map[string]int
	// tg kesiapan kanal Telegram (akun aktif + kanal kurasi); diisi CreateSession lewat telegramReadiness.
	tg tgReadiness
}

// ErrBadRequest galat validasi masukan (pesan aman ditampilkan ke pengguna).
var ErrBadRequest = errors.New("permintaan tidak valid")

func badReq(msg string) error { return fmt.Errorf("%w: %s", ErrBadRequest, msg) }

// jsonReq bentuk JSON POST /api/search.
type jsonReq struct {
	Query    string         `json:"query"`
	Variants []string       `json:"variants"`
	Channels []string       `json:"channels"`
	Since    string         `json:"since"`
	Until    string         `json:"until"`
	Range    string         `json:"range"`
	Mode     string         `json:"mode"`
	Targets  map[string]int `json:"targets"`
}

// ParseCreateForm membaca form dari views.PencarianForm ATAU JSON, lalu menormalkan & memvalidasi.
func ParseCreateForm(r *http.Request) (CreateReq, error) {
	return parseCreate(r, time.Now())
}

func parseCreate(r *http.Request, now time.Time) (CreateReq, error) {
	var j jsonReq
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct == "application/json" {
		dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
		if err := dec.Decode(&j); err != nil {
			return CreateReq{}, badReq("JSON tidak valid")
		}
	} else {
		r.Body = http.MaxBytesReader(nil, r.Body, 64<<10)
		if err := r.ParseForm(); err != nil {
			return CreateReq{}, badReq("form tidak valid")
		}
		f := r.PostForm
		if len(f) == 0 {
			f = r.Form
		}
		j.Query = f.Get("query")
		if j.Query == "" {
			j.Query = f.Get("q")
		}
		for _, v := range f["variants"] {
			j.Variants = append(j.Variants, splitList(v)...)
		}
		j.Channels = f["channels"]
		j.Since, j.Until, j.Range, j.Mode = f.Get("since"), f.Get("until"), f.Get("range"), f.Get("mode")
		j.Targets = map[string]int{}
		for k, vs := range f {
			if ch, ok := strings.CutPrefix(k, "target_"); ok && len(vs) > 0 {
				if n, err := strconv.Atoi(strings.TrimSpace(vs[0])); err == nil {
					j.Targets[ch] = n
				}
			}
		}
	}
	return normalize(j, now)
}

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ';' })
}

func parseTime(s string, endOfDay bool) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, WIB)
	if err != nil {
		return time.Time{}, err
	}
	if endOfDay {
		t = t.Add(24*time.Hour - time.Second)
	}
	return t, nil
}

func normalize(j jsonReq, now time.Time) (CreateReq, error) {
	var req CreateReq
	req.Query = strings.Join(strings.Fields(j.Query), " ")
	if req.Query == "" {
		return req, badReq("kata kunci wajib diisi")
	}
	if len([]rune(req.Query)) > MaxQueryLen {
		return req, badReq(fmt.Sprintf("kata kunci maksimal %d karakter", MaxQueryLen))
	}
	seen := map[string]bool{strings.ToLower(req.Query): true}
	for _, v := range j.Variants {
		v = strings.Join(strings.Fields(v), " ")
		if v == "" || seen[strings.ToLower(v)] || len([]rune(v)) > MaxQueryLen {
			continue
		}
		seen[strings.ToLower(v)] = true
		req.Variants = append(req.Variants, v)
		if len(req.Variants) >= MaxVariants {
			break
		}
	}
	chSeen := map[string]bool{}
	for _, c := range j.Channels {
		c = strings.ToLower(strings.TrimSpace(c))
		if !slices.Contains(knownChannels, c) {
			return req, badReq("kanal tidak dikenal: " + c)
		}
		if !chSeen[c] {
			chSeen[c] = true
			req.Channels = append(req.Channels, c)
		}
	}
	if len(req.Channels) == 0 {
		req.Channels = []string{collect.News, collect.YouTube}
	}
	req.Mode = strings.ToLower(strings.TrimSpace(j.Mode))
	if req.Mode == "" {
		req.Mode = ModeCepat
	}
	if req.Mode != ModeCepat && req.Mode != ModeRiset {
		return req, badReq("mode harus cepat atau riset")
	}
	var err error
	if req.Since, err = parseTime(j.Since, false); err != nil {
		return req, badReq("tanggal mulai tidak valid")
	}
	if req.Until, err = parseTime(j.Until, true); err != nil {
		return req, badReq("tanggal akhir tidak valid")
	}
	switch j.Range {
	case "24h":
		req.Since, req.Until = now.Add(-24*time.Hour), now
	case "7d":
		req.Since, req.Until = now.Add(-7*24*time.Hour), now
	case "30d":
		req.Since, req.Until = now.Add(-30*24*time.Hour), now
	case "custom", "":
		if req.Since.IsZero() {
			req.Since = now.Add(-7 * 24 * time.Hour)
		}
	default:
		return req, badReq("rentang waktu tidak valid")
	}
	if req.Until.IsZero() || req.Until.After(now) {
		req.Until = now
	}
	if !req.Since.Before(req.Until) {
		return req, badReq("tanggal mulai harus sebelum tanggal akhir")
	}
	if req.Until.Sub(req.Since) > 366*24*time.Hour {
		return req, badReq("rentang maksimal 1 tahun")
	}
	req.Targets = map[string]int{}
	for _, c := range req.Channels {
		t, ok := j.Targets[c]
		if !ok || t <= 0 {
			t = DefaultTargets[c]
			if t == 0 {
				t = 100
			}
		}
		req.Targets[c] = min(max(t, MinTarget), MaxTarget)
	}
	applyRisetTargets(req.Mode, req.Targets)
	return req, nil
}

type runSpec struct {
	platform, collector, variant string
	since, until                 time.Time
	failCode, failMsg            string
	// deep run berkedalaman Riset (collect.Request.Deep, antrean collect_riset).
	deep bool
}

// deepCollectors collector yang punya jalur kedalaman Riset (paging dalam / pencarian berlapis).
var deepCollectors = map[string]bool{"portal": true, "ytdlp": true, "kaskus": true}

// planRuns menyusun run per (kanal × varian × collector); mode riset: GDELT fan-out per hari.
// Portal & YouTube TIDAK di-fan-out per hari (hasil pencarian keduanya tidak berparameter tanggal per hari);
// kedalaman mode riset (paging dalam portal sampai keluar rentang, pencarian YouTube berfilter tanggal
// upload) hanya untuk run query UTAMA (deep). Run varian memakai jalur dangkal (seperti Cepat) agar
// kedalaman tidak berlipat per varian (F/P-1, ADR-013).
func planRuns(req CreateReq) []runSpec {
	variants := append([]string{""}, req.Variants...)
	var out []runSpec
	for _, ch := range req.Channels {
		cols, ok := ChannelCollectors[ch]
		if ch == collect.TikTok {
			if _, configured := collect.Get(tiktokresearch.Name); configured {
				cols = []string{tiktokresearch.Name}
			}
		}
		if !ok {
			out = append(out, runSpec{platform: ch, collector: ch, since: req.Since, until: req.Until,
				failCode: "belum_tersedia", failMsg: "Kanal " + ch + " belum tersedia di M1"})
			continue
		}
		for _, v := range variants {
			for _, col := range cols {
				if optionalCollectors[col] {
					if _, ok := collect.Get(col); !ok {
						continue
					}
				}
				if externalCollectors[col] {
					if _, ok := collect.Get(col); !ok {
						out = append(out, runSpec{platform: ch, collector: col, variant: v, since: req.Since, until: req.Until,
							failCode: "belum_tersedia", failMsg: "Kanal " + ch + " belum terpasang: worker " + col +
								" tidak ditemukan (lihat docs/KONTRAK-WORKER.md dan workers.json)"})
						continue
					}
				}
				if ch == collect.Telegram && !req.tg.ready {
					out = append(out, runSpec{platform: ch, collector: col, variant: v, since: req.Since, until: req.Until,
						failCode: "belum_tersedia", failMsg: req.tg.message()})
					continue
				}
				if req.Mode == ModeRiset && col == "gnews" && risetSkipGNews() {
					// GNews memberi tautan perantara Google News (native_id ≠ URL artikel asli) sehingga artikel
					// yang sama dengan hasil portal menjadi baris ganda; mode riset memakai portal (ADR-013).
					continue
				}
				if req.Mode == ModeRiset && col == "gdelt" {
					for _, d := range splitDays(req.Since, req.Until) {
						out = append(out, runSpec{platform: ch, collector: col, variant: v, since: d[0], until: d[1]})
					}
					continue
				}
				out = append(out, runSpec{platform: ch, collector: col, variant: v, since: req.Since, until: req.Until,
					deep: req.Mode == ModeRiset && v == "" && deepCollectors[col]})
			}
		}
	}
	return out
}

// risetSkipGNews: mode riset melewati GNews bila collector portal tersedia.
func risetSkipGNews() bool {
	_, ok := collect.Get("portal")
	return ok
}

// splitDays memecah rentang menjadi potongan per hari WIB (maks MaxRisetDays, hari terbaru dulu).
func splitDays(since, until time.Time) [][2]time.Time {
	var out [][2]time.Time
	end := until
	for end.After(since) && len(out) < MaxRisetDays {
		e := end.In(WIB)
		dayStart := time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, WIB)
		if !dayStart.Before(end) {
			dayStart = dayStart.Add(-24 * time.Hour)
		}
		if dayStart.Before(since) {
			dayStart = since
		}
		out = append(out, [2]time.Time{dayStart, end})
		end = dayStart
	}
	return out
}

// PelengkapDelay jeda job collector berita pelengkap (gdelt/gnews) bila collector portal ikut berjalan
// (ADR-013).
var PelengkapDelay = 6 * time.Second

// CreateSession membuat search_sessions + collection_runs + job collect (priority 1 cepat, 3 riset)
// dalam satu transaksi. userID 0 = tanpa pemilik. Run deep masuk antrean collect_riset (F/P-2).
func CreateSession(ctx context.Context, db *pgxpool.Pool, rc *river.Client[pgx.Tx], userID int64, req CreateReq) (string, error) {
	if db == nil || rc == nil {
		return "", errors.New("db/klien river nil")
	}
	if strings.TrimSpace(req.Query) == "" {
		return "", badReq("kata kunci wajib diisi")
	}
	if req.Mode == "" {
		req.Mode = ModeCepat
	}
	if len(req.Channels) == 0 {
		req.Channels = []string{collect.News, collect.YouTube}
	}
	if req.Targets == nil {
		req.Targets = map[string]int{}
	}
	for _, c := range req.Channels {
		if req.Targets[c] <= 0 {
			req.Targets[c] = max(DefaultTargets[c], MinTarget)
		}
	}
	applyRisetTargets(req.Mode, req.Targets)
	if req.Variants == nil {
		req.Variants = []string{}
	}
	targets, err := json.Marshal(req.Targets)
	if err != nil {
		return "", fmt.Errorf("marshal targets: %w", err)
	}
	var since, until any
	if !req.Since.IsZero() {
		since = req.Since
	}
	if !req.Until.IsZero() {
		until = req.Until
	}
	var owner any
	if userID > 0 {
		owner = userID
	}
	priority := 1
	if req.Mode == ModeRiset {
		priority = 3
	}
	if slices.Contains(req.Channels, collect.Telegram) {
		req.tg = telegramReadiness(ctx, db)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var sid string
	if err := tx.QueryRow(ctx, `INSERT INTO search_sessions (id, query, variants, channels, since, until, mode, targets, created_by)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7::jsonb, $8) RETURNING id::text`,
		req.Query, req.Variants, req.Channels, since, until, req.Mode, string(targets), owner).Scan(&sid); err != nil {
		return "", fmt.Errorf("buat sesi: %w", err)
	}
	var params []river.InsertManyParams
	plan := planRuns(req)
	// ADR-013 (amandemen ADR-008): kanal news — portal (bergambar, URL asli) mengisi carousel lebih dulu;
	// gdelt/gnews sebagai pelengkap dijadwalkan PelengkapDelay kemudian agar 24 slot carousel tidak terisi kartu
	// tanpa gambar.
	hasPortal := false
	for _, rs := range plan {
		if rs.collector == "portal" && rs.failCode == "" {
			hasPortal = true
		}
	}
	for _, rs := range plan {
		var variant any
		if rs.variant != "" {
			variant = rs.variant
		}
		status := "antri"
		var code, msg, fin any
		if rs.failCode != "" {
			status, code, msg, fin = "gagal", rs.failCode, rs.failMsg, time.Now()
		}
		var runID int64
		if err := tx.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, variant, platform, since, until,
			sort_mode, collector, status, error_code, error_msg, started_at, finished_at)
			VALUES ($1::uuid,$2,$3,$4,$5,$6,'latest',$7,$8,$9,$10,$11,$11) RETURNING id`,
			sid, req.Query, variant, rs.platform, rs.since, rs.until, rs.collector, status, code, msg, fin).Scan(&runID); err != nil {
			return "", fmt.Errorf("buat run: %w", err)
		}
		if rs.failCode == "" {
			opts := &river.InsertOpts{Priority: priority}
			if hasPortal && (rs.collector == "gdelt" || rs.collector == "gnews") {
				opts.ScheduledAt = time.Now().Add(PelengkapDelay)
			}
			params = append(params, river.InsertManyParams{Args: jobs.CollectArgs{RunID: runID, Deep: rs.deep}, InsertOpts: opts})
		}
	}
	if len(params) > 0 {
		if _, err := rc.InsertManyTx(ctx, tx, params); err != nil {
			return "", fmt.Errorf("enqueue job collect: %w", err)
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE search_sessions SET status = 'selesai', finished_at = now() WHERE id = $1::uuid`, sid); err != nil {
			return "", fmt.Errorf("tutup sesi kosong: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit sesi: %w", err)
	}
	return sid, nil
}

// ChannelProgress progres agregat satu kanal sesi.
type ChannelProgress struct {
	Channel, Status string
	Found, Target   int
	Error           string
}

// Status progres kanal: berjalan|selesai|gagal|ratelimit|antri.
func aggStatus(statuses []string) string {
	has := func(s string) bool { return slices.Contains(statuses, s) }
	switch {
	case has("berjalan"):
		return "berjalan"
	case has("ratelimit"):
		return "ratelimit"
	case has("antri"):
		return "antri"
	case len(statuses) > 0 && !has("selesai"):
		return "gagal"
	default:
		return "selesai"
	}
}

// Progress progres per kanal (urut sesuai search_sessions.channels) + status sesi.
func Progress(ctx context.Context, db *pgxpool.Pool, sid string) ([]ChannelProgress, string, error) {
	var status string
	var channels []string
	var targetsRaw []byte
	err := db.QueryRow(ctx, `SELECT status, channels, targets FROM search_sessions WHERE id = $1::uuid`, sid).
		Scan(&status, &channels, &targetsRaw)
	if err != nil {
		return nil, "", fmt.Errorf("muat sesi %s: %w", sid, err)
	}
	targets := map[string]int{}
	_ = json.Unmarshal(targetsRaw, &targets)
	rows, err := db.Query(ctx, `
SELECT cr.platform, array_agg(cr.status), (SELECT count(DISTINCT ri.post_pk) FROM run_items ri
   JOIN collection_runs c2 ON c2.id = ri.run_id WHERE c2.search_session_id = $1::uuid AND c2.platform = cr.platform),
  COALESCE((array_agg(cr.error_msg ORDER BY cr.id) FILTER (WHERE cr.error_msg IS NOT NULL))[1], '')
FROM collection_runs cr WHERE cr.search_session_id = $1::uuid GROUP BY cr.platform`, sid)
	if err != nil {
		return nil, "", fmt.Errorf("progres sesi %s: %w", sid, err)
	}
	defer rows.Close()
	by := map[string]ChannelProgress{}
	for rows.Next() {
		var p ChannelProgress
		var sts []string
		if err := rows.Scan(&p.Channel, &sts, &p.Found, &p.Error); err != nil {
			return nil, "", fmt.Errorf("scan progres: %w", err)
		}
		p.Status = aggStatus(sts)
		if p.Status == "selesai" && p.Found > 0 {
			// galat sebagian collector tidak ditampilkan bila kanal tetap menghasilkan item
			p.Error = ""
		}
		p.Target = targets[p.Channel]
		by[p.Channel] = p
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("baca progres: %w", err)
	}
	out := make([]ChannelProgress, 0, len(channels))
	for _, c := range channels {
		p, ok := by[c]
		if !ok {
			p = ChannelProgress{Channel: c, Status: "selesai", Target: targets[c]}
		}
		out = append(out, p)
	}
	return out, status, nil
}

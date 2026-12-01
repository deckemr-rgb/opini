// Package youtube: collector YouTube lewat yt-dlp.
//   - Mode Cepat (Limit ≤ 100): `ytsearch<N>:<q> --flat-playlist -J` (urut relevansi, tanpa tanggal).
//   - Mode Riset (Limit > 100): beberapa halaman hasil pencarian YouTube dengan filter "tanggal upload"
//     (`/results?search_query=<q>&sp=<filter>`), dipartisi per durasi + satu urut relevansi
//     (RisetArgSets), `--playlist-end N` (maks RisetMaxLimit) dan `youtubetab:approximate_date` sehingga
//     setiap video punya perkiraan tanggal upload untuk disaring pasca-ambil terhadap rentang sesi.
package youtube

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

const (
	defaultLimit = 20
	maxLimit     = 100
	// RisetMaxLimit batas jumlah hasil satu pencarian mode Riset (paging hasil YouTube oleh yt-dlp).
	RisetMaxLimit = 1000
	// DefaultYtDlpPath lokasi yt-dlp terpasang via uv.
	DefaultYtDlpPath = `E:\uv\bin\yt-dlp.exe`
	// DefaultTempDir TEMP untuk proses yt-dlp (jangan menulis ke C:).
	DefaultTempDir = `E:\opini-data\tmp`
)

// Runner menjalankan biner dengan argumen & env, mengembalikan stdout. Bisa diganti di test.
type Runner func(ctx context.Context, bin string, args, env []string) (stdout, stderr []byte, err error)

// YtDlp collector YouTube berbasis yt-dlp.
type YtDlp struct {
	Bin     string // kosong = ResolveBin()
	TempDir string // kosong = DefaultTempDir
	Run     Runner // nil = execRunner
}

// New membuat collector dengan biner hasil ResolveBin.
func New() *YtDlp { return &YtDlp{} }

func (y *YtDlp) Platform() string { return collect.YouTube }
func (y *YtDlp) Name() string     { return "ytdlp" }
func (y *YtDlp) Capabilities() collect.Caps {
	// ytsearch tidak punya filter tanggal → date_filter_supported=false; disaring pasca-ambil.
	return collect.Caps{DateFilter: false, SortModes: []string{"relevance"}, MaxPerQuery: RisetMaxLimit}
}

// ResolveBin: env OPINI_YTDLP → E:\uv\bin\yt-dlp.exe → PATH.
func ResolveBin() string {
	if p := strings.TrimSpace(os.Getenv("OPINI_YTDLP")); p != "" {
		return p
	}
	if st, err := os.Stat(DefaultYtDlpPath); err == nil && !st.IsDir() {
		return DefaultYtDlpPath
	}
	if p, err := exec.LookPath("yt-dlp"); err == nil {
		return p
	}
	return "yt-dlp"
}

// BuildArgs menyusun argumen (slice, bukan shell).
func BuildArgs(query string, limit int) []string {
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	q := strings.Join(strings.Fields(query), " ")
	return []string{"ytsearch" + strconv.Itoa(limit) + ":" + q, "--flat-playlist", "-J", "--no-warnings"}
}

// uploadFilter kode filter "tanggal upload" YouTube untuk rentang sejak since (relatif now):
// 2 = hari ini, 3 = minggu ini, 4 = bulan ini, 5 = tahun ini, 0 = tanpa filter.
func uploadFilter(since, now time.Time) int {
	if since.IsZero() {
		return 0
	}
	age := now.Sub(since)
	switch {
	case age <= 24*time.Hour:
		return 2
	case age <= 7*24*time.Hour:
		return 3
	case age <= 31*24*time.Hour:
		return 4
	case age <= 365*24*time.Hour:
		return 5
	}
	return 0
}

// Kode filter durasi pencarian YouTube (partisi hasil mode Riset).
const (
	DurAny    = 0
	DurShort  = 1 // < 4 menit
	DurLong   = 2 // > 20 menit
	DurMedium = 3 // 4–20 menit
)

// SearchParam parameter `sp` halaman hasil pencarian: filter tanggal upload (+ durasi), urut terbaru
// bila byDate (selain itu relevansi). Bentuknya protobuf ter-base64: field 1 (urutan) = 2 "upload date";
// field 2 = pesan filter { field 1 = kode tanggal upload, field 3 = kode durasi }.
func SearchParam(since, now time.Time, byDate bool, dur int) string {
	var b, f []byte
	if byDate {
		b = append(b, 0x08, 0x02)
	}
	if u := uploadFilter(since, now); u > 0 {
		f = append(f, 0x08, byte(u))
	}
	if dur > 0 {
		f = append(f, 0x18, byte(dur))
	}
	if len(f) > 0 {
		b = append(b, 0x12, byte(len(f)))
		b = append(b, f...)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// BuildRisetArgs argumen satu pencarian mode Riset: halaman hasil pencarian berfilter tanggal upload
// (+ durasi), urut terbaru (byDate) atau relevansi.
func BuildRisetArgs(query string, limit int, since, now time.Time, byDate bool, dur int) []string {
	limit = min(max(limit, 1), RisetMaxLimit)
	q := strings.Join(strings.Fields(query), " ")
	u := "https://www.youtube.com/results?" + url.Values{"search_query": {q}, "sp": {SearchParam(since, now, byDate, dur)}}.Encode()
	return []string{u, "--flat-playlist", "-J", "--no-warnings", "--playlist-end", strconv.Itoa(limit),
		"--extractor-args", "youtubetab:approximate_date"}
}

// RisetArgSets daftar pencarian mode Riset. Satu daftar hasil YouTube berhenti di ±250–550 video, jadi
// hasil dipartisi per durasi (pendek/sedang/panjang, urut terbaru) — tiap partisi daftar terpisah — plus
// satu pencarian relevansi tanpa partisi. Duplikat antar-pencarian dibuang di Collect.
func RisetArgSets(query string, limit int, since, now time.Time) [][]string {
	return [][]string{
		BuildRisetArgs(query, limit, since, now, true, DurShort),
		BuildRisetArgs(query, limit, since, now, true, DurMedium),
		BuildRisetArgs(query, limit, since, now, true, DurLong),
		BuildRisetArgs(query, limit, since, now, false, DurAny),
	}
}

func execRunner(ctx context.Context, bin string, args, env []string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	return out.Bytes(), errb.Bytes(), err
}

// buildEnv mewarisi env proses lalu menimpa TEMP/TMP dan encoding Python.
func buildEnv(tempDir string) []string {
	over := map[string]string{"TEMP": tempDir, "TMP": tempDir, "PYTHONUTF8": "1", "PYTHONIOENCODING": "utf-8"}
	env := make([]string, 0, len(os.Environ())+len(over))
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if _, ok := over[strings.ToUpper(k)]; ok {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range over {
		env = append(env, k+"="+v)
	}
	return env
}

// Collect menjalankan yt-dlp, mengurai JSON, menyaring tanggal (bila diketahui), mengirim item.
func (y *YtDlp) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	q := strings.TrimSpace(req.Query)
	if v := strings.TrimSpace(req.Variant); v != "" {
		q = v
	}
	if q == "" {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: errors.New("ytdlp: query kosong")}
	}
	bin := y.Bin
	if bin == "" {
		bin = ResolveBin()
	}
	tmp := y.TempDir
	if tmp == "" {
		tmp = DefaultTempDir
	}
	run := y.Run
	if run == nil {
		run = execRunner
	}
	riset := req.Limit > maxLimit
	argSets := [][]string{BuildArgs(q, req.Limit)}
	if riset {
		argSets = RisetArgSets(q, req.Limit, req.Since, time.Now())
	}
	var items []collect.RawItem
	var firstErr error
	for _, args := range argSets {
		stdout, stderr, err := run(ctx, bin, args, buildEnv(tmp))
		if ctx.Err() != nil {
			return "", fmt.Errorf("ytdlp: dibatalkan: %w", ctx.Err())
		}
		if err != nil {
			firstErr = cmp.Or(firstErr, classifyErr(err, stderr))
			continue
		}
		got, err := Parse(stdout)
		if err != nil {
			firstErr = cmp.Or(firstErr, err)
			continue
		}
		items = append(items, got...)
	}
	if len(items) == 0 && firstErr != nil {
		return "", firstErr
	}
	if riset {
		items = markApprox(items)
	}
	items = FilterByDate(items, req.Since, req.Until)
	seen := map[string]bool{}
	sent := 0
	for _, it := range items {
		if req.Limit > 0 && sent >= req.Limit {
			break
		}
		if seen[it.NativeID] {
			continue // hasil pencarian berhalaman bisa memuat video yang sama dua kali
		}
		seen[it.NativeID] = true
		sent++
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case out <- it:
		}
	}
	return "", nil
}

func classifyErr(err error, stderr []byte) error {
	msg := strings.TrimSpace(string(stderr))
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	low := strings.ToLower(msg)
	kind := collect.ErrRetry
	switch {
	case strings.Contains(low, "429") || strings.Contains(low, "too many requests"):
		kind = collect.ErrRateLimit
	case strings.Contains(low, "sign in to confirm") || strings.Contains(low, "bot"):
		kind = collect.ErrBanned
	case errors.Is(err, exec.ErrNotFound):
		kind = collect.ErrPermanent
	}
	return &collect.Error{Kind: kind, Err: fmt.Errorf("ytdlp: %w: %s", err, msg)}
}

type ytThumb struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type ytEntry struct {
	ID               string    `json:"id"`
	URL              string    `json:"url"`
	Title            string    `json:"title"`
	Description      *string   `json:"description"`
	Duration         *float64  `json:"duration"`
	ChannelID        string    `json:"channel_id"`
	Channel          string    `json:"channel"`
	ChannelURL       string    `json:"channel_url"`
	Uploader         string    `json:"uploader"`
	UploaderID       string    `json:"uploader_id"`
	ViewCount        *int64    `json:"view_count"`
	Timestamp        *float64  `json:"timestamp"`
	ReleaseTimestamp *float64  `json:"release_timestamp"`
	Thumbnails       []ytThumb `json:"thumbnails"`
	LiveStatus       *string   `json:"live_status"`
}

type ytPlaylist struct {
	Entries []json.RawMessage `json:"entries"`
}

// ytRaw isi kolom Raw: penanda vertikal (Shorts) & metadata ringan.
type ytRaw struct {
	Vertical   bool   `json:"vertical,omitempty"`
	Kind       string `json:"kind"` // video|short|live
	ChannelURL string `json:"channel_url,omitempty"`
	LiveStatus string `json:"live_status,omitempty"`
}

// Parse mengurai output `-J --flat-playlist`.
func Parse(stdout []byte) ([]collect.RawItem, error) {
	var pl ytPlaylist
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &pl); err != nil {
		return nil, &collect.Error{Kind: collect.ErrPlatformChanged, Err: fmt.Errorf("ytdlp: decode JSON: %w", err)}
	}
	items := make([]collect.RawItem, 0, len(pl.Entries))
	for _, raw := range pl.Entries {
		var e ytEntry
		if err := json.Unmarshal(raw, &e); err != nil || e.ID == "" {
			continue
		}
		items = append(items, mapEntry(e))
	}
	return items, nil
}

func mapEntry(e ytEntry) collect.RawItem {
	text := strings.TrimSpace(e.Title)
	if e.Description != nil {
		if d := strings.TrimSpace(*e.Description); d != "" {
			text += "\n\n" + d
		}
	}
	handle := e.ChannelID
	if handle == "" {
		handle = e.UploaderID
	}
	name := e.Channel
	if name == "" {
		name = e.Uploader
	}
	it := collect.RawItem{
		Platform:           collect.YouTube,
		NativeID:           e.ID,
		URL:                "https://www.youtube.com/watch?v=" + e.ID,
		Author:             collect.Author{Handle: handle, ID: e.ChannelID, Name: strings.TrimSpace(name), URL: e.ChannelURL},
		Title:              strings.TrimSpace(e.Title),
		Text:               text,
		TextOrigin:         "title_description",
		CreatedAtPrecision: "unknown",
		ImageURL:           bestThumb(e),
		Collector:          "ytdlp",
	}
	if e.ViewCount != nil {
		it.Metrics = map[string]int64{"view": *e.ViewCount}
	}
	if e.Duration != nil {
		it.DurationS = int(*e.Duration + 0.5)
	}
	ts := e.Timestamp
	if ts == nil {
		ts = e.ReleaseTimestamp
	}
	if ts != nil && *ts > 0 {
		it.CreatedAt = time.Unix(int64(*ts), 0).UTC()
		it.CreatedAtPrecision = "exact"
	}
	r := ytRaw{Kind: "video", ChannelURL: e.ChannelURL}
	if e.LiveStatus != nil {
		r.LiveStatus = *e.LiveStatus
		if *e.LiveStatus == "is_live" {
			r.Kind = "live"
		}
	}
	if isShort(e) {
		r.Vertical = true
		r.Kind = "short"
	}
	if b, err := json.Marshal(r); err == nil {
		it.Raw = b
	}
	return it
}

// isShort: URL /shorts/ atau thumbnail potret.
func isShort(e ytEntry) bool {
	if strings.Contains(e.URL, "/shorts/") {
		return true
	}
	for _, t := range e.Thumbnails {
		if t.Width > 0 && t.Height > t.Width {
			return true
		}
	}
	return false
}

// bestThumb memilih thumbnail terlebar dengan lebar ≤ 480; fallback hqdefault.jpg.
func bestThumb(e ytEntry) string {
	best := ytThumb{}
	for _, t := range e.Thumbnails {
		if t.URL == "" || t.Width > 480 || !strings.HasPrefix(t.URL, "https://") {
			continue
		}
		if t.Width > best.Width {
			best = t
		}
	}
	if best.URL != "" {
		return best.URL
	}
	return "https://i.ytimg.com/vi/" + e.ID + "/hqdefault.jpg"
}

// markApprox: tanggal hasil pencarian flat berasal dari teks relatif ("2 hari lalu") lewat
// approximate_date — tengah malam UTC = presisi hari, selain itu relatif.
func markApprox(items []collect.RawItem) []collect.RawItem {
	for i := range items {
		if items[i].CreatedAt.IsZero() {
			continue
		}
		if items[i].CreatedAt.Unix()%86400 == 0 {
			items[i].CreatedAtPrecision = "day"
		} else {
			items[i].CreatedAtPrecision = "relative"
		}
	}
	return items
}

// FilterByDate menyaring pasca-ambil; item tanpa tanggal dipertahankan. Item berpresisi "day"
// dipertahankan bila harinya (UTC) beririsan dengan rentang.
func FilterByDate(items []collect.RawItem, since, until time.Time) []collect.RawItem {
	if since.IsZero() && until.IsZero() {
		return items
	}
	out := items[:0:0]
	for _, it := range items {
		if !it.CreatedAt.IsZero() {
			lo := since
			if it.CreatedAtPrecision == "day" && !lo.IsZero() {
				lo = lo.Add(-24*time.Hour + time.Second)
			}
			if !lo.IsZero() && it.CreatedAt.Before(lo) {
				continue
			}
			if !until.IsZero() && it.CreatedAt.After(until) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

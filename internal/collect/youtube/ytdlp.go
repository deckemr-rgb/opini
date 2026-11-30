// Package youtube: collector YouTube mode Cepat lewat yt-dlp (`ytsearch<N>:<q> --flat-playlist -J`).
package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	return collect.Caps{DateFilter: false, SortModes: []string{"relevance"}, MaxPerQuery: maxLimit}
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
	stdout, stderr, err := run(ctx, bin, BuildArgs(q, req.Limit), buildEnv(tmp))
	if ctx.Err() != nil {
		return "", fmt.Errorf("ytdlp: dibatalkan: %w", ctx.Err())
	}
	if err != nil {
		return "", classifyErr(err, stderr)
	}
	items, err := Parse(stdout)
	if err != nil {
		return "", err
	}
	items = FilterByDate(items, req.Since, req.Until)
	for i, it := range items {
		if req.Limit > 0 && i >= req.Limit {
			break
		}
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

// FilterByDate menyaring pasca-ambil; item tanpa tanggal dipertahankan.
func FilterByDate(items []collect.RawItem, since, until time.Time) []collect.RawItem {
	if since.IsZero() && until.IsZero() {
		return items
	}
	out := items[:0:0]
	for _, it := range items {
		if !it.CreatedAt.IsZero() {
			if !since.IsZero() && it.CreatedAt.Before(since) {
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

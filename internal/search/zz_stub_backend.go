//go:build stubbackend

// File sementara agen LIVE: tiruan API agen BACKEND (signature persis w2-backend.md) agar paket
// search bisa dikompilasi & diuji sebelum digabung. Hanya aktif dengan `-tags stubbackend`.
// Orkestrator: hapus file ini setelah service.go/stats.go/export.go dari agen backend di-merge.
package search

import (
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

type CreateReq struct {
	Query              string
	Variants, Channels []string
	Since, Until       time.Time
	Mode               string
	Targets            map[string]int
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func CreateSession(ctx context.Context, db *pgxpool.Pool, _ *river.Client[pgx.Tx], userID int64, req CreateReq) (string, error) {
	id := newUUID()
	tg, _ := json.Marshal(req.Targets)
	var uid any
	if userID > 0 {
		uid = userID
	}
	if _, err := db.Exec(ctx, `INSERT INTO search_sessions (id, query, variants, channels, mode, targets, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, id, req.Query, req.Variants, req.Channels, req.Mode, tg, uid); err != nil {
		return "", fmt.Errorf("stub: buat sesi: %w", err)
	}
	for _, ch := range req.Channels {
		col := map[string]string{"news": "gdelt", "youtube": "ytdlp", "telegram": "telegram"}[ch]
		if _, err := db.Exec(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector)
			VALUES ($1,$2,$3,$4)`, id, req.Query, ch, col); err != nil {
			return "", fmt.Errorf("stub: buat run: %w", err)
		}
	}
	return id, nil
}

func ParseCreateForm(r *http.Request) (CreateReq, error) {
	var req CreateReq
	if err := r.ParseForm(); err != nil {
		return req, err
	}
	req.Query = strings.TrimSpace(r.PostFormValue("query"))
	if req.Query == "" {
		return req, errors.New("kata kunci wajib diisi")
	}
	req.Channels = r.PostForm["channels"]
	if len(req.Channels) == 0 {
		req.Channels = []string{"news", "youtube"}
	}
	req.Mode = r.PostFormValue("mode")
	if req.Mode != "riset" {
		req.Mode = "cepat"
	}
	req.Targets = map[string]int{}
	for _, c := range req.Channels {
		n, _ := strconv.Atoi(r.PostFormValue("target_" + c))
		req.Targets[c] = n
	}
	return req, nil
}

type Stats struct {
	Total       int              `json:"total"`
	ByChannel   map[string]int   `json:"by_channel"`
	Sentiment   map[string]any   `json:"sentiment"`
	Timeline    [][2]any         `json:"timeline"`
	TopTerms    [][2]any         `json:"top_terms"`
	TopHashtags [][2]any         `json:"top_hashtags"`
	TopEntities []any            `json:"top_entities"`
	TopDomains  [][2]any         `json:"top_domains"`
	TopLinks    []map[string]any `json:"top_links"`
	TopVideos   []map[string]any `json:"top_videos"`
	Regions     map[string]int   `json:"regions"`
	GeoCoverage float64          `json:"geo_coverage"`
	Hours       [][3]int         `json:"hours"`
}

func ComputeStats(ctx context.Context, db *pgxpool.Pool, sid string) (Stats, error) {
	st := Stats{ByChannel: map[string]int{}, Sentiment: map[string]any{"pos": 0, "neu": 0, "neg": 0, "pending": 0},
		Timeline: [][2]any{}, TopTerms: [][2]any{}, TopHashtags: [][2]any{}, TopEntities: []any{}, TopDomains: [][2]any{},
		TopLinks: []map[string]any{}, TopVideos: []map[string]any{}, Regions: map[string]int{}, Hours: [][3]int{}}
	rows, err := db.Query(ctx, `SELECT p.platform, count(DISTINCT p.post_pk) FROM run_items ri
		JOIN collection_runs cr ON cr.id = ri.run_id JOIN posts p ON p.post_pk = ri.post_pk
		WHERE cr.search_session_id = $1 GROUP BY 1`, sid)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return st, err
		}
		st.ByChannel[p] = n
		st.Total += n
	}
	st.Sentiment["pending"] = st.Total
	return st, rows.Err()
}

type ChannelProgress struct {
	Channel, Status string
	Found, Target   int
	Error           string
}

func Progress(ctx context.Context, db *pgxpool.Pool, sid string) ([]ChannelProgress, string, error) {
	var status string
	if err := db.QueryRow(ctx, `SELECT status FROM search_sessions WHERE id = $1`, sid).Scan(&status); err != nil {
		return nil, "", err
	}
	rows, err := db.Query(ctx, `SELECT platform,
		CASE WHEN bool_or(status IN ('antri','berjalan')) THEN 'berjalan' WHEN bool_and(status='gagal') THEN 'gagal'
		     WHEN bool_or(status='ratelimit') THEN 'ratelimit' ELSE 'selesai' END,
		sum(items_found)::int, coalesce(max(error_msg),'')
		FROM collection_runs WHERE search_session_id = $1 GROUP BY platform ORDER BY platform`, sid)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []ChannelProgress
	for rows.Next() {
		var c ChannelProgress
		if err := rows.Scan(&c.Channel, &c.Status, &c.Found, &c.Error); err != nil {
			return nil, "", err
		}
		c.Target = 200
		out = append(out, c)
	}
	return out, status, rows.Err()
}

func ExportCSV(ctx context.Context, db *pgxpool.Pool, sid string, w io.Writer) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"post_pk", "platform", "url_public", "title"})
	rows, err := db.Query(ctx, `SELECT DISTINCT p.post_pk, p.platform, p.url_public, coalesce(p.title,'') FROM run_items ri
		JOIN collection_runs cr ON cr.id = ri.run_id JOIN posts p ON p.post_pk = ri.post_pk WHERE cr.search_session_id = $1`, sid)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pk int64
		var a, b, c string
		if err := rows.Scan(&pk, &a, &b, &c); err != nil {
			return err
		}
		_ = cw.Write([]string{strconv.FormatInt(pk, 10), a, b, c})
	}
	cw.Flush()
	return cw.Error()
}

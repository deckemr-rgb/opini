// Package tiktokresearch reads public video metadata through an approved TikTok Research API project.
package tiktokresearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

const Name = "tiktok-research"
const TokenFile = "tiktok-research.token"
const endpoint = "https://open.tiktokapis.com/v2/research/video/query/?fields=id,video_description,create_time,username,like_count,comment_count,view_count,share_count,video_duration"

type Collector struct {
	tokenFile string
	http      *http.Client
}

func New(path string, client *http.Client) *Collector {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Collector{path, &c}
}
func (*Collector) Name() string     { return Name }
func (*Collector) Platform() string { return collect.TikTok }
func (*Collector) Capabilities() collect.Caps {
	return collect.Caps{DateFilter: true, SortModes: []string{"latest"}, MaxPerQuery: 5000}
}

type video struct {
	ID       int64  `json:"id"`
	Text     string `json:"video_description"`
	Created  int64  `json:"create_time"`
	Username string `json:"username"`
	Likes    int64  `json:"like_count"`
	Comments int64  `json:"comment_count"`
	Views    int64  `json:"view_count"`
	Shares   int64  `json:"share_count"`
	Duration int    `json:"video_duration"`
}
type result struct {
	Data struct {
		Videos   []video `json:"videos"`
		Cursor   int64   `json:"cursor"`
		SearchID string  `json:"search_id"`
		More     bool    `json:"has_more"`
	} `json:"data"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func failure(kind collect.ErrKind, msg string) error {
	return &collect.Error{Kind: kind, Err: errors.New(msg)}
}
func (c *Collector) page(ctx context.Context, token string, body map[string]any) (result, error) {
	var res result
	data, err := json.Marshal(body)
	if err != nil {
		return res, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return res, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	r, err := c.http.Do(req)
	if err != nil {
		return res, failure(collect.ErrRetry, "koneksi TikTok Research API gagal")
	}
	defer r.Body.Close()
	switch r.StatusCode {
	case 401, 403:
		return res, failure(collect.ErrPermanent, "Akses Research API ditolak. Periksa masa berlaku client access token dan izin research.data.basic.")
	case 429:
		return res, failure(collect.ErrRateLimit, "Kuota TikTok Research API dibatasi (HTTP 429).")
	}
	if r.StatusCode != 200 {
		kind := collect.ErrPermanent
		if r.StatusCode >= 500 {
			kind = collect.ErrRetry
		}
		return res, failure(kind, fmt.Sprintf("TikTok Research API mengembalikan HTTP %d", r.StatusCode))
	}
	if err = json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&res); err != nil {
		if errors.Is(err, io.EOF) {
			return res, failure(collect.ErrEmptyResponse, "Research API mengembalikan HTTP 200 dengan isi kosong")
		}
		return res, failure(collect.ErrPermanent, "Respons Research API tidak memuat JSON video yang dapat dibaca")
	}
	if res.Error.Code != "ok" || res.Data.Videos == nil {
		return res, failure(collect.ErrPermanent, "Research API tidak memberikan daftar video yang valid")
	}
	return res, nil
}
func (c *Collector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	b, err := os.ReadFile(c.tokenFile)
	if err != nil {
		return "", failure(collect.ErrPermanent, "Token proyek TikTok Research API tidak dapat dibaca")
	}
	token := strings.TrimSpace(string(b))
	clear(b)
	if token == "" || strings.ContainsAny(token, " \r\n\t") {
		return "", failure(collect.ErrPermanent, "Format token TikTok Research API tidak valid")
	}
	word := strings.TrimSpace(req.Variant)
	if word == "" {
		word = strings.TrimSpace(req.Query)
	}
	field := "keyword"
	if strings.HasPrefix(word, "#") {
		field = "hashtag_name"
		word = strings.TrimPrefix(word, "#")
	}
	if word == "" {
		return "", failure(collect.ErrPermanent, "Kata kunci TikTok kosong")
	}
	end := req.Until.UTC()
	if end.IsZero() {
		end = time.Now().UTC()
	}
	start := req.Since.UTC()
	if start.IsZero() {
		start = end.AddDate(0, 0, -7)
	}
	if start.After(end) {
		return "", failure(collect.ErrPermanent, "Rentang tanggal TikTok terbalik")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 40
	}
	limit = min(limit, c.Capabilities().MaxPerQuery)
	seen := make(map[int64]bool)
	condition := map[string]any{"operation": "EQ", "field_name": field, "field_values": []string{word}}
	for day := end.Truncate(24 * time.Hour); !day.Before(start.Truncate(24 * time.Hour)); {
		first := day.AddDate(0, 0, -29)
		if first.Before(start.Truncate(24 * time.Hour)) {
			first = start.Truncate(24 * time.Hour)
		}
		body := map[string]any{"query": map[string]any{"and": []any{condition}}, "start_date": first.Format("20060102"), "end_date": day.Format("20060102")}
		var cursor int64
		for {
			body["max_count"] = min(100, limit-len(seen))
			page, err := c.page(ctx, token, body)
			if err != nil {
				return "", err
			}
			for _, v := range page.Data.Videos {
				t := time.Unix(v.Created, 0).UTC()
				if seen[v.ID] || v.ID <= 0 || v.Username == "" || t.Before(start) || t.After(end) {
					continue
				}
				id := strconv.FormatInt(v.ID, 10)
				item := collect.RawItem{
					Platform: collect.TikTok, Collector: Name, NativeID: id,
					URL:    "https://www.tiktok.com/@" + url.PathEscape(v.Username) + "/video/" + id,
					Author: collect.Author{Handle: v.Username},
					Text:   v.Text, TextOrigin: "caption", MatchType: "keyword_match",
					CreatedAt: t, CreatedAtPrecision: "exact", DurationS: v.Duration,
					Metrics: map[string]int64{"like": v.Likes, "comment": v.Comments, "view": v.Views, "share": v.Shares},
				}
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case out <- item:
				}
				seen[v.ID] = true
				if len(seen) >= limit {
					return "", nil
				}
			}
			if !page.Data.More {
				break
			}
			if page.Data.Cursor <= cursor || page.Data.SearchID == "" {
				return "", failure(collect.ErrPermanent, "Research API mengirim paginasi yang tidak dapat dilanjutkan")
			}
			cursor = page.Data.Cursor
			body["cursor"] = cursor
			body["search_id"] = page.Data.SearchID
		}
		day = first.AddDate(0, 0, -1)
	}
	return "", nil
}

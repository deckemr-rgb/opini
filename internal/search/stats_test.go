package search

import (
	"bytes"
	"context"
	"encoding/csv"
	"github.com/opini-riset/opini/internal/pseudo"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSentimentClass(t *testing.T) {
	for in, want := range map[string]string{"positif": "pos", "POSITIVE": "pos", "negatif": "neg", "netral": "neu",
		"neutral": "neu", "lainnya": ""} {
		if got := sentimentClass(in); got != want {
			t.Errorf("%s → %q, mau %q", in, got, want)
		}
	}
	s := sentCount{pos: 1, neu: 1, neg: 2, total: 10}.toSentiment()
	if s.Pos != 0.25 || s.Neg != 0.5 || s.Pending != 6 {
		t.Fatalf("%+v", s)
	}
}

func TestCSVSafe(t *testing.T) {
	if pseudo.CSVCell("=HYPERLINK(1)") != "'=HYPERLINK(1)" || pseudo.CSVCell("biasa") != "biasa" || pseudo.CSVCell("") != "" {
		t.Fatal("csvSafe")
	}
}

func TestSplitDaysCap(t *testing.T) {
	until := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	d := splitDays(until.Add(-90*24*time.Hour), until)
	if len(d) != MaxRisetDays {
		t.Fatalf("hari = %d", len(d))
	}
	if !d[0][1].Equal(until) || d[0][0].Hour() != 0 {
		t.Fatalf("potongan pertama %v", d[0])
	}
	for i := 1; i < len(d); i++ {
		if !d[i][1].Equal(d[i-1][0]) {
			t.Fatalf("potongan tidak bersambung di %d", i)
		}
	}
}

// checkStats dipanggil TestSessionEndToEnd (data contoh: 30 berita + 3 video YouTube).
func checkStats(t *testing.T, pool *pgxpool.Pool, sid string) {
	t.Helper()
	ctx := context.Background()
	s, err := computeStats(ctx, pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	if s.Total != 33 || s.ByChannel["news"] != 30 || s.ByChannel["youtube"] != 3 {
		t.Fatalf("total/by_channel: %d %v", s.Total, s.ByChannel)
	}
	if s.Sentiment.Pending != 33 || s.Sentiment.Pos != 0 {
		t.Fatalf("sentimen awal: %+v", s.Sentiment)
	}
	// berita: 3 jam berbeda (08,09,10 WIB) + youtube 10 WIB
	if len(s.TimelineByChannel["news"]) != 3 || len(s.TimelineByChannel["youtube"]) != 1 {
		t.Fatalf("timeline_by_channel: %v", s.TimelineByChannel)
	}
	if len(s.Timeline) != 3 || s.Timeline[0][0] != "2026-11-30T08:00" || s.Timeline[2][1] != 13 {
		t.Fatalf("timeline: %v", s.Timeline)
	}
	// 30 Nov 2026 = Senin (ISODOW 1)
	if len(s.Hours) != 3 || s.Hours[0] != [3]int{1, 8, 10} {
		t.Fatalf("hours: %v", s.Hours)
	}
	if len(s.TopDomains) < 2 || s.TopDomains[0][0] != "kompas.com" || s.TopDomains[0][1] != 20 {
		t.Fatalf("top_domains: %v", s.TopDomains)
	}
	if len(s.TopHashtags) != 1 || s.TopHashtags[0][0] != "#banjirjakarta" || s.TopHashtags[0][1] != 30 {
		t.Fatalf("top_hashtags: %v", s.TopHashtags)
	}
	if len(s.TopTerms) == 0 {
		t.Fatal("top_terms kosong")
	}
	if len(s.TopVideos) != 3 || s.TopVideos[0].ID != "vidAAAAAAA1" || s.TopVideos[0].Refs != 3 || s.TopVideos[0].Title == "" {
		t.Fatalf("top_videos: %+v", s.TopVideos)
	}
	if len(s.TopLinks) != 10 || s.TopLinks[0].Shares != 1 || s.TopLinks[0].Img == "" || s.TopLinks[0].Title == "" {
		t.Fatalf("top_links: %+v", s.TopLinks)
	}
	// P/K-01: geoparse di ingest → peta provinsi terisi (semua judul menyebut "Jakarta" → DKI 31)
	if !reflect.DeepEqual(s.Regions, map[string]int{"31": 33}) || s.GeoCoverage != 1 {
		t.Fatalf("regions/geo_coverage: %v %v", s.Regions, s.GeoCoverage)
	}
	if s.UniqueSources != 3 { // kompas, detik, 1 penulis youtube
		t.Fatalf("unique_sources = %d", s.UniqueSources)
	}
	if s.Engagement != 30 {
		t.Fatalf("engagement = %d", s.Engagement)
	}
	// label sentimen: 2 positif, 1 negatif (satu post punya 2 versi model → pakai terbaru)
	if _, err := pool.Exec(ctx, `
INSERT INTO labels (post_pk, task, label, model_id, model_version, created_at)
SELECT post_pk, 'sentiment', CASE WHEN rn <= 2 THEN 'positif' ELSE 'negatif' END, 'm', 'v1', now() - interval '1 hour'
FROM (SELECT post_pk, row_number() OVER (ORDER BY post_pk) rn FROM posts WHERE platform='news') x WHERE rn <= 3;
INSERT INTO labels (post_pk, task, label, model_id, model_version)
SELECT post_pk, 'sentiment', 'netral', 'm', 'v2' FROM posts WHERE platform='youtube' ORDER BY post_pk LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	s, err = computeStats(ctx, pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	if s.Sentiment.Pending != 29 || s.Sentiment.Pos != 0.5 || s.Sentiment.Neg != 0.25 || s.Sentiment.Neu != 0.25 {
		t.Fatalf("sentimen: %+v", s.Sentiment)
	}
	if yt := s.SentimentByChannel["youtube"]; yt.Neu != 1 || yt.Pending != 2 {
		t.Fatalf("sentimen youtube: %+v", yt)
	}
	// cache: panggilan beruntun memakai cache
	a, err := ComputeStats(ctx, pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := ComputeStats(ctx, pool, sid)
	if a.Total != b.Total || a.Total != 33 {
		t.Fatal("cache stats")
	}
}

// checkExport: CSV tanpa handle/nama asli, PII dimasking, URL publik.
func checkExport(t *testing.T, pool *pgxpool.Pool, sid string) {
	t.Helper()
	var buf bytes.Buffer
	if err := ExportCSV(context.Background(), pool, sid, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.HasPrefix(out, utf8BOM) {
		t.Fatal("CSV tanpa BOM")
	}
	low := strings.ToLower(out)
	for _, bad := range []string{"budisantoso", "budi santoso", "0812-3456-7890", "budi@contoh.id"} {
		if strings.Contains(low, bad) {
			t.Fatalf("ekspor membocorkan %q", bad)
		}
	}
	if !strings.Contains(out, "[TELEPON]") || !strings.Contains(out, "[EMAIL]") {
		t.Fatal("masking PII tidak diterapkan")
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(out, utf8BOM))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 34 || len(recs[0]) != len(ExportColumns) {
		t.Fatalf("baris CSV = %d", len(recs))
	}
	hashes := 0
	for _, r := range recs[1:] {
		if r[1] == "youtube" {
			if !strings.HasPrefix(r[3], "https://www.youtube.com/watch?v=") {
				t.Fatalf("url_public youtube: %s", r[3])
			}
			if len(r[10]) == 64 {
				hashes++
			}
		}
	}
	if hashes != 3 {
		t.Fatalf("author_hash youtube = %d", hashes)
	}
}

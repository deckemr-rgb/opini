package e2e

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/collect/fixture"
)

// Pemeriksaan "tautan = URL asli" terhadap SUMBER KEBENARAN: URL mentah yang dikeluarkan collector
// fixture (RawItem.URL dari parser produksi atas testdata), bukan sekadar posts.source_url. Membandingkan
// dengan DB saja tidak menangkap regresi di upsert (R3: source_url YouTube kehilangan ?v=, kartu & DB
// sama-sama salah sehingga tetap "cocok").

// rawURL URL mentah fixture untuk satu (platform, native_id). urls bisa >1 bila dua collector
// menghasilkan native_id sama dari URL berbeda (mis. parameter pelacak).
type rawURL struct {
	urls []string
	// unresolved: collector menandai URL belum final (Google News redirect). Worker link-resolve boleh
	// menggantinya dengan URL artikel asli (posts.url_resolved menjadi true).
	unresolved bool
}

// dbPost data post untuk pemeriksaan URL mentah.
type dbPost struct {
	platform, nativeID, sourceURL string
	resolved                      bool
}

func rawKey(platform, nativeID string) string {
	return platform + "\x00" + strings.TrimSpace(nativeID)
}

// fixtureRawURLs memuat URL mentah semua item collector fixture (termasuk post XSS portal).
func fixtureRawURLs(dir string) (map[string]*rawURL, error) {
	cols, err := fixture.Load(dir, time.Now(), 0)
	if err != nil {
		return nil, err
	}
	out := map[string]*rawURL{}
	for _, c := range cols {
		for _, it := range c.Items {
			k := rawKey(it.Platform, it.NativeID)
			r := out[k]
			if r == nil {
				r = &rawURL{}
				out[k] = r
			}
			r.urls = append(r.urls, it.URL)
			if it.URLResolved != nil && !*it.URLResolved {
				r.unresolved = true
			}
		}
	}
	return out, nil
}

// rawURLResult ringkasan perbandingan href kartu vs URL mentah collector.
type rawURLResult struct {
	checked  int
	resolved int            // href = URL hasil resolve worker (URL mentah = redirect Google News)
	per      map[string]int // kartu tercek per kanal
	bad      []string
}

// compareRawURLs membandingkan href tombol utama tiap kartu dengan URL mentah collector:
//   - href harus SAMA PERSIS dengan URL mentah item fixture yang sama (platform, native_id);
//   - pengecualian satu-satunya: URL mentah ditandai belum final (url_resolved=false di RawItem) DAN
//     worker sudah me-resolve-nya (posts.url_resolved=true) → href harus = posts.source_url dan http(s).
//
// Kartu tanpa padanan fixture = gagal (mode fixture: semua post berasal dari fixture).
func compareRawURLs(cards []cardInfo, db map[int64]dbPost, raw map[string]*rawURL) rawURLResult {
	res := rawURLResult{per: map[string]int{}}
	for _, c := range cards {
		pk, ok := c.pk()
		if !ok || c.Href == "" {
			continue
		}
		res.checked++
		p, ok := db[pk]
		if !ok {
			res.bad = append(res.bad, fmt.Sprintf("%s: post tidak ada di DB", c.ID))
			continue
		}
		res.per[p.platform]++
		r := raw[rawKey(p.platform, p.nativeID)]
		if r == nil {
			res.bad = append(res.bad, fmt.Sprintf("%s (%s/%s): tidak ada di fixture collector", c.ID, p.platform, p.nativeID))
			continue
		}
		match := false
		for _, u := range r.urls {
			if c.Href == u {
				match = true
				break
			}
		}
		if !match && r.unresolved && p.resolved && c.Href == p.sourceURL &&
			(strings.HasPrefix(c.Href, "https://") || strings.HasPrefix(c.Href, "http://")) {
			match = true
			res.resolved++
		}
		if !match {
			res.bad = append(res.bad, fmt.Sprintf("%s (%s) href=%q mentah=%q", c.ID, p.platform, c.Href, strings.Join(r.urls, " | ")))
		}
	}
	return res
}

// pass: ada kartu tercek, nol selisih, dan kanal berita + YouTube sama-sama terwakili (agar regresi
// khusus satu kanal, seperti R3 di YouTube, tidak lolos secara hampa).
func (r rawURLResult) pass() bool {
	return r.checked > 0 && len(r.bad) == 0 && r.per["news"] > 0 && r.per["youtube"] > 0
}

func (r rawURLResult) summary() string {
	ks := make([]string, 0, len(r.per))
	for k, n := range r.per {
		ks = append(ks, fmt.Sprintf("%s %d", k, n))
	}
	sort.Strings(ks)
	return fmt.Sprintf("%d/%d cocok (%s; %d via resolve)", r.checked-len(r.bad), r.checked, strings.Join(ks, ", "), r.resolved)
}

// dbPosts platform, native_id, source_url, url_resolved per post_pk.
func (e *env) dbPosts(ctx context.Context, pks []int64) (map[int64]dbPost, error) {
	rows, err := e.pool.Query(ctx, `SELECT post_pk, platform, native_id, source_url, url_resolved FROM posts WHERE post_pk = ANY($1)`, pks)
	if err != nil {
		return nil, fmt.Errorf("query post: %w", err)
	}
	defer rows.Close()
	out := map[int64]dbPost{}
	for rows.Next() {
		var pk int64
		var p dbPost
		if err := rows.Scan(&pk, &p.platform, &p.nativeID, &p.sourceURL, &p.resolved); err != nil {
			return nil, fmt.Errorf("scan post: %w", err)
		}
		out[pk] = p
	}
	return out, rows.Err()
}

const checkRawURLName = "tautan Buka Sumber/Tonton = URL mentah collector (fixture)"

// checkRawURLs pemeriksaan E2E: href kartu vs URL mentah fixture (dilewati pada --live).
func (e *env) checkRawURLs(ctx context.Context, cards []cardInfo) {
	r := e.report
	if e.opt.Live {
		return
	}
	dir := e.opt.TestdataDir
	if dir == "" {
		var err error
		if dir, err = fixture.FindDir("."); err != nil {
			r.Add(checkRawURLName, false, "", "", err.Error())
			return
		}
	}
	raw, err := fixtureRawURLs(dir)
	if err != nil {
		r.Add(checkRawURLName, false, "", "", err.Error())
		return
	}
	var pks []int64
	for _, c := range cards {
		if pk, ok := c.pk(); ok {
			pks = append(pks, pk)
		}
	}
	db, err := e.dbPosts(ctx, pks)
	if err != nil {
		r.Add(checkRawURLName, false, "", "", err.Error())
		return
	}
	res := compareRawURLs(cards, db, raw)
	r.Add(checkRawURLName, res.pass(), res.summary(), "semua; berita & YouTube ≥1", strings.Join(first(res.bad, 3), "; "))
}

package e2e

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/opini-riset/opini/internal/collect/fixture"
	"github.com/opini-riset/opini/internal/collect/news"
)

// Pemeriksaan "tautan = URL asli yang benar" terhadap daftar GOLDEN (golden_urls.go): URL yang ditulis
// tetap dari isi testdata, bukan keluaran parser produksi saat runtime (review M1 r2 P/K-06: oracle dari
// parser yang sama membuat regresi parser lolos karena href dan "mentah" sama-sama salah). Membandingkan
// dengan DB saja juga tidak cukup (R3: source_url YouTube kehilangan ?v=, kartu & DB sama-sama salah).

// goldenURL satu URL benar untuk item fixture collector Collector.
type goldenURL struct {
	Collector string
	URL       string
	// Unresolved: URL redirect Google News; worker link-resolve boleh menggantinya dengan URL artikel
	// asli (posts.url_resolved menjadi true).
	Unresolved bool
	// NativeID tetap untuk item buatan tangan (post XSS); kosong = diturunkan dari URL (itemOf).
	NativeID string
}

// owns true bila URL golden g milik post p.
func (g goldenURL) owns(p dbPost) bool {
	if g.NativeID != "" {
		return g.NativeID == p.nativeID
	}
	return itemOf(g.URL, p)
}

// dbPost data post untuk pemeriksaan URL.
type dbPost struct {
	platform, nativeID, sourceURL, collector string
	resolved                                 bool
}

// goldenIndex URL golden → entri.
func goldenIndex(g []goldenURL) map[string]goldenURL {
	out := make(map[string]goldenURL, len(g))
	for _, e := range g {
		out[e.URL] = e
	}
	return out
}

// itemOf true bila URL u memang milik post p (identitas item, bukan kebenaran URL): YouTube →
// watch?v=<native_id>; berita → native_id = sha256 URL kanonik.
func itemOf(u string, p dbPost) bool {
	if p.platform == "youtube" {
		return u == "https://www.youtube.com/watch?v="+p.nativeID
	}
	return news.NativeID(u) == p.nativeID
}

// rawURLResult ringkasan perbandingan href kartu vs golden.
type rawURLResult struct {
	checked  int
	resolved int            // href = URL hasil resolve worker (URL golden = redirect Google News)
	per      map[string]int // kartu tercek per kanal
	perCol   map[string]int // kartu tercek per collector (portal tanpa post XSS)
	bad      []string
}

// compareRawURLs membandingkan href tombol utama tiap kartu dengan daftar golden:
//   - href harus ADA di golden untuk collector post itu DAN milik post itu (itemOf);
//   - pengecualian satu-satunya: post berasal dari URL golden yang belum final (Unresolved) DAN worker
//     sudah me-resolve-nya (posts.url_resolved=true) → href harus = posts.source_url dan http(s).
//
// Kartu tanpa padanan golden = gagal (mode fixture: semua post berasal dari fixture).
func compareRawURLs(cards []cardInfo, db map[int64]dbPost, golden []goldenURL) rawURLResult {
	res := rawURLResult{per: map[string]int{}, perCol: map[string]int{}}
	idx := goldenIndex(golden)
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
		if p.nativeID != fixture.XSSNativeID {
			res.perCol[p.collector]++
		}
		if g, ok := idx[c.Href]; ok && g.Collector == p.collector && g.owns(p) {
			continue
		}
		// URL redirect golden yang sudah di-resolve worker
		resolvedOK := false
		if p.resolved && c.Href == p.sourceURL &&
			(strings.HasPrefix(c.Href, "https://") || strings.HasPrefix(c.Href, "http://")) {
			for _, g := range golden {
				if g.Unresolved && g.Collector == p.collector && g.owns(p) {
					resolvedOK = true
					break
				}
			}
		}
		if resolvedOK {
			res.resolved++
			continue
		}
		res.bad = append(res.bad, fmt.Sprintf("%s (%s/%s) href=%q tidak ada di golden untuk item ini", c.ID, p.platform, p.collector, c.Href))
	}
	return res
}

// pass: ada kartu tercek, nol selisih, dan berita (termasuk portal & GDELT) + YouTube terwakili (agar
// regresi khusus satu sumber tidak lolos secara hampa).
func (r rawURLResult) pass() bool {
	return r.checked > 0 && len(r.bad) == 0 && r.per["news"] > 0 && r.per["youtube"] > 0 &&
		r.perCol["portal"] > 0 && r.perCol["gdelt"] > 0
}

func (r rawURLResult) summary() string {
	ks := make([]string, 0, len(r.per))
	for k, n := range r.per {
		ks = append(ks, fmt.Sprintf("%s %d", k, n))
	}
	sort.Strings(ks)
	cs := make([]string, 0, len(r.perCol))
	for k, n := range r.perCol {
		cs = append(cs, fmt.Sprintf("%s %d", k, n))
	}
	sort.Strings(cs)
	return fmt.Sprintf("%d/%d cocok golden (%s; collector: %s; %d via resolve)", r.checked-len(r.bad), r.checked,
		strings.Join(ks, ", "), strings.Join(cs, ", "), r.resolved)
}

// dbPosts platform, native_id, source_url, collector, url_resolved per post_pk.
func (e *env) dbPosts(ctx context.Context, pks []int64) (map[int64]dbPost, error) {
	rows, err := e.pool.Query(ctx, `SELECT post_pk, platform, native_id, source_url, collector, url_resolved FROM posts WHERE post_pk = ANY($1)`, pks)
	if err != nil {
		return nil, fmt.Errorf("query post: %w", err)
	}
	defer rows.Close()
	out := map[int64]dbPost{}
	for rows.Next() {
		var pk int64
		var p dbPost
		if err := rows.Scan(&pk, &p.platform, &p.nativeID, &p.sourceURL, &p.collector, &p.resolved); err != nil {
			return nil, fmt.Errorf("scan post: %w", err)
		}
		out[pk] = p
	}
	return out, rows.Err()
}

const checkRawURLName = "tautan Buka Sumber/Tonton = URL asli golden (fixture)"

// checkRawURLs pemeriksaan E2E: href kartu vs URL golden (dilewati pada --live: tidak ada golden untuk
// data internet; kebenaran parser live dicek uji paket collector).
func (e *env) checkRawURLs(ctx context.Context, cards []cardInfo) {
	r := e.report
	if e.opt.Live {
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
	res := compareRawURLs(cards, db, goldenURLs)
	r.Add(checkRawURLName, res.pass(), res.summary(), "semua; berita (portal & GDELT) & YouTube ≥1", strings.Join(first(res.bad, 3), "; "))
}

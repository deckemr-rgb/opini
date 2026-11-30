package portal

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gocolly/colly/v2"
)

// Daftar portal yang terverifikasi server-rendered (live 2026-12-01, "banjir jakarta").
// Dilewati (lihat docs/sources-portal.md): tribunnews (Google CSE/JS), cnnindonesia (hasil dirender JS),
// tempo & inews (403 Cloudflare), liputan6 (redirect ke beranda), merdeka (404), suara (hasil tidak relevan),
// okezone (404).

// Detik: https://www.detik.com/search/searchall?query=<q>&result_type=latest&page=N (12 kartu/halaman).
var Detik = Site{
	Name:     "detik",
	Domain:   "detik.com",
	PerPage:  12,
	Selector: "article.list-content__item",
	SearchURL: func(q string, page int) string {
		v := url.Values{"query": {q}, "result_type": {"latest"}}
		if page > 1 {
			v.Set("page", strconv.Itoa(page))
		}
		return "https://www.detik.com/search/searchall?" + v.Encode()
	},
	Extract: func(e *colly.HTMLElement, now time.Time) (Entry, bool) {
		en := Entry{
			URL:     e.ChildAttr(".media__title a", "href"),
			Title:   e.ChildText(".media__title"),
			Image:   imgOf(e, ".media__image img"),
			Snippet: e.ChildText(".media__desc"),
			Section: clean(e.ChildText(".media__subtitle")),
		}
		if en.URL == "" {
			en.URL = e.ChildAttr("a.media__link", "href")
		}
		if ts, err := strconv.ParseInt(strings.TrimSpace(e.ChildAttr(".media__date span[d-time]", "d-time")), 10, 64); err == nil && ts > 0 {
			en.CreatedAt, en.Precision = time.Unix(ts, 0).In(WIB), PrecExact
		} else {
			en.CreatedAt, en.Precision = parseFirst(now, e.ChildAttr(".media__date span", "title"), e.ChildText(".media__date"))
		}
		return en, en.URL != ""
	},
}

// reKompasURL: /read/YYYY/MM/DD/HHMMxxxx/ → jam terbit dari URL.
var reKompasURL = regexp.MustCompile(`/read/(\d{4})/(\d{2})/(\d{2})/(\d{2})(\d{2})\d*/`)

// Kompas: https://search.kompas.com/search?q=<q>&page=N (≈20 kartu/halaman).
var Kompas = Site{
	Name:     "kompas",
	Domain:   "kompas.com",
	PerPage:  20,
	Selector: "div.articleItem",
	SearchURL: func(q string, page int) string {
		v := url.Values{"q": {q}}
		if page > 1 {
			v.Set("page", strconv.Itoa(page))
		}
		return "https://search.kompas.com/search?" + v.Encode()
	},
	Extract: func(e *colly.HTMLElement, now time.Time) (Entry, bool) {
		en := Entry{
			URL:     e.ChildAttr("a.article-link", "href"),
			Title:   e.ChildText(".articleTitle"),
			Image:   imgOf(e, ".articleItem-img img"),
			Snippet: e.ChildText(".articleLead"),
			Section: clean(e.ChildText(".articlePost-subtitle")),
		}
		if m := reKompasURL.FindStringSubmatch(en.URL); m != nil {
			y, _ := strconv.Atoi(m[1])
			mo, _ := strconv.Atoi(m[2])
			d, _ := strconv.Atoi(m[3])
			hh, _ := strconv.Atoi(m[4])
			mm, _ := strconv.Atoi(m[5])
			if mo >= 1 && mo <= 12 && hh < 24 && mm < 60 {
				en.CreatedAt, en.Precision = time.Date(y, time.Month(mo), d, hh, mm, 0, 0, WIB), PrecExact
			}
		}
		if en.CreatedAt.IsZero() {
			en.CreatedAt, en.Precision = parseFirst(now, e.ChildText(".articlePost-date"))
		}
		return en, en.URL != ""
	},
}

// Antara: https://www.antaranews.com/search?q=<q>&page=N (≈15 kartu/halaman; tanggal "4 jam lalu").
var Antara = Site{
	Name:     "antara",
	Domain:   "antaranews.com",
	PerPage:  15,
	Selector: "div.card__post.card__post-list.card__post__transition",
	SearchURL: func(q string, page int) string {
		v := url.Values{"q": {q}}
		if page > 1 {
			v.Set("page", strconv.Itoa(page))
		}
		return "https://www.antaranews.com/search?" + v.Encode()
	},
	Extract: func(e *colly.HTMLElement, now time.Time) (Entry, bool) {
		en := Entry{
			URL:     e.ChildAttr(".card__post__title a", "href"),
			Title:   e.ChildText(".card__post__title"),
			Image:   imgOf(e, "img"),
			Snippet: e.ChildText(".card__post__content > p"),
		}
		if en.URL == "" {
			en.URL = e.ChildAttr("a", "href")
		}
		if !strings.Contains(en.URL, "/berita/") {
			return en, false // bukan artikel (foto/video/iklan)
		}
		en.CreatedAt, en.Precision = parseFirst(now, e.ChildText(".card__post__author-info"))
		return en, true
	},
}

// Republika: https://www.republika.co.id/search/v3/all/N/?q=<q> (≈25 kartu/halaman).
var Republika = Site{
	Name:     "republika",
	Domain:   "republika.co.id",
	PerPage:  25,
	Selector: "div.news-item",
	SearchURL: func(q string, page int) string {
		if page < 1 {
			page = 1
		}
		return "https://www.republika.co.id/search/v3/all/" + strconv.Itoa(page) + "/?" + url.Values{"q": {q}}.Encode()
	},
	Extract: func(e *colly.HTMLElement, now time.Time) (Entry, bool) {
		en := Entry{
			URL:     e.ChildAttr(".news-title a", "href"),
			Title:   e.ChildText(".news-title"),
			Image:   imgOf(e, ".news-image img"),
			Snippet: e.ChildText(".news-description"),
		}
		en.CreatedAt, en.Precision = parseFirst(now, e.ChildText(".news-source"))
		return en, en.URL != ""
	},
}

// Sindonews: https://www.sindonews.com/search/go[/<offset>]?type=artikel&q=<q> (10 kartu/halaman).
var Sindonews = Site{
	Name:     "sindonews",
	Domain:   "sindonews.com",
	PerPage:  10,
	Selector: "div.list-article",
	SearchURL: func(q string, page int) string {
		p := "https://www.sindonews.com/search/go"
		if page > 1 {
			p += "/" + strconv.Itoa((page-1)*10)
		}
		return p + "?" + url.Values{"type": {"artikel"}, "q": {q}}.Encode()
	},
	Extract: func(e *colly.HTMLElement, now time.Time) (Entry, bool) {
		en := Entry{
			URL:     e.ChildAttr(".title-article a", "href"),
			Title:   e.ChildText(".title-article"),
			Image:   imgOf(e, ".img-article img"),
			Section: clean(e.ChildText(".sub-kanal")),
		}
		if en.Image == "" {
			en.Image = e.Attr("data-img")
		}
		if en.Title == "" {
			en.Title = e.Attr("data-title")
		}
		en.CreatedAt, en.Precision = parseFirst(now, e.ChildText(".date-article"))
		return en, en.URL != ""
	},
}

// Sites semua portal yang didukung, urut prioritas tampilan.
func Sites() []Site { return []Site{Detik, Kompas, Antara, Republika, Sindonews} }

// parseFirst mencoba setiap kandidat teks tanggal sampai ada yang terurai.
func parseFirst(now time.Time, cands ...string) (time.Time, string) {
	for _, s := range cands {
		if t, p, ok := ParseIndoDate(s, now); ok {
			return t, p
		}
	}
	return time.Time{}, PrecUnknown
}

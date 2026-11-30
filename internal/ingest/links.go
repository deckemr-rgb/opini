package ingest

import (
	"net/url"
	"regexp"
	"strings"
)

// Link tautan yang diekstrak dari teks post (tabel post_links).
type Link struct {
	URL       string
	Canonical string
	Domain    string // eTLD+1 sederhana
	Kind      string // news|youtube|tiktok|other
	VideoID   string // ID YouTube 11 karakter bila Kind=youtube
	Resolved  bool   // false untuk shortener (t.co, bit.ly, ...)
}

var (
	reLink      = regexp.MustCompile(`(?i)https?://[^\s<>"'\x60]+`)
	reYouTubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
)

// Sufiks tingkat-dua yang diperlakukan sebagai "TLD" (eTLD sederhana).
var secondLevel = map[string]bool{
	"co.id": true, "go.id": true, "ac.id": true, "or.id": true, "web.id": true, "my.id": true,
	"sch.id": true, "net.id": true, "mil.id": true, "biz.id": true, "ponpes.id": true, "desa.id": true,
	"co.uk": true, "com.au": true, "com.sg": true, "com.my": true,
}

var shorteners = map[string]bool{
	"t.co": true, "bit.ly": true, "s.id": true, "lnkd.in": true, "tinyurl.com": true,
	"ow.ly": true, "buff.ly": true, "goo.gl": true, "cutt.ly": true, "shorturl.at": true, "rebrand.ly": true,
	"vt.tiktok.com": true, "vm.tiktok.com": true,
}

// Domain outlet berita utama (eTLD+1). Domain .go.id juga dianggap sumber berita/rilis resmi.
var newsDomains = map[string]bool{
	"detik.com": true, "kompas.com": true, "kompas.id": true, "kompas.tv": true, "cnnindonesia.com": true,
	"tempo.co": true, "liputan6.com": true, "tribunnews.com": true, "antaranews.com": true,
	"republika.co.id": true, "okezone.com": true, "sindonews.com": true, "suara.com": true,
	"merdeka.com": true, "viva.co.id": true, "cnbcindonesia.com": true, "kumparan.com": true,
	"idntimes.com": true, "jawapos.com": true, "mediaindonesia.com": true, "bisnis.com": true,
	"kontan.co.id": true, "katadata.co.id": true, "beritasatu.com": true, "inews.id": true,
	"metrotvnews.com": true, "tirto.id": true, "thejakartapost.com": true, "jpnn.com": true,
	"grid.id": true, "pikiran-rakyat.com": true, "medcom.id": true, "rmol.id": true,
	"kompasiana.com": true, "voaindonesia.com": true, "bbc.com": true, "detiknews.com": true,
	"tvonenews.com": true, "rri.co.id": true, "harianjogja.com": true, "solopos.com": true,
	"radarbogor.id": true, "fajar.co.id": true, "tribun-medan.com": true, "kabar24.com": true,
}

// trackingParam true untuk parameter pelacak yang dibuang dari URL kanonik.
func trackingParam(k string) bool {
	k = strings.ToLower(k)
	if strings.HasPrefix(k, "utm_") {
		return true
	}
	switch k {
	case "fbclid", "gclid", "si", "igsh", "igshid", "mc_cid", "mc_eid", "ref_src":
		return true
	}
	return false
}

// Canonicalize: host huruf kecil, tanpa fragmen, tanpa parameter pelacak (utm_*, fbclid, gclid, si, igsh).
// URL tidak valid dikembalikan apa adanya.
func Canonicalize(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return raw
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	u.RawFragment = ""
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if trackingParam(k) {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
	}
	if u.Path == "/" && u.RawQuery == "" {
		u.Path = ""
	}
	return u.String()
}

// hostOf mengembalikan host huruf kecil tanpa port dan tanpa titik akhir.
func hostOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
}

// RegistrableDomain eTLD+1 sederhana dari host (mis. news.detik.com → detik.com,
// www.bps.go.id → bps.go.id).
func RegistrableDomain(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	labels := strings.Split(host, ".")
	if len(labels) <= 2 {
		return host
	}
	last2 := strings.Join(labels[len(labels)-2:], ".")
	if secondLevel[last2] {
		return strings.Join(labels[len(labels)-3:], ".")
	}
	return last2
}

// DomainOf eTLD+1 dari URL.
func DomainOf(raw string) string {
	return RegistrableDomain(hostOf(raw))
}

// YouTubeID mengekstrak ID video YouTube (11 karakter) dari youtu.be/ID, watch?v=, /shorts/, /embed/,
// /live/, /v/. Kosong bila bukan URL video YouTube valid.
func YouTubeID(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	var id string
	switch {
	case host == "youtu.be" || host == "www.youtu.be":
		id = strings.SplitN(strings.TrimPrefix(u.Path, "/"), "/", 2)[0]
	case host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") || host == "youtube-nocookie.com" || strings.HasSuffix(host, ".youtube-nocookie.com"):
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		switch {
		case len(parts) >= 1 && parts[0] == "watch":
			id = u.Query().Get("v")
		case len(parts) >= 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live" || parts[0] == "v"):
			id = parts[1]
		}
	}
	if reYouTubeID.MatchString(id) {
		return id
	}
	return ""
}

func linkKind(domain string) string {
	switch {
	case domain == "youtube.com" || domain == "youtu.be" || domain == "youtube-nocookie.com":
		return "youtube"
	case domain == "tiktok.com":
		return "tiktok"
	case newsDomains[domain] || strings.HasSuffix(domain, ".go.id"):
		return "news"
	}
	return "other"
}

// trimLinkTail membuang tanda baca penutup yang biasa menempel di akhir tautan dalam kalimat.
func trimLinkTail(s string) string {
	for len(s) > 0 {
		c := s[len(s)-1]
		switch c {
		case '.', ',', ';', ':', '!', '?', '\'', '"', ']', '}', '>':
			s = s[:len(s)-1]
			continue
		case ')':
			if strings.Count(s, "(") < strings.Count(s, ")") {
				s = s[:len(s)-1]
				continue
			}
		}
		break
	}
	// "…" atau emoji yang menempel bukan bagian URL ASCII
	if i := strings.IndexFunc(s, func(r rune) bool { return r > 0x7e }); i > 0 {
		s = s[:i]
	}
	return s
}

// ExtractLinks mengekstrak tautan http/https unik dari teks.
func ExtractLinks(text string) []Link {
	found := reLink.FindAllString(text, -1)
	if len(found) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []Link
	for _, raw := range found {
		raw = trimLinkTail(raw)
		host := hostOf(raw)
		if host == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		dom := RegistrableDomain(host)
		l := Link{
			URL:       raw,
			Canonical: Canonicalize(raw),
			Domain:    dom,
			Kind:      linkKind(dom),
			Resolved:  !shorteners[host] && !shorteners[dom],
		}
		if l.Kind == "youtube" {
			l.VideoID = YouTubeID(raw)
		}
		out = append(out, l)
	}
	return out
}

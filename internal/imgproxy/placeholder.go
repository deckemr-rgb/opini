package imgproxy

import (
	"fmt"
	"strings"
	"sync"
)

// warna kanal PROMPT §5.1.
type chanStyle struct {
	label  string
	fill   string // warna latar; "ig" = gradien Instagram
	accent string // warna teks/aksen
}

var chanStyles = map[string]chanStyle{
	"x":         {"X", "#0f172a", "#ffffff"},
	"threads":   {"Threads", "#0f172a", "#ffffff"},
	"youtube":   {"YouTube", "#ff0000", "#ffffff"},
	"tiktok":    {"TikTok", "#111827", "#25f4ee"},
	"instagram": {"Instagram", "ig", "#ffffff"},
	"facebook":  {"Facebook", "#1877f2", "#ffffff"},
	"telegram":  {"Telegram", "#229ed9", "#ffffff"},
	"news":      {"Berita", "#0ea5e9", "#ffffff"},
	"kaskus":    {"Kaskus", "#1e3a8a", "#ffffff"},
	"playstore": {"Play Store", "#34a853", "#ffffff"},
}

var genericStyle = chanStyle{"Gambar", "#94a3b8", "#ffffff"}

var placeholderCache sync.Map // platform → []byte

// PlaceholderSVG membuat placeholder SVG kanal (dibuat kode, tanpa sumber eksternal). Platform tak
// dikenal/kosong → placeholder generik.
func PlaceholderSVG(platform string) []byte {
	platform = strings.ToLower(strings.TrimSpace(platform))
	if v, ok := placeholderCache.Load(platform); ok {
		return v.([]byte)
	}
	st, ok := chanStyles[platform]
	if !ok {
		st = genericStyle
	}
	var defs, fill string
	if st.fill == "ig" {
		defs = `<defs><linearGradient id="g" x1="0" y1="1" x2="1" y2="0">` +
			`<stop offset="0" stop-color="#f58529"/><stop offset=".5" stop-color="#dd2a7b"/>` +
			`<stop offset="1" stop-color="#8134af"/></linearGradient></defs>`
		fill = "url(#g)"
	} else {
		fill = st.fill
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="480" height="270" viewBox="0 0 480 270" role="img" aria-label="%s">`+
		`%s<rect width="480" height="270" fill="%s"/>`+
		`<g fill="none" stroke="%s" stroke-width="6" stroke-linejoin="round" opacity=".85">`+
		`<rect x="200" y="85" width="80" height="64" rx="8"/><path d="M206 141l22-24 16 16 12-10 18 18"/></g>`+
		`<circle cx="262" cy="104" r="7" fill="%s" opacity=".85"/>`+
		`<text x="240" y="190" text-anchor="middle" font-family="system-ui,sans-serif" font-size="22" font-weight="600" fill="%s">%s</text>`+
		`</svg>`, st.label, defs, fill, st.accent, st.accent, st.accent, st.label)
	b := []byte(svg)
	placeholderCache.Store(platform, b)
	return b
}

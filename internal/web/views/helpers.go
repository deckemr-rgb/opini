package views

import (
	"encoding/json"
	"hash/fnv"
	"strconv"
	"strings"

	"github.com/opini-riset/opini/web/static"
)

// File ini: tipe tambahan komponen (di luar kontrak vm.go) dan helper murni untuk template.

// AvatarVM satu lingkaran di AvatarGrid.
type AvatarVM struct {
	Label    string // nama sumber/akun
	Initials string // 1–2 huruf
	Count    string // sudah diformat ringkas, "" = tanpa badge
	Href     string // tautan (mis. Explorer terfilter); "" = tidak bisa diklik
}

// NotifVM kartu notifikasi rail / toast.
type NotifVM struct {
	ID    string
	Title string
	Body  string
	Meta  string // "Worker X · 17.10"
}

// FilterChipVM satu chip di FilterBar (checkbox GET → state di URL).
type FilterChipVM struct {
	Name    string // nama parameter URL, mis. "kanal"
	Value   string
	Label   string
	Icon    string // id ikon Lucide, opsional
	Checked bool
}

// FilterGroupVM kelompok chip FilterBar (kanal, tanggal, sentimen, …).
type FilterGroupVM struct {
	Label string
	Chips []FilterChipVM
}

// HealthVM satu baris panel kesehatan sistem.
type HealthVM struct {
	Icon   string
	Label  string
	OK     bool
	Detail string
}

// navItem menu sidebar.
type navItem struct {
	Key, Label, Href, Icon string
}

// navItems 12 menu kerangka §5.2 (urutan tetap).
var navItems = []navItem{
	{"beranda", "Beranda", "/", "house"},
	{"pencarian", "Pencarian", "/pencarian", "search"},
	{"survei", "Survei", "/survei", "clipboard-list"},
	{"explorer", "Explorer", "/explorer", "compass"},
	{"isu", "Isu", "/isu", "flame"},
	{"peta", "Peta", "/peta", "map"},
	{"jaringan", "Jaringan", "/jaringan", "network"},
	{"validasi", "Validasi", "/validasi", "badge-check"},
	{"brief", "Brief", "/brief", "file-text"},
	{"ekspor", "Ekspor", "/ekspor", "download"},
	{"operasional", "Operasional", "/operasional", "activity"},
	{"pengaturan", "Pengaturan", "/pengaturan", "settings"},
}

// iconHref URL simbol ikon Lucide di sprite ber-hash.
func iconHref(id string) string {
	return static.URL("vendor/lucide-sprite-1.84.0.svg") + "#" + id
}

// csrfHeaders JSON untuk atribut hx-headers di <body>. Dibangun dengan encoding/json agar token
// ter-escape benar; templ kemudian meng-escape atribut.
func csrfHeaders(token string) string {
	b, err := json.Marshal(map[string]string{"X-CSRF-Token": token})
	if err != nil {
		return "{}"
	}
	return string(b)
}

// fontFaceCSS deklarasi @font-face dengan URL ber-hash (static.Handler hanya melayani nama ber-hash).
// Isi hanya berasal dari konstanta + static.URL (bukan input pengguna), aman dirender mentah.
func fontFaceCSS() string {
	var b strings.Builder
	for _, w := range []string{"400", "500", "600", "700", "800"} {
		b.WriteString(`@font-face{font-family:"Plus Jakarta Sans";font-style:normal;font-weight:`)
		b.WriteString(w)
		b.WriteString(`;font-display:optional;src:url("`)
		b.WriteString(static.URL("fonts/plus-jakarta-sans-latin-" + w + "-normal.woff2"))
		b.WriteString(`") format("woff2");}`)
	}
	return "<style>" + b.String() + "</style>"
}

// platformIcon ikon Lucide pengganti logo platform (sprite Lucide tidak memuat ikon merek).
func platformIcon(p string) string {
	switch p {
	case "news":
		return "newspaper"
	case "youtube":
		return "play"
	case "x":
		return "at-sign"
	case "threads":
		return "at-sign"
	case "tiktok":
		return "music-2"
	case "instagram":
		return "camera"
	case "facebook":
		return "thumbs-up"
	case "telegram":
		return "send"
	case "kaskus":
		return "messages-square"
	case "playstore":
		return "store"
	}
	return "globe"
}

// platformLabel nama kanal dalam Bahasa Indonesia.
func platformLabel(p string) string {
	switch p {
	case "news":
		return "Berita"
	case "youtube":
		return "YouTube"
	case "x":
		return "X"
	case "threads":
		return "Threads"
	case "tiktok":
		return "TikTok"
	case "instagram":
		return "Instagram"
	case "facebook":
		return "Facebook"
	case "telegram":
		return "Telegram"
	case "kaskus":
		return "Kaskus"
	case "playstore":
		return "Play Store"
	}
	return "Lainnya"
}

// platformKey menormalkan kunci kanal untuk nama kelas CSS (mencegah kelas sembarang).
func platformKey(p string) string {
	switch p {
	case "news", "youtube", "x", "threads", "tiktok", "instagram", "facebook", "telegram", "kaskus", "playstore":
		return p
	}
	return "other"
}

// sentimentLabel teks chip sentimen.
func sentimentLabel(s string) string {
	switch s {
	case "pos":
		return "Positif"
	case "neu":
		return "Netral"
	case "neg":
		return "Negatif"
	case "pending":
		return "sentimen menyusul"
	}
	return ""
}

func sentimentClass(s string) string {
	switch s {
	case "pos", "neu", "neg", "pending":
		return "chip sent-" + s
	}
	return "chip"
}

// avatarClass warna lingkaran inisial yang stabil per label.
func avatarClass(label string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(label))
	return "av-" + strconv.Itoa(int(h.Sum32()%8))
}

// notifCount teks badge notifikasi ("99+").
func notifCount(n int) string {
	if n > 99 {
		return "99+"
	}
	return strconv.Itoa(n)
}

// isVideo menentukan label tombol utama.
func isVideo(c CardVM) bool {
	return c.Kind == "video" || c.YouTubeID != ""
}

func cardID(pk int64) string { return "card-" + strconv.FormatInt(pk, 10) }

// thumbSize ukuran eksplisit img (hindari CLS); fallback sesuai rasio.
func thumbSize(c CardVM) (string, string) {
	w, h := c.Width, c.Height
	if w <= 0 || h <= 0 {
		if c.Vertical {
			w, h = 270, 480
		} else {
			w, h = 480, 270
		}
	}
	return strconv.Itoa(w), strconv.Itoa(h)
}

func thumbW(c CardVM) string { w, _ := thumbSize(c); return w }
func thumbH(c CardVM) string { _, h := thumbSize(c); return h }

// cardAlt teks alt thumbnail dari judul.
func cardAlt(c CardVM) string {
	var b strings.Builder
	for _, s := range c.Title {
		b.WriteString(s.Text)
	}
	t := strings.TrimSpace(b.String())
	if t == "" {
		return "Gambar " + platformLabel(c.Platform)
	}
	if r := []rune(t); len(r) > 120 {
		t = string(r[:120]) + "…"
	}
	return "Gambar: " + t
}

func initials(c CardVM) string {
	if c.Initials != "" {
		return c.Initials
	}
	r := []rune(strings.TrimSpace(c.SourceName))
	if len(r) == 0 {
		return "?"
	}
	return strings.ToUpper(string(r[0]))
}

func itoa(n int) string { return strconv.Itoa(n) }

// pageList nomor halaman yang ditampilkan di Pagination (maks 12 pill di sekitar halaman aktif).
func pageList(cur, total int) []int {
	if total < 1 {
		return nil
	}
	start, end := 1, total
	if total > 12 {
		start = cur - 5
		if start < 1 {
			start = 1
		}
		end = start + 11
		if end > total {
			end = total
			start = end - 11
		}
	}
	out := make([]int, 0, end-start+1)
	for i := start; i <= end; i++ {
		out = append(out, i)
	}
	return out
}

func lihatSemua(n int) string { return "Lihat semua (" + strconv.Itoa(n) + ")" }

func deltaClass(up bool) string {
	if up {
		return "kpi-delta up"
	}
	return "kpi-delta down"
}

func kpiTone(t string) string {
	switch t {
	case "red", "blue", "pink", "green", "amber", "violet":
		return "kpi-ico tone-" + t
	}
	return "kpi-ico tone-red"
}

func pageTitle(p PageVM) string {
	if p.Title == "" {
		return "Opini"
	}
	return p.Title + " · Opini"
}

func versionText(v string) string {
	if v == "" {
		v = "dev"
	}
	return "Opini " + v
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

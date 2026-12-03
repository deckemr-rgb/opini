// Package views berisi komponen & halaman templ. File ini = KONTRAK view-model antara handler
// (internal/server) dan template. Ubah hanya lewat orkestrator.
package views

// UserVM pengguna yang sedang login.
type UserVM struct {
	Username    string
	DisplayName string
	Role        string // admin|peneliti|coder
}

// PageVM data bersama untuk setiap halaman di dalam kerangka (sidebar + header).
type PageVM struct {
	Title    string // judul besar header, mis. "Pencarian"
	Subtitle string
	Active   string // kunci menu aktif: beranda|pencarian|survei|explorer|isu|peta|jaringan|validasi|brief|ekspor|operasional|pengaturan
	User     UserVM
	CSRF     string // dikirim lewat hx-headers di <body>
	Dev      bool
	Version  string
	Status   SystemStatusVM
	Notif    int // jumlah notifikasi belum dibaca
}

// SystemStatusVM chip status di header.
type SystemStatusVM struct {
	DB     bool
	GPU    bool
	Worker bool
}

// LoginVM halaman /login (di luar kerangka).
type LoginVM struct {
	Error   string
	CSRF    string // token pra-login (cookie double-submit)
	Next    string
	Version string
}

// KpiVM kartu KPI.
type KpiVM struct {
	ID      string // id elemen angka, untuk update live
	Icon    string // nama ikon lucide
	Tone    string // red|blue|pink|green|amber|violet
	Label   string
	Value   string // sudah diformat (FormatRingkas)
	Delta   string // "▲ 12%" / "▼ 3%" / ""
	DeltaUp bool
}

// CardVM satu MediaCard. Semua string adalah teks mentah; template meng-escape. Highlight keyword
// dikirim sebagai segmen agar <mark> dibuat oleh template (bukan HTML mentah).
type CardVM struct {
	PostPK      int64
	Platform    string // news|youtube|x|tiktok|instagram|facebook|telegram|kaskus|playstore|threads
	Kind        string // video|article|post|review
	Vertical    bool   // 9:16 (TikTok/Reels/IG)
	ImageURL    string // selalu /img/{hash} atau "" (placeholder gradien kanal)
	Width       int
	Height      int
	SourceName  string // outlet / penulis pseudonim
	AvatarURL   string // /img/{hash} atau ""
	Initials    string
	RelTime     string // "2 jam"
	DateBadge   string // "1 Okt 26"
	Views       string // diformat, "" bila tidak ada
	Duration    string // "12:03" untuk video
	Title       []Seg
	Likes       string
	Comments    string
	Rating      string // Play Store "4,5"
	Sentiment   string // pos|neu|neg|pending|"" ("sentimen menyusul" bila pending)
	Issue       string
	WeakMatch   bool
	HasArchive  bool
	Unavailable bool   // "Sumber tidak tersedia" + tombol Arsip lokal
	URL         string // URL asli (Buka Sumber / Tonton)
	YouTubeID   string // bila ada → lightbox facade
}

// Seg segmen teks; Mark=true dirender dalam <mark>.
type Seg struct {
	Text string
	Mark bool
}

// SearchFormVM hero pencarian.
type SearchFormVM struct {
	Query    string
	Channels []ChannelOpt
	Recent   []RecentSearchVM
}

type ChannelOpt struct {
	Key, Label string
	Enabled    bool // kanal tersedia di milestone ini
	Checked    bool
	Default    int // target default per kanal
}

type RecentSearchVM struct {
	ID, Query, When, Status string
	Total                   string
}

package views

import "github.com/opini-riset/opini/web/static"

// Data contoh untuk /dev/komponen dan Beranda (M0a: belum ada data nyata). Gambar = SVG lokal.

func berandaKPI() []KpiVM {
	return []KpiVM{
		{ID: "kpi-total-post", Icon: "newspaper", Tone: "red", Label: "Total post", Value: "0"},
		{ID: "kpi-sumber-unik", Icon: "users", Tone: "blue", Label: "Sumber unik", Value: "0"},
		{ID: "kpi-pencarian-aktif", Icon: "search", Tone: "pink", Label: "Pencarian aktif", Value: "0"},
		{ID: "kpi-survei", Icon: "clipboard-list", Tone: "green", Label: "Survei", Value: "0"},
	}
}

func berandaNotif() []NotifVM {
	return []NotifVM{
		{ID: "selamat-datang", Title: "Selamat datang di Opini", Body: "Mulai dari menu Pencarian: ketik isu atau kebijakan, pilih kanal, lalu tekan Mulai Cari untuk melihat hasil secara langsung.", Meta: "Sistem · baru saja"},
		{ID: "kanal-m1", Title: "Kanal tahap awal", Body: "Berita, YouTube, dan Telegram aktif lebih dulu. Kanal media sosial lain menyusul di milestone M2.", Meta: "Sistem · hari ini"},
	}
}

func berandaHealth(s SystemStatusVM) []HealthVM {
	return []HealthVM{
		{Icon: "database", Label: "Database PostgreSQL", OK: s.DB},
		{Icon: "cpu", Label: "GPU (opini-gpu)", OK: s.GPU, Detail: "pengayaan sentimen"},
		{Icon: "server", Label: "Worker antrean", OK: s.Worker},
	}
}

func devKPI() []KpiVM {
	return []KpiVM{
		{ID: "dev-kpi-1", Icon: "newspaper", Tone: "red", Label: "Total hasil", Value: "3,4rb", Delta: "▲ 12%", DeltaUp: true},
		{ID: "dev-kpi-2", Icon: "eye", Tone: "blue", Label: "Tayangan 24 jam", Value: "445,9rb", Delta: "▼ 3%"},
		{ID: "dev-kpi-3", Icon: "heart", Tone: "pink", Label: "Engagement", Value: "6,8rb"},
		{ID: "dev-kpi-4", Icon: "users", Tone: "green", Label: "Sumber unik", Value: "159"},
	}
}

func segT(s ...any) []Seg {
	out := make([]Seg, 0, len(s))
	for _, v := range s {
		switch x := v.(type) {
		case string:
			out = append(out, Seg{Text: x})
		case Seg:
			out = append(out, x)
		}
	}
	return out
}

func segM(s string) Seg { return Seg{Text: s, Mark: true} }

func devCards() []CardVM {
	return []CardVM{
		{PostPK: 9001, Platform: "news", Kind: "article", ImageURL: static.URL("img/contoh-berita.svg"), Width: 480, Height: 270,
			SourceName: "kompas.com", Initials: "K", RelTime: "2 jam", DateBadge: "1 Des 26",
			Title: segT("Pemerintah umumkan ", segM("kenaikan PPN 12%"), " mulai Januari, pengusaha minta penundaan"),
			Likes: "1,2rb", Comments: "348", Sentiment: "neg", Issue: "PPN 12%", URL: "https://www.kompas.com/contoh"},
		{PostPK: 9002, Platform: "youtube", Kind: "video", ImageURL: static.URL("img/contoh-video.svg"), Width: 480, Height: 270,
			SourceName: "Kanal Diskusi Publik", RelTime: "5 jam", DateBadge: "1 Des 26", Views: "12,3rb", Duration: "12:03",
			Title: segT("Debat terbuka: dampak ", segM("PPN 12%"), " ke harga kebutuhan pokok"),
			Likes: "845", Comments: "1,1rb", Sentiment: "neu", URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", YouTubeID: "dQw4w9WgXcQ"},
		{PostPK: 9003, Platform: "tiktok", Kind: "video", Vertical: true, ImageURL: static.URL("img/contoh-vertikal.svg"), Width: 270, Height: 480,
			SourceName: "warga_8f2c", RelTime: "kemarin", DateBadge: "30 Nov 26", Views: "98,1rb", Duration: "0:45",
			Title: segT("Reaksi ibu-ibu di pasar soal ", segM("PPN"), " naik"), Likes: "7,6rb", Comments: "912", Sentiment: "pos",
			URL: "https://www.tiktok.com/@contoh/video/1"},
		{PostPK: 9004, Platform: "x", Kind: "post",
			SourceName: "akun_3b9e", RelTime: "15 mnt", DateBadge: "1 Des 26",
			Title: segT("Kalau ", segM("PPN 12%"), " jadi berlaku, UMKM harus siap-siap hitung ulang harga jual. Ada yang sudah simulasi?"),
			Likes: "56", Comments: "12", Sentiment: "pending", URL: "https://x.com/contoh/status/1"},
		{PostPK: 9005, Platform: "playstore", Kind: "review", ImageURL: static.URL("img/contoh-aplikasi.svg"), Width: 480, Height: 270,
			SourceName: "Aplikasi Pajak Contoh", RelTime: "3 hari", DateBadge: "28 Nov 26", Rating: "4,5",
			Title: segT("Ulasan: fitur lapor ", segM("pajak"), " makin mudah, tapi sering logout sendiri"),
			Likes: "23", Comments: "0", Sentiment: "pos", URL: "https://play.google.com/store/apps/details?id=contoh"},
		{PostPK: 9006, Platform: "telegram", Kind: "post",
			SourceName: "Kanal Info Kebijakan", RelTime: "6 hari", DateBadge: "25 Nov 26", Views: "4,1rb",
			Title: segT("Pesan diteruskan: kabar ", segM("PPN"), " batal naik ternyata hoaks lama"), Unavailable: true, HasArchive: true, URL: "https://t.me/contoh/1"},
		{PostPK: 9007, Platform: "news", Kind: "article",
			SourceName: "portal-daerah.id", RelTime: "1 jam", DateBadge: "1 Des 26",
			Title: segT("Harga beras stabil menjelang akhir tahun, pedagang optimistis"), WeakMatch: true, Sentiment: "neu",
			URL: "https://portal-daerah.id/contoh"},
		{PostPK: 9008, Platform: "instagram", Kind: "video", Vertical: true,
			SourceName: "kreator_a71d", RelTime: "4 jam", DateBadge: "1 Des 26", Views: "2,2jt", Duration: "1:02:03",
			Title: segT("Reels: penjelasan singkat ", segM("PPN 12%"), " dalam 60 detik"), Likes: "120rb", Comments: "3,4rb", Sentiment: "pending",
			URL: "https://www.instagram.com/reel/contoh"},
	}
}

func devAvatars() []AvatarVM {
	names := []struct{ l, i, c string }{
		{"Kompas", "K", "2,9rb"}, {"Detik", "D", "1,8rb"}, {"Tempo", "T", "657"}, {"CNN Indonesia", "CN", "445"},
		{"Liputan6", "L6", "213"}, {"Tribun", "TR", "80"}, {"akun_3b9e", "A3", "17"}, {"warga_8f2c", "W8", "5"},
		{"Kanal Diskusi", "KD", "3,1rb"}, {"Info Kebijakan", "IK", "1"}, {"kreator_a71d", "KA", "11"}, {"portal-daerah.id", "PD", "4"},
	}
	out := make([]AvatarVM, 0, len(names))
	for _, n := range names {
		out = append(out, AvatarVM{Label: n.l, Initials: n.i, Count: n.c, Href: "/explorer?sumber=" + n.l})
	}
	return out
}

func devFilter() []FilterGroupVM {
	return []FilterGroupVM{
		{Label: "Kanal", Chips: []FilterChipVM{
			{Name: "kanal", Value: "news", Label: "Berita", Icon: "newspaper", Checked: true},
			{Name: "kanal", Value: "youtube", Label: "YouTube", Icon: "play", Checked: true},
			{Name: "kanal", Value: "telegram", Label: "Telegram", Icon: "send"},
		}},
		{Label: "Sentimen", Chips: []FilterChipVM{
			{Name: "sentimen", Value: "pos", Label: "Positif"},
			{Name: "sentimen", Value: "neg", Label: "Negatif", Checked: true},
		}},
		{Label: "Opsi", Chips: []FilterChipVM{
			{Name: "sembunyi_buzzer", Value: "1", Label: "Sembunyikan buzzer", Icon: "shield-alert"},
			{Name: "sembunyi_lemah", Value: "1", Label: "Sembunyikan kecocokan lemah"},
		}},
	}
}

// devStats contoh bentuk `stats` (PROMPT §7) untuk chart di /dev/komponen.
func devStats() map[string]any {
	return map[string]any{
		"total":      1834,
		"by_channel": map[string]int{"news": 912, "youtube": 421, "telegram": 260, "x": 241},
		"sentiment":  map[string]any{"pos": .21, "neu": .48, "neg": .31, "pending": 120},
		"emotion":    map[string]any{"status": "belum_tersedia", "counts": map[string]int{}, "share": map[string]float64{}, "labeled": 0, "pending": 0},
		"sentiment_by_channel": map[string]map[string]float64{
			"news": {"pos": .2, "neu": .5, "neg": .3}, "youtube": {"pos": .25, "neu": .4, "neg": .35},
			"telegram": {"pos": .1, "neu": .55, "neg": .35}, "x": {"pos": .3, "neu": .35, "neg": .35},
		},
		"timeline": [][]any{
			{"2026-11-30T08:00", 42}, {"2026-11-30T10:00", 66}, {"2026-11-30T12:00", 120}, {"2026-11-30T14:00", 98},
			{"2026-11-30T16:00", 143}, {"2026-11-30T18:00", 171}, {"2026-11-30T20:00", 130}, {"2026-11-30T22:00", 77},
		},
		"timeline_by_channel": map[string][][]any{
			"news":     {{"2026-11-30T08:00", 20}, {"2026-11-30T10:00", 30}, {"2026-11-30T12:00", 60}, {"2026-11-30T14:00", 50}, {"2026-11-30T16:00", 70}, {"2026-11-30T18:00", 80}, {"2026-11-30T20:00", 60}, {"2026-11-30T22:00", 40}},
			"youtube":  {{"2026-11-30T08:00", 12}, {"2026-11-30T10:00", 20}, {"2026-11-30T12:00", 35}, {"2026-11-30T14:00", 28}, {"2026-11-30T16:00", 40}, {"2026-11-30T18:00", 50}, {"2026-11-30T20:00", 40}, {"2026-11-30T22:00", 20}},
			"telegram": {{"2026-11-30T08:00", 10}, {"2026-11-30T10:00", 16}, {"2026-11-30T12:00", 25}, {"2026-11-30T14:00", 20}, {"2026-11-30T16:00", 33}, {"2026-11-30T18:00", 41}, {"2026-11-30T20:00", 30}, {"2026-11-30T22:00", 17}},
		},
		"top_terms":    [][]any{{"ppn", 311}, {"pajak", 204}, {"harga", 150}, {"umkm", 98}, {"<b>naik</b>", 77}, {"januari", 60}},
		"top_hashtags": [][]any{{"#ppn12persen", 120}, {"#tolakppn", 88}, {"#pajak", 41}},
		"top_entities": []any{},
		"top_domains":  [][]any{{"kompas.com", 88}, {"detik.com", 71}, {"cnnindonesia.com", 54}, {"tempo.co", 40}},
		"top_links":    []any{},
		"top_videos":   []any{},
		"regions":      map[string]int{"31": 120},
		"geo_coverage": .37,
		"hours":        [][]int{{0, 8, 14}, {1, 9, 20}, {2, 12, 31}, {3, 20, 18}, {4, 19, 25}, {5, 10, 9}, {6, 21, 12}, {1, 13, 22}, {2, 8, 6}},
	}
}

// devPeta contoh kartu peta provinsi (/dev/komponen); tautan provinsi ke halaman ini sendiri.
func devPeta() PetaVM {
	return PetaVM{API: "/dev/komponen/peta", PageHref: "/dev/komponen", Coverage: 0.42,
		Counts: map[string]int{"31": 120, "32": 64, "33": 40, "35": 52, "36": 18, "51": 6, "64": 9, "73": 22, "94": 3, "12": 15}}
}

// devEntitas contoh kartu entitas (id elemen unik per halaman → hanya satu; state kosong diuji di peta_test.go).
func devEntitas() EntitasVM {
	return EntitasVM{API: "/dev/komponen/entitas", Tersedia: true, Cakupan: 0.6, Grup: EntitasGrup(
		[]EntitasItemVM{{Nama: "Pramono Anung", N: 84}, {Nama: "Rano Karno", N: 41}, {Nama: "Dedi Mulyadi", N: 20}},
		[]EntitasItemVM{{Nama: "BPBD DKI", N: 66}, {Nama: "BMKG", N: 38}, {Nama: "Basarnas", N: 9}},
		[]EntitasItemVM{{Nama: "Jakarta Utara", N: 70}, {Nama: "Bekasi", N: 33}})}
}

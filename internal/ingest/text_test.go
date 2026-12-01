package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/web/views"
)

func TestNormalizeText(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Gak kuat BGT sama harga #Beras yg naik!! https://t.co/abc @menteri_x", "tidak kuat banget sama harga beras yang naik"},
		{"  Sdh   blm?  ", "sudah belum"},
		{"Lihat www.detik.com/berita, krn penting", "lihat karena penting"},
		{"Kupu-kupu ꦲꦏ꧀ꦱꦫ 😀 dgn emoji", "kupu-kupu ꦲꦏ꧀ꦱꦫ dengan emoji"},
		{"", ""},
	}
	for _, c := range cases {
		if got := NormalizeText(c.in); got != c.want {
			t.Errorf("NormalizeText(%q) = %q, mau %q", c.in, got, c.want)
		}
	}
}

func TestDictSizes(t *testing.T) {
	dict.RLock()
	defer dict.RUnlock()
	if len(dict.slang) < 300 {
		t.Errorf("kamus slang %d entri, minimal 300", len(dict.slang))
	}
	if len(dict.stop) < 250 {
		t.Errorf("stopword %d entri, ~300", len(dict.stop))
	}
}

func TestLoadDict(t *testing.T) {
	if err := LoadDict(filepath.Join(t.TempDir(), "tidak-ada.tsv")); err != nil {
		t.Fatalf("file tak ada harus nil: %v", err)
	}
	p := filepath.Join(t.TempDir(), "slang_tim.tsv")
	if err := os.WriteFile(p, []byte("# komentar\r\nzkzk\tsangat lucu\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := LoadDict(p); err != nil {
		t.Fatal(err)
	}
	if got := NormalizeText("zkzk deh"); got != "sangat lucu deh" {
		t.Fatalf("kamus tim tidak dipakai: %q", got)
	}
}

func TestTopTerms(t *testing.T) {
	texts := []string{
		NormalizeText("Harga beras naik lagi, gak kuat"),
		NormalizeText("harga beras mahal bgt di pasar"),
		NormalizeText("Pemerintah harus turunkan harga beras"),
		NormalizeText("2024 yang dan di ke"),
	}
	top := TopTerms(texts, 5)
	if len(top) == 0 {
		t.Fatal("kosong")
	}
	got := map[string]int{}
	for _, tc := range top {
		got[tc.Term] = tc.Count
		if IsStopword(tc.Term) || tc.Term == "2024" {
			t.Errorf("stopword/angka lolos: %q", tc.Term)
		}
	}
	if got["harga"] != 3 || got["beras"] != 3 || got["harga beras"] != 3 {
		t.Errorf("TopTerms = %+v", top)
	}
}

func TestMinHash(t *testing.T) {
	a := NormalizeText("Harga beras di pasar induk naik tajam minggu ini, warga mengeluh karena gaji tidak naik")
	nearly := NormalizeText("Harga beras di pasar induk naik tajam minggu ini, warga mengeluh karena gaji tidak naik juga")
	other := NormalizeText("Timnas Indonesia menang dua gol tanpa balas atas Vietnam di stadion GBK tadi malam")
	sa, sb, sc := Signature(a), Signature(a), Signature(nearly)
	if len(sa) != NumHashes {
		t.Fatalf("panjang signature %d", len(sa))
	}
	if j := Jaccard(sa, sb); j < 0.999 {
		t.Errorf("identik = %.3f", j)
	}
	if j := Jaccard(sa, sc); j <= 0.8 {
		t.Errorf("hampir sama = %.3f, mau > 0,8", j)
	}
	if j := Jaccard(sa, Signature(other)); j >= 0.2 {
		t.Errorf("berbeda = %.3f, mau < 0,2", j)
	}
	ka, kc, ko := BandKeys(sa), BandKeys(sc), BandKeys(Signature(other))
	if len(ka) != NumBands {
		t.Fatalf("band keys %d", len(ka))
	}
	share := func(x, y []string) int {
		n := 0
		for i := range x {
			if x[i] == y[i] {
				n++
			}
		}
		return n
	}
	if share(ka, kc) == 0 {
		t.Error("hampir sama harus berbagi minimal satu band")
	}
	if share(ka, ko) != 0 {
		t.Error("teks berbeda tidak boleh berbagi band")
	}
	if Signature("") != nil || Jaccard(nil, nil) != 0 {
		t.Error("teks kosong harus nil")
	}
	if len(Signature("abc")) != NumHashes {
		t.Error("teks pendek tetap punya signature")
	}
}

func TestExtractLinks(t *testing.T) {
	text := "Baca https://News.Detik.com/berita/d-123/harga?utm_source=x&id=5#atas, juga " +
		"(https://www.bps.go.id/id/pressrelease) dan https://youtu.be/dQw4w9WgXcQ?si=abc. " +
		"Video https://www.youtube.com/shorts/abcdefghijk dan https://m.youtube.com/watch?v=ZZZZZZZZZZZ&t=3s " +
		"https://youtube.com/live/AAAAAAAAAAA https://www.youtube.com/embed/BBBBBBBBBBB https://www.youtube.com/watch?v=pendek " +
		"tiktok https://www.tiktok.com/@akun/video/123?igsh=xx short https://bit.ly/3abc https://t.co/XyZ " +
		"https://s.id/abc https://kampus.ui.ac.id/x https://contoh.web.id/ https://shop.example.co.uk/p?fbclid=1&gclid=2"
	links := ExtractLinks(text)
	by := map[string]Link{}
	for _, l := range links {
		by[l.URL] = l
	}
	d := by["https://News.Detik.com/berita/d-123/harga?utm_source=x&id=5#atas"]
	if d.Canonical != "https://news.detik.com/berita/d-123/harga?id=5" || d.Domain != "detik.com" || d.Kind != "news" || !d.Resolved {
		t.Errorf("detik = %+v", d)
	}
	if b := by["https://www.bps.go.id/id/pressrelease"]; b.Domain != "bps.go.id" || b.Kind != "news" {
		t.Errorf("bps = %+v (tanda kurung harus dipangkas)", b)
	}
	if y := by["https://youtu.be/dQw4w9WgXcQ?si=abc"]; y.Kind != "youtube" || y.VideoID != "dQw4w9WgXcQ" || y.Canonical != "https://youtu.be/dQw4w9WgXcQ" {
		t.Errorf("youtu.be = %+v", y)
	}
	wantIDs := map[string]string{
		"https://www.youtube.com/shorts/abcdefghijk":     "abcdefghijk",
		"https://m.youtube.com/watch?v=ZZZZZZZZZZZ&t=3s": "ZZZZZZZZZZZ",
		"https://youtube.com/live/AAAAAAAAAAA":           "AAAAAAAAAAA",
		"https://www.youtube.com/embed/BBBBBBBBBBB":      "BBBBBBBBBBB",
		"https://www.youtube.com/watch?v=pendek":         "",
	}
	for u, id := range wantIDs {
		if by[u].VideoID != id || by[u].Kind != "youtube" {
			t.Errorf("%s → %+v, mau id %q", u, by[u], id)
		}
	}
	if tk := by["https://www.tiktok.com/@akun/video/123?igsh=xx"]; tk.Kind != "tiktok" || tk.Canonical != "https://www.tiktok.com/@akun/video/123" {
		t.Errorf("tiktok = %+v", tk)
	}
	for _, s := range []string{"https://bit.ly/3abc", "https://t.co/XyZ", "https://s.id/abc"} {
		if by[s].Resolved || by[s].Kind != "other" {
			t.Errorf("shortener %s = %+v", s, by[s])
		}
	}
	if by["https://kampus.ui.ac.id/x"].Domain != "ui.ac.id" || by["https://contoh.web.id/"].Domain != "contoh.web.id" {
		t.Error("eTLD .ac.id/.web.id salah")
	}
	if u := by["https://shop.example.co.uk/p?fbclid=1&gclid=2"]; u.Canonical != "https://shop.example.co.uk/p" || u.Domain != "example.co.uk" {
		t.Errorf("fbclid/gclid = %+v", u)
	}
	if ExtractLinks("tanpa tautan") != nil {
		t.Error("harus nil")
	}
	if YouTubeID("https://example.com/watch?v=dQw4w9WgXcQ") != "" {
		t.Error("bukan youtube")
	}
}

func segText(s []views.Seg) string {
	var b strings.Builder
	for _, x := range s {
		if x.Mark {
			b.WriteString("[" + x.Text + "]")
		} else {
			b.WriteString(x.Text)
		}
	}
	return b.String()
}

func TestHighlight(t *testing.T) {
	got := segText(Highlight("Harga BERAS naik, beras langka", []string{"beras", "harga beras"}, 0))
	if got != "[Harga BERAS] naik, [beras] langka" {
		t.Errorf("highlight = %q", got)
	}
	long := strings.Repeat("kata lain ", 50) + "akhirnya Beras naik " + strings.Repeat("lagi ", 30)
	segs := Highlight(long, []string{"beras"}, 80)
	s := segText(segs)
	if !strings.Contains(s, "[Beras]") || !strings.HasPrefix(s, "…") || !strings.HasSuffix(s, "…") {
		t.Errorf("potong salah: %q", s)
	}
	n := 0
	for _, sg := range segs {
		n += len([]rune(sg.Text))
	}
	if n > 82 {
		t.Errorf("panjang %d > 80+2 elipsis", n)
	}
	short := segText(Highlight("Beras ꦲꦏ꧀ꦱꦫ 😀 naik", []string{"ꦲꦏ꧀ꦱꦫ"}, 0))
	if short != "Beras [ꦲꦏ꧀ꦱꦫ] 😀 naik" {
		t.Errorf("unicode = %q", short)
	}
	head := segText(Highlight(strings.Repeat("x", 100), []string{"beras"}, 10))
	if head != "xxxxxxxxxx…" {
		t.Errorf("tanpa kecocokan = %q", head)
	}
	if Highlight("", []string{"a"}, 5) != nil {
		t.Error("kosong harus nil")
	}
}

func TestWeakMatch(t *testing.T) {
	terms := []string{"harga beras", "bulog"}
	if WeakMatch("Harga BERAS naik", "", terms) {
		t.Error("frasa ada → bukan weak")
	}
	if WeakMatch("beras mahal, harganya gila", "", []string{"harga beras"}) {
		t.Error("semua kata ada → bukan weak")
	}
	if WeakMatch("cuma teks", "Bulog impor", terms) {
		t.Error("cocok di judul → bukan weak")
	}
	if !WeakMatch("timnas menang lagi", "", terms) {
		t.Error("tidak ada term → weak")
	}
	if WeakMatch("apa saja", "", nil) {
		t.Error("tanpa term → false")
	}
	if WeakMatch("hrg beras naik bgt", "", []string{"harga beras"}) {
		t.Error("slang dinormalisasi → cocok")
	}
}

func TestPublicURLAndStrip(t *testing.T) {
	strip := []struct{ platform, raw, handle, want string }{
		// query non-allowlist dibuang seluruhnya (share-param bisa memuat id pengguna)
		{"tiktok", "https://www.TikTok.com/@budi.s/video/123?lang=id&u_code=abc#x", "budi.s", "https://www.tiktok.com/video/123"},
		{"threads", "https://www.threads.net/@budi/post/Abc", "budi", "https://www.threads.net/post/Abc"},
		{"facebook", "https://www.facebook.com/budi/posts/1", "Budi", "https://www.facebook.com/posts/1"},
		// tanpa skema → dicoba https:// lalu tetap di-strip (dulu lolos mentah)
		{"tiktok", "tiktok.com/@budi/video/123", "budi", "https://tiktok.com/video/123"},
		// tak ter-parse / tanpa host → kosong (gagal-tertutup)
		{"tiktok", "%zz/@budi", "budi", ""},
		{"instagram", "/budi/p/Abc", "budi", ""},
		{"kaskus", "", "x", ""},
		{"kaskus", "ftp://kaskus.co.id/thread/1", "", ""},
		// URL profil → kosong
		{"facebook", "https://www.facebook.com/profile.php?id=1000123", "", ""},
		{"tiktok", "https://www.tiktok.com/@budi", "", ""},
		{"x", "https://x.com/budi", "budi", ""},
		{"instagram", "https://www.instagram.com/budi/", "budi", ""},
		// allowlist Play Store mempertahankan id aplikasi, membuang reviewId
		{"playstore", "https://play.google.com/store/apps/details?id=com.contoh.app&reviewId=gp:AOq123", "", "https://play.google.com/store/apps/details?id=com.contoh.app"},
	}
	for _, c := range strip {
		if got := stripHandle(c.platform, c.raw, c.handle); got != c.want {
			t.Errorf("stripHandle(%s, %q) = %q, mau %q", c.platform, c.raw, got, c.want)
		}
	}

	pub := []struct {
		it   collect.RawItem
		want string
	}{
		{collect.RawItem{Platform: "tiktok", NativeID: "7300000000000000001", URL: "tiktok.com/@budi/video/7300000000000000001",
			Author: collect.Author{Handle: "budi"}}, "https://www.tiktok.com/@_/video/7300000000000000001"},
		{collect.RawItem{Platform: "x", NativeID: "777", URL: "https://x.com/budi/status/777?s=20"}, "https://x.com/i/status/777"},
		{collect.RawItem{Platform: "instagram", NativeID: "Cx1_ab-Z9", URL: "https://www.instagram.com/budi/p/Cx1_ab-Z9/?igsh=MTIz",
			Author: collect.Author{Handle: "budi"}}, "https://www.instagram.com/p/Cx1_ab-Z9/"},
		{collect.RawItem{Platform: "facebook", NativeID: "123_456", URL: "https://www.facebook.com/budi.santoso.77/posts/456?__cft__=x",
			Author: collect.Author{Handle: "budi"}}, "https://www.facebook.com/123_456"},
		// FB tanpa native_id yang valid: slug profil tidak bisa dibedakan → kosong
		{collect.RawItem{Platform: "facebook", NativeID: "pfbid0abc", URL: "https://www.facebook.com/budi.santoso.77/posts/pfbid0abc",
			Author: collect.Author{Handle: "budi"}}, ""},
		{collect.RawItem{Platform: "facebook", NativeID: "pfbid0abc", URL: "https://www.facebook.com/profile.php?id=1000123"}, ""},
		// TikTok native_id bukan angka + URL tak ter-parse → kosong, bukan URL mentah ber-handle
		{collect.RawItem{Platform: "tiktok", NativeID: "abc", URL: "%zz/@budi/video/1", Author: collect.Author{Handle: "budi"}}, ""},
		// Instagram native_id = pk angka: bukan shortcode → pakai url_public (tanpa handle)
		{collect.RawItem{Platform: "instagram", NativeID: "4040349378936833234", URL: "https://www.instagram.com/p/AnonCode01/",
			URLPublic: "https://www.instagram.com/p/AnonCode01/", Author: collect.Author{Handle: "budi"}}, "https://www.instagram.com/p/AnonCode01"},
		// komentar TikTok (native_id c<cid>): url_public "@_" dipertahankan, handle asli tetap dibuang
		{collect.RawItem{Platform: "tiktok", NativeID: "c7400000000000000001", URL: "https://www.tiktok.com/@budi/video/7300000000000000001?share_comment_id=1",
			URLPublic: "https://www.tiktok.com/@_/video/7300000000000000001", Author: collect.Author{Handle: "budi"}}, "https://www.tiktok.com/@_/video/7300000000000000001"},
		// url_public dari worker juga di-strip
		{collect.RawItem{Platform: "kaskus", NativeID: "k1", URL: "https://www.kaskus.co.id/thread/k1/judul?ref=budi",
			URLPublic: "https://www.kaskus.co.id/thread/k1/judul?ref=budi#post1"}, "https://www.kaskus.co.id/thread/k1/judul"},
		{collect.RawItem{Platform: "youtube", NativeID: "abcdefghijk", URL: "https://youtu.be/abcdefghijk?si=xyz"}, "https://www.youtube.com/watch?v=abcdefghijk"},
	}
	for _, c := range pub {
		got := PublicURL(c.it)
		if got != c.want {
			t.Errorf("PublicURL(%s %q) = %q, mau %q", c.it.Platform, c.it.URL, got, c.want)
		}
		if strings.Contains(strings.ToLower(got), "budi") || strings.Contains(got, "1000123") {
			t.Errorf("PublicURL(%s) membocorkan identitas: %q", c.it.Platform, got)
		}
	}
	if FollowersBucket(0) != "" || FollowersBucket(50) != "<100" || FollowersBucket(5000) != "1rb-10rb" || FollowersBucket(5e6) != ">1jt" {
		t.Error("bucket salah")
	}
	if len(ImageHash("https://a/b.jpg")) != 64 || ImageHash("") != "" {
		t.Error("image hash salah")
	}
}

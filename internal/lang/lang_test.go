package lang

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDetectPrefilter(t *testing.T) {
	cases := []struct {
		name, title, text, src string
		lang                   string
		pending                bool
		method                 string
	}{
		{"indonesia formal", "Harga beras naik", "Pemerintah akhirnya menurunkan harga bahan bakar minyak setelah gelombang protes mahasiswa di berbagai kota besar.", "", "id", false, MethodLingua},
		{"indonesia slang", "", "gila sih harga minyak goreng udah naik lagi, emak2 pada ngeluh semua di pasar, pemerintah kemana aja coba", "", "id", false, MethodLingua},
		{"inggris", "", "The government finally lowered fuel prices after weeks of student protests across major cities.", "", "en", false, MethodLingua},
		{"jawa: penanda daerah", "", "Aku ora ngerti kenapa reregan beras saiki mundhak terus, wong cilik tambah susah urip e.", "", "", true, MethodLingua},
		{"sunda: penanda daerah", "", "Abdi teu terang naon sababna harga beas naek wae, kumaha atuh ieu teh pamarentah.", "", "", true, MethodLingua},
		{"pendek", "", "mantap gan", "", "", true, MethodLingua},
		{"aksara arab", "", "الحكومة تخفض أسعار الوقود بعد احتجاجات الطلاب في المدن الكبرى", "", Undetermined, true, MethodLingua},
		{"tanpa teks, bahasa sumber", "", "  ", "en-US", "en", false, MethodSource},
		{"tanpa teks, sumber kosong", "", "", "", "", false, ""},
		{"hanya emoji", "", "😂😂🔥 123", "in", "id", false, MethodSource},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Detect(c.title, c.text, c.src)
			if c.lang != "" && r.Lang != c.lang {
				t.Errorf("lang %q, ingin %q (%+v)", r.Lang, c.lang, r)
			}
			if r.Pending != c.pending || r.Method != c.method {
				t.Errorf("pending=%v method=%q, ingin %v %q (%+v)", r.Pending, r.Method, c.pending, c.method, r)
			}
			if r.Method == MethodLingua && r.Lang == "" {
				t.Errorf("hasil lingua tanpa kode bahasa: %+v", r)
			}
		})
	}
}

func TestDetectMelayuSelaluRagu(t *testing.T) {
	r := Detect("", "Kerajaan Malaysia telah mengumumkan bahawa harga minyak petrol akan diturunkan mulai minggu hadapan, kata menteri kewangan.", "")
	if r.Lang == Malay && !r.Pending {
		t.Fatalf("Melayu yakin mestinya tetap ragu (GlotLID memutuskan id vs ms): %+v", r)
	}
	if r.Lang == English || r.Lang == Undetermined {
		t.Fatalf("teks Melayu terbaca %+v", r)
	}
}

func TestDetectTeksPanjangDipotong(t *testing.T) {
	long := strings.Repeat("Pemerintah daerah membangun jembatan baru untuk warga desa. ", 500)
	r := Detect("", long, "")
	if r.Lang != Indonesian || r.Pending {
		t.Fatalf("teks panjang: %+v", r)
	}
	if got := cut("aé😀b", 3); got != "aé😀" || !utf8.ValidString(got) {
		t.Fatalf("cut rune: %q", got)
	}
	if got := cut("abc", 10); got != "abc" {
		t.Fatal(got)
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"id": "id", "ID": "id", "in": "id", "id-ID": "id", "ind": "id", "ind_Latn": "id", "__label__ind_Latn": "id",
		"en_US": "en", "eng_Latn": "en", "zsm_Latn": "ms", "msa": "ms", "jav_Latn": "jv", "jw": "jv",
		"sun_Latn": "su", "min_Latn": "min", "ban_Latn": "ban", "bjn_Latn": "bjn", "und_Arab": "und",
		"zxx_Zxxx": "und", "cmn_Hani": "zh", "": "", "  ": "", "x1": "", "abcd": "", "日本": "", "fil": "tl",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, ingin %q", in, got, want)
		}
	}
}

func TestRouting(t *testing.T) {
	cases := map[string]Route{
		"": RouteIndonesian, "id": RouteIndonesian, "jv": RouteRegional, "su": RouteRegional, "min": RouteRegional,
		"bug": RouteRegional, "en": RouteOther, "ms": RouteOther, "und": RouteOther, "ar": RouteOther,
	}
	for code, want := range cases {
		if got := RouteOf(code); got != want {
			t.Errorf("RouteOf(%q) = %q, ingin %q", code, got, want)
		}
		if SentimentEligible(code) != (want == RouteIndonesian) {
			t.Errorf("SentimentEligible(%q) salah", code)
		}
	}
}

func TestRegionalMarkers(t *testing.T) {
	if n := RegionalMarkers("Aku ORA ngerti, ora ngerti tenan!"); n != 3 {
		t.Fatalf("penanda berbeda = %d, ingin 3", n)
	}
	// kata Indonesia informal yang mirip bahasa daerah tidak dihitung
	if n := RegionalMarkers("udah aja banget, mah gue teh manis urang awak media abdi negara"); n != 0 {
		t.Fatalf("teks Indonesia informal dihitung %d penanda", n)
	}
}

func TestDecideGlotLID(t *testing.T) {
	lbl := func(pairs ...any) []GlotLabel {
		var out []GlotLabel
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, GlotLabel{Label: pairs[i].(string), Score: pairs[i+1].(float64)})
		}
		return out
	}
	if r := DecideGlotLID(lbl("jav_Latn", 0.93, "ind_Latn", 0.05), "id"); r.Lang != "jv" || r.Pending || r.Method != MethodGlotLID || r.Conf < 0.92 {
		t.Fatalf("label yakin dipakai: %+v", r)
	}
	// skor rendah: prior prefilter ada di antara label teratas → dipertahankan
	if r := DecideGlotLID(lbl("tgl_Latn", 0.31, "ind_Latn", 0.29, "zsm_Latn", 0.2), "id"); r.Lang != "id" || r.Conf < 0.28 || r.Conf > 0.3 {
		t.Fatalf("prior dipertahankan: %+v", r)
	}
	// skor rendah tanpa prior di label → label teratas
	if r := DecideGlotLID(lbl("tgl_Latn", 0.31, "ceb_Latn", 0.2), "id"); r.Lang != "tl" {
		t.Fatalf("label teratas: %+v", r)
	}
	if r := DecideGlotLID(nil, "id"); r.Lang != Undetermined || r.Method != MethodGlotLID {
		t.Fatalf("tanpa label: %+v", r)
	}
	if r := DecideGlotLID(lbl("zxx_Zxxx", 0.9), ""); r.Lang != Undetermined {
		t.Fatalf("zxx: %+v", r)
	}
}

func TestGlotText(t *testing.T) {
	if got := GlotText(" Judul ", " isi "); got != "Judul\nisi" {
		t.Fatalf("%q", got)
	}
	if got := GlotText("", strings.Repeat("é", GlotMaxRunes+50)); utf8.RuneCountInString(got) != GlotMaxRunes {
		t.Fatalf("panjang %d", utf8.RuneCountInString(got))
	}
}

func BenchmarkDetect(b *testing.B) {
	s := "gila sih harga minyak goreng udah naik lagi, emak2 pada ngeluh semua di pasar, pemerintah kemana aja coba #minyakgoreng"
	Detect("", s, "")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Detect("", s, "")
	}
}

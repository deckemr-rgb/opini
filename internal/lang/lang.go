// Package lang: deteksi bahasa post (KONSEP §7 langkah 6, PROMPT M3).
//
// Dua tahap:
//  1. Prefilter murah di ingest (CPU, Go murni): lingua-go v1.4.0 hanya untuk id/en/ms dalam mode
//     low-accuracy (trigram saja). Hasil yang yakin langsung final (metode "lingua"); hasil ragu (teks
//     pendek, confidence rendah, Melayu, aksara non-Latin, atau penanda kata bahasa daerah) ditandai
//     posts.lang_pending = true.
//  2. GlotLID batch (`opini lang glotlid`, worker Python lewat kontrak JSONL) untuk post yang ragu:
//     membedakan bahasa daerah (jv, su, min, ban, bug, bjn, …) dan bahasa asing lain; metode "glotlid".
//
// Kode bahasa yang disimpan di posts.lang = kode BCP-47 terpendek: ISO 639-1 bila ada (id, en, ms, jv,
// su), selain itu ISO 639-3 (min, ban, bug, …); "und" = tidak dapat ditentukan.
package lang

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/pemistahl/lingua-go"
)

// Metode deteksi (posts.lang_method).
const (
	MethodSource  = "sumber"  // dari metadata collector (teks tidak cukup untuk dideteksi)
	MethodLingua  = "lingua"  // prefilter lingua-go di ingest
	MethodGlotLID = "glotlid" // GlotLID batch
)

// Kode khusus.
const (
	Indonesian   = "id"
	English      = "en"
	Malay        = "ms"
	Undetermined = "und"
)

// Ambang prefilter.
const (
	// MinLetters jumlah huruf minimum agar hasil lingua dianggap yakin. Di bawahnya (mis. "mantap",
	// "wkwk") trigram terlalu sedikit: hasil disimpan sementara dan ditandai ragu.
	MinLetters = 20
	// MinConf confidence lingua minimum (relatif di antara id/en/ms) agar hasil dianggap yakin.
	MinConf = 0.80
	// MaxDetectRunes panjang teks (rune) yang diperiksa lingua. Bahasa artikel terbaca dari paragraf awal;
	// memeriksa seluruh artikel hanya memperlambat ingest.
	MaxDetectRunes = 1000
	// MinRegionalMarkers jumlah kata penanda bahasa daerah (berbeda) yang membuat hasil "id" diragukan.
	MinRegionalMarkers = 2
)

// Result hasil deteksi satu post. Lang "" = tidak ada teks untuk dideteksi (kolom dibiarkan NULL).
type Result struct {
	Lang    string
	Conf    float32
	Method  string
	Pending bool // perlu GlotLID
}

var (
	detOnce sync.Once
	det     lingua.LanguageDetector
)

// detector membangun detektor lingua sekali per proses (model trigram id/en/ms dimuat malas).
func detector() lingua.LanguageDetector {
	detOnce.Do(func() {
		det = lingua.NewLanguageDetectorBuilder().
			FromLanguages(lingua.Indonesian, lingua.English, lingua.Malay).
			WithLowAccuracyMode().
			Build()
	})
	return det
}

func linguaCode(l lingua.Language) string {
	switch l {
	case lingua.Indonesian:
		return Indonesian
	case lingua.English:
		return English
	case lingua.Malay:
		return Malay
	}
	return Undetermined
}

// cut memotong s menjadi paling banyak n rune.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

// letterStats menghitung huruf dan huruf Latin dalam s.
func letterStats(s string) (letters, latin int) {
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
			if unicode.Is(unicode.Latin, r) {
				latin++
			}
		}
	}
	return letters, latin
}

// Detect prefilter lingua untuk judul + teks post. sourceLang = kode bahasa dari collector (boleh kosong),
// dipakai hanya bila teks tidak punya huruf sama sekali.
func Detect(title, text, sourceLang string) Result {
	s := strings.TrimSpace(strings.TrimSpace(title) + "\n" + strings.TrimSpace(text))
	s = cut(s, MaxDetectRunes)
	letters, latin := letterStats(s)
	if letters == 0 {
		if c := Normalize(sourceLang); c != "" && c != Undetermined {
			return Result{Lang: c, Method: MethodSource}
		}
		return Result{}
	}
	// Aksara non-Latin dominan (Arab, Han, Jawa, …): di luar jangkauan id/en/ms → GlotLID.
	if latin*2 < letters {
		return Result{Lang: Undetermined, Method: MethodLingua, Pending: true}
	}
	vals := detector().ComputeLanguageConfidenceValues(s)
	if len(vals) == 0 || vals[0].Value() <= 0 {
		return Result{Lang: Undetermined, Method: MethodLingua, Pending: true}
	}
	r := Result{Lang: linguaCode(vals[0].Language()), Conf: float32(vals[0].Value()), Method: MethodLingua}
	switch {
	case letters < MinLetters, r.Conf < MinConf:
		r.Pending = true
	case r.Lang == Malay:
		// id↔ms sangat mirip pada trigram; GlotLID (ind vs zsm) yang memutuskan.
		r.Pending = true
	case RegionalMarkers(s) >= MinRegionalMarkers:
		// lingua tidak mengenal bahasa daerah: teks Jawa/Sunda tetap terbaca "id" dengan yakin.
		r.Pending = true
	}
	return r
}

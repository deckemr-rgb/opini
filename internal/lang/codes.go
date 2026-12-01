package lang

import (
	"strings"
	"unicode"
)

// iso3to1 ISO 639-3 (termasuk kode individu GlotLID) → ISO 639-1 untuk bahasa yang punya kode 2 huruf
// dan relevan bagi korpus Indonesia. Kode lain disimpan apa adanya (3 huruf).
var iso3to1 = map[string]string{
	"ind": "id", "eng": "en", "zsm": "ms", "msa": "ms", "zlm": "ms", "may": "ms",
	"jav": "jv", "sun": "su",
	"ara": "ar", "arb": "ar", "cmn": "zh", "zho": "zh", "chi": "zh", "jpn": "ja", "kor": "ko", "tha": "th",
	"vie": "vi", "tgl": "tl", "fil": "tl", "nld": "nl", "dut": "nl", "deu": "de", "ger": "de", "fra": "fr",
	"fre": "fr", "spa": "es", "por": "pt", "ita": "it", "rus": "ru", "hin": "hi", "tur": "tr", "ben": "bn",
	"urd": "ur", "tam": "ta", "khm": "km", "mya": "my", "bur": "my", "lao": "lo", "pol": "pl", "ukr": "uk",
	"heb": "he", "fas": "fa", "pes": "fa", "per": "fa",
}

// iso1Alias kode 2 huruf usang/varian → kode kini.
var iso1Alias = map[string]string{"in": "id", "jw": "jv", "iw": "he", "fil": "tl"}

// regional bahasa daerah Indonesia (KONSEP §7): tidak masuk model sentimen Indonesia, ditandai
// "perlu validasi" sampai ada model NusaX/fine-tune.
var regional = map[string]bool{
	"jv": true, "su": true, "min": true, "ban": true, "bug": true, "bjn": true, "ace": true, "mad": true,
	"bbc": true, "btx": true, "bts": true, "btm": true, "mak": true, "sas": true, "nij": true, "gor": true,
	"bew": true, "mui": true, "rej": true, "lbw": true, "abl": true, "kge": true, "nia": true, "mvp": true,
	"jax": true, "pse": true, "ljp": true, "sxn": true, "mnb": true, "osi": true, "tsg": true,
}

// Normalize mengubah kode bahasa dari sumber mana pun (ISO 639-1/639-3, BCP-47 "id-ID", label GlotLID
// "ind_Latn" atau "__label__ind_Latn") menjadi kode yang disimpan. "" untuk masukan kosong/tak bermakna;
// "und" untuk kode tak-tentu GlotLID (und_*, zxx_*).
func Normalize(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	c = strings.TrimPrefix(c, "__label__")
	if c == "" {
		return ""
	}
	// buang aksara/region: ind_latn, id-id, en_us
	if i := strings.IndexAny(c, "_-"); i > 0 {
		c = c[:i]
	}
	for _, r := range c {
		if !unicode.IsLetter(r) || r > unicode.MaxASCII {
			return ""
		}
	}
	switch c {
	case "und", "zxx", "mis", "mul":
		return Undetermined
	}
	if a, ok := iso1Alias[c]; ok {
		return a
	}
	switch len(c) {
	case 2:
		return c
	case 3:
		if two, ok := iso3to1[c]; ok {
			return two
		}
		return c
	}
	return ""
}

// IsRegional true bila kode (sudah dinormalisasi) adalah bahasa daerah Indonesia.
func IsRegional(code string) bool { return regional[code] }

// Route jalur analisis untuk satu post menurut bahasanya (KONSEP §7).
type Route string

const (
	// RouteIndonesian: sentimen Indonesia (IndoBERTweet/w11wo).
	RouteIndonesian Route = "id"
	// RouteRegional: bahasa daerah → "perlu validasi" (belum ada model NusaX/fine-tune).
	RouteRegional Route = "daerah"
	// RouteOther: bahasa asing / tak tentu → tidak masuk sentimen Indonesia.
	RouteOther Route = "lain"
)

// RouteOf jalur analisis untuk kode bahasa tersimpan. Kode kosong (post lama sebelum deteksi bahasa,
// atau tanpa teks) diperlakukan sebagai Indonesia agar perilaku lama tidak berubah.
func RouteOf(code string) Route {
	switch {
	case code == "" || code == Indonesian:
		return RouteIndonesian
	case IsRegional(code):
		return RouteRegional
	}
	return RouteOther
}

// SentimentEligible true bila post boleh masuk model sentimen Indonesia.
func SentimentEligible(code string) bool { return RouteOf(code) == RouteIndonesian }

// SentimentEligibleSQL predikat SQL padanan SentimentEligible untuk alias tabel posts `p`.
const SentimentEligibleSQL = "(p.lang IS NULL OR p.lang = 'id')"

// regionalMarkers kata fungsi/kosakata sehari-hari bahasa daerah yang TIDAK lazim dalam bahasa Indonesia
// (termasuk slang Jakarta). Kata yang juga umum dalam bahasa Indonesia informal (aja, banget, mah, teh,
// urang, ndak, wong, sing) sengaja tidak dimasukkan agar post Indonesia tidak ikut diragukan.
var regionalMarkers = map[string]bool{
	// Jawa
	"ora": true, "kowe": true, "opo": true, "piye": true, "iki": true, "kuwi": true, "ngono": true,
	"ngene": true, "durung": true, "arep": true, "ngerti": true, "saiki": true, "mundhak": true,
	"ojo": true, "sampeyan": true, "panjenengan": true, "matur": true, "nuwun": true, "sugeng": true,
	"dhewe": true, "tenan": true, "mergo": true, "amarga": true, "kudu": true, "uwis": true, "wis": true,
	"ning": true, "nang": true, "luwih": true, "akeh": true, "sithik": true, "reregan": true,
	"cilik": true, "omah": true, "mangan": true, "turu": true, "lungo": true, "nggih": true,
	// Sunda
	"teu": true, "naon": true, "kumaha": true, "atuh": true, "jeung": true, "keur": true, "henteu": true,
	"sanes": true, "ieu": true, "geus": true, "acan": true, "wae": true, "hoyong": true, "hatur": true,
	"nuhun": true, "sareng": true, "beas": true, "sababna": true,
	// Minang
	"ambo": true, "indak": true, "baa": true, "bana": true, "sajo": true, "baliak": true,
	// Bali
	"suksma": true, "rahajeng": true, "titiang": true, "kenken": true, "ngudiang": true,
	// Banjar
	"kada": true, "ulun": true, "pian": true, "banar": true, "handak": true,
	// Madura
	"engkok": true, "dhika": true, "bekna": true,
	// Batak / Bugis-Makassar
	"horas": true, "mauliate": true, "tabe": true,
}

// RegionalMarkers menghitung kata penanda bahasa daerah yang BERBEDA di s.
func RegionalMarkers(s string) int {
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if regionalMarkers[w] && !seen[w] {
			seen[w] = true
		}
	}
	return len(seen)
}

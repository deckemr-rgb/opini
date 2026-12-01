// Package geo melakukan geoparse teks → kode wilayah administrasi Indonesia (ADM1 provinsi "31",
// ADM2 kabupaten/kota "31.74") memakai gazetteer cahyadsn/wilayah (wilayah.tsv, MIT) beserta alias.
//
// Aturan presisi (lebih baik melewatkan daripada salah tangkap):
//   - Pencocokan per token utuh, kiri-ke-kanan, frasa terpanjang menang ("Papua Barat Daya" bukan
//     "Papua"; "Aceh Selatan" bukan "Aceh"; "Kepulauan Riau" bukan "Riau").
//   - Didahului penanda ("kabupaten", "kab", "pemkab", "bupati" / "kota", "pemkot", "walikota",
//     "wali kota") → hanya kabupaten / hanya kota yang dicocokkan, termasuk nama yang juga kata umum
//     ("Kota Batu", "Kabupaten Bangli", "Bupati Pati").
//   - Tanpa penanda: nama yang juga kata umum/nama orang/tempat lain ("batu", "bangli", "serang",
//     "pati", "kudus", "palu", "bima", ...) TIDAK dicocokkan; frasa idiom ("nasi padang", "medan
//     perang", "nasib malang", "karier solo", "papua nugini") diredam.
//   - Nama sama untuk provinsi dan kab/kota ("Jambi", "Gorontalo") → provinsi. Nama kabupaten = nama
//     kota di provinsi yang sama ("Bandung", "Bogor") → kode provinsi saja (confidence lebih rendah).
package geo

import (
	_ "embed"
	"sort"
	"strings"
	"sync"
	"unicode"
)

//go:embed wilayah.tsv
var wilayahTSV string

// Match satu wilayah yang ditemukan di teks.
type Match struct {
	Code       string  // "31" (provinsi) atau "31.74" (kabupaten/kota)
	Confidence float32 // 1 = bertanda (kabupaten/kota/nama provinsi), < 1 = nama polos
}

// Province kode provinsi (2 digit) dari kode wilayah apa pun.
func Province(code string) string {
	if len(code) >= 2 {
		return code[:2]
	}
	return code
}

// Confidence per jenis cocokan.
const (
	confQualified = 1.0 // "Kabupaten X", "Kota X", nama/alias provinsi
	confBare      = 0.9 // nama kab/kota polos yang unik
	confAmbiguous = 0.7 // nama polos milik kab & kota se-provinsi → kode provinsi
)

const maxSpan = 6 // panjang frasa terpanjang (token)

type kind uint8

const (
	kindProv kind = iota
	kindKab
	kindKota
)

type entry struct {
	code string
	kind kind
}

// Gazetteer indeks nama/alias → wilayah.
type Gazetteer struct {
	names    map[string]string  // kode → nama resmi
	prov     map[string]string  // frasa → kode provinsi
	adm2     map[string][]entry // frasa → kab/kota (bisa >1: "bandung")
	blocked  map[string]bool    // frasa polos yang tidak dicocokkan tanpa penanda
	suppress [][]string         // frasa idiom yang meredam cocokan di dalamnya
	aliasAdm map[string]string  // alias kab/kota → kode (tanpa penanda)
	concat   map[string]bool    // kunci tanpa spasi yang boleh dicocokkan dari 2 token
	qualKab  map[string]bool    // token penanda kabupaten
	qualKota map[string]bool    // token penanda kota
	skipQual map[string]bool    // token yang dilewati setelah penanda ("administrasi")
}

// provAlias alias provinsi (selain nama resmi).
var provAlias = map[string][]string{
	"11": {"aceh", "nad", "nanggroe aceh darussalam"},
	"12": {"sumut"},
	"13": {"sumbar"},
	"15": {"jambi"},
	"16": {"sumsel"},
	"19": {"bangka belitung", "babel"},
	"21": {"kepri"},
	"31": {"jakarta", "dki", "dki jakarta", "daerah khusus jakarta", "daerah khusus ibukota jakarta"},
	"32": {"jabar"},
	"33": {"jateng"},
	"34": {"diy", "yogyakarta", "jogja", "yogya", "jogjakarta", "jogya"},
	"35": {"jatim"},
	"52": {"ntb"},
	"53": {"ntt"},
	"61": {"kalbar"},
	"62": {"kalteng"},
	"63": {"kalsel"},
	"64": {"kaltim"},
	"65": {"kaltara"},
	"71": {"sulut"},
	"72": {"sulteng"},
	"73": {"sulsel"},
	"74": {"sultra"},
	"76": {"sulbar"},
	"82": {"malut"},
	"92": {"pabar"},
	"96": {"pbd"},
}

// adm2Alias alias kab/kota yang lazim di berita (dicocokkan tanpa penanda).
var adm2Alias = map[string]string{
	"solo": "33.72", "siantar": "12.72", "sidrap": "73.14", "pangkep": "73.10", "kukar": "64.02",
	"tangsel": "36.74", "jaksel": "31.74", "jaktim": "31.75", "jakbar": "31.73", "jakut": "31.72",
	"jakpus": "31.71", "labuan bajo": "53.15", "tidore": "82.72", "tolitoli": "72.04",
}

// blockedBare nama kab/kota yang juga kata umum, nama orang, atau tempat lain: hanya dicocokkan bila
// didahului penanda kabupaten/kota. Ditulis sebagai satu string berpemisah koma (bukan literal per kata)
// agar internal/tools/spritesubset tidak mengira kata di sini (mis. bone) sebagai nama ikon.
var blockedBare = strings.Split(`batu, batu bara, bangli, serang, pati, kudus, palu, bima, agam, kaur,
lingga, malaka, sula, meranti, seribu, banjar, batang, bone, buru, puncak, landak, ketapang, kapuas,
lebak, kuningan, tebing tinggi, sungai penuh, tanah datar, pesisir selatan, pesisir barat, metro,
tanah laut, gunung mas, empat lawang, barru, lima puluh kota, kepulauan seribu, aru, seram, muna, belu,
ende, sigi, tapin, paser, kota baru, kotabaru, halmahera, tual, siak, karo, toba, nias, alor, lahat`, ",")

// suppressPhrases idiom/nama lain yang memuat nama wilayah tetapi tidak merujuk wilayah itu.
var suppressPhrases = []string{
	"nasi padang", "masakan padang", "rumah makan padang", "sate padang", "padang pasir", "padang rumput",
	"padang golf", "padang savana", "padang sabana", "padang mahsyar", "padang ilalang", "padang gurun",
	"nasib malang", "bernasib malang", "malang nasib", "malang melintang", "malang tak dapat ditolak",
	"medan perang", "medan laga", "medan magnet", "medan magnetik", "medan listrik", "medan tempur",
	"medan pertempuran", "medan berat", "medan juang", "medan dakwah", "medan terjal", "medan sulit",
	"medan gravitasi", "medan energi", "medan elektromagnetik",
	"karier solo", "karir solo", "album solo", "penyanyi solo", "konser solo", "aksi solo", "solo karier",
	"solo karir", "single solo", "debut solo", "solo traveling", "solo traveler", "proyek solo",
	"penampilan solo", "solo leveling", "solo player", "mode solo",
	"papua nugini", "papua new guinea",
	"lebak bulus", "roh kudus", "sabang sampai merauke",
}

var (
	defOnce sync.Once
	defG    *Gazetteer
)

// Default gazetteer bawaan (diurai sekali dari wilayah.tsv tersemat).
func Default() *Gazetteer {
	defOnce.Do(func() { defG = Parse(wilayahTSV) })
	return defG
}

// Name nama resmi wilayah ("" bila kode tak dikenal).
func (g *Gazetteer) Name(code string) string { return g.names[code] }

// Codes seluruh kode di gazetteer, terurut.
func (g *Gazetteer) Codes() []string {
	out := make([]string, 0, len(g.names))
	for c := range g.names {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// Parse membangun gazetteer dari TSV "kode<TAB>nama" (baris '#' diabaikan).
func Parse(tsv string) *Gazetteer {
	g := &Gazetteer{
		names: map[string]string{}, prov: map[string]string{}, adm2: map[string][]entry{},
		blocked: map[string]bool{}, aliasAdm: map[string]string{}, concat: map[string]bool{},
		qualKab:  map[string]bool{"kabupaten": true, "kab": true, "pemkab": true, "bupati": true},
		qualKota: map[string]bool{"kota": true, "pemkot": true, "walikota": true},
		skipQual: map[string]bool{"administrasi": true, "adm": true},
	}
	for _, b := range blockedBare {
		g.blocked[key(b)] = true
	}
	for _, s := range suppressPhrases {
		g.suppress = append(g.suppress, Tokens(s))
	}
	for _, line := range strings.Split(tsv, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		code, name, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		code, name = strings.TrimSpace(code), strings.TrimSpace(name)
		g.names[code] = name
		if len(code) == 2 {
			g.addProv(key(name), code)
			continue
		}
		k := kindKab
		base := name
		switch {
		case strings.HasPrefix(base, "Kabupaten "):
			base = strings.TrimPrefix(base, "Kabupaten ")
		case strings.HasPrefix(base, "Kota "):
			base, k = strings.TrimPrefix(base, "Kota "), kindKota
		}
		base = strings.TrimPrefix(base, "Administrasi ")
		base = strings.Replace(base, "Kep. ", "Kepulauan ", 1)
		g.addAdm2(key(base), entry{code, k})
		for _, p := range []string{"Kepulauan ", "Pulau "} {
			if strings.HasPrefix(base, p) {
				g.addAdm2(key(strings.TrimPrefix(base, p)), entry{code, k})
			}
		}
	}
	for code, al := range provAlias {
		for _, a := range al {
			g.addProv(key(a), code)
		}
	}
	for a, code := range adm2Alias {
		g.aliasAdm[key(a)] = code
		g.concat[strings.ReplaceAll(key(a), " ", "")] = true
	}
	return g
}

func (g *Gazetteer) addProv(k, code string) {
	g.prov[k] = code
	if strings.Contains(k, " ") {
		c := strings.ReplaceAll(k, " ", "")
		if _, ada := g.prov[c]; !ada {
			g.prov[c] = code
		}
	}
}

func (g *Gazetteer) addAdm2(k string, e entry) {
	g.adm2[k] = append(g.adm2[k], e)
	if strings.Contains(k, " ") {
		// bentuk sambung ("bau bau" → "baubau", "gunung kidul" → "gunungkidul")
		c := strings.ReplaceAll(k, " ", "")
		if !containsEntry(g.adm2[c], e) {
			g.adm2[c] = append(g.adm2[c], e)
		}
	} else {
		g.concat[k] = true // kunci satu kata: boleh dicocokkan dari dua token ("bukit tinggi")
	}
}

func containsEntry(es []entry, e entry) bool {
	for _, x := range es {
		if x == e {
			return true
		}
	}
	return false
}

// Tokens memecah teks menjadi token huruf/angka kecil (pemisah: semua karakter lain).
func Tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

func key(s string) string { return strings.Join(Tokens(s), " ") }

// Find mengembalikan wilayah yang disebut teks (unik per kode, confidence tertinggi), terurut kode.
func (g *Gazetteer) Find(text string) []Match {
	toks := Tokens(text)
	if len(toks) == 0 {
		return nil
	}
	mati := make([]bool, len(toks)) // token di dalam frasa idiom
	for _, ph := range g.suppress {
		for i := 0; i+len(ph) <= len(toks); i++ {
			if equalAt(toks, i, ph) {
				for j := i; j < i+len(ph); j++ {
					mati[j] = true
				}
			}
		}
	}
	best := map[string]float32{}
	add := func(code string, c float32) {
		if c > best[code] {
			best[code] = c
		}
	}
	for i := 0; i < len(toks); {
		// penanda kabupaten/kota → cocokkan jenis itu saja (nama yang diblok pun boleh)
		if want, ok := g.qualAt(toks, i); ok {
			j := i + 1
			for j < len(toks) && g.skipQual[toks[j]] {
				j++
			}
			if code, n := g.matchAdm2(toks, mati, j, want); n > 0 {
				add(code, confQualified)
				i = j + n
				continue
			}
		}
		if code, c, n := g.matchBare(toks, mati, i); n > 0 {
			add(code, c)
			i += n
			continue
		}
		i++
	}
	if len(best) == 0 {
		return nil
	}
	out := make([]Match, 0, len(best))
	for c, f := range best {
		out = append(out, Match{c, f})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Code < out[b].Code })
	return out
}

func equalAt(toks []string, i int, ph []string) bool {
	for k, p := range ph {
		if toks[i+k] != p {
			return false
		}
	}
	return true
}

// qualAt: apakah token i penanda kabupaten (kindKab) atau kota (kindKota).
func (g *Gazetteer) qualAt(toks []string, i int) (kind, bool) {
	switch {
	case g.qualKab[toks[i]]:
		return kindKab, true
	case g.qualKota[toks[i]]:
		return kindKota, true
	}
	return 0, false
}

// span frasa toks[i:i+n] (nil bila melewati token idiom).
func span(toks []string, mati []bool, i, n int) (string, bool) {
	if i+n > len(toks) {
		return "", false
	}
	for j := i; j < i+n; j++ {
		if mati[j] {
			return "", false
		}
	}
	return strings.Join(toks[i:i+n], " "), true
}

// matchAdm2 cocokan terpanjang kab/kota berjenis want mulai token i.
func (g *Gazetteer) matchAdm2(toks []string, mati []bool, i int, want kind) (string, int) {
	for n := maxSpan; n >= 1; n-- {
		s, ok := span(toks, mati, i, n)
		if !ok {
			continue
		}
		for _, e := range g.adm2[s] {
			if e.kind == want {
				return e.code, n
			}
		}
		if n == 2 && g.concat[toks[i]+toks[i+1]] {
			for _, e := range g.adm2[toks[i]+toks[i+1]] {
				if e.kind == want {
					return e.code, n
				}
			}
		}
	}
	return "", 0
}

// matchBare cocokan terpanjang tanpa penanda: provinsi (menang bila sama panjang), alias kab/kota,
// lalu nama kab/kota yang tidak diblok.
func (g *Gazetteer) matchBare(toks []string, mati []bool, i int) (string, float32, int) {
	for n := maxSpan; n >= 1; n-- {
		s, ok := span(toks, mati, i, n)
		if !ok {
			continue
		}
		cands := []string{s}
		if n == 2 && !g.qualKota[toks[i]] && !g.qualKab[toks[i]] {
			if c := toks[i] + toks[i+1]; g.concat[c] || g.prov[c] != "" {
				cands = append(cands, c)
			}
		}
		for _, k := range cands {
			if code := g.prov[k]; code != "" {
				return code, confQualified, n
			}
			if code := g.aliasAdm[k]; code != "" {
				return code, confBare, n
			}
			if g.blocked[k] {
				continue
			}
			if es := g.adm2[k]; len(es) > 0 {
				if len(es) == 1 {
					return es[0].code, confBare, n
				}
				p := Province(es[0].code)
				for _, e := range es[1:] {
					if Province(e.code) != p {
						p = ""
						break
					}
				}
				if p != "" {
					return p, confAmbiguous, n
				}
			}
		}
	}
	return "", 0, 0
}

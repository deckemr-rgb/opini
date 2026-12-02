package nlp

// NER (M3): model token-classification cahya/bert-base-indonesian-NER (ekspor ONNX sendiri, lihat
// docs/VERSIONS.md). Backend ORT (hugot) hanya mengeluarkan label per TOKEN (aggregation NONE);
// agregasi menjadi entitas dilakukan di sini, dalam Go murni, meniru pipeline Hugging Face
// `aggregation_strategy="first"` (label kata = label token pertama kata itu, lalu kata-kata B-/I-
// yang berurutan digabung). Dengan begitu logika agregasi bisa diuji di build biasa dan dicek
// silang terhadap keluaran Python (internal/bench/nerref, `opini bench ner`).

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Model NER yang dipakai (revisi HF dipin; docs/VERSIONS.md).
const (
	NERModelID       = "cahya/bert-base-indonesian-NER"
	NERModelRevision = "a3a3fa494cf7555ef87f446af5e826de3ed181c0"
	// NERModelVersion nilai kolom entities.model_version / entity_runs.model_version.
	NERModelVersion = NERModelID + "@" + NERModelRevision
	// NERMaxTokens panjang posisi maksimum BERT (termasuk [CLS]/[SEP]).
	NERMaxTokens = 512
	// NERChunkBytes ukuran maksimum satu potongan teks (byte). Teks Indonesia ±1.200 byte ≈ 250–400
	// token WordPiece, aman di bawah 512 sehingga entitas di akhir potongan tidak terpotong tokenizer.
	NERChunkBytes = 1200
	// NERMaxChunks batas potongan per post (artikel sangat panjang hanya ±9,6 KB pertama yang diproses).
	NERMaxChunks = 8
	// unkToken token tidak dikenal WordPiece (BERT).
	unkToken = "[UNK]"
)

// NamedEntityTypes tipe entitas bernama yang DISIMPAN dan ditampilkan di chart (label NERGrit/OntoNotes
// model cahya; NOR = lembaga politik/pemerintahan, REG = agama). Tipe numerik/waktu (DAT, TIM, MON,
// CRD, ORD, QTY, PRC) dan bahasa (LAN) dibuang:
// bukan "entitas" dalam arti aktor/tempat/lembaga yang dicari peneliti opini publik.
var NamedEntityTypes = []string{"PER", "ORG", "NOR", "GPE", "LOC", "FAC", "EVT", "LAW", "PRD", "WOA", "REG"}

// IsNamedEntityType true bila typ termasuk NamedEntityTypes.
func IsNamedEntityType(typ string) bool { return slices.Contains(NamedEntityTypes, typ) }

// TokenTag label satu token (tanpa token khusus) dari backend: token WordPiece, label argmax, skor
// softmax label itu, dan rentang BYTE token di teks input.
type TokenTag struct {
	Token      string
	Label      string
	Score      float32
	Start, End int
}

// Entity satu entitas hasil agregasi. Start/End = rentang BYTE di teks input; Text = teks asli
// (bukan hasil decode tokenizer yang sudah huruf kecil).
type Entity struct {
	Type  string  `json:"type"`
	Text  string  `json:"text"`
	Start int     `json:"start"`
	End   int     `json:"end"`
	Score float32 `json:"score"`
}

// TokenTagger backend token-classification (hugot/ORT di build gpu).
type TokenTagger interface {
	// TagTokens mengembalikan label per token untuk setiap teks (urutan sama dengan input).
	TagTokens(texts []string) ([][]TokenTag, error)
	Close() error
}

// tagParts memecah label "B-PER" → ("B", "PER"); label tanpa awalan B-/I- dianggap "I" (sama dengan HF).
func tagParts(label string) (bi, tag string) {
	switch {
	case strings.HasPrefix(label, "B-"):
		return "B", label[2:]
	case strings.HasPrefix(label, "I-"):
		return "I", label[2:]
	}
	return "I", label
}

// entityType tipe grup = bagian label setelah "-" pertama (HF: split("-", 1)[-1]).
func entityType(label string) string {
	if _, after, ok := strings.Cut(label, "-"); ok {
		return after
	}
	return label
}

// isSubword meniru HF untuk tokenizer fast ber-continuing_subword_prefix (WordPiece "##"):
// subword bila panjang token (karakter) berbeda dengan panjang teks rujukannya; [UNK] bukan subword.
func isSubword(text string, t TokenTag) bool {
	if t.Token == unkToken {
		return false
	}
	if t.Start < 0 || t.End > len(text) || t.Start > t.End {
		return strings.HasPrefix(t.Token, "##")
	}
	return utf8.RuneCountInString(t.Token) != utf8.RuneCountInString(text[t.Start:t.End])
}

// AggregateFirst mengubah label per token menjadi entitas (HF aggregation_strategy="first"):
//  1. token dikelompokkan per kata (token subword menempel ke kata sebelumnya); label & skor kata =
//     label argmax & skor token pertamanya;
//  2. kata berurutan dengan tipe sama digabung kecuali kata berlabel B-; skor grup = rata-rata skor kata;
//  3. grup bertipe "O" dibuang.
//
// Start/End entitas = awal token pertama s.d. akhir token terakhir (byte), Text = text[Start:End].
func AggregateFirst(text string, toks []TokenTag) []Entity {
	type word struct {
		label      string
		score      float32
		start, end int
	}
	var words []word
	for _, t := range toks {
		if len(words) > 0 && isSubword(text, t) {
			words[len(words)-1].end = t.End
			continue
		}
		words = append(words, word{label: t.Label, score: t.Score, start: t.Start, end: t.End})
	}
	var out []Entity
	var grp []word
	flush := func() {
		if len(grp) == 0 {
			return
		}
		typ := entityType(grp[0].label)
		if typ != "O" {
			var sum float32
			for _, w := range grp {
				sum += w.score
			}
			s, e := snapRunes(text, grp[0].start, grp[len(grp)-1].end)
			ent := Entity{Type: typ, Start: s, End: e, Score: sum / float32(len(grp))}
			if s >= 0 && e <= len(text) && s <= e {
				ent.Text = text[s:e]
			}
			out = append(out, ent)
		}
		grp = grp[:0]
	}
	for _, w := range words {
		if len(grp) > 0 {
			bi, tag := tagParts(w.label)
			_, lastTag := tagParts(grp[len(grp)-1].label)
			if tag != lastTag || bi == "B" {
				flush()
			}
		}
		grp = append(grp, w)
	}
	flush()
	return out
}

// snapRunes melebarkan rentang byte [s, e) ke batas rune terdekat: offset tokenizer bisa jatuh di
// tengah karakter multibyte (mis. NBSP U+00A0 = C2 A0 yang dinormalisasi tokenizer), dan text[s:e]
// yang terpotong menghasilkan UTF-8 tidak valid yang ditolak Postgres (uji terima M3).
func snapRunes(text string, s, e int) (int, int) {
	if s < 0 || e > len(text) || s > e {
		return s, e
	}
	for s > 0 && s < len(text) && !utf8.RuneStart(text[s]) {
		s--
	}
	for e < len(text) && e > 0 && !utf8.RuneStart(text[e]) {
		e++
	}
	return s, e
}

// Chunk satu potongan teks beserta offset byte-nya di teks asal.
type Chunk struct {
	Text string
	Off  int
}

// SplitChunks memotong text menjadi potongan ≤ maxBytes byte (paling banyak maxChunks), memilih batas
// terbaik di bagian akhir jendela: baris baru, lalu akhir kalimat (". ", "! ", "? "), lalu spasi, lalu
// batas rune. Spasi di tepi potongan dibuang tetapi offset tetap menunjuk ke teks asal.
func SplitChunks(text string, maxBytes, maxChunks int) []Chunk {
	if maxBytes <= 0 {
		maxBytes = NERChunkBytes
	}
	var out []Chunk
	off := 0
	for off < len(text) && (maxChunks <= 0 || len(out) < maxChunks) {
		// lewati spasi di awal
		for off < len(text) {
			r, n := utf8.DecodeRuneInString(text[off:])
			if !unicode.IsSpace(r) {
				break
			}
			off += n
		}
		if off >= len(text) {
			break
		}
		end := len(text)
		if end-off > maxBytes {
			end = cutPoint(text, off, off+maxBytes)
		}
		piece := strings.TrimRightFunc(text[off:end], unicode.IsSpace)
		if piece != "" {
			out = append(out, Chunk{Text: piece, Off: off})
		}
		off = end
	}
	return out
}

// cutPoint memilih titik potong dalam (off, limit]: batas alami di paruh kedua jendela bila ada.
func cutPoint(text string, off, limit int) int {
	for limit > off && limit < len(text) && !utf8.RuneStart(text[limit]) {
		limit--
	}
	win := text[off:limit]
	minPos := len(win) / 2
	if i := strings.LastIndexByte(win, '\n'); i >= minPos {
		return off + i + 1
	}
	best := -1
	for _, sep := range []string{". ", "! ", "? ", "; "} {
		if i := strings.LastIndex(win, sep); i >= minPos && i+1 > best {
			best = i + 1
		}
	}
	if best > 0 {
		return off + best
	}
	if i := strings.LastIndexByte(win, ' '); i >= minPos {
		return off + i + 1
	}
	if limit <= off { // satu rune lebih besar dari jendela (mustahil untuk maxBytes ≥ 4)
		_, n := utf8.DecodeRuneInString(text[off:])
		return off + n
	}
	return limit
}

// NERTagBatch jumlah potongan maksimal per panggilan TagTokens (= batch bench M3, 32 × 512 token
// BERT-base ≈ ratusan MB aktivasi, sesuai OPINI_GPU_NEED_NER_BATCH_MB 600).
var NERTagBatch = 32

// ExtractEntities memotong setiap teks (SplitChunks), menjalankan potongan per sub-batch ≤ NERTagBatch
// lewat TagTokens, mengagregasi per potongan, lalu menggeser offset ke teks asal. Hanya tipe NamedEntityTypes
// yang dikembalikan bila namedOnly. Urutan keluaran = urutan input.
func ExtractEntities(tt TokenTagger, texts []string, maxBytes, maxChunks int, namedOnly bool) ([][]Entity, error) {
	if tt == nil {
		return nil, errors.New("nlp: TokenTagger nil")
	}
	out := make([][]Entity, len(texts))
	var in []string
	var owner []int
	var offs []int
	for i, t := range texts {
		for _, c := range SplitChunks(t, maxBytes, maxChunks) {
			in = append(in, c.Text)
			owner = append(owner, i)
			offs = append(offs, c.Off)
		}
	}
	if len(in) == 0 {
		return out, nil
	}
	// Sub-batch ≤ NERTagBatch potongan per panggilan: satu job (128 post × ≤ 8 potongan = 1.024 urutan
	// hingga 512 token) dalam SATU RunPipeline akan butuh tensor atensi belasan GB (OOM CUDA, §2.3).
	var tags [][]TokenTag
	for i := 0; i < len(in); i += NERTagBatch {
		part := in[i:min(i+NERTagBatch, len(in))]
		tg, err := tt.TagTokens(part)
		if err != nil {
			return nil, err
		}
		if len(tg) != len(part) {
			return nil, fmt.Errorf("nlp: keluaran NER %d != potongan %d", len(tg), len(part))
		}
		tags = append(tags, tg...)
	}
	for k, tk := range tags {
		for _, e := range AggregateFirst(in[k], tk) {
			if namedOnly && !IsNamedEntityType(e.Type) {
				continue
			}
			e.Start += offs[k]
			e.End += offs[k]
			out[owner[k]] = append(out[owner[k]], e)
		}
	}
	return out, nil
}

// gelar sapaan/jabatan yang dibuang dari awal nama orang saat normalisasi ("Pak Jokowi" = "Jokowi").
var gelarPER = []string{
	"bapak", "pak", "ibu", "bu", "bung", "mas", "mbak", "kak", "bang", "saudara", "sdr", "presiden",
	"wapres", "menteri", "gubernur", "bupati", "walikota", "wali kota", "jenderal", "jend", "kapolri",
	"ketua", "dr", "drs", "prof", "ir", "h", "hj", "kh", "habib", "ustaz", "ustadz", "tuan", "nyonya",
}

// lipatAksen memetakan huruf Latin beraksen umum ke huruf dasar (tanpa x/text).
var lipatAksen = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ñ", "n", "ç", "c", "ý", "y", "ÿ", "y",
)

// NormalizeEntity menghasilkan kunci normal nama entitas untuk penggabungan di chart:
// huruf kecil, aksen dilipat, tanda kutip/tanda baca di tepi dan '@'/'#' dibuang, titik di dalam
// singkatan dihapus ("K.P.K." → "kpk"), tanda hubung/garis bawah menjadi spasi, spasi dirapikan,
// akhiran klitik "-nya" dibuang, dan untuk PER gelar/sapaan di awal dibuang. Hasil "" = tidak layak
// (terlalu pendek, > 100 karakter, atau hanya angka/tanda baca).
func NormalizeEntity(typ, text string) string {
	s := strings.ToLower(strings.TrimSpace(text))
	s = lipatAksen.Replace(s)
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '.' || r == '\'' || r == '’' || r == '`':
			return -1
		case r == '-' || r == '_' || r == '/' || unicode.IsSpace(r):
			return ' '
		case unicode.IsLetter(r) || unicode.IsNumber(r) || r == '&':
			return r
		}
		return ' '
	}, s)
	words := strings.Fields(s)
	if n := len(words); n > 0 && n <= 6 {
		// klitik "-nya" pada kata terakhir ("jokowinya"): hanya bila sisa kata ≥ 4 huruf
		if w := words[n-1]; strings.HasSuffix(w, "nya") && utf8.RuneCountInString(w) >= 7 {
			words[n-1] = strings.TrimSuffix(w, "nya")
		}
	}
	if typ == "PER" {
		for len(words) > 1 {
			if slices.Contains(gelarPER, words[0]) {
				words = words[1:]
				continue
			}
			if len(words) > 2 && slices.Contains(gelarPER, words[0]+" "+words[1]) {
				words = words[2:]
				continue
			}
			break
		}
	}
	s = strings.Join(words, " ")
	n := utf8.RuneCountInString(s)
	if n < 2 || n > 100 {
		return ""
	}
	hasLetter := false
	for _, r := range s {
		if unicode.IsLetter(r) {
			hasLetter = true
			break
		}
	}
	if !hasLetter {
		return ""
	}
	return s
}

// RuneOffsets mengubah offset byte (start, end) di s menjadi offset karakter (rune).
func RuneOffsets(s string, start, end int) (int, int) {
	start = max(0, min(start, len(s)))
	end = max(start, min(end, len(s)))
	rs := utf8.RuneCountInString(s[:start])
	return rs, rs + utf8.RuneCountInString(s[start:end])
}

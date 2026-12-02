package nlp

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// tok membuat TokenTag dengan rentang = kemunculan pertama sub di text mulai dari *pos.
func tok(t *testing.T, text string, pos *int, token, sub, label string, score float32) TokenTag {
	t.Helper()
	i := strings.Index(text[*pos:], sub)
	if i < 0 {
		t.Fatalf("%q tidak ada setelah %d", sub, *pos)
	}
	s := *pos + i
	*pos = s + len(sub)
	return TokenTag{Token: token, Label: label, Score: score, Start: s, End: s + len(sub)}
}

func TestAggregateFirst(t *testing.T) {
	text := "Presiden Joko Widodo ke Subang, Jawa Barat. KPK KPU [x] Éva"
	p := 0
	toks := []TokenTag{
		tok(t, text, &p, "presiden", "Presiden", "O", 0.99),
		tok(t, text, &p, "joko", "Joko", "B-PER", 0.9),
		tok(t, text, &p, "widodo", "Widodo", "I-PER", 0.8),
		tok(t, text, &p, "ke", "ke", "O", 0.99),
		tok(t, text, &p, "sub", "Sub", "B-GPE", 0.7),
		tok(t, text, &p, "##ang", "ang", "O", 0.6), // subword berlabel O: ikut kata "Subang"
		tok(t, text, &p, ",", ",", "O", 0.99),
		tok(t, text, &p, "jawa", "Jawa", "B-GPE", 0.95),
		tok(t, text, &p, "barat", "Barat", "I-GPE", 0.85),
		tok(t, text, &p, ".", ".", "O", 0.99),
		tok(t, text, &p, "kpk", "KPK", "B-NOR", 0.9),
		tok(t, text, &p, "kpu", "KPU", "B-NOR", 0.8), // B- berturut-turut: dua entitas
		tok(t, text, &p, "[", "[", "O", 0.9),
		tok(t, text, &p, "[UNK]", "x", "I-ORG", 0.5), // [UNK] bukan subword; I- setelah O = entitas baru
		tok(t, text, &p, "]", "]", "O", 0.9),
		tok(t, text, &p, "eva", "Éva", "B-PER", 0.7), // panjang karakter sama → bukan subword
	}
	got := AggregateFirst(text, toks)
	want := []Entity{
		{Type: "PER", Text: "Joko Widodo", Score: 0.85},
		{Type: "GPE", Text: "Subang", Score: 0.7},
		{Type: "GPE", Text: "Jawa Barat", Score: 0.9},
		{Type: "NOR", Text: "KPK", Score: 0.9},
		{Type: "NOR", Text: "KPU", Score: 0.8},
		{Type: "ORG", Text: "x", Score: 0.5},
		{Type: "PER", Text: "Éva", Score: 0.7},
	}
	if len(got) != len(want) {
		t.Fatalf("dapat %d entitas %+v, ingin %d", len(got), got, len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.Type != w.Type || g.Text != w.Text || math.Abs(float64(g.Score-w.Score)) > 1e-6 {
			t.Errorf("#%d dapat %+v, ingin %+v", i, g, w)
		}
		if text[g.Start:g.End] != g.Text {
			t.Errorf("#%d rentang %d:%d != %q", i, g.Start, g.End, g.Text)
		}
	}
}

func TestAggregateFirstSubwordLabelDiabaikan(t *testing.T) {
	// strategi first: label kata = label token PERTAMA walau subword berlabel lain
	text := "Tokopedia"
	toks := []TokenTag{
		{Token: "toko", Label: "O", Score: 0.6, Start: 0, End: 4},
		{Token: "##pedia", Label: "B-ORG", Score: 0.9, Start: 4, End: 9},
	}
	if got := AggregateFirst(text, toks); len(got) != 0 {
		t.Fatalf("kata berlabel O (token pertama) harus dibuang: %+v", got)
	}
	toks[0].Label = "B-ORG"
	got := AggregateFirst(text, toks)
	if len(got) != 1 || got[0].Text != "Tokopedia" || got[0].Score != 0.6 {
		t.Fatalf("dapat %+v", got)
	}
	if AggregateFirst("", nil) != nil {
		t.Fatal("input kosong harus nil")
	}
}

func TestSplitChunks(t *testing.T) {
	if got := SplitChunks("  pendek  ", 100, 4); len(got) != 1 || got[0].Text != "pendek" || got[0].Off != 2 {
		t.Fatalf("pendek: %+v", got)
	}
	if got := SplitChunks("   ", 100, 4); len(got) != 0 {
		t.Fatalf("spasi saja: %+v", got)
	}
	s := strings.Repeat("Kalimat pertama yang cukup panjang. ", 10) + strings.Repeat("é", 300)
	chunks := SplitChunks(s, 100, 0)
	for i, c := range chunks {
		if len(c.Text) > 100 {
			t.Fatalf("potongan %d %d byte > 100", i, len(c.Text))
		}
		if !utf8.ValidString(c.Text) {
			t.Fatalf("potongan %d memecah rune", i)
		}
		if s[c.Off:c.Off+len(c.Text)] != c.Text {
			t.Fatalf("offset potongan %d salah", i)
		}
		if c.Text != strings.TrimFunc(c.Text, unicode.IsSpace) {
			t.Fatalf("potongan %d bertepi spasi: %q", i, c.Text)
		}
	}
	// batas kalimat dipilih bila ada di paruh kedua jendela
	if !strings.HasSuffix(chunks[0].Text, ".") {
		t.Fatalf("potongan pertama tidak berakhir di batas kalimat: %q", chunks[0].Text)
	}
	// semua isi non-spasi tercakup
	var total int
	for _, c := range chunks {
		total += len(strings.Join(strings.Fields(c.Text), ""))
	}
	if want := len(strings.Join(strings.Fields(s), "")); total != want {
		t.Fatalf("isi tercakup %d byte, ingin %d", total, want)
	}
	if got := SplitChunks(s, 100, 3); len(got) != 3 {
		t.Fatalf("maxChunks 3: %d potongan", len(got))
	}
}

// fakeTagger memberi B-PER pada kata berhuruf besar, B-DAT pada "Senin", O selain itu; spasi = batas token.
type fakeTagger struct {
	calls [][]string
	err   error
}

func (f *fakeTagger) TagTokens(texts []string) ([][]TokenTag, error) {
	f.calls = append(f.calls, texts)
	if f.err != nil {
		return nil, f.err
	}
	out := make([][]TokenTag, len(texts))
	for i, t := range texts {
		off := 0
		for _, w := range strings.Fields(t) {
			s := off + strings.Index(t[off:], w)
			off = s + len(w)
			l := "O"
			r, _ := utf8.DecodeRuneInString(w)
			switch {
			case w == "Senin":
				l = "B-DAT"
			case unicode.IsUpper(r):
				l = "B-PER"
			}
			out[i] = append(out[i], TokenTag{Token: strings.ToLower(w), Label: l, Score: 0.9, Start: s, End: off})
		}
	}
	return out, nil
}

func (f *fakeTagger) Close() error { return nil }

// Satu job (banyak post × banyak potongan) tidak boleh dikirim dalam satu RunPipeline: sub-batch
// ≤ NERTagBatch, urutan & offset tetap benar.
func TestExtractEntitiesSubBatch(t *testing.T) {
	old := NERTagBatch
	NERTagBatch = 4
	defer func() { NERTagBatch = old }()
	var texts []string
	for i := 0; i < 5; i++ {
		// tiap teks 3 potongan (maxBytes 30) → 15 potongan → 4 panggilan (4,4,4,3)
		texts = append(texts, strings.Repeat("kata biasa di sini. ", 3)+"lalu Budi datang")
	}
	ft := &fakeTagger{}
	got, err := ExtractEntities(ft, texts, 30, 10, true)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, c := range ft.calls {
		if len(c) > NERTagBatch {
			t.Fatalf("panggilan TagTokens %d potongan > %d", len(c), NERTagBatch)
		}
		total += len(c)
	}
	if len(ft.calls) < 2 || total < 10 {
		t.Fatalf("harus dipecah ke beberapa panggilan: %d panggilan, %d potongan", len(ft.calls), total)
	}
	for i, es := range got {
		if len(es) != 1 || es[0].Text != "Budi" || texts[i][es[0].Start:es[0].End] != "Budi" {
			t.Fatalf("teks %d: %+v", i, es)
		}
	}
}

func TestExtractEntities(t *testing.T) {
	long := strings.Repeat("kata biasa di sini. ", 8) + "lalu Budi datang Senin"
	texts := []string{"Ani bertemu Senin", "", long}
	ft := &fakeTagger{}
	got, err := ExtractEntities(ft, texts, 60, 10, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(ft.calls) != 1 {
		t.Fatalf("semua potongan harus satu panggilan, dapat %d", len(ft.calls))
	}
	if len(got) != 3 || len(got[0]) != 1 || got[0][0].Text != "Ani" || len(got[1]) != 0 {
		t.Fatalf("dapat %+v", got)
	}
	if len(got[2]) != 1 || got[2][0].Text != "Budi" || long[got[2][0].Start:got[2][0].End] != "Budi" {
		t.Fatalf("offset entitas di potongan berikutnya tidak digeser: %+v", got[2])
	}
	all, _ := ExtractEntities(&fakeTagger{}, texts[:1], 60, 10, false)
	if len(all[0]) != 2 || all[0][1].Type != "DAT" {
		t.Fatalf("namedOnly=false harus memuat DAT: %+v", all[0])
	}
	boom := errors.New("boom")
	if _, err := ExtractEntities(&fakeTagger{err: boom}, texts, 60, 10, true); !errors.Is(err, boom) {
		t.Fatalf("galat backend: %v", err)
	}
	if _, err := ExtractEntities(nil, texts, 60, 10, true); err == nil {
		t.Fatal("tagger nil harus galat")
	}
}

func TestNormalizeEntity(t *testing.T) {
	cases := []struct{ typ, in, want string }{
		{"PER", "Joko Widodo", "joko widodo"},
		{"PER", "Pak Jokowi", "jokowi"},
		{"PER", "Presiden  Prabowo", "prabowo"},
		{"PER", "Jenderal Listyo Sigit Prabowo", "listyo sigit prabowo"},
		{"PER", "Dr. H. Anies", "anies"},
		{"PER", "Wali Kota Eri Cahyadi", "eri cahyadi"},
		{"PER", "Pak", "pak"}, // satu kata: gelar tidak dibuang
		{"ORG", "Presiden University", "presiden university"},
		{"NOR", "K.P.K.", "kpk"},
		{"NOR", "\"KPU\"", "kpu"},
		{"GPE", "Jawa-Barat", "jawa barat"},
		{"PER", "@jokowi", "jokowi"},
		{"PER", "Jokowinya", "jokowi"},
		{"GPE", "Kenya", "kenya"},
		{"PER", "José", "jose"},
		{"MON", "12", ""},
		{"PER", "A", ""},
		{"PER", strings.Repeat("a", 101), ""},
	}
	for _, c := range cases {
		if got := NormalizeEntity(c.typ, c.in); got != c.want {
			t.Errorf("NormalizeEntity(%s, %q) = %q, ingin %q", c.typ, c.in, got, c.want)
		}
	}
}

func TestRuneOffsets(t *testing.T) {
	s := "Éva ke Bandung"
	b := strings.Index(s, "Bandung")
	if rs, re := RuneOffsets(s, b, b+len("Bandung")); rs != 7 || re != 14 {
		t.Fatalf("dapat %d:%d", rs, re)
	}
	if rs, re := RuneOffsets(s, -5, 999); rs != 0 || re != utf8.RuneCountInString(s) {
		t.Fatalf("klem: %d:%d", rs, re)
	}
}

func TestNERStub(t *testing.T) {
	if Available {
		t.Skip("build gpu")
	}
	if _, err := NewTokenTagger(context.Background(), Options{}); !errors.Is(err, ErrButuhBuildGPU) {
		t.Fatalf("ingin ErrButuhBuildGPU, dapat %v", err)
	}
	if _, err := TokenIDs("", nil); !errors.Is(err, ErrButuhBuildGPU) {
		t.Fatalf("ingin ErrButuhBuildGPU, dapat %v", err)
	}
	if !IsNamedEntityType("PER") || IsNamedEntityType("DAT") {
		t.Fatal("IsNamedEntityType")
	}
}

// Offset tokenizer di tengah karakter multibyte (NBSP C2 A0 dinormalisasi tokenizer) tidak boleh
// menghasilkan teks entitas UTF-8 tidak valid (uji terima M3: upsert entities SQLSTATE 22021).
func TestAggregateFirstOffsetTengahRune(t *testing.T) {
	text := "Gubernur Pramono Anung"
	s := strings.Index(text, "Pramono")
	toks := []TokenTag{
		// awal entitas jatuh di byte A0 (tengah NBSP)
		{Token: "pramono", Label: "B-PER", Score: 0.9, Start: s - 1, End: s + 7},
		{Token: "anung", Label: "I-PER", Score: 0.8, Start: s + 8, End: len(text)},
	}
	got := AggregateFirst(text, toks)
	if len(got) != 1 || !utf8.ValidString(got[0].Text) || !strings.Contains(got[0].Text, "Pramono Anung") {
		t.Fatalf("entitas %+v", got)
	}
	if text[got[0].Start:got[0].End] != got[0].Text {
		t.Fatalf("rentang %d:%d != %q", got[0].Start, got[0].End, got[0].Text)
	}
	if s2, e2 := snapRunes(text, 9, 9); s2 != 8 || e2 != 10 {
		t.Fatalf("snapRunes(9,9) = %d,%d", s2, e2)
	}
}

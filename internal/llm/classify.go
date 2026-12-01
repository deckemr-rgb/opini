package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Label sentimen yang diizinkan skema.
const (
	SentimenPositif = "positif"
	SentimenNetral  = "netral"
	SentimenNegatif = "negatif"
)

// Batas yang dicek ValidateClassification (skema JSON tidak bisa membatasi jumlah kata).
const (
	MaxAlasanWords = 15
	MaxTopikWords  = 6
)

// Classification adalah hasil klasifikasi satu post.
type Classification struct {
	ID          int    `json:"id"`
	Sentimen    string `json:"sentimen"`
	Topik       string `json:"topik"`
	OpiniPublik bool   `json:"opini_publik"`
	Alasan      string `json:"alasan"`
}

// ClassifySchema mengembalikan JSON schema untuk `format` /api/chat: objek {"hasil":[...]} berisi tepat n item.
func ClassifySchema(n int) json.RawMessage {
	item := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id":           map[string]any{"type": "integer"},
			"sentimen":     map[string]any{"type": "string", "enum": []string{SentimenPositif, SentimenNetral, SentimenNegatif}},
			"topik":        map[string]any{"type": "string"},
			"opini_publik": map[string]any{"type": "boolean"},
			"alasan":       map[string]any{"type": "string"},
		},
		"required": []string{"id", "sentimen", "topik", "opini_publik", "alasan"},
	}
	s := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"hasil": map[string]any{"type": "array", "items": item, "minItems": n, "maxItems": n},
		},
		"required": []string{"hasil"},
	}
	b, _ := json.Marshal(s) // peta literal: tidak mungkin gagal
	return b
}

const systemPrompt = `Kamu adalah pengode analisis opini publik untuk media sosial dan berita berbahasa Indonesia.
Untuk SETIAP post yang diberikan, tentukan:
- "id": nomor post persis seperti di masukan.
- "sentimen": sikap penulis terhadap topiknya: "positif", "netral", atau "negatif".
- "topik": topik singkat 1-4 kata dalam bahasa Indonesia (mis. "harga beras", "layanan BPJS").
- "opini_publik": true bila post menyatakan pendapat/penilaian/keluhan/dukungan tentang isu publik (kebijakan, layanan publik, pejabat, harga, peristiwa); false bila iklan, spam, berita datar tanpa penilaian, atau urusan pribadi.
- "alasan": alasan singkat, paling banyak 15 kata.
Jawab HANYA dengan JSON sesuai skema: {"hasil":[...]} dengan satu item per post, urut sesuai id.`

// BuildMessages menyusun pesan system + user untuk mengklasifikasi posts (id mulai 1).
// Baris baru di dalam post diratakan agar penomoran tetap jelas.
func BuildMessages(posts []string) []Message {
	var b strings.Builder
	fmt.Fprintf(&b, "Klasifikasikan %d post berikut.\n\n", len(posts))
	for i, p := range posts {
		fmt.Fprintf(&b, "[%d] %s\n", i+1, strings.Join(strings.Fields(p), " "))
	}
	return []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: strings.TrimRight(b.String(), "\n")},
	}
}

// ErrJSON menandai keluaran yang bukan JSON sesuai struktur (beda dengan pelanggaran aturan isi).
var ErrJSON = errors.New("keluaran bukan JSON sesuai skema")

// ValidateClassification memeriksa keluaran model untuk n post: JSON ketat (tanpa field asing),
// tepat n item, id 1..n unik, sentimen dalam enum, topik ≤ MaxTopikWords kata, alasan ≤ MaxAlasanWords kata.
// Galat yang membungkus ErrJSON berarti JSON/struktur rusak; selainnya berarti isi melanggar aturan.
func ValidateClassification(content string, n int) ([]Classification, error) {
	type rawItem struct {
		ID          *int    `json:"id"`
		Sentimen    *string `json:"sentimen"`
		Topik       *string `json:"topik"`
		OpiniPublik *bool   `json:"opini_publik"`
		Alasan      *string `json:"alasan"`
	}
	var raw struct {
		Hasil *[]rawItem `json:"hasil"`
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(strings.TrimSpace(content))))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrJSON, err)
	}
	if dec.More() {
		return nil, fmt.Errorf("%w: ada data setelah objek JSON", ErrJSON)
	}
	if raw.Hasil == nil {
		return nil, fmt.Errorf("%w: field hasil tidak ada", ErrJSON)
	}
	items := *raw.Hasil
	out := make([]Classification, 0, len(items))
	for i, it := range items {
		if it.ID == nil || it.Sentimen == nil || it.Topik == nil || it.OpiniPublik == nil || it.Alasan == nil {
			return nil, fmt.Errorf("%w: item ke-%d tidak lengkap", ErrJSON, i+1)
		}
		out = append(out, Classification{ID: *it.ID, Sentimen: *it.Sentimen, Topik: *it.Topik, OpiniPublik: *it.OpiniPublik, Alasan: *it.Alasan})
	}
	if len(out) != n {
		return out, fmt.Errorf("jumlah item %d, seharusnya %d", len(out), n)
	}
	seen := make(map[int]bool, n)
	for _, c := range out {
		if c.ID < 1 || c.ID > n || seen[c.ID] {
			return out, fmt.Errorf("id %d tidak sah/duplikat", c.ID)
		}
		seen[c.ID] = true
		switch c.Sentimen {
		case SentimenPositif, SentimenNetral, SentimenNegatif:
		default:
			return out, fmt.Errorf("id %d: sentimen %q di luar enum", c.ID, c.Sentimen)
		}
		if w := len(strings.Fields(c.Topik)); w == 0 || w > MaxTopikWords {
			return out, fmt.Errorf("id %d: topik %d kata (1-%d)", c.ID, w, MaxTopikWords)
		}
		if w := len(strings.Fields(c.Alasan)); w == 0 || w > MaxAlasanWords {
			return out, fmt.Errorf("id %d: alasan %d kata (1-%d)", c.ID, w, MaxAlasanWords)
		}
	}
	return out, nil
}

package bench

// Cek silang NER Go (hugot/ORT + nlp.AggregateFirst) terhadap referensi Python (transformers pipeline
// token-classification, aggregation_strategy="first"; ml/ner_reference.py). Logika banding di sini
// tanpa hugot sehingga diuji di build biasa; `opini bench ner` (build gpu) yang menjalankannya.

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
)

//go:embed nerref/reference.json
var nerReferenceJSON []byte

// NERRefEntity satu entitas referensi Python. Start/End = offset KARAKTER (rune).
type NERRefEntity struct {
	Type  string  `json:"type"`
	Start int     `json:"start"`
	End   int     `json:"end"`
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

// NERRefCase satu kalimat referensi.
type NERRefCase struct {
	Text     string         `json:"text"`
	InputIDs []int          `json:"input_ids"`
	Entities []NERRefEntity `json:"entities"`
}

// NERReference isi reference.json.
type NERReference struct {
	Model       string       `json:"model"`
	Revision    string       `json:"revision"`
	Aggregation string       `json:"aggregation"`
	Cases       []NERRefCase `json:"cases"`
}

// LoadNERReference membaca referensi (raw kosong = referensi tersemat).
func LoadNERReference(raw []byte) (NERReference, error) {
	if len(raw) == 0 {
		raw = nerReferenceJSON
	}
	var r NERReference
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, fmt.Errorf("bench: baca referensi NER: %w", err)
	}
	if len(r.Cases) == 0 {
		return r, errors.New("bench: referensi NER tanpa kalimat")
	}
	return r, nil
}

// NERCaseResult keluaran Go untuk satu kalimat. Offset entitas = KARAKTER (sudah dikonversi).
type NERCaseResult struct {
	InputIDs []int
	Entities []NERRefEntity
}

// NERCheck hasil cek silang.
type NERCheck struct {
	Cases          int      `json:"cases"`
	IDsMatch       int      `json:"ids_match"`
	EntitiesRef    int      `json:"entities_ref"`
	EntitiesGo     int      `json:"entities_go"`
	EntitiesMatch  int      `json:"entities_match"` // tipe + rentang sama persis
	MaxScoreDiff   float64  `json:"max_score_diff"`
	Mismatches     []string `json:"mismatches,omitempty"`
	Pass           bool     `json:"pass"`
	ScoreTolerance float64  `json:"score_tolerance"`
}

// CompareNER membandingkan hasil Go dengan referensi. Lulus bila semua id token sama, himpunan
// entitas (tipe, start, end) sama persis, dan selisih skor ≤ tol. inputIDs nil untuk suatu kalimat =
// id token tidak dicek (mis. tokenizer tidak tersedia) dan dihitung tidak cocok.
func CompareNER(ref NERReference, got []NERCaseResult, tol float64) (NERCheck, error) {
	if len(got) != len(ref.Cases) {
		return NERCheck{}, fmt.Errorf("bench: hasil NER %d kalimat, referensi %d", len(got), len(ref.Cases))
	}
	c := NERCheck{Cases: len(ref.Cases), ScoreTolerance: tol}
	key := func(e NERRefEntity) string { return fmt.Sprintf("%s[%d:%d]", e.Type, e.Start, e.End) }
	for i, rc := range ref.Cases {
		g := got[i]
		if slices.Equal(g.InputIDs, rc.InputIDs) {
			c.IDsMatch++
		} else {
			c.Mismatches = append(c.Mismatches, fmt.Sprintf("#%d id token berbeda: go=%v py=%v", i, g.InputIDs, rc.InputIDs))
		}
		c.EntitiesRef += len(rc.Entities)
		c.EntitiesGo += len(g.Entities)
		gm := map[string]NERRefEntity{}
		for _, e := range g.Entities {
			gm[key(e)] = e
		}
		for _, re := range rc.Entities {
			ge, ok := gm[key(re)]
			if !ok {
				c.Mismatches = append(c.Mismatches, fmt.Sprintf("#%d entitas Python %s %q tidak ada di Go", i, key(re), re.Text))
				continue
			}
			delete(gm, key(re))
			c.EntitiesMatch++
			if d := math.Abs(ge.Score - re.Score); d > c.MaxScoreDiff {
				c.MaxScoreDiff = d
			}
		}
		for k, e := range gm {
			c.Mismatches = append(c.Mismatches, fmt.Sprintf("#%d entitas Go %s %q tidak ada di Python", i, k, e.Text))
		}
	}
	c.MaxScoreDiff = math.Round(c.MaxScoreDiff*1e6) / 1e6
	c.Pass = c.IDsMatch == c.Cases && c.EntitiesMatch == c.EntitiesRef && c.EntitiesGo == c.EntitiesRef &&
		c.MaxScoreDiff <= tol
	return c, nil
}

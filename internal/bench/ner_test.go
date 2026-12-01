package bench

import (
	"strings"
	"testing"
)

func TestNERReferenceTersemat(t *testing.T) {
	r, err := LoadNERReference(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Cases) != 20 {
		t.Fatalf("referensi %d kalimat, ingin 20", len(r.Cases))
	}
	if r.Aggregation != "first" || r.Revision == "" {
		t.Fatalf("metadata referensi: %+v", r.Aggregation)
	}
	for i, c := range r.Cases {
		rs := []rune(c.Text)
		for _, e := range c.Entities {
			if e.Start < 0 || e.End > len(rs) || string(rs[e.Start:e.End]) != e.Text {
				t.Fatalf("#%d rentang karakter %d:%d tidak menunjuk %q", i, e.Start, e.End, e.Text)
			}
		}
		if len(c.InputIDs) < 3 || c.InputIDs[0] != 3 || c.InputIDs[len(c.InputIDs)-1] != 1 {
			t.Fatalf("#%d input_ids tidak diawali [CLS]=3 / diakhiri [SEP]=1: %v", i, c.InputIDs)
		}
	}
}

func refToResults(r NERReference) []NERCaseResult {
	out := make([]NERCaseResult, len(r.Cases))
	for i, c := range r.Cases {
		out[i] = NERCaseResult{InputIDs: append([]int(nil), c.InputIDs...), Entities: append([]NERRefEntity(nil), c.Entities...)}
	}
	return out
}

func TestCompareNER(t *testing.T) {
	r, err := LoadNERReference(nil)
	if err != nil {
		t.Fatal(err)
	}
	got := refToResults(r)
	c, err := CompareNER(r, got, 1e-3)
	if err != nil || !c.Pass || c.EntitiesMatch != c.EntitiesRef {
		t.Fatalf("identik harus lulus: %+v %v", c, err)
	}

	// skor bergeser sedikit: masih lulus; bergeser besar: gagal
	got[0].Entities[0].Score += 5e-4
	if c, _ := CompareNER(r, got, 1e-3); !c.Pass {
		t.Fatalf("selisih 5e-4 harus lulus: %+v", c)
	}
	got[0].Entities[0].Score += 1e-2
	if c, _ := CompareNER(r, got, 1e-3); c.Pass {
		t.Fatal("selisih skor 1e-2 harus gagal")
	}

	got = refToResults(r)
	got[1].Entities[0].End++ // rentang berbeda
	c, _ = CompareNER(r, got, 1e-3)
	if c.Pass || len(c.Mismatches) != 2 {
		t.Fatalf("rentang berbeda harus gagal dengan 2 catatan: %+v", c.Mismatches)
	}

	got = refToResults(r)
	got[2].InputIDs[1]++
	c, _ = CompareNER(r, got, 1e-3)
	if c.Pass || c.IDsMatch != len(r.Cases)-1 || !strings.Contains(c.Mismatches[0], "id token") {
		t.Fatalf("id token berbeda harus gagal: %+v", c)
	}

	got = refToResults(r)
	got[3].Entities = append(got[3].Entities, NERRefEntity{Type: "PER", Start: 0, End: 2, Text: "An"})
	if c, _ := CompareNER(r, got, 1e-3); c.Pass {
		t.Fatal("entitas tambahan di Go harus gagal")
	}
	if _, err := CompareNER(r, got[:3], 1e-3); err == nil {
		t.Fatal("jumlah kalimat berbeda harus galat")
	}
}

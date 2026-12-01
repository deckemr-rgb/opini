package llm

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestBuildMessages(t *testing.T) {
	msgs := BuildMessages([]string{"Harga beras naik\nlagi", "  KRL   nyaman  "})
	if len(msgs) != 2 || msgs[0].Role != "system" || msgs[1].Role != "user" {
		t.Fatalf("struktur pesan salah: %+v", msgs)
	}
	for _, w := range []string{"positif", "netral", "negatif", "opini_publik", "15 kata", `{"hasil":[...]}`} {
		if !strings.Contains(msgs[0].Content, w) {
			t.Errorf("prompt system tidak menyebut %q", w)
		}
	}
	want := "Klasifikasikan 2 post berikut.\n\n[1] Harga beras naik lagi\n[2] KRL nyaman"
	if msgs[1].Content != want {
		t.Errorf("pesan user:\n%q\nmau\n%q", msgs[1].Content, want)
	}
}

func TestClassifySchema(t *testing.T) {
	var s struct {
		Type       string
		Required   []string
		Properties struct {
			Hasil struct {
				Type     string
				MinItems int
				MaxItems int
				Items    struct {
					Required   []string
					Properties map[string]struct {
						Type string
						Enum []string
					}
				}
			} `json:"hasil"`
		}
	}
	if err := json.Unmarshal(ClassifySchema(7), &s); err != nil {
		t.Fatal(err)
	}
	h := s.Properties.Hasil
	if s.Type != "object" || h.Type != "array" || h.MinItems != 7 || h.MaxItems != 7 {
		t.Fatalf("skema: %+v", s)
	}
	if len(h.Items.Required) != 5 {
		t.Errorf("required item: %v", h.Items.Required)
	}
	if e := h.Items.Properties["sentimen"].Enum; strings.Join(e, ",") != "positif,netral,negatif" {
		t.Errorf("enum sentimen: %v", e)
	}
	if h.Items.Properties["opini_publik"].Type != "boolean" {
		t.Errorf("opini_publik bukan boolean")
	}
}

func item(id int, sent, topik, alasan string) string {
	b, _ := json.Marshal(map[string]any{"id": id, "sentimen": sent, "topik": topik, "opini_publik": true, "alasan": alasan})
	return string(b)
}

func TestValidateClassification(t *testing.T) {
	ok := `{"hasil":[` + item(1, "negatif", "harga beras", "penulis mengeluh harga mahal") + "," +
		item(2, "positif", "KRL", "memuji tambahan rangkaian") + `]}`
	got, err := ValidateClassification("\n "+ok+"\n", 2)
	if err != nil || len(got) != 2 || got[0].Sentimen != "negatif" || !got[1].OpiniPublik {
		t.Fatalf("valid ditolak: %v %+v", err, got)
	}

	long := strings.Repeat("kata ", 16)
	cases := []struct {
		name    string
		in      string
		n       int
		jsonErr bool
	}{
		{"bukan json", "Berikut hasilnya: ...", 2, true},
		{"json terpotong", `{"hasil":[` + item(1, "netral", "x", "y"), 1, true},
		{"field asing", `{"hasil":[],"catatan":"x"}`, 0, true},
		{"hasil hilang", `{}`, 1, true},
		{"item tidak lengkap", `{"hasil":[{"id":1,"sentimen":"netral","topik":"x","alasan":"y"}]}`, 1, true},
		{"data sisa", ok + ` {}`, 2, true},
		{"jumlah kurang", `{"hasil":[` + item(1, "netral", "x", "y") + `]}`, 2, false},
		{"id duplikat", `{"hasil":[` + item(1, "netral", "x", "y") + "," + item(1, "netral", "x", "y") + `]}`, 2, false},
		{"id di luar rentang", `{"hasil":[` + item(3, "netral", "x", "y") + `]}`, 1, false},
		{"enum salah", `{"hasil":[` + item(1, "campuran", "x", "y") + `]}`, 1, false},
		{"alasan 16 kata", `{"hasil":[` + item(1, "netral", "x", long) + `]}`, 1, false},
		{"alasan kosong", `{"hasil":[` + item(1, "netral", "x", " ") + `]}`, 1, false},
		{"topik terlalu panjang", `{"hasil":[` + item(1, "netral", "a b c d e f g", "y") + `]}`, 1, false},
	}
	for _, c := range cases {
		_, err := ValidateClassification(c.in, c.n)
		if err == nil {
			t.Errorf("%s: seharusnya ditolak", c.name)
			continue
		}
		if errors.Is(err, ErrJSON) != c.jsonErr {
			t.Errorf("%s: ErrJSON=%v, mau %v (%v)", c.name, errors.Is(err, ErrJSON), c.jsonErr, err)
		}
	}
	// tepat 15 kata masih sah
	if _, err := ValidateClassification(`{"hasil":[`+item(1, "netral", "x", strings.Repeat("kata ", 15))+`]}`, 1); err != nil {
		t.Errorf("15 kata ditolak: %v", err)
	}
}

func TestGPUPercent(t *testing.T) {
	if p := (RunningModel{Size: 200, SizeVRAM: 200}).GPUPercent(); p != 100 {
		t.Errorf("100%% GPU: %v", p)
	}
	if p := (RunningModel{Size: 200, SizeVRAM: 150}).GPUPercent(); p != 75 {
		t.Errorf("75%% GPU: %v", p)
	}
	if p := (RunningModel{}).GPUPercent(); p != 0 {
		t.Errorf("ukuran 0: %v", p)
	}
}

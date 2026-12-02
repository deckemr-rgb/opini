package brief

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGroundingRules(t *testing.T) {
	text := "Penduduk meminta jalan diperbaiki."
	if e := CheckText(Candidate{"Jalan perlu diperbaiki.", text}, text); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []Candidate{{"Ada 8 laporan.", text}, {"Jalan perlu diperbaiki.", "Penduduk meminta perbaikan."}, {"", "Penduduk"}} {
		if e := CheckText(bad, text); e == nil {
			t.Errorf("klaim lolos: %+v", bad)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/generate" || r.Method != "POST" {
			t.Error("permintaan Ollama salah")
		}
		var req map[string]any
		if e := json.NewDecoder(r.Body).Decode(&req); e != nil {
			t.Error(e)
		}
		if !strings.Contains(req["prompt"].(string), "verbatim") && !strings.Contains(req["prompt"].(string), "disalin persis") {
			t.Error("instruksi grounding hilang")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"done": true, "response": "{\"claim\":\"Jalan perlu diperbaiki.\",\"quote\":\"Penduduk meminta jalan diperbaiki.\"}"})
	}))
	defer srv.Close()
	c, e := Generate(context.Background(), srv.URL, "uji", text, "")
	if e != nil || CheckText(c, text) != nil {
		t.Fatalf("keluaran: %+v %v", c, e)
	}
}
func TestDocumentCitations(t *testing.T) {
	d := Document{ID: 3, Snapshot: 2, Status: "final", Lines: []Line{{Seq: 1, Section: "Peta klaim", Tag: "p", Ref: "4", Claim: "Teks {< x >}", Quote: "Kutipan.", Attempts: 2, Checked: Yes(true)}}}
	md := renderText(d)
	for _, part := range []string{"(#ev-1)", "{#ev-1}", "1 dari 2 percobaan (50.0%)"} {
		if !strings.Contains(md, part) {
			t.Errorf("tidak memuat %s", part)
		}
	}
	if strings.Contains(md, "{< x >}") {
		t.Error("sintaks Quarto dari teks masuk tanpa escape")
	}
}

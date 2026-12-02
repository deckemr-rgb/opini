package brief

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/testpg"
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

func TestLegacyPolicyCitationExports(t *testing.T) {
	l := Line{Tag: "d", Claim: "Surat kepada kontak@contoh.id", Detail: "https://example.org/dok?x=kontak%40contoh.id"}
	got := publicLine(l)
	if got.Detail != "" || strings.Contains(got.Claim, "kontak") {
		t.Fatal("sitasi lama mengandung PII")
	}
	result := renderText(Document{Lines: []Line{l}})
	if strings.Contains(result, "kontak") || !strings.Contains(result, "Metrik validasi tidak tersedia") {
		t.Fatal("render bocor atau metrik lama tidak ditandai")
	}
}

func TestValidationFromFrozenManifest(t *testing.T) {
	ctx := context.Background()
	p, err := pgxpool.New(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	_, err = p.Exec(ctx, `INSERT INTO surveys(id,title) VALUES(1,'Uji');
INSERT INTO snapshots(id,survey_id,filter_spec,codebook_versi,post_count,manifest_sha256) VALUES(1,1,'{"gate":"terbit","validation_alpha":0.85,"validation_f1":0.92}','uji',0,'fixture'),(2,1,'{"gate":"terbit"}','uji',0,'lama');
INSERT INTO briefs(id,snapshot_id,method) VALUES(1,1,'{"Alpha":0.1,"F1":0.1}'),(2,2,'{"Alpha":0.1,"F1":0.1}')`)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := Load(ctx, p, 1)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Method.Alpha == nil || latest.Method.F1 == nil || *latest.Method.Alpha != 0.85 || *latest.Method.F1 != 0.92 {
		t.Fatal("metrik dibaca dari brief lama")
	}
	old, err := Load(ctx, p, 2)
	if err != nil {
		t.Fatal(err)
	}
	if old.Method.Alpha != nil || old.Method.F1 != nil {
		t.Fatal("snapshot lama menampilkan metrik hidup")
	}
}

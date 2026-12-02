package ekspor

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/xml"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/snapshot"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
	parquet "github.com/parquet-go/parquet-go"
	"github.com/xuri/excelize/v2"
)

// Use the real worker; it reads back both statistical files and verifies
// every cell plus the sentiment and withdrawal value labels before success.
func TestPaketSnapshotRoundtrip(t *testing.T) {
	if _, err := exec.LookPath("uv"); err != nil {
		t.Skip("uv diperlukan untuk SPSS/Stata")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(ctx, `INSERT INTO surveys (id,title) VALUES (11,'Survei uji');
 INSERT INTO posts(post_pk,platform,native_id,source_url,url_public,text,lang) VALUES
 (9007199254740993,'news','1','https://private.example/identitas','https://example.org/article','=Rumus anggota uji@example.org','id'),
 (9007199254740994,'x','2','https://private.example/identitas','https://example.org/2','teks dicabut','id');
 INSERT INTO survey_posts (survey_id,post_pk) SELECT 11, post_pk FROM posts;
 INSERT INTO labels(post_pk,task,label,model_id,model_version) SELECT post_pk,'sentiment','positive','m','1' FROM posts;`)
	if err != nil {
		t.Fatal(err)
	}
	m, err := snapshot.Create(ctx, db, 11)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "UPDATE posts SET availability='deleted' WHERE native_id='2'"); err != nil {
		t.Fatal(err)
	}
	script, _ := filepath.Abs("../../workers/readstat/export.py")
	path, clean, err := Bundle(ctx, db, m.ID, t.TempDir(), script)
	if err != nil {
		t.Fatal(err)
	}
	defer clean()
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	files := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = data
	}
	for _, name := range []string{"data.csv", "data.parquet", "data.sav", "data.dta", "nvivo.xlsx", "jaringan.gexf", "manifest.json", "kamus-data.md", "kodebuku.md", "metodologi.md"} {
		if len(files[name]) == 0 {
			t.Fatal(name)
		}
	}
	if len(files) != 10 {
		t.Fatalf("arsip memuat %d berkas", len(files))
	}
	recs, err := csv.NewReader(bytes.NewReader(files["data.csv"])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || !strings.HasPrefix(recs[1][4], "'=") || strings.Contains(recs[1][4], "uji@example.org") || recs[2][4] != "" || recs[2][5] != "" || recs[2][9] != "1" {
		t.Fatal(recs)
	}
	pq := files["data.parquet"]
	ps, err := parquet.Read[record](bytes.NewReader(pq), int64(len(pq)))
	if err != nil || len(ps) != 2 || ps[0].ID != "9007199254740993" || ps[0].Sentiment != 3 || ps[1].Text != "" {
		t.Fatalf("parquet %+v: %v", ps, err)
	}
	x, err := excelize.OpenReader(bytes.NewReader(files["nvivo.xlsx"]))
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	rows, err := x.GetRows("Post1")
	if err != nil || len(rows) != 3 || rows[1][0] != ps[0].ID || rows[1][4] != ps[0].Text {
		t.Fatalf("xlsx %v: %v", rows, err)
	}
	formula, err := x.GetCellFormula("Post1", "E2")
	if err != nil || formula != "" {
		t.Fatal("formula ekspor", formula, err)
	}
	var graphXML struct {
		Edges []struct{} `xml:"graph>edges>edge"`
		Nodes []struct{} `xml:"graph>nodes>node"`
	}
	if err := xml.Unmarshal(files["jaringan.gexf"], &graphXML); err != nil || len(graphXML.Edges) != 2 || len(graphXML.Nodes) != 4 {
		t.Fatal(graphXML, err)
	}
	if !bytes.Contains(files["metodologi.md"], []byte(m.SHA256)) {
		t.Fatal("hash manifest tidak tercantum")
	}
}

package lang

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Worker palsu: test binary dijalankan ulang dengan GLOTLID_FAKE=<mode> (pola helper process).
func TestMain(m *testing.M) {
	if mode := os.Getenv("GLOTLID_FAKE"); mode != "" {
		os.Exit(fakeWorker(mode))
	}
	os.Exit(m.Run())
}

func fakeWorker(mode string) int {
	if mode == "noready" {
		fmt.Fprintln(os.Stderr, "gagal memuat model palsu")
		return 2
	}
	fmt.Println(`{"type":"ready","model":"palsu.ftz","labels":3}`)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	n := 0
	for sc.Scan() {
		var in GlotItem
		if err := json.Unmarshal(sc.Bytes(), &in); err != nil {
			fmt.Println(`{"id":null,"error":"json"}`)
			continue
		}
		n++
		if mode == "badid" && n == 2 {
			fmt.Println(`{"id":999999,"labels":[]}`)
			continue
		}
		if mode == "die" && n == 2 {
			return 3
		}
		lbl := "ind_Latn"
		switch {
		case strings.Contains(in.Text, "ora"):
			lbl = "jav_Latn"
		case strings.Contains(in.Text, "the"):
			lbl = "eng_Latn"
		case strings.Contains(in.Text, "ERR"):
			b, _ := json.Marshal(GlotResult{ID: in.ID, Err: "rusak"})
			fmt.Println(string(b))
			continue
		}
		b, _ := json.Marshal(GlotResult{ID: in.ID, Labels: []GlotLabel{{Label: lbl, Score: 0.9}, {Label: "zsm_Latn", Score: 0.05}}})
		fmt.Println(string(b))
	}
	return 0
}

func fakeSpec(t *testing.T, mode string) ProcSpec {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return ProcSpec{Command: exe, Args: []string{"-test.run=^$"}, Env: []string{"GLOTLID_FAKE=" + mode}, ReadyTimeout: 20 * time.Second}
}

func TestProcPredictKontrak(t *testing.T) {
	ctx := context.Background()
	p, err := StartProc(ctx, fakeSpec(t, "ok"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Model != "palsu.ftz" || p.Labels != 3 {
		t.Fatalf("ready: %q %d", p.Model, p.Labels)
	}
	// batch besar (melebihi buffer pipa) + teks multibaris & non-ASCII
	var items []GlotItem
	for i := 1; i <= 3000; i++ {
		txt := fmt.Sprintf("post %d kêna\nbanjir 😀", i)
		if i%3 == 0 {
			txt = "aku ora ngerti " + strings.Repeat("x", 300)
		}
		items = append(items, GlotItem{ID: int64(i), Text: txt})
	}
	items = append(items, GlotItem{ID: 5000, Text: "ERR"})
	res, err := p.Predict(ctx, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != len(items) || res[2].Labels[0].Label != "jav_Latn" || res[0].Labels[0].Label != "ind_Latn" {
		t.Fatalf("hasil: %d %+v %+v", len(res), res[0], res[2])
	}
	if last := res[len(res)-1]; last.ID != 5000 || last.Err != "rusak" {
		t.Fatalf("galat per baris: %+v", last)
	}
	// batch kedua pada proses yang sama
	if res, err := p.Predict(ctx, items[:2]); err != nil || len(res) != 2 {
		t.Fatalf("batch kedua: %v %d", err, len(res))
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProcGagal(t *testing.T) {
	ctx := context.Background()
	if _, err := StartProc(ctx, fakeSpec(t, "noready")); err == nil || !strings.Contains(err.Error(), "gagal memuat model palsu") {
		t.Fatalf("tanpa ready: galat mestinya memuat stderr, dapat %v", err)
	}
	items := []GlotItem{{ID: 1, Text: "a"}, {ID: 2, Text: "b"}, {ID: 3, Text: "c"}}
	p, err := StartProc(ctx, fakeSpec(t, "badid"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Predict(ctx, items); err == nil || !strings.Contains(err.Error(), "id hasil") {
		t.Fatalf("id salah urut mestinya galat, dapat %v", err)
	}
	_ = p.Close()
	p, err = StartProc(ctx, fakeSpec(t, "die"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Predict(ctx, items); err == nil {
		t.Fatal("worker mati di tengah batch mestinya galat")
	}
	_ = p.Close()
	if _, err := StartProc(ctx, ProcSpec{}); err == nil {
		t.Fatal("perintah kosong")
	}
}

// Worker Python asli + model asli (dilewati bila venv/model belum disiapkan: `opini lang glotlid --download`).
func TestProcWorkerAsli(t *testing.T) {
	model := os.Getenv("GLOTLID_MODEL")
	if model == "" {
		model = GlotLIDModelPath(`E:\opini-data\models`)
	}
	py := VenvPython(`E:\opini-data\venv\glotlid`)
	if _, err := os.Stat(model); err != nil {
		t.Skip("model GlotLID belum ada: ", model)
	}
	if _, err := os.Stat(py); err != nil {
		t.Skip("venv glotlid belum ada: ", py)
	}
	dir, err := filepath.Abs(filepath.Join("..", "..", "workers", "glotlid"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p, err := StartProc(ctx, ProcSpec{Command: py, Args: []string{"-I", filepath.Join(dir, "glotlid_worker.py"), "--model", model},
		Env: []string{"PYTHONUTF8=1"}, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	items := []GlotItem{
		{ID: 1, Text: "Pemerintah akhirnya menurunkan harga BBM setelah protes mahasiswa di berbagai kota."},
		{ID: 2, Text: "Aku ora ngerti kenapa reregan beras saiki mundhak terus,\nwong cilik tambah susah."},
		{ID: 3, Text: "Abdi teu terang naon sababna harga beas naek wae, kumaha atuh ieu teh."},
		{ID: 4, Text: "Kerajaan telah mengumumkan bahawa harga petrol akan diturunkan minggu hadapan, kata menteri kewangan."},
		{ID: 5, Text: ""},
	}
	res, err := p.Predict(ctx, items)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]string{1: "id", 2: "jv", 3: "su", 4: "ms", 5: Undetermined}
	for _, r := range res {
		if got := DecideGlotLID(r.Labels, "").Lang; got != want[r.ID] {
			t.Errorf("post %d: %q (%+v), ingin %q", r.ID, got, r.Labels, want[r.ID])
		}
	}
}

func TestDownloadDanSHA(t *testing.T) {
	body := []byte("model palsu glotlid")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	dir := t.TempDir()
	dst := filepath.Join(dir, "m", "model.ftz")
	want := "2b8ea8a25cbca8e9d9c0e0ab7fa9d6cb3ce1d5bc6b9e8adcbe2ba50d0f9a8b57" // sha256 salah → ditolak
	if err := Download(context.Background(), srv.Client(), srv.URL, dst, want); err == nil {
		t.Fatal("sha256 salah mestinya ditolak")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Fatal("berkas dengan sha salah tidak boleh tersisa")
	}
	good, err := writeAndHash(t, body)
	if err != nil {
		t.Fatal(err)
	}
	if err := Download(context.Background(), srv.Client(), srv.URL, dst, good); err != nil {
		t.Fatal(err)
	}
	if err := VerifySHA256(dst, good); err != nil {
		t.Fatal(err)
	}
	// sudah ada & cocok → tidak mengunduh ulang (server mati pun lolos)
	srv.Close()
	if err := Download(context.Background(), http.DefaultClient, srv.URL, dst, good); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(filepath.Dir(dst)); len(ents) != 1 {
		t.Fatalf("berkas .part tersisa: %v", ents)
	}
	if !strings.Contains(GlotLIDURL(), GlotLIDRevision) || !strings.HasSuffix(GlotLIDModelPath(`E:\m`), GlotLIDFile) {
		t.Fatal("URL/path model tidak memuat revisi/berkas")
	}
}

func writeAndHash(t *testing.T, b []byte) (string, error) {
	p := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return "", err
	}
	return FileSHA256(p)
}

func TestFindWorkerDir(t *testing.T) {
	if _, err := FindWorkerDir(t.TempDir()); err == nil {
		// direktori kerja test = internal/lang → tidak ada workers/glotlid di sana; kandidat eksplisit kosong
		t.Fatal("folder tanpa glotlid_worker.py mestinya ditolak")
	}
	d, err := FindWorkerDir(filepath.Join("..", "..", "workers", "glotlid"))
	if err != nil || !filepath.IsAbs(d) {
		t.Fatalf("%q %v", d, err)
	}
}

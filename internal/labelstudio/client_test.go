package labelstudio_test

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	ls "github.com/opini-riset/opini/internal/labelstudio"
	"github.com/opini-riset/opini/internal/labelstudio/lstest"
)

const tok = "0123456789abcdef0123456789abcdef01234567"

func newClient(t *testing.T, srv *httptest.Server, token string) *ls.Client {
	t.Helper()
	c, err := ls.New(srv.URL, token, ls.Options{HTTP: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNewValidasiURL(t *testing.T) {
	bad := []string{"", "ftp://127.0.0.1", "http://", "http://u:p@127.0.0.1:8081", "http://127.0.0.1:8081/?a=1",
		"http://contoh.com:8081", "http://10.0.0.5:8081"}
	for _, u := range bad {
		if _, err := ls.New(u, tok, ls.Options{}); err == nil {
			t.Errorf("URL %q seharusnya ditolak", u)
		}
	}
	for _, u := range []string{"http://127.0.0.1:8081", "http://localhost:8081/", "http://[::1]:8081"} {
		if _, err := ls.New(u, tok, ls.Options{}); err != nil {
			t.Errorf("URL %q seharusnya diterima: %v", u, err)
		}
	}
	if _, err := ls.New("http://contoh.com", tok, ls.Options{AllowRemote: true}); err != nil {
		t.Errorf("AllowRemote: %v", err)
	}
	if _, err := ls.New("http://127.0.0.1:8081", "  ", ls.Options{}); err == nil {
		t.Error("token kosong harus ditolak")
	}
}

func TestAlurProyekImporEkspor(t *testing.T) {
	f := lstest.NewFake(tok)
	f.ExpandCompletedBy = true
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, tok)
	ctx := context.Background()

	me, err := c.Whoami(ctx)
	if err != nil || me.ID != 1 {
		t.Fatalf("whoami: %+v %v", me, err)
	}
	cfg, err := ls.ChoicesConfig("Sentimen penulis", ls.SentimentChoices)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := c.CreateProject(ctx, ls.Project{Title: "Validasi b1", LabelConfig: cfg, MaximumAnnotations: 2})
	if err != nil || pid == 0 {
		t.Fatalf("buat proyek: %d %v", pid, err)
	}
	if f.Projects[pid].MaximumAnnotations != 2 {
		t.Fatal("maximum_annotations tidak terkirim")
	}
	// 1.234 tugas → 3 permintaan impor (500, 500, 234); id kembali berurutan.
	var tasks []ls.Task
	for i := 0; i < 1234; i++ {
		tasks = append(tasks, ls.Task{Data: map[string]any{"text": fmt.Sprintf("t%d", i), "post_pk": i}})
	}
	ids, err := c.ImportTasks(ctx, pid, tasks)
	if err != nil || len(ids) != 1234 {
		t.Fatalf("impor: %d %v", len(ids), err)
	}
	imports := 0
	for _, r := range f.Requests {
		if strings.HasSuffix(r, "/import") {
			imports++
		}
	}
	if imports != 3 {
		t.Fatalf("impor harus dipecah 3 batch, dapat %d", imports)
	}
	for i, id := range ids {
		if f.Tasks[pid][i].ID != id || f.Tasks[pid][i].Data["text"] != fmt.Sprintf("t%d", i) {
			t.Fatalf("urutan id tugas %d tidak cocok", i)
		}
	}
	f.Annotate(pid, ids[0], 7, "neg", false)
	f.Annotate(pid, ids[0], 8, "neu", false)
	f.Annotate(pid, ids[1], 7, "", true)

	exp, err := c.Export(ctx, pid, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(exp) != 2 {
		t.Fatalf("ekspor hanya tugas beranotasi: %d", len(exp))
	}
	a := exp[0].Annotations
	if len(a) != 2 || a[0].CompletedBy.ID != 7 || a[0].CompletedBy.Email == "" || a[0].Result[0].Choices()[0] != "neg" ||
		a[1].Result[0].Choices()[0] != "neu" || a[0].LeadTime != 12.5 {
		t.Fatalf("anotasi: %+v", a)
	}
	if !exp[1].Annotations[0].WasCancelled {
		t.Fatal("was_cancelled hilang")
	}
	all, err := c.Export(ctx, pid, true)
	if err != nil || len(all) != 1234 {
		t.Fatalf("ekspor semua: %d %v", len(all), err)
	}
	// completed_by angka (tanpa expand) juga terbaca.
	f.ExpandCompletedBy = false
	exp, err = c.Export(ctx, pid, false)
	if err != nil || exp[0].Annotations[0].CompletedBy.ID != 7 {
		t.Fatalf("completed_by angka: %+v %v", exp, err)
	}
	if p, err := c.GetProject(ctx, pid); err != nil || p.Title != "Validasi b1" {
		t.Fatalf("get proyek: %+v %v", p, err)
	}
	// Semua permintaan memakai skema Token legacy.
	for _, h := range f.AuthSeen {
		if h != "Token "+tok {
			t.Fatalf("header Authorization tak terduga: %q", h)
		}
	}
}

func TestUsersDaftarDanHalaman(t *testing.T) {
	f := lstest.NewFake(tok)
	f.UserList = []ls.User{{ID: 2, Email: "a@opini.local"}, {ID: 3, Email: "b@opini.local"}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, tok)
	for _, pg := range []bool{false, true} {
		f.Paginate = pg
		us, err := c.Users(context.Background())
		if err != nil || len(us) != 2 || us[1].ID != 3 {
			t.Fatalf("paginate=%v: %+v %v", pg, us, err)
		}
	}
}

func TestPATRefreshDanUlangSaat401(t *testing.T) {
	pat := "eyJhbGciOiJIUzI1NiJ9.eyJ0b2tlbl90eXBlIjoicmVmcmVzaCJ9.c2lnbmF0dXJl"
	f := lstest.NewFake("")
	f.PAT = pat
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, pat)
	ctx := context.Background()
	if _, err := c.Whoami(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(f.AuthSeen[len(f.AuthSeen)-1], "Bearer acc") {
		t.Fatalf("PAT harus ditukar ke Bearer access: %v", f.AuthSeen)
	}
	// access kedaluwarsa di server → 401 → klien refresh sekali lalu berhasil.
	f.ExpireAccess()
	if _, err := c.Whoami(ctx); err != nil {
		t.Fatalf("setelah kedaluwarsa: %v", err)
	}
	refresh := 0
	for _, r := range f.Requests {
		if r == "POST /api/token/refresh/" {
			refresh++
		}
	}
	if refresh != 2 {
		t.Fatalf("refresh %d kali, mau 2", refresh)
	}
	// PAT salah → galat, dan PAT tidak muncul di pesan galat.
	bad := newClient(t, srv, "aaa.bbb.ccc")
	_, err := bad.Whoami(ctx)
	if err == nil || strings.Contains(err.Error(), "aaa.bbb.ccc") {
		t.Fatalf("PAT salah: %v", err)
	}
}

func TestGalatTanpaToken(t *testing.T) {
	f := lstest.NewFake("tokenbenar123")
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, tok) // token salah
	_, err := c.Whoami(context.Background())
	var ae *ls.APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized {
		t.Fatalf("mau APIError 401, dapat %v", err)
	}
	if strings.Contains(err.Error(), tok) {
		t.Fatal("token bocor ke pesan galat")
	}
	// proyek tak ada → 404
	c2 := newClient(t, srv, "tokenbenar123")
	if _, err := c2.Export(context.Background(), 999, false); !errors.As(err, &ae) || ae.Status != 404 {
		t.Fatalf("mau 404: %v", err)
	}
	// impor yang tidak mengembalikan task_ids lengkap → galat (bukan pemetaan diam-diam salah)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"task_count":2}`))
	}))
	defer srv2.Close()
	c3 := newClient(t, srv2, tok)
	if _, err := c3.ImportTasks(context.Background(), 1, []ls.Task{{Data: map[string]any{}}, {Data: map[string]any{}}}); err == nil {
		t.Fatal("impor tanpa task_ids harus galat")
	}
	// redirect tidak diikuti
	srv3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://contoh.com/", http.StatusFound)
	}))
	defer srv3.Close()
	c4 := newClient(t, srv3, tok)
	if _, err := c4.Whoami(context.Background()); !errors.As(err, &ae) || ae.Status != http.StatusFound {
		t.Fatalf("redirect harus jadi galat: %v", err)
	}
}

func TestChoicesConfig(t *testing.T) {
	cfg, err := ls.ChoicesConfig(`Pilih "sentimen" <penulis>`, ls.SentimentChoices)
	if err != nil {
		t.Fatal(err)
	}
	// XML sah
	if err := xml.Unmarshal([]byte(cfg), new(struct{})); err != nil {
		t.Fatalf("XML tidak sah: %v\n%s", err, cfg)
	}
	for _, s := range []string{`alias="neg"`, `value="Negatif"`, `name="label" toName="text"`, `value="$text"`, `value="$url_public"`, "&lt;penulis&gt;", "&#34;sentimen&#34;"} {
		if !strings.Contains(cfg, s) {
			t.Errorf("konfigurasi tidak memuat %q:\n%s", s, cfg)
		}
	}
	if _, err := ls.ChoicesConfig("", []ls.Choice{{Value: "a"}}); err == nil {
		t.Error("< 2 pilihan harus ditolak")
	}
	if _, err := ls.ChoicesConfig("", []ls.Choice{{Value: "a"}, {Value: "a"}}); err == nil {
		t.Error("pilihan ganda harus ditolak")
	}
}

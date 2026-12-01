package search

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/collect"
)

// ---- unit (tanpa DB) ----

func TestRegionsFromStats(t *testing.T) {
	m, cov := regionsFrom([]byte(`{"regions":{"31":4,"32":0,"x":3,"35":1.0},"geo_coverage":0.25}`))
	if len(m) != 2 || m["31"] != 4 || m["35"] != 1 || cov != 0.25 {
		t.Fatalf("regionsFrom = %v %v", m, cov)
	}
	if m, cov := regionsFrom([]byte(`{}`)); len(m) != 0 || cov != 0 {
		t.Fatalf("stats kosong = %v %v", m, cov)
	}
}

func TestProvParam(t *testing.T) {
	for q, want := range map[string]string{"31": "31", "96": "96", "99": "", "3": "", "31.74": "", "<x>": "", "": ""} {
		r := httptest.NewRequest("GET", "/x?prov="+q, nil)
		if got := provParam(r); got != want {
			t.Errorf("provParam(%q) = %q, harap %q", q, got, want)
		}
	}
}

func TestLingkup(t *testing.T) {
	s := Lingkup{SID: "6f1c2c0e-1111-4a2b-9c3d-0123456789ab"}
	if s.api() != "/api/search/"+s.SID || s.page() != "/pencarian/"+s.SID || s.scope() != "session:"+s.SID {
		t.Fatalf("lingkup sesi: %s %s %s", s.api(), s.page(), s.scope())
	}
	v := Lingkup{SurveyID: 7}
	if v.api() != "/api/survei/7" || v.page() != "/survei/7" || v.scope() != "survey:7" {
		t.Fatalf("lingkup survei: %s %s %s", v.api(), v.page(), v.scope())
	}
	if cte, arg := v.postsCTE(); !strings.Contains(cte, "survey_posts") || arg != int64(7) {
		t.Fatalf("cte survei: %s %v", cte, arg)
	}
}

func TestEntitasVM(t *testing.T) {
	k := Lingkup{SurveyID: 3}
	vm := entitasVM(k, "32", EntitasTop{Tersedia: true, Terpasang: true, Cakupan: 0.4,
		PER: []EntitasItem{{"Ridwan Kamil", 8}, {"Dedi", 2}}, LOC: []EntitasItem{{"Bandung", 5}}})
	if !vm.Tersedia || vm.ProvNama != "Jawa Barat" || !vm.Poll || vm.API != "/api/survei/3" || len(vm.Grup) != 3 {
		t.Fatalf("vm = %+v", vm)
	}
	if vm.Grup[0].Items[0].Pct != 100 || vm.Grup[0].Items[1].Pct != 25 || len(vm.Grup[1].Items) != 0 {
		t.Fatalf("grup = %+v", vm.Grup)
	}
	// NER selesai → tanpa polling; NER tidak terpasang → tanpa polling, state kosong
	if vm := entitasVM(k, "", EntitasTop{Tersedia: true, Terpasang: true, Cakupan: 1}); vm.Poll {
		t.Error("cakupan 100% tidak boleh polling")
	}
	if vm := entitasVM(k, "", EntitasTop{Alasan: AlasanNERBelumAda}); vm.Poll || vm.Tersedia || vm.Alasan != AlasanNERBelumAda || vm.Grup != nil {
		t.Errorf("belum tersedia: %+v", vm)
	}
}

// entitasTiruan EntitasSumber data tiruan (mencatat argumen panggilan).
type entitasTiruan struct {
	top   EntitasTop
	err   error
	calls []string
}

func (f *entitasTiruan) TopEntitas(_ context.Context, k Lingkup, prov string, n int) (EntitasTop, error) {
	f.calls = append(f.calls, fmt.Sprintf("%s|%s|%d", k.api(), prov, n))
	return f.top, f.err
}

// ---- integrasi (Docker/testpg) ----

func TestWilayahEntitasIntegrasi(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	jkt := e.upsert(t, collect.RawItem{Platform: "news", NativeID: "w1", URL: "https://kompas.com/w1",
		Title: "Banjir rendam Jakarta Utara", Text: "banjir di Provinsi DKI Jakarta", Outlet: "kompas.com", Collector: "gdelt"})
	bdg := e.upsert(t, collect.RawItem{Platform: "news", NativeID: "w2", URL: "https://detik.com/w2",
		Title: "Banjir di Jawa Barat meluas", Text: "banjir melanda Jawa Barat", Outlet: "detik.com", Collector: "gdelt"})
	lain := e.upsert(t, collect.RawItem{Platform: "x", NativeID: "w3", URL: "https://x.com/a/status/w3",
		Text: "banjir lagi tanpa tempat", Collector: "x", Author: collect.Author{Handle: "HandleRahasia", Name: "Nama Asli Orang"}})
	// pastikan geoparse M1 mengisi post_regions (bukan bagian tugas ini, tetapi prasyarat peta)
	var nReg int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM post_regions WHERE post_pk = ANY($1)`, []int64{jkt, bdg}).Scan(&nReg); err != nil || nReg < 2 {
		t.Fatalf("post_regions geoparse: %d %v", nReg, err)
	}
	base := "/api/search/" + e.sid

	t.Run("halaman hasil: peta aktif + entitas belum tersedia", func(t *testing.T) {
		code, html := e.get(t, e.admin, "/pencarian/"+e.sid)
		if code != 200 {
			t.Fatalf("halaman: %d", code)
		}
		for _, want := range []string{`id="peta"`, `data-peta-api="` + base + `"`, `class="prov lvl-5" data-prov="31"`,
			`class="prov lvl-5" data-prov="32"`, `class="prov lvl-0" data-prov="11"`, `id="entitas-card"`, `Belum tersedia`,
			AlasanNERBelumAda, `>67%</span>`} {
			if !strings.Contains(html, want) {
				t.Errorf("halaman hasil tidak memuat %q", want)
			}
		}
		if strings.Contains(html, `data-chart="peta"`) || strings.Contains(html, `data-chart-empty="peta"`) {
			t.Error("ChartCard peta lama masih dirender")
		}
	})

	t.Run("klik provinsi: panel kartu terfilter + oob entitas", func(t *testing.T) {
		code, html := e.get(t, e.admin, base+"/wilayah?prov=31")
		if code != 200 {
			t.Fatalf("wilayah: %d %s", code, html)
		}
		if !strings.Contains(html, fmt.Sprintf(`id="card-%d"`, jkt)) || strings.Contains(html, fmt.Sprintf(`id="card-%d"`, bdg)) ||
			strings.Contains(html, fmt.Sprintf(`id="card-%d"`, lain)) {
			t.Errorf("kartu wilayah 31 salah: %s", html)
		}
		for _, want := range []string{`data-wilayah-track="31"`, `(1)`, `hx-swap-oob="outerHTML"`, `id="entitas-card"`, `data-entitas-prov="31"`} {
			if !strings.Contains(html, want) {
				t.Errorf("panel tidak memuat %q", want)
			}
		}
		// hapus filter → tanpa kartu, entitas tanpa provinsi
		_, html = e.get(t, e.admin, base+"/wilayah?prov=")
		if strings.Contains(html, `id="card-`) || strings.Contains(html, "data-entitas-prov") || !strings.Contains(html, `hx-swap-oob`) {
			t.Errorf("hapus filter: %s", html)
		}
		if code, _ := e.get(t, e.admin, base+"/wilayah?prov=99"); code != 400 {
			t.Errorf("provinsi tak dikenal: %d", code)
		}
		if code, _ := e.get(t, e.admin, "/api/search/00000000-0000-4000-8000-000000000000/wilayah?prov=31"); code != 404 {
			t.Errorf("sesi tak ada: %d", code)
		}
		// fallback tanpa JS: ?prov= dirender di halaman
		_, page := e.get(t, e.admin, "/pencarian/"+e.sid+"?prov=32")
		if !strings.Contains(page, fmt.Sprintf(`id="card-%d"`, bdg)) || !strings.Contains(page, `data-peta-aktif="32"`) ||
			!strings.Contains(page, `class="prov lvl-5 aktif" data-prov="32"`) {
			t.Error("render ?prov=32 tidak memfilter")
		}
	})

	t.Run("coder: kartu wilayah tanpa nama asli/source_url", func(t *testing.T) {
		if _, err := e.pool.Exec(ctx, `INSERT INTO post_regions (post_pk, region_code, metode) VALUES ($1, '31', 'profil')`, lain); err != nil {
			t.Fatal(err)
		}
		_, html := e.get(t, e.coder, base+"/wilayah?prov=31")
		if !strings.Contains(html, fmt.Sprintf(`id="card-%d"`, lain)) {
			t.Fatal("kartu x tidak muncul")
		}
		if strings.Contains(html, "Nama Asli Orang") || strings.Contains(html, "HandleRahasia") {
			t.Error("coder melihat identitas asli di panel wilayah")
		}
	})

	t.Run("entitas dari tabel entities (data tiruan) + filter provinsi", func(t *testing.T) {
		if _, err := e.pool.Exec(ctx, `INSERT INTO entities (post_pk, start_pos, end_pos, type, text, norm, score, model_version) VALUES
			($1, 0, 5, 'PER', 'Pramono', 'pramono', .99, 'uji@1'),
			($1, 10, 13, 'NOR', 'BPBD', 'bpbd', .9, 'uji@1'),
			($1, 20, 27, 'GPE', 'Jakarta', 'jakarta', .9, 'uji@1'),
			($1, 30, 33, 'DAT', 'Senin', 'senin', .9, 'uji@1'),
			($2, 0, 5, 'PER', 'Dedi Mulyadi', 'dedi mulyadi', .99, 'uji@1'),
			($2, 8, 12, 'NOR', 'bpbd', 'bpbd', .9, 'uji@1'),
			($2, 20, 27, 'PER', 'Pramono', 'pramono', .9, 'uji@1')`, jkt, bdg); err != nil {
			t.Fatal(err)
		}
		top, err := EntitasDB{DB: e.pool}.TopEntitas(ctx, Lingkup{SID: e.sid}, "", 5)
		if err != nil {
			t.Fatal(err)
		}
		if !top.Tersedia || top.Terpasang || len(top.PER) != 2 || top.PER[0] != (EntitasItem{"Pramono", 2}) ||
			len(top.ORG) != 1 || top.ORG[0].N != 2 || len(top.LOC) != 1 || top.LOC[0].Nama != "Jakarta" {
			t.Fatalf("top entitas = %+v", top)
		}
		top, err = EntitasDB{DB: e.pool}.TopEntitas(ctx, Lingkup{SID: e.sid}, "32", 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(top.PER) != 2 || len(top.LOC) != 0 || top.PER[0].N != 1 {
			t.Fatalf("top entitas prov 32 = %+v", top)
		}
		code, html := e.get(t, e.admin, base+"/entitas?prov=31")
		if code != 200 || !strings.Contains(html, "Pramono") || strings.Contains(html, "Dedi Mulyadi") || strings.Contains(html, "Senin") ||
			!strings.Contains(html, `data-entitas="1"`) || strings.Contains(html, "hx-trigger") {
			t.Errorf("kartu entitas prov 31: %d %s", code, html)
		}
	})

	t.Run("NER terpasang (entity_runs ada): menunggu + polling + cakupan", func(t *testing.T) {
		// simulasi migrasi agen NER (0090_ner_entitas.sql) di DB uji sekali-pakai
		if _, err := e.pool.Exec(ctx, `CREATE TABLE entity_runs (post_pk bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
			model_version text NOT NULL, n_entities integer NOT NULL DEFAULT 0, created_at timestamptz NOT NULL DEFAULT now(),
			PRIMARY KEY (post_pk, model_version))`); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO entity_runs (post_pk, model_version) VALUES ($1, 'uji@1')`, jkt); err != nil {
			t.Fatal(err)
		}
		top, err := EntitasDB{DB: e.pool}.TopEntitas(ctx, Lingkup{SID: e.sid}, "", 5)
		if err != nil {
			t.Fatal(err)
		}
		if !top.Tersedia || !top.Terpasang || top.Cakupan != 0.333 {
			t.Fatalf("cakupan: %+v", top)
		}
		_, html := e.get(t, e.admin, base+"/entitas")
		if !strings.Contains(html, `hx-trigger="every 30s"`) || !strings.Contains(html, "33% post sudah dianalisis NER") {
			t.Errorf("polling/cakupan tidak tampil: %s", html)
		}
		// lingkup tanpa post diproses & tanpa entitas → "Menunggu NER"
		if _, err := e.pool.Exec(ctx, `INSERT INTO surveys (id, title) VALUES (901, 'Kosong')`); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO survey_posts (survey_id, post_pk) VALUES (901, $1)`, lain); err != nil {
			t.Fatal(err)
		}
		top, err = EntitasDB{DB: e.pool}.TopEntitas(ctx, Lingkup{SurveyID: 901}, "", 5)
		if err != nil || top.Tersedia || top.Alasan != AlasanMenungguNER || !top.Terpasang {
			t.Fatalf("menunggu NER: %+v %v", top, err)
		}
	})

	t.Run("dasbor survei: peta + entitas + filter", func(t *testing.T) {
		if _, err := e.pool.Exec(ctx, `INSERT INTO surveys (id, title, description, channels) VALUES (77, 'Banjir 2026', 'Uji dasbor', '{news,x}')`); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO survey_posts (survey_id, post_pk, inclusion_status) VALUES (77, $1, 'masuk'), (77, $2, 'masuk'), (77, $3, 'dikecualikan')`, jkt, bdg, lain); err != nil {
			t.Fatal(err)
		}
		code, html := e.get(t, e.admin, "/survei/77")
		if code != 200 {
			t.Fatalf("dasbor: %d %s", code, html[:min(400, len(html))])
		}
		for _, want := range []string{"Banjir 2026", `data-peta-api="/api/survei/77"`, `class="prov lvl-5" data-prov="31"`,
			`class="prov lvl-5" data-prov="32"`, `id="entitas-card"`, "Pramono", `id="kpi-survei-total"`, ">100%</span>"} {
			if !strings.Contains(html, want) {
				t.Errorf("dasbor survei tidak memuat %q", want)
			}
		}
		code, html = e.get(t, e.admin, "/api/survei/77/wilayah?prov=32")
		if code != 200 || !strings.Contains(html, fmt.Sprintf(`id="card-%d"`, bdg)) || strings.Contains(html, fmt.Sprintf(`id="card-%d"`, jkt)) {
			t.Errorf("wilayah survei: %d %s", code, html)
		}
		// post dikecualikan tidak ikut (lain disebut 31 lewat profil)
		_, html = e.get(t, e.admin, "/api/survei/77/wilayah?prov=31")
		if strings.Contains(html, fmt.Sprintf(`id="card-%d"`, lain)) {
			t.Error("post dikecualikan muncul di panel survei")
		}
		if code, _ := e.get(t, e.admin, "/api/survei/77/entitas?prov=31"); code != 200 {
			t.Errorf("entitas survei: %d", code)
		}
		for _, p := range []string{"/survei/999999", "/survei/abc", "/api/survei/999999/wilayah?prov=31"} {
			if code, _ := e.get(t, e.admin, p); code != 404 {
				t.Errorf("%s: %d, harap 404", p, code)
			}
		}
	})

	t.Run("antarmuka EntitasSumber tiruan dipakai halaman", func(t *testing.T) {
		l := LiveOf(e.srv)
		f := &entitasTiruan{top: EntitasTop{Tersedia: true, ORG: []EntitasItem{{"Lembaga Tiruan", 3}}}}
		l.Entitas = f
		defer func() { l.Entitas = nil }()
		_, html := e.get(t, e.admin, "/pencarian/"+e.sid+"?prov=31")
		if !strings.Contains(html, "Lembaga Tiruan") {
			t.Error("data tiruan tidak dirender")
		}
		if len(f.calls) == 0 || !strings.HasSuffix(f.calls[len(f.calls)-1], "|31|5") {
			t.Errorf("panggilan sumber: %v", f.calls)
		}
		f.err = errors.New("rusak")
		code, html := e.get(t, e.admin, base+"/entitas")
		if code != 200 || !strings.Contains(html, "Gagal memuat entitas") {
			t.Errorf("galat sumber harus jadi state kosong: %d %s", code, html)
		}
	})
}

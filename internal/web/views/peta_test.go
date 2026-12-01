package views

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/geo"
)

func TestGeomLengkap38ProvinsiSamaDenganGazetteer(t *testing.T) {
	g, err := Geom()
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Provinsi) != 38 {
		t.Fatalf("provinsi = %d, harap 38", len(g.Provinsi))
	}
	if g.ViewBox != "0 0 1000 376" {
		t.Errorf("viewBox = %q (CSS .peta-svg aspect-ratio 1000/376 harus ikut)", g.ViewBox)
	}
	if !strings.Contains(g.Lisensi, "MIT") || !strings.Contains(g.Sumber, "wilayah_boundaries") {
		t.Errorf("atribusi sumber hilang: %q / %q", g.Sumber, g.Lisensi)
	}
	reD := regexp.MustCompile(`^(M-?\d+ -?\d+l[-\d ]+z)+$`)
	for _, p := range g.Provinsi {
		if !reD.MatchString(p.D) {
			t.Errorf("path %s bukan path relatif yang diharapkan", p.Kode)
		}
		// kode harus dikenal gazetteer geo (post_regions memakai kode yang sama)
		if geo.Province(p.Kode) != p.Kode || len(p.Kode) != 2 {
			t.Errorf("kode %q bukan kode provinsi", p.Kode)
		}
		if n, ok := ProvNama(p.Kode); !ok || n != p.Nama {
			t.Errorf("ProvNama(%s) = %q,%v", p.Kode, n, ok)
		}
	}
	if _, ok := ProvNama("99"); ok {
		t.Error("kode 99 tidak boleh dikenal")
	}
}

// TestGeomKodeSamaDenganWilayahTSV setiap provinsi gazetteer (internal/geo/wilayah.tsv) punya geometri.
func TestGeomKodeSamaDenganWilayahTSV(t *testing.T) {
	b, err := os.ReadFile("../../geo/wilayah.tsv")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.SplitN(line, "\t", 2)
		if len(f) != 2 || len(f[0]) != 2 || strings.HasPrefix(f[0], "#") {
			continue
		}
		n++
		if _, ok := ProvNama(f[0]); !ok {
			t.Errorf("provinsi %s (%s) tanpa geometri", f[0], strings.TrimSpace(f[1]))
		}
	}
	if n != 38 {
		t.Fatalf("wilayah.tsv punya %d provinsi", n)
	}
}

func TestPetaLevelKasusBersama(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/peta_level_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][3]int
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := PetaLevel(c[0], c[1]); got != c[2] {
			t.Errorf("PetaLevel(%d,%d) = %d, harap %d", c[0], c[1], got, c[2])
		}
	}
}

func renderStr(t *testing.T, f func(*bytes.Buffer) error) string {
	t.Helper()
	var b bytes.Buffer
	if err := f(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestPetaCardRender(t *testing.T) {
	vm := PetaVM{API: "/api/search/abc", PageHref: "/pencarian/abc", Counts: map[string]int{"31": 10, "32": 3, "99": 7},
		Coverage: 0.426, Aktif: "32"}
	html := renderStr(t, func(b *bytes.Buffer) error { return PetaCard(vm).Render(context.Background(), b) })
	if got := strings.Count(html, `<a href="/pencarian/abc?prov=`); got < 38 {
		t.Errorf("tautan provinsi = %d, harap ≥ 38 (peta) + daftar + tabel", got)
	}
	for _, want := range []string{
		`data-peta-api="/api/search/abc"`, `data-peta-aktif="32"`, `id="wilayah-panel"`, `aria-live="polite"`,
		`class="prov lvl-5" data-prov="31"`, `class="prov lvl-3 aktif" data-prov="32"`, `class="prov lvl-0" data-prov="11"`,
		`aria-label="DKI Jakarta: 10 post"`, `aria-current="true"`, `>43%</span>`,
		`viewBox="0 0 1000 376"`, `data-peta-tabel`, `id="peta-tabel"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("PetaCard tidak memuat %q", want)
		}
	}
	if strings.Contains(html, `data-prov="99"`) {
		t.Error("kode tak dikenal tidak boleh dirender")
	}
	// daftar teratas: Jakarta (10) sebelum Jawa Barat (3)
	top := html[strings.Index(html, "data-peta-top"):]
	if i, j := strings.Index(top, "DKI Jakarta"), strings.Index(top, "Jawa Barat"); i < 0 || j < 0 || i > j {
		t.Errorf("urutan provinsi teratas salah (%d, %d)", i, j)
	}
}

func TestPetaCardKosong(t *testing.T) {
	html := renderStr(t, func(b *bytes.Buffer) error {
		return PetaCard(PetaVM{API: "/api/survei/1", PageHref: "/survei/1"}).Render(context.Background(), b)
	})
	if strings.Contains(html, "lvl-1") && strings.Contains(html, `class="prov lvl-1`) {
		t.Error("tanpa data semua provinsi harus lvl-0")
	}
	if !strings.Contains(html, "Belum ada post yang menyebut wilayah.") || !strings.Contains(html, ">0%</span>") {
		t.Error("state kosong peta tidak tampil")
	}
}

func TestWilayahPanelDanEntitasOOB(t *testing.T) {
	ent := EntitasVM{API: "/api/search/abc", Prov: "31", ProvNama: "Daerah Khusus Ibukota Jakarta", Tersedia: false, Alasan: "Menunggu NER"}
	vm := WilayahVM{API: "/api/search/abc", Kode: "31", Nama: "Daerah Khusus Ibukota Jakarta", Total: 2,
		Cards: []CardVM{{PostPK: 7, Platform: "news", URL: "https://contoh.test/a", Title: []Seg{{Text: "<b>Banjir</b>"}}}}, Entitas: &ent}
	html := renderStr(t, func(b *bytes.Buffer) error { return WilayahPanel(vm).Render(context.Background(), b) })
	for _, want := range []string{`id="card-7"`, `data-wilayah-track="31"`, `data-peta-hapus`, `(2)`,
		`id="entitas-card"`, `hx-swap-oob="outerHTML"`, `Belum tersedia`, `Menunggu NER`, `data-entitas-prov="31"`, `&lt;b&gt;Banjir`} {
		if !strings.Contains(html, want) {
			t.Errorf("panel wilayah tidak memuat %q", want)
		}
	}
	if strings.Contains(html, "<b>Banjir") {
		t.Error("judul kartu tidak ter-escape")
	}
	// filter dihapus: panel kosong, hanya oob entitas
	vm2 := WilayahVM{API: "/api/search/abc", Entitas: &EntitasVM{API: "/api/search/abc"}}
	html2 := renderStr(t, func(b *bytes.Buffer) error { return WilayahPanel(vm2).Render(context.Background(), b) })
	if strings.Contains(html2, "data-peta-hapus") || !strings.Contains(html2, `hx-swap-oob="outerHTML"`) {
		t.Errorf("panel tanpa filter salah: %s", html2)
	}
}

func TestEntitasCardTersedia(t *testing.T) {
	vm := EntitasVM{API: "/api/survei/4", Tersedia: true, Cakupan: 0.5, Poll: true,
		Grup: EntitasGrup([]EntitasItemVM{{Nama: "Prabowo <script>", N: 40}, {Nama: "Anies", N: 1}}, nil,
			[]EntitasItemVM{{Nama: "Jakarta", N: 9}})}
	html := renderStr(t, func(b *bytes.Buffer) error { return EntitasCard(vm).Render(context.Background(), b) })
	for _, want := range []string{`data-entitas="1"`, `data-entitas-tipe="PER"`, `data-entitas-tipe="ORG"`, `data-entitas-tipe="LOC"`,
		`Prabowo &lt;script&gt;`, `style="width:100%;"`, `style="width:4%;"`, `hx-get="/api/survei/4/entitas?prov="`,
		`hx-trigger="every 30s"`, `50% post sudah dianalisis NER`, `Belum ada.`} {
		if !strings.Contains(html, want) {
			t.Errorf("kartu entitas tidak memuat %q", want)
		}
	}
	if strings.Contains(html, "hx-swap-oob") {
		t.Error("render halaman tidak boleh oob")
	}
	// tanpa polling
	vm.Poll = false
	html = renderStr(t, func(b *bytes.Buffer) error { return EntitasCard(vm).Render(context.Background(), b) })
	if strings.Contains(html, "hx-trigger") {
		t.Error("Poll=false tidak boleh memasang polling")
	}
}

func TestEntitasGrupUrutanDanPersen(t *testing.T) {
	g := EntitasGrup(nil, []EntitasItemVM{{Nama: "KPU", N: 10}, {Nama: "DPR", N: 5}}, nil)
	if len(g) != 3 || g[0].Tipe != "PER" || g[1].Tipe != "ORG" || g[2].Tipe != "LOC" {
		t.Fatalf("urutan grup: %+v", g)
	}
	if g[1].Items[0].Pct != 100 || g[1].Items[1].Pct != 50 {
		t.Errorf("persen bar: %+v", g[1].Items)
	}
}

func TestNamaPendek(t *testing.T) {
	for in, want := range map[string]string{"Daerah Khusus Ibukota Jakarta": "DKI Jakarta", "Daerah Istimewa Yogyakarta": "DI Yogyakarta",
		"Kepulauan Bangka Belitung": "Kep. Bangka Belitung", "Kepulauan Riau": "Kepulauan Riau", "Aceh": "Aceh"} {
		if got := namaPendek(in); got != want {
			t.Errorf("namaPendek(%q) = %q", in, got)
		}
	}
	if n, _ := ProvNama("31"); n != "DKI Jakarta" {
		t.Errorf("ProvNama(31) = %q", n)
	}
}

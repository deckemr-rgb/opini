package views

// Peta provinsi aktif + chart entitas teratas (M3). Geometri: web/static/geo/provinsi-38.json
// (internal/tools/petagen, sumber cahyadsn/wilayah_boundaries MIT) dibaca sekali dari static.FS lalu
// dirender sebagai SVG inline (tanpa JS untuk tampilan; peta.js hanya memperbarui warna & filter).

import (
	"encoding/json"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/a-h/templ"

	"github.com/opini-riset/opini/internal/web"
	"github.com/opini-riset/opini/web/static"
)

// PetaGeomPath lokasi geometri di static.FS.
const PetaGeomPath = "geo/provinsi-38.json"

// PetaLevels jumlah tingkat warna choropleth selain 0 (sama dengan peta.js).
const PetaLevels = 5

// ProvGeom satu provinsi: kode Kemendagri 2 digit, nama, path SVG, titik label.
type ProvGeom struct {
	Kode string `json:"kode"`
	Nama string `json:"nama"`
	D    string `json:"d"`
	CX   int    `json:"cx"`
	CY   int    `json:"cy"`
}

// PetaGeom isi berkas geometri.
type PetaGeom struct {
	Sumber   string     `json:"sumber"`
	Lisensi  string     `json:"lisensi"`
	ViewBox  string     `json:"viewBox"`
	Provinsi []ProvGeom `json:"provinsi"`
}

var (
	geomOnce sync.Once
	geom     PetaGeom
	geomErr  error
	geomIdx  map[string]int
)

// Geom geometri provinsi (dimuat sekali). Galat hanya terjadi bila berkas embed rusak (dijaga test).
func Geom() (PetaGeom, error) {
	geomOnce.Do(func() {
		b, err := static.FS.ReadFile(PetaGeomPath)
		if err != nil {
			geomErr = err
			return
		}
		geomErr = json.Unmarshal(b, &geom)
		geomIdx = make(map[string]int, len(geom.Provinsi))
		for i, p := range geom.Provinsi {
			geom.Provinsi[i].Nama = namaPendek(p.Nama)
			geomIdx[p.Kode] = i
		}
	})
	return geom, geomErr
}

// ProvNama nama provinsi untuk kode 2 digit; ok=false bila kode tidak dikenal.
func ProvNama(kode string) (string, bool) {
	if _, err := Geom(); err != nil {
		return "", false
	}
	i, ok := geomIdx[kode]
	if !ok {
		return "", false
	}
	return geom.Provinsi[i].Nama, true
}

// namaPendek nama provinsi ringkas untuk tampilan sempit (sumber memakai nama resmi panjang).
func namaPendek(n string) string {
	for _, r := range [][2]string{{"Daerah Khusus Ibukota ", "DKI "}, {"Daerah Istimewa ", "DI "}, {"Kepulauan Bangka Belitung", "Kep. Bangka Belitung"}} {
		if strings.HasPrefix(n, r[0]) {
			return r[1] + strings.TrimPrefix(n, r[0])
		}
	}
	return n
}

// PetaLevel tingkat warna 0..PetaLevels: 0 = tanpa post; selain itu ceil(5·ln(1+n)/ln(1+max)) (skala
// log: satu provinsi dominan — biasanya lokasi isu — tidak membuat provinsi lain tampak kosong).
// Port 1:1 di peta.js; kasus bersama testdata/peta_level_cases.json.
func PetaLevel(n, max int) int {
	if n <= 0 || max <= 0 {
		return 0
	}
	if n > max {
		n = max
	}
	l := int(math.Ceil(float64(PetaLevels)*math.Log1p(float64(n))/math.Log1p(float64(max)) - 1e-9))
	if l < 1 {
		l = 1
	}
	if l > PetaLevels {
		l = PetaLevels
	}
	return l
}

// PetaVM kartu peta provinsi.
type PetaVM struct {
	API      string         // basis API lingkup, mis. "/api/search/<sid>" (→ <API>/wilayah?prov=)
	PageHref string         // URL halaman tanpa query (fallback tanpa JS: <PageHref>?prov=XX)
	Counts   map[string]int // kode provinsi → jumlah post
	Coverage float64        // pecahan post terpetakan (0–1)
	Aktif    string         // provinsi terpilih ("" = semua)
	Panel    *WilayahVM     // panel kartu terfilter (render awal bila Aktif != "")
}

// ProvRowVM satu provinsi siap render.
type ProvRowVM struct {
	ProvGeom
	N     int
	Level int
}

// Rows semua provinsi (urutan geometri) dengan jumlah & tingkat warna.
func (vm PetaVM) Rows() []ProvRowVM {
	g, err := Geom()
	if err != nil {
		return nil
	}
	max := 0
	for _, n := range vm.Counts {
		if n > max {
			max = n
		}
	}
	out := make([]ProvRowVM, 0, len(g.Provinsi))
	for _, p := range g.Provinsi {
		n := vm.Counts[p.Kode]
		out = append(out, ProvRowVM{ProvGeom: p, N: n, Level: PetaLevel(n, max)})
	}
	return out
}

// Ranked provinsi diurutkan jumlah menurun lalu kode (tabel & daftar teratas).
func (vm PetaVM) Ranked() []ProvRowVM {
	rs := vm.Rows()
	sort.SliceStable(rs, func(i, j int) bool {
		if rs[i].N != rs[j].N {
			return rs[i].N > rs[j].N
		}
		return rs[i].Kode < rs[j].Kode
	})
	return rs
}

// Top maksimal n provinsi dengan post > 0.
func (vm PetaVM) Top(n int) []ProvRowVM {
	var out []ProvRowVM
	for _, r := range vm.Ranked() {
		if r.N <= 0 || len(out) >= n {
			break
		}
		out = append(out, r)
	}
	return out
}

// Total jumlah post terpetakan per provinsi (satu post bisa dihitung di > 1 provinsi).
func (vm PetaVM) Mapped() int {
	t := 0
	for _, n := range vm.Counts {
		t += n
	}
	return t
}

func (vm PetaVM) viewBox() string {
	g, _ := Geom()
	return g.ViewBox
}

func provClass(r ProvRowVM, aktif string) string {
	c := "prov lvl-" + strconv.Itoa(r.Level)
	if r.Kode == aktif {
		c += " aktif"
	}
	return c
}

func provLabel(nama string, n int) string {
	return nama + ": " + web.FormatPenuh(int64(n)) + " post"
}

func provHref(page, kode string) templ.SafeURL {
	return templ.SafeURL(page + "?prov=" + url.QueryEscape(kode) + "#peta")
}

func coverageText(c float64) string {
	return strconv.Itoa(int(math.Round(c*100))) + "%"
}

// WilayahVM panel kartu terfilter satu provinsi.
type WilayahVM struct {
	API   string
	Kode  string
	Nama  string
	Total int
	Cards []CardVM
	// Entitas kartu entitas terfilter provinsi (dikirim sebagai hx-swap-oob). nil = tidak dikirim.
	Entitas *EntitasVM
}

// EntitasVM kartu entitas teratas (PER/ORG/LOC).
type EntitasVM struct {
	API      string // basis API lingkup (→ <API>/entitas?prov=)
	Prov     string
	ProvNama string
	Tersedia bool
	Alasan   string // teks state kosong bila !Tersedia
	Cakupan  float64
	Poll     bool // perbarui berkala (NER masih berjalan)
	Grup     []EntitasGrupVM
}

// EntitasGrupVM satu kelompok tipe (Orang/Organisasi/Lokasi).
type EntitasGrupVM struct {
	Tipe  string // PER|ORG|LOC
	Label string
	Icon  string
	Items []EntitasItemVM
}

// EntitasItemVM satu entitas: nama tampilan, jumlah post, lebar bar relatif (persen dari terbesar grup).
type EntitasItemVM struct {
	Nama string
	N    int
	Pct  int
}

// EntitasGrup membangun grup PER/ORG/LOC (urutan tetap) dari daftar per tipe; Pct dihitung relatif
// terhadap item terbesar grup (min 4% agar bar tetap terlihat).
func EntitasGrup(per, org, loc []EntitasItemVM) []EntitasGrupVM {
	mk := func(tipe, label, icon string, it []EntitasItemVM) EntitasGrupVM {
		max := 0
		for _, x := range it {
			if x.N > max {
				max = x.N
			}
		}
		out := make([]EntitasItemVM, len(it))
		for i, x := range it {
			x.Pct = 0
			if max > 0 {
				x.Pct = int(math.Round(100 * float64(x.N) / float64(max)))
				if x.Pct < 4 {
					x.Pct = 4
				}
			}
			out[i] = x
		}
		return EntitasGrupVM{Tipe: tipe, Label: label, Icon: icon, Items: out}
	}
	return []EntitasGrupVM{
		mk("PER", "Orang", "user", per),
		mk("ORG", "Organisasi", "building-2", org),
		mk("LOC", "Lokasi", "map-pin", loc),
	}
}

func entitasURL(vm EntitasVM) string {
	return vm.API + "/entitas?prov=" + url.QueryEscape(vm.Prov)
}

func barPct(p int) templ.SafeCSS {
	return templ.SafeCSS("width:" + strconv.Itoa(p) + "%")
}

func cakupanText(c float64) string {
	if c <= 0 || c >= 1 {
		return ""
	}
	return coverageText(c) + " post sudah dianalisis NER"
}

func fmtN(n int) string { return web.FormatPenuh(int64(n)) }

func boolAttr(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

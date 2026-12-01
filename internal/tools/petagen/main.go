// Command petagen membuat geometri ringan peta provinsi Indonesia (38 provinsi, kode Kemendagri =
// kode internal/geo) untuk kartu "Peta provinsi" di halaman hasil pencarian & dasbor survei.
//
// Sumber: github.com/cahyadsn/wilayah_boundaries (MIT, (c) cahya dsn) commit srcCommit, berkas
// db/prov/wilayah_boundaries_prov_{1..8}.sql (sha256 di-pin di srcSHA). Berkas sumber (±4,6 MB) TIDAK
// di-commit; unduh ke folder sementara lalu jalankan dari root repo:
//
//	go run ./internal/tools/petagen -src E:\opini-data\tmp\m3-ui\geo-src
//
// Proses: kolom path (JSON MultiPolygon [lat,lng]) → proyeksi ekuirektangular (lintang ~0°, distorsi
// kecil) ke kotak lebar outW → Douglas–Peucker (toleransi tol satuan) → cincin < minArea satuan²
// dibuang (pulau kecil; cincin terbesar tiap provinsi selalu dipertahankan) → path SVG relatif
// berkoordinat bulat. Keluaran deterministik: web/static/geo/provinsi-38.json.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	srcRepo   = "https://github.com/cahyadsn/wilayah_boundaries"
	srcCommit = "2c0d8c791af7ca55ee06d17b8f34813e8e6bf1b1"
	outPath   = "web/static/geo/provinsi-38.json"

	outW = 1000.0 // lebar viewBox
	// Kotak batas (derajat) seluruh Indonesia + margin kecil.
	lngMin, lngMax = 94.9, 141.2
	latMin, latMax = -11.2, 6.2
)

// srcSHA sha256 berkas sumber (diperiksa sebelum diproses).
var srcSHA = map[string]string{
	"wilayah_boundaries_prov_1.sql": "a1d6d5d419df444298fdb3647ec533770e80f13a673cc44860e5d6c1cd16127d",
	"wilayah_boundaries_prov_2.sql": "ab881f05e54fa8594d5faeac1ef203c90fc61d8f6c4d1ae16152da8832fe58b7",
	"wilayah_boundaries_prov_3.sql": "6345c0fbb8be3d246b160ae8e25e1f4fd5c587da401c66e01cbab960130ee487",
	"wilayah_boundaries_prov_4.sql": "6d32082f68ee0ffb741b0eb98ad4f18ef0f160f37bf4928887253054c73af911",
	"wilayah_boundaries_prov_5.sql": "fcad3531c4ddce92dc7f4b55a844b57aa21262daaf2a094707c0fd3dd81a5202",
	"wilayah_boundaries_prov_6.sql": "5f139f7161860c89ce844215bffd4471f49245c9eef297bb8413801c07526cd4",
	"wilayah_boundaries_prov_7.sql": "ba9717155950a68f32f2f11187e1401584827c46593581d3d2381dfef9a01ad4",
	"wilayah_boundaries_prov_8.sql": "600f347431d4083980d9be57f1f46ecebd518091110cf6f922e760054bea343c",
}

// Peta keluaran (dibaca internal/web/views/peta.go).
type Peta struct {
	Sumber   string     `json:"sumber"`
	Lisensi  string     `json:"lisensi"`
	ViewBox  string     `json:"viewBox"`
	Provinsi []Provinsi `json:"provinsi"`
}

// Provinsi satu provinsi: kode 2 digit, nama, path SVG, titik label (centroid sumber, terproyeksi).
type Provinsi struct {
	Kode string `json:"kode"`
	Nama string `json:"nama"`
	D    string `json:"d"`
	CX   int    `json:"cx"`
	CY   int    `json:"cy"`
}

type pt struct{ X, Y float64 }

// reRow satu baris INSERT: ('11','Aceh',lat,lng,'[[[[lat,lng],...]]]')
var reRow = regexp.MustCompile(`^\s*\('(\d{2})',\s*'([^']*)',\s*(-?[\d.]+),\s*(-?[\d.]+),\s*'(\[.*\])'\)[,;]?\s*$`)

func scale() float64 { return outW / (lngMax - lngMin) }

func project(lat, lng float64) pt {
	k := scale()
	return pt{(lng - lngMin) * k, (latMax - lat) * k}
}

// parseRow mengurai satu baris INSERT; ok=false bila bukan baris data.
func parseRow(line string) (kode, nama string, lat, lng float64, mp [][][][2]float64, ok bool, err error) {
	m := reRow.FindStringSubmatch(line)
	if m == nil {
		return "", "", 0, 0, nil, false, nil
	}
	lat, err = strconv.ParseFloat(m[3], 64)
	if err != nil {
		return "", "", 0, 0, nil, false, fmt.Errorf("lat %s: %w", m[1], err)
	}
	lng, err = strconv.ParseFloat(m[4], 64)
	if err != nil {
		return "", "", 0, 0, nil, false, fmt.Errorf("lng %s: %w", m[1], err)
	}
	// MultiPolygon (4 tingkat); beberapa baris sumber berupa Polygon (3 tingkat).
	if err := json.Unmarshal([]byte(m[5]), &mp); err != nil {
		var poly [][][2]float64
		if err2 := json.Unmarshal([]byte(m[5]), &poly); err2 != nil {
			return "", "", 0, 0, nil, false, fmt.Errorf("path %s: %w", m[1], err)
		}
		mp = [][][][2]float64{poly}
	}
	return m[1], m[2], lat, lng, mp, true, nil
}

// simplify Douglas–Peucker (iteratif) dengan toleransi tol; titik pertama & terakhir dipertahankan.
func simplify(ps []pt, tol float64) []pt {
	if len(ps) < 3 {
		return ps
	}
	keep := make([]bool, len(ps))
	keep[0], keep[len(ps)-1] = true, true
	type span struct{ a, b int }
	stack := []span{{0, len(ps) - 1}}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		maxD, idx := -1.0, -1
		for i := s.a + 1; i < s.b; i++ {
			if d := segDist(ps[i], ps[s.a], ps[s.b]); d > maxD {
				maxD, idx = d, i
			}
		}
		if idx >= 0 && maxD > tol {
			keep[idx] = true
			stack = append(stack, span{s.a, idx}, span{idx, s.b})
		}
	}
	out := make([]pt, 0, len(ps)/4+2)
	for i, k := range keep {
		if k {
			out = append(out, ps[i])
		}
	}
	return out
}

// segDist jarak titik p ke ruas a–b.
func segDist(p, a, b pt) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(p.X-a.X, p.Y-a.Y)
	}
	t := ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / l2
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(p.X-(a.X+t*dx), p.Y-(a.Y+t*dy))
}

// area luas cincin (shoelace, nilai mutlak).
func area(ps []pt) float64 {
	s := 0.0
	for i := range ps {
		j := (i + 1) % len(ps)
		s += ps[i].X*ps[j].Y - ps[j].X*ps[i].Y
	}
	return math.Abs(s) / 2
}

// ringPath path SVG relatif berkoordinat bulat untuk satu cincin ("" bila degeneratif).
func ringPath(ps []pt) string {
	type ip struct{ x, y int }
	var q []ip
	for _, p := range ps {
		c := ip{int(math.Round(p.X)), int(math.Round(p.Y))}
		if len(q) > 0 && q[len(q)-1] == c {
			continue
		}
		q = append(q, c)
	}
	if len(q) > 1 && q[0] == q[len(q)-1] {
		q = q[:len(q)-1]
	}
	if len(q) < 3 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "M%d %d", q[0].x, q[0].y)
	b.WriteString("l")
	for i := 1; i < len(q); i++ {
		dx, dy := q[i].x-q[i-1].x, q[i].y-q[i-1].y
		if i > 1 && dx >= 0 {
			b.WriteByte(' ')
		}
		b.WriteString(strconv.Itoa(dx))
		if dy >= 0 {
			b.WriteByte(' ')
		}
		b.WriteString(strconv.Itoa(dy))
	}
	b.WriteString("z")
	return b.String()
}

// provinsiPath path SVG satu provinsi dari MultiPolygon [lat,lng]. Lubang (cincin ke-2 dst. tiap
// poligon) diabaikan — pada skala ini hanya danau kecil. Cincin terbesar selalu dipertahankan.
func provinsiPath(mp [][][][2]float64, tol, minArea float64) string {
	type ring struct {
		ps []pt
		a  float64
	}
	var rings []ring
	for _, poly := range mp {
		if len(poly) == 0 {
			continue
		}
		var ps []pt
		for _, c := range poly[0] {
			ps = append(ps, project(c[0], c[1]))
		}
		if len(ps) < 3 {
			continue
		}
		rings = append(rings, ring{ps, area(ps)})
	}
	if len(rings) == 0 {
		return ""
	}
	big := 0
	for i, r := range rings {
		if r.a > rings[big].a {
			big = i
		}
	}
	var parts []string
	for i, r := range rings {
		if i != big && r.a < minArea {
			continue
		}
		if s := ringPath(simplify(r.ps, tol)); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "")
}

func sha256File(p string) (string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func build(src string, tol, minArea float64) (Peta, error) {
	k := scale()
	h := math.Ceil((latMax - latMin) * k)
	pe := Peta{
		Sumber:  srcRepo + " @ " + srcCommit + " (db/prov/*.sql), disederhanakan oleh internal/tools/petagen",
		Lisensi: "MIT, (c) cahya dsn",
		ViewBox: fmt.Sprintf("0 0 %d %d", int(outW), int(h)),
	}
	names := make([]string, 0, len(srcSHA))
	for n := range srcSHA {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		p := filepath.Join(src, n)
		got, err := sha256File(p)
		if err != nil {
			return pe, fmt.Errorf("baca sumber: %w", err)
		}
		if got != srcSHA[n] {
			return pe, fmt.Errorf("sha256 %s = %s, harap %s", n, got, srcSHA[n])
		}
		f, err := os.Open(p)
		if err != nil {
			return pe, fmt.Errorf("buka sumber: %w", err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
		for sc.Scan() {
			kode, nama, lat, lng, mp, ok, err := parseRow(sc.Text())
			if err != nil {
				f.Close()
				return pe, fmt.Errorf("%s: %w", n, err)
			}
			if !ok {
				continue
			}
			c := project(lat, lng)
			pe.Provinsi = append(pe.Provinsi, Provinsi{Kode: kode, Nama: nama, D: provinsiPath(mp, tol, minArea),
				CX: int(math.Round(c.X)), CY: int(math.Round(c.Y))})
		}
		err = sc.Err()
		f.Close()
		if err != nil {
			return pe, fmt.Errorf("pindai %s: %w", n, err)
		}
	}
	sort.Slice(pe.Provinsi, func(i, j int) bool { return pe.Provinsi[i].Kode < pe.Provinsi[j].Kode })
	if len(pe.Provinsi) != 38 {
		return pe, fmt.Errorf("jumlah provinsi %d, harap 38", len(pe.Provinsi))
	}
	for _, p := range pe.Provinsi {
		if p.D == "" {
			return pe, fmt.Errorf("provinsi %s tanpa geometri", p.Kode)
		}
	}
	return pe, nil
}

func run() error {
	src := flag.String("src", "", "folder berisi wilayah_boundaries_prov_{1..8}.sql")
	tol := flag.Float64("tol", 0.7, "toleransi Douglas–Peucker (satuan viewBox)")
	minArea := flag.Float64("min-area", 2.5, "luas minimum cincin (satuan² viewBox)")
	flag.Parse()
	if *src == "" {
		return errors.New("-src wajib")
	}
	pe, err := build(*src, *tol, *minArea)
	if err != nil {
		return err
	}
	b, err := json.Marshal(pe)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("buat folder: %w", err)
	}
	if err := os.WriteFile(outPath, b, 0o644); err != nil {
		return fmt.Errorf("tulis %s: %w", outPath, err)
	}
	h := sha256.Sum256(b)
	fmt.Printf("%s: %d provinsi, %d byte, sha256 %s\n", outPath, len(pe.Provinsi), len(b), hex.EncodeToString(h[:]))
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "petagen:", err)
		os.Exit(1)
	}
}

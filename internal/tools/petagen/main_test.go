package main

import (
	"math"
	"testing"
)

func TestParseRowMultiPolygonDanPolygon(t *testing.T) {
	kode, nama, lat, lng, mp, ok, err := parseRow(`	('31','Daerah Khusus Ibukota Jakarta',-6.2, 106.8,'[[[[-6.1,106.7],[-6.1,106.9],[-6.3,106.9],[-6.1,106.7]]]]'),`)
	if err != nil || !ok || kode != "31" || nama != "Daerah Khusus Ibukota Jakarta" || lat != -6.2 || lng != 106.8 || len(mp) != 1 || len(mp[0][0]) != 4 {
		t.Fatalf("multipolygon: %v %v %q %q %v %v %d", err, ok, kode, nama, lat, lng, len(mp))
	}
	// beberapa baris sumber berupa Polygon (3 tingkat)
	_, _, _, _, mp, ok, err = parseRow(`('95','Papua Pegunungan',-4.0,139.0,'[[[-4.0,139.0],[-4.1,139.2],[-4.2,139.0],[-4.0,139.0]]]');`)
	if err != nil || !ok || len(mp) != 1 || len(mp[0]) != 1 || len(mp[0][0]) != 4 {
		t.Fatalf("polygon: %v %v %d", err, ok, len(mp))
	}
	if _, _, _, _, _, ok, _ := parseRow("INSERT INTO wilayah_boundaries(kode,nama,lat,lng,path) VALUES"); ok {
		t.Fatal("baris header bukan data")
	}
}

func TestSimplifyMembuangTitikKolinear(t *testing.T) {
	ps := []pt{{0, 0}, {1, 0.01}, {2, 0}, {3, 0.02}, {4, 0}, {4, 4}, {0, 4}, {0, 0}}
	got := simplify(ps, 0.5)
	if len(got) != 5 { // 4 sudut + titik penutup
		t.Fatalf("simplify = %v", got)
	}
	if got[0] != ps[0] || got[len(got)-1] != ps[len(ps)-1] {
		t.Fatal("titik ujung harus dipertahankan")
	}
}

func TestAreaDanRingPath(t *testing.T) {
	sq := []pt{{0, 0}, {10, 0}, {10, 10}, {0, 10}, {0, 0}}
	if a := area(sq); math.Abs(a-100) > 1e-9 {
		t.Fatalf("area = %v", a)
	}
	if d := ringPath(sq); d != "M0 0l10 0 0 10-10 0z" {
		t.Fatalf("ringPath = %q", d)
	}
	if d := ringPath([]pt{{0, 0}, {0.2, 0.1}, {0.1, 0.3}}); d != "" {
		t.Fatalf("cincin degeneratif harus kosong, dapat %q", d)
	}
}

func TestProvinsiPathMempertahankanCincinTerbesar(t *testing.T) {
	// dua pulau: besar (~1°) dan sangat kecil (dibuang min-area), terbesar selalu ada
	big := [][2]float64{{-6, 106}, {-6, 107}, {-7, 107}, {-7, 106}, {-6, 106}}
	tiny := [][2]float64{{-5, 110}, {-5, 110.01}, {-5.01, 110.01}, {-5, 110}}
	d := provinsiPath([][][][2]float64{{tiny}, {big}}, 0.5, 2.5)
	if d == "" || countM(d) != 1 {
		t.Fatalf("path = %q", d)
	}
}

func countM(s string) int {
	n := 0
	for _, c := range s {
		if c == 'M' {
			n++
		}
	}
	return n
}

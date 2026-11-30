package e2e

import (
	"math"
	"strings"
	"testing"
)

func TestCLSJendelaSesi(t *testing.T) {
	cases := []struct {
		name string
		in   []Shift
		want float64
	}{
		{"kosong", nil, 0},
		{"satu", []Shift{{T: 100, V: 0.02}}, 0.02},
		{"satu jendela", []Shift{{T: 100, V: 0.01}, {T: 500, V: 0.02}, {T: 1200, V: 0.01}}, 0.04},
		{"jeda >1s memutus", []Shift{{T: 0, V: 0.03}, {T: 1500, V: 0.01}, {T: 1700, V: 0.01}}, 0.03},
		{"jendela >5s dipotong", []Shift{{T: 0, V: 0.01}, {T: 900, V: 0.01}, {T: 1800, V: 0.01}, {T: 2700, V: 0.01}, {T: 3600, V: 0.01}, {T: 4500, V: 0.01}, {T: 5400, V: 0.01}}, 0.06},
		{"tidak terurut", []Shift{{T: 1200, V: 0.01}, {T: 100, V: 0.01}, {T: 500, V: 0.02}}, 0.04},
	}
	for _, c := range cases {
		if got := CLS(c.in); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: CLS=%v mau %v", c.name, got, c.want)
		}
	}
	if s := SumShift([]Shift{{T: 0, V: 0.1}, {T: 5000, V: 0.2}}); math.Abs(s-0.3) > 1e-9 {
		t.Errorf("SumShift=%v", s)
	}
}

func TestPercentile(t *testing.T) {
	xs := make([]float64, 100)
	for i := range xs {
		xs[i] = float64(100 - i) // 100..1
	}
	if p := Percentile(xs, 95); p != 95 {
		t.Errorf("p95=%v", p)
	}
	if p := Percentile(xs, 0); p != 1 {
		t.Errorf("p0=%v", p)
	}
	if p := Percentile([]float64{7}, 95); p != 7 {
		t.Errorf("p95 tunggal=%v", p)
	}
	if !math.IsNaN(Percentile(nil, 95)) {
		t.Errorf("kosong harus NaN")
	}
}

func TestLongTaskTotal(t *testing.T) {
	ts := []Task{{100, 60}, {2000, 80}, {9000, 200}, {12000, 300}}
	if s := LongTaskTotal(ts, 1000, 10000); s != 280 {
		t.Errorf("total=%v", s)
	}
}

func TestReport(t *testing.T) {
	var r Report
	if !r.Failed() {
		t.Errorf("laporan kosong harus gagal")
	}
	r.Mode = "fixture"
	r.Add("node DOM", true, "1200", "< 4000", "")
	r.Add("dialog | alert", false, "1", "0", "baris\nbaru")
	if !r.Failed() {
		t.Errorf("harus gagal")
	}
	md := r.Markdown()
	for _, want := range []string{"| 1 | node DOM | LULUS | 1200 | < 4000 |", `dialog \| alert`, "**GAGAL**", "1 lulus, 1 gagal"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown tidak memuat %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "baris\nbaru") {
		t.Errorf("baris baru tidak di-escape")
	}
	if txt := r.Text(); !strings.Contains(txt, "GAGAL  dialog | alert") {
		t.Errorf("teks:\n%s", txt)
	}
}

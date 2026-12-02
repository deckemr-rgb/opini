package isu

import (
	"math/rand"
	"testing"
)

func v3(a, b, c float32) []float32 { return []float32{a, b, c} }

func TestAssignTerdekat(t *testing.T) {
	a, err := NewAssigner([]Centroid{
		{TopicID: 2, Vec: v3(0, 0, 5)},
		{TopicID: 0, Vec: v3(1, 0, 0)},
		{TopicID: 1, Vec: v3(0, 2, 0)},
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		v    []float32
		want int
	}{
		{v3(10, 1, 0), 0}, {v3(0.1, 3, 0.2), 1}, {v3(0, -1, 4), 2},
	}
	for _, c := range cases {
		if got, _ := a.Assign(c.v); got != c.want {
			t.Errorf("Assign(%v) = %d, mau %d", c.v, got, c.want)
		}
	}
	// skala vektor tidak berpengaruh (cosine)
	_, s1 := a.Assign(v3(1, 1, 0))
	_, s2 := a.Assign(v3(100, 100, 0))
	if d := s1 - s2; d > 1e-6 || d < -1e-6 {
		t.Errorf("cosine tidak invarian skala: %v vs %v", s1, s2)
	}
}

func TestAssignSeriTopikTerkecil(t *testing.T) {
	// v tepat di tengah topik 3 dan 7 → selalu 3, apa pun urutan masukan
	for i := 0; i < 20; i++ {
		cs := []Centroid{{TopicID: 7, Vec: v3(0, 1, 0)}, {TopicID: 3, Vec: v3(1, 0, 0)}}
		if i%2 == 1 {
			cs[0], cs[1] = cs[1], cs[0]
		}
		a, err := NewAssigner(cs)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := a.Assign(v3(1, 1, 0)); got != 3 {
			t.Fatalf("seri: dapat %d, mau 3", got)
		}
	}
}

func TestAssignDeterministikAcak(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	rnd := func() []float32 {
		v := make([]float32, 384)
		for i := range v {
			v[i] = float32(r.NormFloat64())
		}
		return v
	}
	var cs []Centroid
	for i := 0; i < 40; i++ {
		cs = append(cs, Centroid{TopicID: i, Vec: rnd(), MinSim: 0.05})
	}
	a1, err := NewAssigner(cs)
	if err != nil {
		t.Fatal(err)
	}
	// urutan centroid dibalik → hasil identik
	rev := make([]Centroid, len(cs))
	for i := range cs {
		rev[len(cs)-1-i] = cs[i]
	}
	a2, _ := NewAssigner(rev)
	for i := 0; i < 500; i++ {
		v := rnd()
		t1, s1 := a1.Assign(v)
		t2, s2 := a2.Assign(v)
		t3, s3 := a1.Assign(v)
		if t1 != t2 || s1 != s2 || t1 != t3 || s1 != s3 {
			t.Fatalf("tidak deterministik: (%d,%v) (%d,%v) (%d,%v)", t1, s1, t2, s2, t3, s3)
		}
	}
}

func TestAssignOutlier(t *testing.T) {
	a, err := NewAssigner([]Centroid{{TopicID: 0, Vec: v3(1, 0, 0), MinSim: 0.9}, {TopicID: 1, Vec: v3(0, 1, 0)}})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := a.Assign(v3(1, 0.8, 0)); got != Outlier { // terdekat 0 tetapi cos≈0,78 < 0,9
		t.Errorf("mau outlier, dapat %d", got)
	}
	if got, _ := a.Assign(v3(1, 0.1, 0)); got != 0 {
		t.Errorf("mau 0, dapat %d", got)
	}
	if got, _ := a.Assign(v3(0, 0, 0)); got != Outlier {
		t.Errorf("vektor nol harus outlier, dapat %d", got)
	}
	if got, _ := a.Assign([]float32{1, 2}); got != Outlier {
		t.Errorf("dimensi salah harus outlier, dapat %d", got)
	}
}

func TestNewAssignerValidasi(t *testing.T) {
	bad := [][]Centroid{
		nil,
		{{TopicID: 0, Vec: nil}},
		{{TopicID: -1, Vec: v3(1, 0, 0)}},
		{{TopicID: 0, Vec: v3(1, 0, 0)}, {TopicID: 0, Vec: v3(0, 1, 0)}},
		{{TopicID: 0, Vec: v3(1, 0, 0)}, {TopicID: 1, Vec: []float32{1, 0}}},
		{{TopicID: 0, Vec: v3(0, 0, 0)}},
	}
	for i, cs := range bad {
		if _, err := NewAssigner(cs); err == nil {
			t.Errorf("kasus %d: mau galat", i)
		}
	}
}

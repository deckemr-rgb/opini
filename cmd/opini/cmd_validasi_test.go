package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/validasi"
)

func TestParseSampelFlags(t *testing.T) {
	seed := func() uint64 { return 777 }
	o, err := parseSampelFlags([]string{"--survey", "3", "--batch", "b1", "--per-strata", "100"}, seed)
	if err != nil {
		t.Fatal(err)
	}
	d := o.spec.Design
	if d.Mode != validasi.AlokasiSama || d.PerStrata != 100 || d.Acak != 150 || d.Seed != 777 ||
		o.spec.Task != "sentiment" || strings.Join(o.spec.Labels, ",") != "pos,neu,neg" || o.spec.Guideline != "v1" {
		t.Fatalf("bawaan: %+v", o.spec)
	}
	o, err = parseSampelFlags([]string{"--survey", "3", "--batch", "b2", "--total", "600", "--min-per-strata", "20",
		"--seed", "42", "--acak", "0", "--labels", "setuju, menolak ,netral", "--task", "stance"}, seed)
	if err != nil {
		t.Fatal(err)
	}
	d = o.spec.Design
	if d.Mode != validasi.AlokasiProporsional || d.Total != 600 || d.MinPerStrata != 20 || d.Seed != 42 || d.Acak != 0 ||
		strings.Join(o.spec.Labels, "|") != "setuju|menolak|netral" {
		t.Fatalf("proporsional: %+v", o.spec)
	}
	for _, bad := range [][]string{
		{"--batch", "b"},
		{"--survey", "1"},
		{"--survey", "1", "--batch", "b", "--per-strata", "5", "--total", "9"},
		{"--survey", "1", "--batch", "b", "--seed", "-1"},
		{"--survey", "1", "--batch", "b", "--seed", "9223372036854775808"},
	} {
		if _, err := parseSampelFlags(bad, seed); err == nil {
			t.Errorf("%v seharusnya ditolak", bad)
		}
	}
	if s := cryptoSeed(); s>>63 != 0 {
		t.Fatal("seed harus < 2^63")
	}
}

func TestPrintSampel(t *testing.T) {
	var units []validasi.Unit
	for i := 0; i < 20; i++ {
		units = append(units, validasi.Unit{PostPK: int64(i + 1), Channel: "news", Lang: "id", Class: "neg"})
	}
	spec := validasi.BatchSpec{BatchID: "b1", SurveyID: 1, Task: "sentiment", Design: validasi.Design{Seed: 5, Acak: 4, Mode: validasi.AlokasiSama, PerStrata: 5}}
	res, err := validasi.Draw(units, spec.Design)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	printSampel(&buf, spec, res)
	out := buf.String()
	for _, s := range []string{"seed 5", "N=20", "π=0.200000", "news|id|neg", "0.250000"} {
		if !strings.Contains(out, s) {
			t.Fatalf("keluaran tidak memuat %q:\n%s", s, out)
		}
	}
}

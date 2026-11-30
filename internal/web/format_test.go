package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type formatCases struct {
	Ringkas [][2]json.RawMessage `json:"ringkas"`
	Penuh   [][2]json.RawMessage `json:"penuh"`
	Tanggal [][2]string          `json:"tanggal"`
	Relatif [][3]string          `json:"relatif"`
	Durasi  [][2]json.RawMessage `json:"durasi"`
}

func loadCases(t *testing.T) formatCases {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "format_cases.json"))
	if err != nil {
		t.Fatalf("baca kasus: %v", err)
	}
	var c formatCases
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("parse kasus: %v", err)
	}
	return c
}

func numStr(t *testing.T, p [2]json.RawMessage) (int64, string) {
	t.Helper()
	var n int64
	var s string
	if err := json.Unmarshal(p[0], &n); err != nil {
		t.Fatalf("angka: %v", err)
	}
	if err := json.Unmarshal(p[1], &s); err != nil {
		t.Fatalf("string: %v", err)
	}
	return n, s
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("waktu %q: %v", s, err)
	}
	return tm
}

func TestFormatRingkas(t *testing.T) {
	for _, c := range loadCases(t).Ringkas {
		n, want := numStr(t, c)
		if got := FormatRingkas(n); got != want {
			t.Errorf("FormatRingkas(%d) = %q, mau %q", n, got, want)
		}
	}
}

func TestFormatPenuh(t *testing.T) {
	for _, c := range loadCases(t).Penuh {
		n, want := numStr(t, c)
		if got := FormatPenuh(n); got != want {
			t.Errorf("FormatPenuh(%d) = %q, mau %q", n, got, want)
		}
	}
}

func TestFormatTanggalBadge(t *testing.T) {
	for _, c := range loadCases(t).Tanggal {
		if got := FormatTanggalBadge(mustTime(t, c[0])); got != c[1] {
			t.Errorf("FormatTanggalBadge(%s) = %q, mau %q", c[0], got, c[1])
		}
	}
}

func TestFormatRelatif(t *testing.T) {
	for _, c := range loadCases(t).Relatif {
		if got := FormatRelatif(mustTime(t, c[0]), mustTime(t, c[1])); got != c[2] {
			t.Errorf("FormatRelatif(%s, %s) = %q, mau %q", c[0], c[1], got, c[2])
		}
	}
}

func TestFormatDurasi(t *testing.T) {
	for _, c := range loadCases(t).Durasi {
		n, want := numStr(t, c)
		if got := FormatDurasi(n); got != want {
			t.Errorf("FormatDurasi(%d) = %q, mau %q", n, got, want)
		}
	}
}

func TestFormatEkstrem(t *testing.T) {
	// Tidak boleh panik di batas int64.
	_ = FormatRingkas(-9223372036854775808)
	_ = FormatPenuh(-9223372036854775808)
	if got := FormatPenuh(-9223372036854775808); got != "-9.223.372.036.854.775.808" {
		t.Errorf("FormatPenuh(MinInt64) = %q", got)
	}
}

package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestParseTreesDurasiMenit(t *testing.T) {
	tr, err := parseTrees(" uji=123, demo=456 ")
	if err != nil || tr["uji"] != 123 || tr["demo"] != 456 || len(tr) != 2 {
		t.Fatalf("%v %v", tr, err)
	}
	for _, bad := range []string{"123", "uji=", "uji=0", "=5", "uji=x"} {
		if _, err := parseTrees(bad); err == nil {
			t.Fatalf("%q harus ditolak", bad)
		}
	}
	d, err := parseDurations("2m, 3m,2m30s")
	if err != nil || len(d) != 3 || d[2] != 150*time.Second {
		t.Fatalf("%v %v", d, err)
	}
	if _, err := parseDurations("2m,-1s"); err == nil {
		t.Fatal("durasi negatif harus ditolak")
	}
	m, err := parseMarks("0,5,10,20,30")
	if err != nil || len(m) != 5 || m[4] != 30 {
		t.Fatalf("%v %v", m, err)
	}
	if _, err := parseMarks("5,-1"); err == nil {
		t.Fatal("menit negatif harus ditolak")
	}
}

func TestBenchBebanTolakDBUtamaDanDemo(t *testing.T) {
	ctx := context.Background()
	if err := runBenchBeban(ctx, []string{"--base", "http://127.0.0.1:5555"}); err == nil {
		t.Fatal("tanpa --db harus ditolak")
	}
	err := runBenchBeban(ctx, []string{"--base", "http://127.0.0.1:5555", "--db", "postgres://opini:x@127.0.0.1:5433/opini"})
	if err == nil || !strings.Contains(err.Error(), "menolak DB utama") {
		t.Fatalf("DB utama: %v", err)
	}
	err = runBenchBeban(ctx, []string{"--base", "http://127.0.0.1:8080", "--db", "postgres://opini:x@127.0.0.1:55999/opini"})
	if err == nil || !strings.Contains(err.Error(), "instans demo") {
		t.Fatalf("instans demo: %v", err)
	}
	if err := runBenchRAM(ctx, []string{"--interval", "1s"}); err == nil {
		t.Fatal("bench ram tanpa --csv harus ditolak")
	}
}

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/bench"
)

func TestBenchPGTolakDBUtama(t *testing.T) {
	for _, args := range [][]string{
		{"--db", "postgres://opini:x@127.0.0.1:5433/opini", "--skip-load"},
		{"--db", "host=localhost port=5433 user=opini", "--n", "10", "--upsert", "0", "--reupsert", "0"},
		{},
	} {
		err := runBenchPG(context.Background(), args)
		if err == nil {
			t.Fatalf("args %v seharusnya ditolak", args)
		}
	}
	if err := runBenchPG(context.Background(), []string{"--db", "postgres://opini:x@127.0.0.1:5433/opini"}); err == nil ||
		!strings.Contains(err.Error(), "menolak DB utama") {
		t.Fatalf("galat penolakan DB utama tidak jelas: %v", err)
	}
}

func TestPrintBenchPG(t *testing.T) {
	r := bench.PGResult{
		Server: map[string]string{"server_version": "17"},
		Bulk:   &bench.PhaseResult{Posts: 10, Seconds: 1, PostsPerSec: 10, DBSeconds: 0.5},
		Tables: []bench.RelSize{{Name: "posts", Rows: 10, TotalBytes: 1 << 20}},
		FTS:    bench.FTSResult{Queries: 1, Runs: 2, PerQuery: []bench.FTSQuery{{Q: "banjir", Hits: 3}}},
	}
	var b bytes.Buffer
	if err := printBenchPG(&b, r); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"muat massal (COPY)", "posts", "1.0 MiB", "banjir"} {
		if !strings.Contains(out, want) {
			t.Errorf("keluaran tanpa %q:\n%s", want, out)
		}
	}
}

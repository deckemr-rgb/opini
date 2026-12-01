package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/bench"
	"github.com/opini-riset/opini/internal/nlp"
)

func TestNERCaseResultsOffsetKarakter(t *testing.T) {
	text := "Éva ke Bandung"
	b := strings.Index(text, "Bandung")
	got := nerCaseResults([]string{text, "x"}, [][]int{{3, 9, 1}},
		[][]nlp.Entity{{{Type: "GPE", Text: "Bandung", Start: b, End: b + 7, Score: 0.5}}})
	if len(got) != 2 || len(got[0].Entities) != 1 || got[1].InputIDs != nil || got[1].Entities != nil {
		t.Fatalf("dapat %+v", got)
	}
	if e := got[0].Entities[0]; e.Start != 7 || e.End != 14 || e.Type != "GPE" || e.Score != 0.5 {
		t.Fatalf("entitas %+v", e)
	}
}

func TestPrintBenchNER(t *testing.T) {
	var b bytes.Buffer
	r := NERBenchResult{Check: bench.NERCheck{Cases: 20, IDsMatch: 20, Pass: false, Mismatches: []string{"#1 beda"}}}
	if err := printBenchNER(&b, r, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "lulus=false") || !strings.Contains(b.String(), "BEDA #1 beda") {
		t.Fatalf("keluaran %q", b.String())
	}
	b.Reset()
	if err := printBenchNER(&b, r, true); err != nil || !strings.Contains(b.String(), `"ids_match":20`) {
		t.Fatalf("json %q %v", b.String(), err)
	}
}

func TestBenchNERButuhGPU(t *testing.T) {
	if nlp.Available {
		t.Skip("build gpu")
	}
	err := runBenchNER(context.Background(), []string{"--n", "1"})
	if !errors.Is(err, nlp.ErrButuhBuildGPU) {
		t.Fatalf("ingin ErrButuhBuildGPU, dapat %v", err)
	}
}

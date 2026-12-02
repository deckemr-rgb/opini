package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/jobs"
)

func TestSurveiArgumen(t *testing.T) {
	ctx := context.Background()
	if err := runSurveiAnalisis(ctx, []string{"--survey", "1", "--prioritas", "1"}); err == nil || !strings.Contains(err.Error(), "prioritas") {
		t.Fatalf("priority 1 (sesi live) harus ditolak: %v", err)
	}
	if err := runSurveiAnalisis(ctx, nil); err == nil {
		t.Fatal("--survey wajib")
	}
	if err := runSurveiTambah(ctx, []string{"--survey", "1"}); err == nil {
		t.Fatal("--sesi wajib")
	}
	if got := splitList(" a, ,b,"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("splitList %q", got)
	}
}

func TestPrintSurveyCoverage(t *testing.T) {
	var b bytes.Buffer
	printSurveyCoverage(&b, jobs.SurveyCoverage{SurveyID: 7, Members: 10, WithText: 8, LangFinal: 10, SentEligible: 6, SentLabeled: 6,
		NERDone: 10, Embedded: 8, Videos: 2, TranscriptFinal: 2, Full: 8, ByPlatform: map[string]int64{"youtube": 2, "news": 8}})
	out := b.String()
	for _, want := range []string{"survei 7: anggota 10 (bertext 8) — news=8 youtube=2", "sentimen         6/6 layak-id (100.0%)",
		"transkrip video  2/2 final", "TERANALISIS PENUH 8/8 bertext (100.0%)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("keluaran tanpa %q:\n%s", want, out)
		}
	}
	if pct(1, 0) != "-" {
		t.Fatal("pct pembagi nol")
	}
}

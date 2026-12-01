package main

import (
	"testing"

	"github.com/opini-riset/opini/internal/collect/fourcat"
)

func TestParseImportArgs(t *testing.T) {
	a, err := parseImportArgs([]string{"--format", "zeeschuimer", "x.ndjson", "--query", "banjir", "--dry-run"})
	if err != nil || a.file != "x.ndjson" || a.format != fourcat.Zeeschuimer || a.query != "banjir" || !a.dryRun {
		t.Fatalf("%+v %v", a, err)
	}
	a, err = parseImportArgs([]string{"data.ndjson", "--format=4cat", "--platform", "TikTok", "--survey", "3"})
	if err != nil || a.format != fourcat.FourCAT || a.platform != "tiktok" || a.survey != 3 {
		t.Fatalf("%+v %v", a, err)
	}
	for _, bad := range [][]string{
		{},
		{"a.ndjson", "b.ndjson"},
		{"--format", "csv", "a.ndjson"},
		{"--platform", "myspace", "a.ndjson"},
		{"--session", "x", "--survey", "1", "a.ndjson"},
		{"--dry-run", "--survey", "1", "a.ndjson"},
	} {
		if _, err := parseImportArgs(bad); err == nil {
			t.Errorf("mestinya galat: %v", bad)
		}
	}
}

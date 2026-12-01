package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

func TestSearchParam(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	cases := map[time.Duration]string{
		12 * time.Hour:       "CAISAggC", // hari ini
		7 * 24 * time.Hour:   "CAISAggD", // minggu ini
		30 * 24 * time.Hour:  "CAISAggE", // bulan ini
		200 * 24 * time.Hour: "CAISAggF", // tahun ini
		800 * 24 * time.Hour: "CAI=",     // urut terbaru saja
	}
	for age, want := range cases {
		if got := SearchParam(now.Add(-age), now, true, DurAny); got != want {
			t.Errorf("umur %v: %s, mau %s", age, got, want)
		}
	}
	if got := SearchParam(now.Add(-7*24*time.Hour), now, false, DurAny); got != "EgIIAw==" {
		t.Errorf("relevansi: %s", got)
	}
	if got := SearchParam(now.Add(-7*24*time.Hour), now, true, DurShort); got != "CAISBAgDGAE=" {
		t.Errorf("durasi pendek: %s", got)
	}
	if n := len(RisetArgSets("x", 600, now.Add(-7*24*time.Hour), now)); n != 4 {
		t.Errorf("RisetArgSets = %d", n)
	}
	args := BuildRisetArgs("  harga   beras ", 5000, now.Add(-7*24*time.Hour), now, true, DurAny)
	got := strings.Join(args, "|")
	want := "https://www.youtube.com/results?search_query=harga+beras&sp=CAISAggD|--flat-playlist|-J|--no-warnings|--playlist-end|1000|--extractor-args|youtubetab:approximate_date"
	if got != want {
		t.Fatalf("args:\n%s\n%s", got, want)
	}
}

// TestCollectRiset: Limit > 100 → argumen riset, dedup ID ganda, filter tanggal (presisi hari longgar 1 hari).
func TestCollectRiset(t *testing.T) {
	now := time.Now().UTC()
	day := func(d int) float64 {
		t := now.AddDate(0, 0, -d)
		return float64(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Unix())
	}
	hoursAgo := float64(now.Add(-2*time.Hour).Unix()) + 7 // bukan tengah malam → relative
	ent := func(id string, ts float64) map[string]any {
		return map[string]any{"id": id, "title": "v " + id, "timestamp": ts}
	}
	pl := map[string]any{"entries": []any{ent("a", hoursAgo), ent("b", day(3)), ent("a", hoursAgo),
		ent("c", day(7)), ent("d", day(8)), ent("e", day(30))}}
	body, _ := json.Marshal(pl)
	var gotArgs []string
	calls := 0
	y := &YtDlp{Bin: "x", TempDir: t.TempDir(), Run: func(_ context.Context, _ string, args, _ []string) ([]byte, []byte, error) {
		gotArgs = args
		calls++
		if calls >= 2 {
			return nil, []byte("ERROR: sementara"), errors.New("exit 1") // urutan kedua gagal: hasil pertama tetap dipakai
		}
		return body, nil, nil
	}}
	out := make(chan collect.RawItem, 20)
	req := collect.Request{Query: "banjir", Limit: 600, Since: now.Add(-7 * 24 * time.Hour), Until: now}
	if _, err := y.Collect(context.Background(), req, out); err != nil {
		t.Fatal(err)
	}
	close(out)
	if calls != 4 || !strings.HasPrefix(gotArgs[0], "https://www.youtube.com/results?") || gotArgs[5] != "600" {
		t.Fatalf("argumen riset: %q", gotArgs)
	}
	var ids []string
	prec := map[string]string{}
	for it := range out {
		ids = append(ids, it.NativeID)
		prec[it.NativeID] = it.CreatedAtPrecision
	}
	// a (sekali), b, c (hari ke-7: beririsan dengan rentang); d & e di luar rentang.
	if strings.Join(ids, ",") != "a,b,c" {
		t.Fatalf("ids = %v", ids)
	}
	if prec["a"] != "relative" || prec["b"] != "day" {
		t.Fatalf("presisi: %v", prec)
	}
	// mode cepat tetap ytsearch
	y.Run = func(_ context.Context, _ string, args, _ []string) ([]byte, []byte, error) {
		gotArgs = args
		return body, nil, nil
	}
	if _, err := y.Collect(context.Background(), collect.Request{Query: "banjir", Limit: 50}, make(chan collect.RawItem, 20)); err != nil {
		t.Fatal(err)
	}
	if gotArgs[0] != "ytsearch50:banjir" {
		t.Fatalf("cepat: %q", gotArgs)
	}
}

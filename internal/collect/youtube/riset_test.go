package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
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
	if n := len(RisetArgSets("x", 600, now.Add(-7*24*time.Hour), now, now)); n != 4 {
		t.Errorf("RisetArgSets = %d", n)
	}
	args := BuildRisetArgs("  harga   beras ", 5000, now.Add(-7*24*time.Hour), now, true, DurAny)
	got := strings.Join(args, "|")
	want := "https://www.youtube.com/results?search_query=harga+beras&sp=CAISAggD|--flat-playlist|-J|--no-warnings|--playlist-end|1000|--extractor-args|youtubetab:approximate_date"
	if got != want {
		t.Fatalf("args:\n%s\n%s", got, want)
	}
}

// TestCollectRiset: Deep (mode Riset) → argumen riset, dedup ID ganda, filter tanggal (presisi hari longgar 1 hari).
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
	req := collect.Request{Query: "banjir", Limit: 600, Since: now.Add(-7 * 24 * time.Hour), Until: now, Deep: true}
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

// TestCollectCepatLargeLimit (K-07/P-11): mode Cepat dengan target besar tetap satu ytsearch (maks 100),
// bukan jalur Riset.
func TestCollectCepatLargeLimit(t *testing.T) {
	var calls []string
	y := &YtDlp{Bin: "x", TempDir: t.TempDir(), Run: func(_ context.Context, _ string, args, _ []string) ([]byte, []byte, error) {
		calls = append(calls, args[0])
		return []byte(`{"entries":[]}`), nil, nil
	}}
	req := collect.Request{Query: "banjir", Limit: 300, Since: time.Now().Add(-7 * 24 * time.Hour), Until: time.Now()}
	if _, err := y.Collect(context.Background(), req, make(chan collect.RawItem, 1)); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0] != "ytsearch100:banjir" {
		t.Fatalf("cepat limit 300: %q", calls)
	}
}

// TestRisetArgSetsPastRange (K-1): rentang lampau → operator after:/before: di kueri, tanpa filter
// "tanggal upload" relatif-ke-now; rentang terkini tetap memakai filter tanggal upload.
func TestRisetArgSetsPastRange(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	since := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(2026, 10, 7, 23, 59, 59, 0, time.UTC)
	sets := RisetArgSets("banjir bandang", 600, since, until, now)
	if len(sets) != 4 {
		t.Fatalf("%d pencarian", len(sets))
	}
	u, err := url.Parse(sets[0][0])
	if err != nil {
		t.Fatal(err)
	}
	if q := u.Query().Get("search_query"); q != "banjir bandang after:2026-09-30 before:2026-10-08" {
		t.Fatalf("kueri rentang lampau: %q", q)
	}
	if sp := u.Query().Get("sp"); sp != SearchParam(time.Time{}, now, true, DurShort) {
		t.Fatalf("sp rentang lampau memakai filter tanggal upload relatif: %q", sp)
	}
	recent := RisetArgSets("banjir", 600, now.Add(-7*24*time.Hour), now, now)
	if strings.Contains(recent[0][0], "after%3A") || !strings.Contains(recent[0][0], "sp=CAISBAgDGAE") {
		t.Fatalf("rentang terkini berubah: %s", recent[0][0])
	}
}

// TestCollectRisetStreamsAndTimeout (P-6): hasil pencarian pertama dikirim sebelum pencarian berikutnya
// berjalan, dan pencarian yang melewati SearchTimeout tidak membuang hasil yang sudah ada.
func TestCollectRisetStreamsAndTimeout(t *testing.T) {
	old := SearchTimeout
	SearchTimeout = 50 * time.Millisecond
	defer func() { SearchTimeout = old }()
	now := time.Now().UTC()
	body, _ := json.Marshal(map[string]any{"entries": []any{
		map[string]any{"id": "a", "title": "a", "timestamp": float64(now.Add(-time.Hour).Unix()) + 7},
		map[string]any{"id": "b", "title": "b", "timestamp": float64(now.Add(-2*time.Hour).Unix()) + 7},
	}})
	out := make(chan collect.RawItem, 10)
	calls := 0
	y := &YtDlp{Bin: "x", TempDir: t.TempDir(), Run: func(ctx context.Context, _ string, _, _ []string) ([]byte, []byte, error) {
		calls++
		if calls == 1 {
			return body, nil, nil
		}
		if calls == 2 && len(out) != 2 {
			t.Errorf("hasil pencarian 1 belum dikirim saat pencarian 2 mulai (len(out)=%d)", len(out))
		}
		<-ctx.Done() // pencarian macet sampai batas waktu per pencarian
		return nil, []byte("killed"), ctx.Err()
	}}
	req := collect.Request{Query: "banjir", Limit: 600, Deep: true, Since: now.Add(-7 * 24 * time.Hour), Until: now}
	if _, err := y.Collect(context.Background(), req, out); err != nil {
		t.Fatalf("galat walau ada hasil: %v", err)
	}
	if calls != 4 || len(out) != 2 {
		t.Fatalf("calls=%d item=%d", calls, len(out))
	}
}

// TestYtDlpSemaphore (F/P-1): proses yt-dlp bersamaan tidak melebihi MaxConcurrent walau banyak run
// (varian/sesi) berjalan paralel.
func TestYtDlpSemaphore(t *testing.T) {
	var cur, peak atomic.Int32
	y := &YtDlp{Bin: "x", TempDir: t.TempDir(), Run: func(context.Context, string, []string, []string) ([]byte, []byte, error) {
		n := cur.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		cur.Add(-1)
		return []byte(`{"entries":[]}`), nil, nil
	}}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := collect.Request{Query: "banjir", Limit: 600, Deep: true}
			if _, err := y.Collect(context.Background(), req, make(chan collect.RawItem, 1)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if p := peak.Load(); p > MaxConcurrent || p < 1 {
		t.Fatalf("puncak yt-dlp bersamaan = %d, maks %d", p, MaxConcurrent)
	}
}

// TestDropCoarseDates (K-1): rentang lampau — perkiraan tanggal berbutir bulan (umur > 4 minggu) atau di
// luar rentang jadi 'unknown' (video tetap disimpan, dibatasi server oleh after:/before:); tanggal exact
// dan perkiraan berbutir hari dalam rentang tetap.
func TestDropCoarseDates(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	since := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	until := time.Date(2026, 11, 27, 23, 0, 0, 0, time.UTC)
	items := []collect.RawItem{
		{NativeID: "luar", CreatedAt: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), CreatedAtPrecision: "day"},
		{NativeID: "dalam", CreatedAt: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), CreatedAtPrecision: "day"},
		{NativeID: "exact", CreatedAt: time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC), CreatedAtPrecision: "exact"},
		{NativeID: "bulan", CreatedAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), CreatedAtPrecision: "day"},
	}
	got := FilterByDate(dropCoarseDates(items, since, until, now), since, until)
	ids := []string{}
	for _, it := range got {
		ids = append(ids, it.NativeID+":"+it.CreatedAtPrecision)
	}
	if strings.Join(ids, ",") != "luar:unknown,dalam:day,bulan:unknown" {
		t.Fatalf("%v", ids)
	}
}

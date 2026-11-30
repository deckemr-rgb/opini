package collect

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadJSONLFixture(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "testdata", "jsonl", "x_sample.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var items []RawItem
	var cps []string
	var doneCount int
	var doneTrunc bool
	var logs []string
	st, err := ReadJSONL(f, Handlers{
		OnItem:       func(it RawItem) error { items = append(items, it); return nil },
		OnCheckpoint: func(c string) { cps = append(cps, c) },
		OnDone:       func(c int, tr bool) { doneCount, doneTrunc = c, tr },
		OnLog:        func(m string) { logs = append(logs, m) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || st.Items != 3 {
		t.Fatalf("items = %d, mau 3", len(items))
	}
	if items[0].Text != "Harga beras naik lagi 😭😭 gak kuat bgt #beras" {
		t.Errorf("emoji rusak: %q", items[0].Text)
	}
	if !strings.Contains(items[1].Text, "ꦲꦏ꧀ꦱꦫ") {
		t.Errorf("aksara Jawa rusak: %q", items[1].Text)
	}
	if strings.ContainsRune(items[2].Text, '\r') {
		t.Error("\\r harus dipangkas")
	}
	if items[0].Author.Handle != "warga_a" || items[0].Metrics["like"] != 12 || items[0].CreatedAt.IsZero() {
		t.Errorf("field item salah: %+v", items[0])
	}
	if len(cps) != 1 || cps[0] != "abc123" || st.LastCursor != "abc123" {
		t.Errorf("checkpoint = %v", cps)
	}
	if doneCount != 3 || !doneTrunc || !st.Done {
		t.Errorf("done = %d %v", doneCount, doneTrunc)
	}
	if st.BadLines != 1 || len(st.Errors) != 1 || !strings.HasPrefix(st.Errors[0], "baris 5:") {
		t.Errorf("baris rusak = %d %v", st.BadLines, st.Errors)
	}
	if len(logs) < 2 {
		t.Errorf("log = %v", logs)
	}
}

func TestReadJSONLCRLFAndBlank(t *testing.T) {
	in := "{\"type\":\"item\",\"native_id\":\"1\",\"url\":\"https://x.com/i/status/1\",\"text\":\"halo\"}\r\n\r\n   \r\n" +
		"{\"type\":\"done\",\"count\":1,\"truncated\":false}\r\n"
	var got []RawItem
	st, err := ReadJSONL(strings.NewReader(in), Handlers{OnItem: func(it RawItem) error { got = append(got, it); return nil }})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Text != "halo" || st.BadLines != 0 || st.Lines != 2 {
		t.Fatalf("hasil salah: %+v %+v", got, st)
	}
}

func TestReadJSONLHugeLine(t *testing.T) {
	big := strings.Repeat("ꦲa😀", 1<<20/8)                                                         // > 1 MB
	in := `{"type":"item","native_id":"9","url":"https://example.com/9","text":"` + big + "\"}\n" // tanpa newline akhir juga dites di bawah
	var got RawItem
	st, err := ReadJSONL(strings.NewReader(in+`{"type":"checkpoint","cursor":"z"}`), Handlers{OnItem: func(it RawItem) error { got = it; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	if len(in) < 1<<20 || got.Text != big || st.Checkpoints != 1 {
		t.Fatalf("baris besar gagal: len=%d items=%d cp=%d", len(got.Text), st.Items, st.Checkpoints)
	}
}

func TestReadJSONLTooManyErrors(t *testing.T) {
	in := strings.Repeat("bukan json\n", MaxJSONLErrors+5)
	st, err := ReadJSONL(strings.NewReader(in), Handlers{})
	if !errors.Is(err, ErrTooManyBadLines) {
		t.Fatalf("mau ErrTooManyBadLines, dapat %v", err)
	}
	if st.BadLines != MaxJSONLErrors+1 {
		t.Fatalf("harus berhenti di baris rusak ke-%d, dapat %d", MaxJSONLErrors+1, st.BadLines)
	}
}

func TestReadJSONLItemErrorStops(t *testing.T) {
	in := "{\"type\":\"item\",\"native_id\":\"1\",\"url\":\"u\"}\n{\"type\":\"item\",\"native_id\":\"2\",\"url\":\"u\"}\n"
	n := 0
	_, err := ReadJSONL(strings.NewReader(in), Handlers{OnItem: func(RawItem) error { n++; return errors.New("db mati") }})
	if err == nil || n != 1 {
		t.Fatalf("galat OnItem harus menghentikan: n=%d err=%v", n, err)
	}
}

func TestReadJSONLUnknownAndMissing(t *testing.T) {
	in := "{\"type\":\"aneh\"}\n{\"native_id\":\"1\"}\n{\"type\":\"item\",\"text\":\"tanpa id\"}\n"
	st, err := ReadJSONL(strings.NewReader(in), Handlers{})
	if err != nil {
		t.Fatal(err)
	}
	if st.BadLines != 3 || st.Items != 0 {
		t.Fatalf("mau 3 baris rusak, dapat %+v", st)
	}
}

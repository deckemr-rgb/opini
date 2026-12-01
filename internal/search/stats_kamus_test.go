package search

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/opini-riset/opini/internal/ingest"
)

// F/P-12: token non-konten (stopword, angka, 1 huruf) tidak boleh diinternir ke kamus sesi.
func TestTermWindowTanpaInternNonKonten(t *testing.T) {
	w := newTermWindow()
	seq := w.seqOf(ingest.NormalizeText("yang dan di 2026 x banjir jakarta"))
	if len(w.ids) != 2 || len(w.words) != 3 {
		t.Fatalf("kamus memuat non-konten: ids=%v words=%v", w.ids, w.words)
	}
	if want := []uint32{0, 1, 2}; !reflect.DeepEqual(seq, want) {
		t.Fatalf("seq = %v mau %v", seq, want)
	}
}

// geser meniru update(): buang post yang keluar jendela, masukkan post baru, bersihkan hitungan 0,
// lalu rapikan kamus.
func geser(w *termWindow, keluar []int64, masuk map[int64]string) {
	for _, pk := range keluar {
		w.apply(w.posts[pk].seq, -1)
		delete(w.posts, pk)
	}
	for pk, txt := range masuk {
		seq := w.seqOf(ingest.NormalizeText(txt))
		w.apply(seq, 1)
		w.posts[pk] = termPost{seq: seq}
	}
	for k, v := range w.counts {
		if v == 0 {
			delete(w.counts, k)
		}
	}
	w.rapikan()
}

// F/P-12: kamus (ids/words) tidak tumbuh tanpa batas saat jendela terus bergeser dengan kosakata baru,
// dan hasil top() tetap sama dengan jendela yang dibangun dari nol.
func TestTermWindowKamusDipangkas(t *testing.T) {
	const perPost, jendela, putaran = 20, 50, 400 // 400 × 20 kata unik = 8.000 kata per putaran
	w := newTermWindow()
	teks := func(pk int64) string {
		s := "banjir jakarta warga mengungsi "
		for i := 0; i < perPost; i++ {
			s += fmt.Sprintf("kata%dx%d ", pk, i)
		}
		return s
	}
	var pk int64
	maxWords := 0
	for p := 0; p < putaran; p++ {
		masuk := map[int64]string{}
		var keluar []int64
		for i := 0; i < jendela; i++ {
			pk++
			masuk[pk] = teks(pk)
			if pk > jendela {
				keluar = append(keluar, pk-jendela)
			}
		}
		geser(w, keluar, masuk)
		maxWords = max(maxWords, len(w.words))
	}
	// kosakata total ±400.000 kata; kata hidup ±1.000 → kamus harus tetap di sekitar ambang pangkas
	if maxWords > termKamusMin+jendela*(perPost+4)*2 || len(w.ids) != len(w.words)-1 {
		t.Fatalf("kamus tidak dipangkas: max words=%d ids=%d words=%d", maxWords, len(w.ids), len(w.words))
	}

	// pembanding: jendela yang sama dibangun dari nol
	ref := newTermWindow()
	for k := range w.posts {
		seq := ref.seqOf(ingest.NormalizeText(teks(k)))
		ref.apply(seq, 1)
		ref.posts[k] = termPost{seq: seq}
	}
	if got, want := w.top(20), ref.top(20); !reflect.DeepEqual(got, want) {
		t.Fatalf("top setelah pangkas\n got %v\nwant %v", got, want)
	}
	// bigram juga terpetakan benar
	if w.counts[uint64(w.ids["banjir"])<<32|uint64(w.ids["jakarta"])] != int32(len(w.posts)) {
		t.Fatal("hitungan bigram rusak setelah pangkas")
	}
}

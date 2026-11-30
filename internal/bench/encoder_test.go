package bench

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestSyntheticPostsDeterministik(t *testing.T) {
	a, b := SyntheticPosts(50, 7), SyntheticPosts(50, 7)
	if !slices.Equal(a, b) {
		t.Fatal("seed sama harus menghasilkan teks sama")
	}
	for i, s := range a {
		if s == "" {
			t.Fatalf("teks %d kosong", i)
		}
	}
}

func TestRunEncoderHitung(t *testing.T) {
	var calls, seen int
	c := ClassifierFunc(func(texts []string) (int, error) {
		calls++
		seen += len(texts)
		time.Sleep(time.Millisecond)
		return len(texts), nil
	})
	res, err := RunEncoder(c, EncoderParams{N: 130, Batch: 64, Warmup: 2, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.N != 130 || calls != 2+3 || seen != 2*64+130 {
		t.Fatalf("N=%d calls=%d seen=%d", res.N, calls, seen)
	}
	if res.PostsPerSec <= 0 || res.P95BatchMS < res.P50BatchMS {
		t.Fatalf("statistik aneh: %+v", res)
	}
}

func TestRunEncoderGalat(t *testing.T) {
	boom := errors.New("boom")
	_, err := RunEncoder(ClassifierFunc(func([]string) (int, error) { return 0, boom }), EncoderParams{N: 10, Batch: 4})
	if !errors.Is(err, boom) {
		t.Fatalf("galat harus dibungkus, dapat %v", err)
	}
	_, err = RunEncoder(ClassifierFunc(func(t []string) (int, error) { return len(t) - 1, nil }), EncoderParams{N: 10, Batch: 4})
	if err == nil {
		t.Fatal("jumlah keluaran salah harus galat")
	}
	if (EncoderParams{N: 0, Batch: 1}).Validate() == nil || (EncoderParams{N: 1, Batch: 0}).Validate() == nil {
		t.Fatal("validasi gagal")
	}
}

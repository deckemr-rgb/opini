package ingest

import (
	"fmt"
)

// Parameter MinHash/LSH (PROMPT M1): 128 hash, 32 band × 4 baris, shingle 5 karakter.
const (
	NumHashes    = 128
	NumBands     = 32
	RowsPerBand  = NumHashes / NumBands
	ShingleRunes = 5
)

const (
	fnvOffset64 = 14695981039346656037
	fnvPrime64  = 1099511628211
)

func fnv1a(s string) uint64 {
	h := uint64(fnvOffset64)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= fnvPrime64
	}
	return h
}

// mix64 = finalizer splitmix64.
func mix64(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	return x
}

var seeds = func() [NumHashes]uint64 {
	var s [NumHashes]uint64
	x := uint64(0x9e3779b97f4a7c15)
	for i := range s {
		x += 0x9e3779b97f4a7c15
		s[i] = mix64(x)
	}
	return s
}()

// shingles mengembalikan hash FNV-1a shingle 5-rune unik dari teks.
func shingles(text string) []uint64 {
	rs := []rune(text)
	if len(rs) == 0 {
		return nil
	}
	if len(rs) <= ShingleRunes {
		return []uint64{fnv1a(string(rs))}
	}
	seen := make(map[uint64]struct{}, len(rs))
	out := make([]uint64, 0, len(rs))
	for i := 0; i+ShingleRunes <= len(rs); i++ {
		h := fnv1a(string(rs[i : i+ShingleRunes]))
		if _, ok := seen[h]; !ok {
			seen[h] = struct{}{}
			out = append(out, h)
		}
	}
	return out
}

// Signature menghitung tanda tangan MinHash 128×int64 atas shingle 5-karakter text_norm.
// Teks kosong → nil.
func Signature(textNorm string) []int64 {
	sh := shingles(textNorm)
	if len(sh) == 0 {
		return nil
	}
	sig := make([]int64, NumHashes)
	for i := range NumHashes {
		minv := ^uint64(0)
		seed := seeds[i]
		for _, h := range sh {
			if v := mix64(h ^ seed); v < minv {
				minv = v
			}
		}
		sig[i] = int64(minv)
	}
	return sig
}

// Jaccard memperkirakan kemiripan Jaccard dari dua tanda tangan (proporsi posisi sama).
func Jaccard(a, b []int64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	eq := 0
	for i := range a {
		if a[i] == b[i] {
			eq++
		}
	}
	return float64(eq) / float64(len(a))
}

// BandKeys mengembalikan 32 kunci LSH ("bNN:<hex>") — dua teks yang berbagi minimal satu kunci adalah
// kandidat duplikat.
func BandKeys(sig []int64) []string {
	if len(sig) != NumHashes {
		return nil
	}
	keys := make([]string, NumBands)
	for b := range NumBands {
		h := uint64(fnvOffset64) ^ uint64(b)
		for r := range RowsPerBand {
			h = mix64(h ^ uint64(sig[b*RowsPerBand+r]))
		}
		keys[b] = fmt.Sprintf("b%02d:%016x", b, h)
	}
	return keys
}

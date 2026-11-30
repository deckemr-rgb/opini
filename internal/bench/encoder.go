// Package bench berisi pengukuran throughput komponen GPU (M0b). Logika ukur tidak bergantung
// pada hugot sehingga bisa diuji di build biasa dengan classifier palsu.
package bench

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

// Classifier adalah subset nlp.Classifier yang dibutuhkan bench.
type Classifier interface {
	ClassifyBatchN(texts []string) (int, error)
}

// ClassifierFunc mengadaptasi fungsi menjadi Classifier.
type ClassifierFunc func(texts []string) (int, error)

func (f ClassifierFunc) ClassifyBatchN(texts []string) (int, error) { return f(texts) }

// EncoderParams mengatur bench encoder.
type EncoderParams struct {
	N      int // jumlah post yang diukur
	Batch  int // ukuran batch
	Warmup int // jumlah batch pemanasan (tidak diukur)
	Seed   uint64
}

// EncoderResult adalah hasil bench encoder.
type EncoderResult struct {
	Device      string         `json:"device"`
	N           int            `json:"n"`
	Batch       int            `json:"batch"`
	Seconds     float64        `json:"seconds"`
	PostsPerSec float64        `json:"posts_per_sec"`
	P50BatchMS  float64        `json:"p50_batch_ms"`
	P95BatchMS  float64        `json:"p95_batch_ms"`
	AvgChars    float64        `json:"avg_chars"`
	LabelCounts map[string]int `json:"label_counts,omitempty"`
}

// Validate memeriksa parameter.
func (p EncoderParams) Validate() error {
	if p.N <= 0 {
		return errors.New("bench: --n harus > 0")
	}
	if p.Batch <= 0 {
		return errors.New("bench: --batch harus > 0")
	}
	if p.Warmup < 0 {
		return errors.New("bench: --warmup tidak boleh negatif")
	}
	return nil
}

// RunEncoder menjalankan pemanasan lalu mengukur throughput klasifikasi atas teks sintetis.
func RunEncoder(c Classifier, p EncoderParams) (EncoderResult, error) {
	if err := p.Validate(); err != nil {
		return EncoderResult{}, err
	}
	texts := SyntheticPosts(p.N, p.Seed)
	var chars int
	for _, t := range texts {
		chars += len([]rune(t))
	}
	warm := SyntheticPosts(p.Batch, p.Seed+1)
	for i := 0; i < p.Warmup; i++ {
		if _, err := c.ClassifyBatchN(warm); err != nil {
			return EncoderResult{}, fmt.Errorf("bench: pemanasan batch %d: %w", i, err)
		}
	}
	var lat []time.Duration
	start := time.Now()
	done := 0
	for off := 0; off < len(texts); off += p.Batch {
		end := min(off+p.Batch, len(texts))
		t0 := time.Now()
		n, err := c.ClassifyBatchN(texts[off:end])
		if err != nil {
			return EncoderResult{}, fmt.Errorf("bench: batch offset %d: %w", off, err)
		}
		if n != end-off {
			return EncoderResult{}, fmt.Errorf("bench: batch offset %d: keluaran %d != %d", off, n, end-off)
		}
		lat = append(lat, time.Since(t0))
		done += n
	}
	el := time.Since(start).Seconds()
	res := EncoderResult{
		N:          done,
		Batch:      p.Batch,
		Seconds:    el,
		P50BatchMS: percentileMS(lat, 0.50),
		P95BatchMS: percentileMS(lat, 0.95),
		AvgChars:   float64(chars) / float64(len(texts)),
	}
	if el > 0 {
		res.PostsPerSec = float64(done) / el
	}
	return res, nil
}

func percentileMS(d []time.Duration, q float64) float64 {
	if len(d) == 0 {
		return 0
	}
	s := make([]time.Duration, len(d))
	copy(s, d)
	// insertion sort cukup: jumlah batch kecil (≤ ribuan)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	idx := int(q*float64(len(s)-1) + 0.5)
	return float64(s[idx].Microseconds()) / 1000
}

var (
	subjek = []string{"Pemerintah", "Harga beras", "Pelayanan BPJS", "Jalan tol baru", "Kebijakan subsidi BBM",
		"Program makan bergizi gratis", "Transportasi umum", "Sinyal internet di desa", "Pajak kendaraan",
		"Pengumuman CPNS", "Banjir di kota", "Debat capres", "Harga minyak goreng", "Layanan KRL"}
	predikat = []string{"bikin kecewa banget", "sangat membantu warga", "biasa saja sih", "makin parah aja",
		"luar biasa bagus", "nggak jelas arahnya", "patut diapresiasi", "bikin rakyat susah",
		"cukup lumayan", "mengecewakan sekali", "keren, lanjutkan!", "masih perlu dievaluasi"}
	tambahan = []string{"", " Semoga cepat diperbaiki.", " Mantap pokoknya.", " Gimana menurut kalian?",
		" Kapan ya beresnya?", " Terima kasih pak.", " Tolong ditindaklanjuti.",
		" Saya sudah antre dari pagi tapi belum juga dilayani, petugasnya entah ke mana.",
		" Dulu waktu awal diumumkan banyak yang optimis, sekarang malah banyak keluhan di media sosial."}
)

// SyntheticPosts membuat n teks pendek mirip post media sosial berbahasa Indonesia (deterministik).
func SyntheticPosts(n int, seed uint64) []string {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	out := make([]string, n)
	var b strings.Builder
	for i := range out {
		b.Reset()
		b.WriteString(subjek[r.IntN(len(subjek))])
		b.WriteByte(' ')
		b.WriteString(predikat[r.IntN(len(predikat))])
		b.WriteString(tambahan[r.IntN(len(tambahan))])
		if r.IntN(3) == 0 {
			b.WriteString(tambahan[r.IntN(len(tambahan))])
		}
		out[i] = b.String()
	}
	return out
}

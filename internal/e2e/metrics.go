package e2e

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Batas pengukuran PROMPT §3.9.
const (
	MaxDOMNodes      = 4000
	MaxHeapBytes     = 150 << 20
	MaxCLS           = 0.05
	MaxFrameP95Ms    = 20.0
	MaxLongTaskMs    = 500.0
	MaxTTFC          = 5 * time.Second // target waktu-ke-kartu-pertama < 5 s (PROMPT §5.4C/M1), fixture & --live
	clsGap           = 1000.0           // ms: jeda antar-shift yang memutus jendela sesi
	clsWindowMax     = 5000.0           // ms: panjang maksimum jendela sesi
	frameSampleFloor = 30               // minimal sampel frame agar p95 bermakna
)

// Shift satu entri layout-shift (startTime ms, value) tanpa hadRecentInput.
type Shift struct {
	T float64 `json:"t"`
	V float64 `json:"v"`
	S string  `json:"s,omitempty"` // sumber elemen yang bergeser (diagnosis)
}

// CLS menghitung Cumulative Layout Shift definisi web-vitals: jendela sesi terbesar (jeda <1 s, maks 5 s).
func CLS(shifts []Shift) float64 {
	if len(shifts) == 0 {
		return 0
	}
	s := append([]Shift(nil), shifts...)
	sort.Slice(s, func(i, j int) bool { return s[i].T < s[j].T })
	var best, cur, first, prev float64
	for i, e := range s {
		if i == 0 || e.T-prev > clsGap || e.T-first > clsWindowMax {
			cur, first = 0, e.T
		}
		cur += e.V
		prev = e.T
		if cur > best {
			best = cur
		}
	}
	return best
}

// SumShift total semua layout-shift (informasi tambahan, lebih ketat dari CLS).
func SumShift(shifts []Shift) float64 {
	var t float64
	for _, e := range shifts {
		t += e.V
	}
	return t
}

// Percentile persentil p (0..100) metode nearest-rank. Kosong → NaN.
func Percentile(xs []float64, p float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	rank := int(math.Ceil(p / 100 * float64(len(s))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(s) {
		rank = len(s)
	}
	return s[rank-1]
}

// Task long task (startTime, duration ms).
type Task struct {
	T float64 `json:"t"`
	D float64 `json:"d"`
}

// LongTaskTotal jumlah durasi long task yang mulai di [from, to] (ms performance.now).
func LongTaskTotal(tasks []Task, from, to float64) float64 {
	var sum float64
	for _, t := range tasks {
		if t.T >= from && t.T <= to {
			sum += t.D
		}
	}
	return sum
}

// Check satu baris hasil.
type Check struct {
	Name  string
	Pass  bool
	Value string
	Limit string
	Note  string
}

// Report kumpulan hasil E2E.
type Report struct {
	Started  time.Time
	Duration time.Duration
	Mode     string // fixture|live
	BaseURL  string
	Checks   []Check
}

// Add menambah satu baris.
func (r *Report) Add(name string, pass bool, value, limit, note string) {
	r.Checks = append(r.Checks, Check{Name: name, Pass: pass, Value: value, Limit: limit, Note: note})
}

// Failed true bila ada pemeriksaan gagal (atau tidak ada pemeriksaan sama sekali).
func (r *Report) Failed() bool {
	if len(r.Checks) == 0 {
		return true
	}
	for _, c := range r.Checks {
		if !c.Pass {
			return true
		}
	}
	return false
}

// Counts jumlah lulus & gagal.
func (r *Report) Counts() (pass, fail int) {
	for _, c := range r.Checks {
		if c.Pass {
			pass++
		} else {
			fail++
		}
	}
	return
}

func cell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.ReplaceAll(s, "\n", " ")
}

// Markdown tabel lulus/gagal.
func (r *Report) Markdown() string {
	var b strings.Builder
	b.WriteString("| # | Pemeriksaan | Hasil | Nilai | Batas | Catatan |\n|---|---|---|---|---|---|\n")
	for i, c := range r.Checks {
		st := "LULUS"
		if !c.Pass {
			st = "**GAGAL**"
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %s | %s |\n", i+1, cell(c.Name), st, cell(c.Value), cell(c.Limit), cell(c.Note))
	}
	p, f := r.Counts()
	fmt.Fprintf(&b, "\nRingkasan: %d lulus, %d gagal (mode %s, %s).\n", p, f, r.Mode, r.Duration.Round(time.Second))
	return b.String()
}

// Text tabel teks untuk stdout.
func (r *Report) Text() string {
	w := 4
	for _, c := range r.Checks {
		if l := len([]rune(c.Name)); l > w {
			w = l
		}
	}
	var b strings.Builder
	for _, c := range r.Checks {
		st := "LULUS"
		if !c.Pass {
			st = "GAGAL"
		}
		line := fmt.Sprintf("%-5s  %-*s  %s", st, w, c.Name, c.Value)
		if c.Limit != "" {
			line += "  (batas " + c.Limit + ")"
		}
		if c.Note != "" {
			line += "  — " + c.Note
		}
		b.WriteString(line + "\n")
	}
	p, f := r.Counts()
	fmt.Fprintf(&b, "\n%d lulus, %d gagal — mode %s, %s\n", p, f, r.Mode, r.Duration.Round(time.Second))
	return b.String()
}

func fmtMs(v float64) string {
	if math.IsNaN(v) {
		return "n/a"
	}
	return fmt.Sprintf("%.1f ms", v)
}

func fmtMB(b float64) string { return fmt.Sprintf("%.1f MB", b/(1<<20)) }

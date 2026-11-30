// Package doctor memeriksa kesiapan lingkungan Opini (PROMPT §6 M0a langkah 5): path di E:, ruang disk,
// Docker + lokasi VHDX, Postgres + pgvector, tool, GPU NVIDIA, dan Ollama dari dalam container.
// Output memakai penanda ASCII [OK]/[X]/[!] agar aman di konsol Windows.
package doctor

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"text/tabwriter"
)

// Status hasil satu butir pemeriksaan.
type Status int

const (
	OK Status = iota
	Warn
	Fail
)

func (s Status) String() string {
	switch s {
	case OK:
		return "[OK]"
	case Warn:
		return "[!]"
	default:
		return "[X]"
	}
}

// Result adalah satu baris tabel doctor.
type Result struct {
	Group    string // kelompok: path, disk, docker, postgres, tool, gpu, ollama
	Name     string
	Status   Status
	Detail   string
	Fix      string // cara memperbaiki (ditampilkan bila bukan OK)
	Required bool   // butir wajib: [X] di sini membuat exit 1
}

// Check menghasilkan satu atau lebih Result.
type Check func(ctx context.Context) []Result

// Run menjalankan semua check secara paralel dan mengembalikan hasil sesuai urutan check.
func Run(ctx context.Context, checks []Check) []Result {
	out := make([][]Result, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Add(1)
		go func(i int, c Check) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					out[i] = []Result{{Group: "internal", Name: fmt.Sprintf("check #%d", i), Status: Fail,
						Detail: fmt.Sprintf("panic: %v", r), Required: true}}
				}
			}()
			out[i] = c(ctx)
		}(i, c)
	}
	wg.Wait()
	var all []Result
	for _, r := range out {
		all = append(all, r...)
	}
	return all
}

// HasRequiredFail true bila ada butir wajib berstatus [X].
func HasRequiredFail(rs []Result) bool {
	for _, r := range rs {
		if r.Required && r.Status == Fail {
			return true
		}
	}
	return false
}

// Print menulis tabel rapi + daftar cara memperbaiki.
func Print(w io.Writer, rs []Result) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STATUS\tKELOMPOK\tBUTIR\tDETAIL")
	fmt.Fprintln(tw, "------\t--------\t-----\t------")
	for _, r := range rs {
		name := r.Name
		if r.Required {
			name += " *"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Status, r.Group, name, oneLine(r.Detail))
	}
	_ = tw.Flush()
	var fixes []string
	nOK, nWarn, nFail := 0, 0, 0
	for _, r := range rs {
		switch r.Status {
		case OK:
			nOK++
		case Warn:
			nWarn++
		case Fail:
			nFail++
		}
		if r.Status != OK && r.Fix != "" {
			fixes = append(fixes, fmt.Sprintf("  %s %s: %s", r.Status, r.Name, r.Fix))
		}
	}
	fmt.Fprintf(w, "\n(* = butir wajib)  ringkasan: %d OK, %d peringatan, %d gagal\n", nOK, nWarn, nFail)
	if len(fixes) > 0 {
		fmt.Fprintln(w, "\nCara memperbaiki:")
		for _, f := range fixes {
			fmt.Fprintln(w, f)
		}
	}
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", " | ")
	if len(s) > 110 {
		s = s[:107] + "..."
	}
	return s
}

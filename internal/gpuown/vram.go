package gpuown

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Anggaran VRAM (KONSEP §10: RTX 4060 8 GB, ±6,5–7 GB yang bisa dipakai; CLAUDE.md §3: butuh + 500 MB).
const (
	// DefaultBudgetMB batas pemakaian VRAM SELURUH GPU (desktop + semua proses) = 7 GB.
	DefaultBudgetMB = 7168
	// MinBudgetMB batas bawah anggaran yang masuk akal (6,5 GB); nilai env lebih kecil diabaikan.
	MinBudgetMB = 6656
	// DefaultReserveMB cadangan VRAM bebas yang wajib tersisa setelah kebutuhan job.
	DefaultReserveMB = 500
)

// VRAM keadaan memori GPU 0 (MiB). TotalMB/UsedMB 0 = tidak diketahui (hanya FreeMB).
type VRAM struct {
	TotalMB, UsedMB, FreeMB int
}

// Probe membaca VRAM. nil = tanpa pengecekan (mis. device CPU).
type Probe func(ctx context.Context) (VRAM, error)

// CheckFit memeriksa apakah kebutuhan needMB muat: VRAM bebas ≥ need + cadangan, dan pemakaian seluruh
// GPU setelahnya (used + need) ≤ anggaran. Galat dibungkus ErrVRAMKurang.
func CheckFit(v VRAM, needMB, budgetMB, reserveMB int) error {
	if v.FreeMB < needMB+reserveMB {
		return fmt.Errorf("%w: bebas %d MB < butuh %d + cadangan %d MB", ErrVRAMKurang, v.FreeMB, needMB, reserveMB)
	}
	if budgetMB > 0 && v.TotalMB > 0 && v.UsedMB+needMB > budgetMB {
		return fmt.Errorf("%w: terpakai %d + butuh %d MB > anggaran %d MB", ErrVRAMKurang, v.UsedMB, needMB, budgetMB)
	}
	return nil
}

// ParseSMI mengurai keluaran `nvidia-smi --query-gpu=memory.total,memory.used,memory.free
// --format=csv,noheader,nounits` (baris pertama = GPU 0).
func ParseSMI(out string) (VRAM, error) {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	parts := strings.Split(line, ",")
	if len(parts) != 3 {
		return VRAM{}, fmt.Errorf("keluaran nvidia-smi tidak dikenal: %q", line)
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || v < 0 {
			return VRAM{}, fmt.Errorf("angka nvidia-smi tidak valid %q: %v", p, err)
		}
		n[i] = v
	}
	if n[0] == 0 || n[1]+n[2] > n[0]+64 {
		return VRAM{}, fmt.Errorf("keluaran nvidia-smi tidak konsisten: %q", line)
	}
	return VRAM{TotalMB: n[0], UsedMB: n[1], FreeMB: n[2]}, nil
}

// smiRun menjalankan nvidia-smi (variabel agar bisa diganti dalam test).
var smiRun = func(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=memory.total,memory.used,memory.free",
		"--format=csv,noheader,nounits", "-i", "0").Output()
	return string(out), err
}

// NvidiaSMI Probe lewat nvidia-smi (host Windows, atau container dengan kapabilitas utility).
// Galat dibungkus ErrVRAMTakDiketahui.
func NvidiaSMI(ctx context.Context) (VRAM, error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := smiRun(cctx)
	if err != nil {
		return VRAM{}, fmt.Errorf("%w: nvidia-smi: %w", ErrVRAMTakDiketahui, err)
	}
	v, err := ParseSMI(out)
	if err != nil {
		return VRAM{}, fmt.Errorf("%w: %w", ErrVRAMTakDiketahui, err)
	}
	return v, nil
}

// BudgetFromEnv membaca OPINI_GPU_BUDGET_MB (bawaan 7168; nilai < 6656 atau tidak valid diabaikan,
// nilai > 8192 dipotong ke 8192).
func BudgetFromEnv() int {
	v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("OPINI_GPU_BUDGET_MB")))
	if err != nil || v < MinBudgetMB {
		return DefaultBudgetMB
	}
	return min(v, 8192)
}

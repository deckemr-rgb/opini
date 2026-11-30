package doctor

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// DriveOf mengembalikan huruf drive (huruf besar, mis. "E") dari path Windows, atau "" bila tidak ada.
// Menangani tanda kutip, awalan \\?\ dan path ber-slash maju.
func DriveOf(p string) string {
	p = strings.TrimSpace(strings.Trim(strings.TrimSpace(p), `"`))
	p = strings.TrimPrefix(p, `\\?\`)
	p = strings.TrimPrefix(p, `//?/`)
	if len(p) >= 2 && p[1] == ':' {
		c := p[0]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c >= 'A' && c <= 'Z' {
			return string(c)
		}
	}
	return ""
}

// OnE true bila path berada di drive E: (ADR-002: cukup "di E:").
func OnE(p string) bool { return DriveOf(p) == "E" }

// OnC true bila path berada di drive C:.
func OnC(p string) bool { return DriveOf(p) == "C" }

// ClassifyEnvPath memberi status nilai env var path M0: kosong = [X], di E: = [OK], lainnya = [X].
func ClassifyEnvPath(val string) (Status, string) {
	if strings.TrimSpace(val) == "" {
		return Fail, "belum diset"
	}
	if OnE(val) {
		return OK, val
	}
	return Fail, val + " (bukan di E:)"
}

// ClassifyBinaryPath: binary di C: = peringatan (ADR-004), lainnya OK.
func ClassifyBinaryPath(p string) Status {
	if OnC(p) {
		return Warn
	}
	return OK
}

// ClassifyDiskFree memberi status ruang kosong berdasarkan ambang peringatan/gagal (byte).
func ClassifyDiskFree(free, warnBelow, failBelow uint64) Status {
	switch {
	case free < failBelow:
		return Fail
	case free < warnBelow:
		return Warn
	default:
		return OK
	}
}

// GB memformat byte sebagai GB desimal satu angka.
func GB(b uint64) string { return fmt.Sprintf("%.1f GB", float64(b)/1e9) }

// ParseDockerSettings membaca CustomWslDistroDir dari settings-store.json Docker Desktop.
func ParseDockerSettings(data []byte) (string, error) {
	var s struct {
		CustomWslDistroDir string `json:"CustomWslDistroDir"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return "", fmt.Errorf("parse settings-store.json: %w", err)
	}
	return s.CustomWslDistroDir, nil
}

// GPU adalah satu baris hasil nvidia-smi.
type GPU struct {
	Name        string
	Driver      string
	MemTotalMiB int
	MemUsedMiB  int
}

// ParseNvidiaSmi mem-parse output
// `nvidia-smi --query-gpu=name,driver_version,memory.total,memory.used --format=csv,noheader`.
// Contoh baris: "NVIDIA GeForce RTX 4060 Laptop GPU, 591.66, 8188 MiB, 512 MiB".
func ParseNvidiaSmi(out string) ([]GPU, error) {
	var gs []GPU
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Split(line, ",")
		if len(f) != 4 {
			return nil, fmt.Errorf("baris nvidia-smi tidak dikenal: %q", line)
		}
		tot, err := parseMiB(f[2])
		if err != nil {
			return nil, err
		}
		used, err := parseMiB(f[3])
		if err != nil {
			return nil, err
		}
		gs = append(gs, GPU{Name: strings.TrimSpace(f[0]), Driver: strings.TrimSpace(f[1]), MemTotalMiB: tot, MemUsedMiB: used})
	}
	if len(gs) == 0 {
		return nil, fmt.Errorf("output nvidia-smi kosong")
	}
	return gs, nil
}

func parseMiB(s string) (int, error) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "MiB"))
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("nilai memori %q: %w", s, err)
	}
	return n, nil
}

// ansiRe mencocokkan kode warna ANSI (mis. output tailwindcss).
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// FirstLine mengembalikan baris tidak kosong pertama tanpa kode warna ANSI.
func FirstLine(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// Package nlp membungkus encoder ONNX (klasifikasi teks) untuk opini-gpu.
//
// Implementasi nyata memakai hugot + ONNX Runtime dan hanya ada di build ber-tag `gpu`
// (lihat hugot_gpu.go). Build biasa (opini.exe, CGO_ENABLED=0) memakai stub yang selalu
// mengembalikan ErrButuhBuildGPU, sehingga binari Windows tidak pernah menautkan ORT.
package nlp

import (
	"errors"
	"fmt"
	"strings"
)

// ErrButuhBuildGPU dikembalikan oleh stub non-gpu.
var ErrButuhBuildGPU = errors.New("nlp: fitur ini butuh build gpu (opini-gpu, -tags gpu,ORT)")

// Device adalah execution provider ORT yang dipakai.
type Device string

const (
	DeviceCPU  Device = "cpu"
	DeviceCUDA Device = "cuda"
)

// ParseDevice mengubah teks flag menjadi Device.
func ParseDevice(s string) (Device, error) {
	switch Device(strings.ToLower(strings.TrimSpace(s))) {
	case DeviceCPU:
		return DeviceCPU, nil
	case DeviceCUDA, "gpu":
		return DeviceCUDA, nil
	}
	return "", fmt.Errorf("device tidak dikenal %q (pilih cpu|cuda)", s)
}

// Label adalah label teratas hasil klasifikasi satu teks.
type Label struct {
	Label string  `json:"label"`
	Score float32 `json:"score"`
}

// Options mengatur pembuatan Classifier.
type Options struct {
	ModelPath   string // folder berisi model.onnx + tokenizer.json + config.json
	OnnxFile    string // nama file onnx di ModelPath (kosong = otomatis)
	Device      Device
	DeviceID    int    // id GPU untuk CUDA EP
	OrtLibPath  string // path libonnxruntime.so (kosong = default hugot /usr/lib/libonnxruntime.so)
	OrtVerbose  bool   // log ORT tingkat VERBOSE (bukti penempatan node ke CUDAExecutionProvider)
	IntraThread int    // 0 = default ORT
	// MaxTokens memotong setiap teks menjadi paling banyak MaxTokens token (termasuk token khusus)
	// memakai tokenizer.json model. 0 = tanpa pemotongan (hanya pra-potong byte PreCutBytes).
	MaxTokens int
}

// Classifier mengklasifikasikan batch teks.
type Classifier interface {
	ClassifyBatch(texts []string) ([]Label, error)
	Close() error
}

// PreCutBytes batas pra-potong teks (byte, aman UTF-8) sebelum tokenisasi agar tokenisasi teks
// sangat panjang (artikel penuh) tetap murah. 128 token jarang melebihi ~1.000 byte teks Indonesia.
const PreCutBytes = 2048

// PreCut memotong s menjadi paling banyak n byte tanpa memecah rune UTF-8.
func PreCut(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	cut := n
	// mundur ke awal rune (byte lanjutan UTF-8 berpola 10xxxxxx)
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut]
}

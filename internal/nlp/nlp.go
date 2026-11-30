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
}

// Classifier mengklasifikasikan batch teks.
type Classifier interface {
	ClassifyBatch(texts []string) ([]Label, error)
	Close() error
}

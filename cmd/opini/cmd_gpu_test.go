package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/gpuown"
)

func TestFormatGPUStatus(t *testing.T) {
	st := gpuown.Status{Holder: gpuown.KindWhisper, Instance: "opini.exe@laptop#9", Priority: 4, Live: true, ExpiresInMS: 14200,
		SessionActive: true, Waiters: []gpuown.WaiterStatus{{Kind: gpuown.KindEncoder, Instance: "opini-gpu@c#1", Priority: 1, WaitMS: 2100}}}
	out := formatGPUStatus(st, gpuown.VRAM{TotalMB: 8188, UsedMB: 3600, FreeMB: 4588}, nil, 7168)
	for _, want := range []string{"whisper (opini.exe@laptop#9)", "14.2s", "AKTIF", "encoder (opini-gpu@c#1), priority 1, menunggu 2s",
		"terpakai 3600 / 8188 MiB", "anggaran 7168"} {
		if !strings.Contains(out, want) {
			t.Errorf("keluaran tanpa %q:\n%s", want, out)
		}
	}
	out = formatGPUStatus(gpuown.Status{}, gpuown.VRAM{}, errors.New("nvidia-smi tidak ada"), 7168)
	for _, want := range []string{"GPU bebas", "Sesi live   : tidak ada", "Penunggu    : tidak ada", "fail-closed"} {
		if !strings.Contains(out, want) {
			t.Errorf("keluaran tanpa %q:\n%s", want, out)
		}
	}
}

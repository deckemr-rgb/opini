// Package gpuown menerapkan aturan pemilik tunggal GPU (PROMPT §2.3, KONSEP §2.6, §10): pada satu
// waktu VRAM hanya dimiliki SATU jenis pemakai — encoder ONNX (opini-gpu: sentimen/NER/embedding/NLI),
// LLM (Ollama, ADR-014), atau whisper-server. Kepemilikan berupa lease satu baris di Postgres
// (`gpu_lease`, berlaku lintas proses: opini-gpu di container dan opini.exe di host) dengan TTL yang
// diperpanjang loop Run. Pemakai yang menunggu mendaftar di `gpu_waiters`; pemilik melepas lease bila
// ada penunggu yang lebih berhak (atau saat ia menganggur), setelah menjalankan hook pelepasan VRAM
// miliknya (tutup sesi ORT, Ollama keep_alive:0, hentikan whisper-server).
//
// Aturan prioritas (ADR-M3-pemilik-gpu):
//   - Peringkat = (priority River, jenis): angka priority kecil menang; pada priority sama encoder >
//     llm > whisper. Encoder sesi live (priority 1) mengalahkan semua batch.
//   - Selama sesi pencarian live aktif, LLM dan whisper tidak boleh memperoleh GPU (ErrSesiAktif,
//     snooze 60 s, PROMPT §5.4) dan pemiliknya diminta berhenti.
//   - Penunggu yang lebih berhak meminta pemilik berhenti di tengah pekerjaan (Work.Preempted).
//     Penunggu lain menunggu sampai pemilik menganggur ≥ IdleGrace.
//   - Saat berpindah tangan: hook Prepare jenis baru (mis. unload Ollama), lalu cek VRAM:
//     anggaran total (BudgetMB, 6,5–7 GB) dan cadangan bebas (ReserveMB, 500 MB) — fail-closed.
package gpuown

import (
	"errors"
	"fmt"
	"time"
)

// Kind jenis pemakai VRAM.
type Kind string

const (
	KindEncoder Kind = "encoder" // ONNX Runtime di opini-gpu (sentimen, NER, embedding, NLI)
	KindLLM     Kind = "llm"     // Ollama (SEA-LION, ADR-014)
	KindWhisper Kind = "whisper" // whisper-server.exe on-demand
)

// Valid true bila k jenis yang dikenal.
func (k Kind) Valid() bool {
	switch k {
	case KindEncoder, KindLLM, KindWhisper:
		return true
	}
	return false
}

// blockedBySession true bila jenis ini dilarang berjalan selama sesi pencarian live aktif.
func (k Kind) blockedBySession() bool { return k == KindLLM || k == KindWhisper }

// kindRank urutan jenis pada priority yang sama (kecil = lebih berhak).
func kindRank(k Kind) int {
	switch k {
	case KindEncoder:
		return 0
	case KindLLM:
		return 1
	}
	return 2
}

// Priority River: 1 = sesi pencarian live, 3–4 = batch survei (PROMPT §5.4).
const (
	PrioritySession = 1
	PriorityBatch   = 4
)

func normPriority(p int) int {
	if p < 1 || p > 4 {
		return PriorityBatch
	}
	return p
}

// Outranks true bila (ka, pa) lebih berhak atas GPU daripada (kb, pb).
func Outranks(ka Kind, pa int, kb Kind, pb int) bool {
	pa, pb = normPriority(pa), normPriority(pb)
	if pa != pb {
		return pa < pb
	}
	return kindRank(ka) < kindRank(kb)
}

// Request permintaan GPU satu pekerjaan.
type Request struct {
	Kind     Kind
	Priority int // priority River job (1–4)
	// NeedMB kebutuhan VRAM bila GPU baru diambil alih (model + arena). 0 = tanpa cek VRAM.
	NeedMB int
}

// Galat Acquire. Semua galat "tunda" dipetakan ke jeda snooze River oleh SnoozeFor.
var (
	// ErrSesiAktif: LLM/whisper ditolak selama sesi pencarian live aktif (juga bila status sesi tidak
	// bisa dibaca: fail-closed).
	ErrSesiAktif = errors.New("sesi pencarian live aktif")
	// ErrGPUDipakai: GPU dimiliki pemakai lain atau ada penunggu yang lebih berhak (lihat *WaitError).
	ErrGPUDipakai = errors.New("GPU sedang dimiliki pemakai lain")
	// ErrVRAMKurang: VRAM bebas di bawah kebutuhan + cadangan, atau pemakaian total melewati anggaran.
	ErrVRAMKurang = errors.New("VRAM bebas kurang")
	// ErrVRAMTakDiketahui: VRAM tidak dapat dibaca (nvidia-smi gagal/rusak) → tunda (fail-closed).
	ErrVRAMTakDiketahui = errors.New("VRAM bebas tidak diketahui")
	// ErrMelebihiAnggaran: kebutuhan + cadangan lebih besar dari anggaran — tidak akan pernah muat,
	// jadi bukan galat tunda (konfigurasi model/anggaran salah).
	ErrMelebihiAnggaran = errors.New("kebutuhan VRAM melebihi anggaran GPU")
)

// Jeda snooze bawaan.
const (
	SessionSnooze = 60 * time.Second // PROMPT §5.4: LLM dan whisper di-snooze 60 s selama sesi aktif
	PreemptSnooze = 2 * time.Second  // pemilik sudah diminta berhenti; coba lagi segera
	WaitSnooze    = 10 * time.Second // menunggu pemilik menganggur
	VRAMSnooze    = 10 * time.Second
	// VRAMUnknownMaxSnoozes batas snooze saat VRAM tidak diketahui (±5 menit). Lewat batas → galat
	// biasa (memakai jatah attempt River) agar job tidak macet selamanya.
	VRAMUnknownMaxSnoozes = 30
)

// WaitError: GPU dimiliki pemakai lain; Snooze = jeda yang disarankan.
type WaitError struct {
	Holder     Kind
	Instance   string
	Preempting bool // pemilik sudah diminta berhenti (penunggu lebih berhak)
	Snooze     time.Duration
	Reason     string
}

func (e *WaitError) Error() string {
	s := fmt.Sprintf("GPU dimiliki %s (%s): %s", e.Holder, e.Instance, e.Reason)
	if e.Preempting {
		s += ", pemilik diminta melepas"
	}
	return s
}

func (e *WaitError) Unwrap() error { return ErrGPUDipakai }

// SnoozeFor memetakan galat Acquire ke jeda snooze River (tanpa memakai attempt).
// snoozes = jumlah snooze job sejauh ini (metadata River `snoozes`).
func SnoozeFor(err error, snoozes int) (time.Duration, bool) {
	var we *WaitError
	switch {
	case err == nil:
		return 0, false
	case errors.Is(err, ErrMelebihiAnggaran):
		return 0, false
	case errors.As(err, &we):
		if we.Snooze <= 0 {
			return WaitSnooze, true
		}
		return we.Snooze, true
	case errors.Is(err, ErrSesiAktif):
		return SessionSnooze, true
	case errors.Is(err, ErrVRAMKurang):
		return VRAMSnooze, true
	case errors.Is(err, ErrVRAMTakDiketahui) && snoozes < VRAMUnknownMaxSnoozes:
		return VRAMSnooze, true
	}
	return 0, false
}

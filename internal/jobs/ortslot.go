package jobs

import (
	"log/slog"
	"sync"
)

// ORTSlot menegakkan "satu sesi ORT per proses" (batasan hugot v0.9.0: NewORTSession menolak sesi kedua)
// untuk beberapa processor GPU di opini-gpu (sentimen, embedding, …). Slot sekaligus kunci GPU: selama
// Acquire dipegang, hanya satu processor yang memakai sesi ORT. Bila pemilik berganti, sesi pemilik lama
// ditutup lebih dulu (VRAM dibebaskan) sebelum pemilik baru membuat sesinya (PROMPT §2.3).
//
// Urutan kunci SELALU slot → mutex processor: fungsi release pemilik lama boleh mengunci mutex
// processor-nya sendiri, dan processor tidak pernah memanggil Acquire sambil memegang mutex-nya.
type ORTSlot struct {
	mu      sync.Mutex
	owner   string
	release func() error
	// Log untuk WARN bila release gagal (opsional).
	Log *slog.Logger
	// Swaps jumlah pergantian pemilik (diagnostik/test).
	Swaps int
}

// Acquire mengunci slot untuk owner. Bila pemilik aktif berbeda, release miliknya dipanggil dulu
// (menutup sesi ORT-nya). release milik owner disimpan untuk pergantian berikutnya. Kembalian = unlock.
func (s *ORTSlot) Acquire(owner string, release func() error) (unlock func()) {
	s.mu.Lock()
	if s.owner != owner {
		if s.owner != "" && s.release != nil {
			if err := s.release(); err != nil {
				l := s.Log
				if l == nil {
					l = slog.Default()
				}
				l.Warn("tutup sesi ORT pemilik lama gagal", "pemilik", s.owner, "pemilik_baru", owner, "err", err)
			}
			s.Swaps++
		}
		s.owner, s.release = owner, release
	}
	return s.mu.Unlock
}

// Forget melepas kepemilikan owner tanpa memanggil release (dipakai Close processor yang sudah menutup
// sesinya sendiri). Forget mengunci slot sendiri: jangan dipanggil di antara Acquire dan unlock.
func (s *ORTSlot) Forget(owner string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner == owner {
		s.owner, s.release = "", nil
	}
}

// Owner pemilik aktif ("" = tidak ada).
func (s *ORTSlot) Owner() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.owner
}

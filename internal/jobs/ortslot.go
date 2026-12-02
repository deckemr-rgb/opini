package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// ORTSlot menegakkan "satu sesi ORT per proses" (batasan hugot v0.9.0: NewORTSession menolak sesi kedua)
// untuk beberapa processor GPU di opini-gpu (sentimen, embedding, …). Slot sekaligus kunci GPU: selama
// Acquire dipegang, hanya satu processor yang memakai sesi ORT. Bila pemilik berganti, sesi pemilik lama
// ditutup lebih dulu (VRAM dibebaskan) sebelum pemilik baru membuat sesinya (PROMPT §2.3).
//
// Urutan kunci SELALU slot → mutex processor: fungsi release pemilik lama boleh mengunci mutex
// processor-nya sendiri, dan processor tidak pernah memanggil Acquire sambil memegang mutex-nya.
//
// Coexist (uji terima M3): pipeline beberapa pemilik tetap hidup bersama di sesi ORT bersama ber-refcount
// (nlp.acquireSession) — slot hanya menyerialkan pemakaian GPU, tanpa menutup pipeline pemilik lama.
// Pergantian model memuat ulang pipeline 4–15 s; dengan sentimen live (priority 1), NER (2) dan embed (3)
// bergantian, latensi sentimen live mencapai p95 24,6 s. Pipeline pemilik lain baru ditutup bila VRAM
// tidak cukup (EvictOne satu per satu, sentimen terakhir; dipanggil sessionVRAM).
type ORTSlot struct {
	mu      sync.Mutex
	owner   string
	release func() error
	// Coexist: jangan tutup pipeline pemilik lama saat pemilik berganti (lihat di atas).
	Coexist bool
	// SessionActive memeriksa sesi live sebelum pemuatan dingin atau penggusuran pipeline.
	SessionActive func(context.Context) (bool, error)
	deferredSince map[string]time.Time
	// EvictOrder urutan pemilik yang ditutup bila VRAM kurang (yang tidak tercantum lebih dulu).
	EvictOrder []string
	// releases fungsi tutup per pemilik yang pipelinenya (mungkin) masih hidup (mode Coexist).
	releases map[string]func() error
	// Log untuk WARN bila release gagal (opsional).
	Log *slog.Logger
	// Swaps jumlah pergantian pemilik (diagnostik/test).
	Swaps int
}

// Acquire mengunci slot untuk owner. Bila pemilik aktif berbeda, release miliknya dipanggil dulu
// (menutup sesi ORT-nya). release milik owner disimpan untuk pergantian berikutnya. Kembalian = unlock.
func (s *ORTSlot) Acquire(owner string, release func() error) (unlock func()) {
	s.mu.Lock()
	if s.Coexist {
		if s.releases == nil {
			s.releases = map[string]func() error{}
		}
		if s.owner != owner && s.owner != "" {
			s.Swaps++
		}
		s.owner, s.release = owner, release
		s.releases[owner] = release
		return s.mu.Unlock
	}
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
	delete(s.releases, owner)
	if s.owner == owner {
		s.owner, s.release = "", nil
	}
}

// EvictOne (mode Coexist) menutup pipeline SATU pemilik selain owner agar VRAM-nya kembali, mengikuti
// EvictOrder (pemilik yang tidak tercantum ditutup lebih dulu, urut nama); sentimen live sebaiknya
// ditaruh terakhir di EvictOrder. HANYA dipanggil oleh pemegang slot (di antara Acquire dan unlock;
// slot tidak dikunci ulang). Mengembalikan nama pemilik yang ditutup ("" = tidak ada lagi).
func (s *ORTSlot) EvictOne(owner string) string {
	rank := func(o string) int {
		for i, x := range s.EvictOrder {
			if x == o {
				return i + 1
			}
		}
		return 0
	}
	victim := ""
	for o := range s.releases {
		if o == owner {
			continue
		}
		if victim == "" || rank(o) < rank(victim) || (rank(o) == rank(victim) && o < victim) {
			victim = o
		}
	}
	if victim == "" {
		return ""
	}
	if rel := s.releases[victim]; rel != nil {
		if err := rel(); err != nil {
			l := s.Log
			if l == nil {
				l = slog.Default()
			}
			l.Warn("tutup sesi ORT pemilik lain gagal", "pemilik", victim, "peminta", owner, "err", err)
		}
	}
	delete(s.releases, victim)
	return victim
}

// Owner pemilik aktif ("" = tidak ada).
func (s *ORTSlot) Owner() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.owner
}

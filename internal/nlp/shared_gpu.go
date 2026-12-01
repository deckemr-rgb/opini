//go:build gpu

package nlp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/knights-analytics/hugot"
)

// Sesi ORT bersama ber-refcount. hugot hanya mengizinkan SATU sesi ORT aktif per proses (satu
// environment ONNX Runtime), padahal worker gpu butuh beberapa model sekaligus (sentimen + NER, kelak
// embedding). Setiap pemakai mendapat pipeline bernama unik di sesi yang sama; Close menutup
// pipeline-nya saja, dan sesi dihancurkan (VRAM/arena CUDA bebas) saat pipeline terakhir ditutup —
// jadi aturan §2.3 "tutup sesi ORT sebelum LLM" tetap terpenuhi dengan menutup semua pemakai.

var shared struct {
	mu    sync.Mutex
	s     *hugot.Session
	key   string
	names map[string]bool
	seq   int
}

// sessionKey opsi yang menentukan sesi ORT (bukan per model).
func sessionKey(o Options) string {
	return fmt.Sprintf("%s|%d|%s|%t|%d", o.Device, o.DeviceID, o.OrtLibPath, o.OrtVerbose, o.IntraThread)
}

// acquireSession mengembalikan sesi bersama (membuatnya bila belum ada) dan nama pipeline unik
// berawalan prefix. Opsi sesi yang berbeda dari sesi yang sudah hidup ditolak.
func acquireSession(ctx context.Context, o Options, prefix string) (*hugot.Session, string, error) {
	if o.ModelPath == "" {
		return nil, "", errors.New("nlp: ModelPath kosong")
	}
	shared.mu.Lock()
	defer shared.mu.Unlock()
	key := sessionKey(o)
	if shared.s == nil {
		s, err := newORTSession(ctx, o)
		if err != nil {
			return nil, "", err
		}
		shared.s, shared.key, shared.names = s, key, map[string]bool{}
	} else if shared.key != key {
		return nil, "", fmt.Errorf("nlp: sesi ORT bersama sudah dibuat dengan opsi %q, diminta %q", shared.key, key)
	}
	shared.seq++
	name := prefix + "-" + strconv.Itoa(shared.seq)
	shared.names[name] = true
	return shared.s, name, nil
}

// releaseSession menutup pipeline name; sesi dihancurkan bila tidak ada pipeline lain.
func releaseSession(name string) error {
	shared.mu.Lock()
	defer shared.mu.Unlock()
	if shared.s == nil || !shared.names[name] {
		return nil
	}
	delete(shared.names, name)
	err := shared.s.ClosePipeline(name)
	if err != nil {
		err = fmt.Errorf("nlp: tutup pipeline %s: %w", name, err)
	}
	if len(shared.names) == 0 {
		if derr := shared.s.Destroy(); derr != nil {
			err = errors.Join(err, fmt.Errorf("nlp: tutup sesi ORT: %w", derr))
		}
		shared.s, shared.key, shared.names = nil, "", nil
	}
	return err
}

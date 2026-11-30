package collect

import (
	"sort"
	"sync"
)

// Registri collector proses: kunci = Collector.Name() (nilai kolom collection_runs.collector).
var (
	regMu     sync.RWMutex
	registry  = map[string]Collector{}
	overrides = map[string]bool{}
)

// Register mendaftarkan collector (dipanggil init()/setup). Collector yang sudah di-Override tidak
// ditimpa, sehingga fixture E2E tetap berlaku walau setup berjalan belakangan.
func Register(c Collector) {
	if c == nil {
		return
	}
	regMu.Lock()
	defer regMu.Unlock()
	name := c.Name()
	if overrides[name] {
		return
	}
	registry[name] = c
}

// Get mengambil collector berdasarkan nama.
func Get(name string) (Collector, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	c, ok := registry[name]
	return c, ok
}

// Override mengganti collector bernama name (untuk E2E/test fixture). c nil = hapus pendaftaran.
func Override(name string, c Collector) {
	regMu.Lock()
	defer regMu.Unlock()
	if c == nil {
		delete(registry, name)
		delete(overrides, name)
		return
	}
	registry[name] = c
	overrides[name] = true
}

// Registered daftar nama collector terdaftar (urut), untuk diagnosis.
func Registered() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]string, 0, len(registry))
	for k := range registry {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

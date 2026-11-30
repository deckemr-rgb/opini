//go:build !e2estub

package e2e

import (
	"github.com/opini-riset/opini/internal/collect"
	// Mendaftarkan server.WorkerStarter (jobs) dan rute pencarian live (search → server.Extras) lewat init().
	_ "github.com/opini-riset/opini/internal/jobs"
	_ "github.com/opini-riset/opini/internal/search"
)

// overrideCollector memasang collector fixture di registri (API agen backend, w2-backend.md).
func overrideCollector(name string, c collect.Collector) { collect.Override(name, c) }

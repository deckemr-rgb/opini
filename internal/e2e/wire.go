//go:build !e2estub

package e2e

import (
	"github.com/opini-riset/opini/internal/collect"
	// Mendaftarkan server.WorkerStarter (jobs) dan rute pencarian live (search → server.Extras) lewat init().
	_ "github.com/opini-riset/opini/internal/briefweb"
	_ "github.com/opini-riset/opini/internal/isuweb"
	"github.com/opini-riset/opini/internal/jobs"
	_ "github.com/opini-riset/opini/internal/ops"
	_ "github.com/opini-riset/opini/internal/search"
)

// migrateRiver skema River (dipakai sebelum worker gpu uji dinyalakan).
var migrateRiver = jobs.MigrateRiver

// overrideCollector memasang collector fixture di registri (API agen backend, w2-backend.md).
func overrideCollector(name string, c collect.Collector) { collect.Override(name, c) }

package main

// Paket yang mendaftar lewat init(): rute pencarian/SSE/Explorer dan halaman Operasional (server.Extras),
// worker River + collector bawaan (server.WorkerStarter, collect.Register).
import (
	_ "github.com/opini-riset/opini/internal/briefweb"
	_ "github.com/opini-riset/opini/internal/isuweb"
	_ "github.com/opini-riset/opini/internal/jobs"
	_ "github.com/opini-riset/opini/internal/ops"
	_ "github.com/opini-riset/opini/internal/search"
)

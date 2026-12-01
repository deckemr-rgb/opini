package main

// Paket yang mendaftar lewat init(): rute pencarian/SSE/Explorer (server.Extras) dan
// worker River + collector bawaan (server.WorkerStarter, collect.Register).
import (
	_ "github.com/opini-riset/opini/internal/isuweb"
	_ "github.com/opini-riset/opini/internal/jobs"
	_ "github.com/opini-riset/opini/internal/search"
)

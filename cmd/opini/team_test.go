package main

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

func TestTeamEndpoint(t *testing.T) {
	for _, raw := range []string{"postgres://u@100.64.8.1:5433/opini", "postgresql://[fd7a:115c:a1e0::7]/opini"} {
		if err := teamEndpoint(raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{"postgres://localhost/opini", "postgres://192.168.1.1/opini", "postgres://8.8.8.8/opini", "postgres://100.64.8.1/opini?host=8.8.8.8", "bad"} {
		if teamEndpoint(raw) == nil {
			t.Fatalf("menerima %s", raw)
		}
	}
}

func TestTeamPeer(t *testing.T) {
	var status tailStatus
	if err := json.Unmarshal([]byte(`{"BackendState":"Running","Peer":{"key":{"TailscaleIPs":["100.90.2.3"]}}}`), &status); err != nil {
		t.Fatal(err)
	}
	if status.verify(netip.MustParseAddr("100.90.2.3")) != nil || status.verify(netip.MustParseAddr("100.90.2.4")) == nil {
		t.Fatal("verifikasi peer gagal")
	}
}

func TestPrimaryWorkerRefusesRemoteDB(t *testing.T) {
	for _, raw := range []string{"postgres://u@localhost/db", "postgres://u@[::1]/db", "postgres://u@host.docker.internal/db"} {
		if err := primaryWorkerDB(raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{"postgres://u@100.64.8.1/db", "postgres://u@peer.example.ts.net/db", "postgres://u@127.0.0.1,100.64.8.1/db", "postgres://u@localhost/db?host=100.64.5.2"} {
		if err := primaryWorkerDB(raw); err == nil {
			t.Fatalf("host luar diterima: %s", raw)
		}
	}
	t.Setenv("OPINI_DATA", t.TempDir())
	t.Setenv("OPINI_DB_URL", "postgres://u@100.64.8.1/db")
	for _, call := range []func() error{func() error { return runWorker(context.Background(), nil) }, func() error { return runServe(context.Background(), []string{"--with-worker"}) }} {
		if e := call(); e == nil || !strings.Contains(e.Error(), "worker utama memerlukan") {
			t.Fatalf("mode primer membuka DB remote: %v", e)
		}
	}
}

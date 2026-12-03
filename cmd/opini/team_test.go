package main

import (
	"encoding/json"
	"net/netip"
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

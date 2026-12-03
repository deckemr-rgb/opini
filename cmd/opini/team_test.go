package main

import "testing"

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

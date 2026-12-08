package jobs

import (
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/bps"
	"testing"
)

func TestBPSCollectorRegistration(t *testing.T) {
	c, ok := collect.Get(bps.Name)
	if !ok || c.Platform() != "bps" || !c.Capabilities().DateFilter {
		t.Fatal("collector BPS tidak terdaftar")
	}
}

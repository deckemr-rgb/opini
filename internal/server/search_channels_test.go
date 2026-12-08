package server

import (
	"testing"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/tiktokresearch"
)

func TestTikTokSearchOptionFollowsRegisteredCollector(t *testing.T) {
	fixture := &tiktokresearch.Collector{}
	for _, name := range []string{"tiktokapi", tiktokresearch.Name} {
		previous, _ := collect.Get(name)
		collect.Override(name, nil)
		t.Cleanup(func() { collect.Override(name, previous) })
	}
	assertAvailable := func(want bool) {
		t.Helper()
		for _, option := range DefaultChannels() {
			if option.Key == collect.TikTok {
				if option.Enabled != want || option.Checked {
					t.Fatalf("TikTok enabled=%v, checked=%v; want enabled=%v, checked=false", option.Enabled, option.Checked, want)
				}
				return
			}
		}
		t.Fatal("opsi TikTok tidak terdapat di formulir")
	}
	assertAvailable(false)
	for _, name := range []string{"tiktokapi", tiktokresearch.Name} {
		collect.Override(name, fixture)
		assertAvailable(true)
		collect.Override(name, nil)
	}
}

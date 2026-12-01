package jobs

import (
	"context"
	"net/http"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/portal"
)

// portalCollector membungkus portal.Multi: Limit dari sesi adalah total untuk kanal news,
// sedangkan Multi memperlakukan Limit per portal — dibagi rata (minimal 8 per portal).
// Paging dalam hanya untuk run Deep (mode Riset, query utama; target news 2000 → ≈400/portal ≥
// portal.DeepLimit); run lain (mode Cepat berapa pun target-nya, varian Riset) tetap memakai
// portal.DefaultMaxPages halaman (ADR-013).
type portalCollector struct{ m *portal.Multi }

func newPortal(hc *http.Client) collect.Collector {
	return portalCollector{m: portal.NewMulti(portal.Options{Client: hc})}
}

func (p portalCollector) Platform() string           { return p.m.Platform() }
func (p portalCollector) Name() string               { return p.m.Name() }
func (p portalCollector) Capabilities() collect.Caps { return p.m.Capabilities() }
func (p portalCollector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	n := len(p.m.Collectors)
	if n > 0 && req.Limit > 0 {
		per := (req.Limit + n - 1) / n
		if per < 8 {
			per = 8
		}
		req.Limit = per
	}
	return p.m.Collect(ctx, req, out)
}

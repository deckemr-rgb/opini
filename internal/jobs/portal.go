package jobs

import (
	"context"
	"errors"
	"net/http"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/comments"
	"github.com/opini-riset/opini/internal/collect/portal"
)

// portalCollector membungkus portal.Multi: Limit dari sesi adalah total untuk kanal news,
// sedangkan Multi memperlakukan Limit per portal — dibagi rata (minimal 8 per portal).
// Paging dalam hanya untuk run Deep (mode Riset, query utama; target news 2000 → ≈400/portal ≥
// portal.DeepLimit); run lain (mode Cepat berapa pun target-nya, varian Riset) tetap memakai
// portal.DefaultMaxPages halaman (ADR-013).
type portalCollector struct {
	m        *portal.Multi
	comments *comments.Collector
}

func newPortal(hc *http.Client) collect.Collector {
	return portalCollector{m: portal.NewMulti(portal.Options{Client: hc}), comments: comments.New(hc)}
}

func (p portalCollector) Platform() string           { return p.m.Platform() }
func (p portalCollector) Name() string               { return p.m.Name() }
func (p portalCollector) Capabilities() collect.Caps { return p.m.Capabilities() }
func (p portalCollector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	target := req.Limit
	n := len(p.m.Collectors)
	if n > 0 && req.Limit > 0 {
		per := (req.Limit + n - 1) / n
		if per < 8 {
			per = 8
		}
		req.Limit = per
	}
	if req.Variant != "" || p.comments == nil {
		return p.m.Collect(ctx, req, out)
	}
	articles := make(chan collect.RawItem, 16)
	done := make(chan error, 1)
	go func() { defer close(articles); _, err := p.m.Collect(ctx, req, articles); done <- err }()
	perSite := 1
	if req.Deep {
		perSite = 3
	}
	var selected []collect.RawItem
	sampled := map[string]int{}
	for item := range articles {
		select {
		case <-ctx.Done():
			continue
		case out <- item:
		}
		site := comments.SiteName(item.URL)
		if site != "" && sampled[site] < perSite {
			sampled[site]++
			selected = append(selected, item)
		}
	}
	if err := <-done; err != nil {
		return "", err
	}
	if target <= 0 {
		target = 40
	}
	var errs []error
	for _, item := range selected {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		replies, err := p.comments.Replies(ctx, item, req)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, reply := range replies {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case out <- reply:
			}
			target--
			if target == 0 {
				return "", errors.Join(errs...)
			}
		}
	}
	return "", errors.Join(errs...)
}

package jobs

import (
	"context"
	"fmt"
	"testing"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/fixture"
	"github.com/opini-riset/opini/internal/imgproxy"
	"github.com/opini-riset/opini/internal/netsafe"
)

// collector fixture E2E wajib membawa tanda offline.
var _ offlineCollector = (*fixture.Collector)(nil)

// offlineStub stubCollector bertanda offline (meniru fixture.Collector).
type offlineStub struct{ *stubCollector }

func (offlineStub) Offline() bool { return true }

// Review r2: item collector fixture (offline) TIDAK memicu job lanjutan yang mengambil halaman/gambar
// asli (thumbs, enrich_article, linkresolve) — E2E fixture hermetis. Collector biasa tetap memicunya.
func TestCollectOfflineTanpaJobLanjutan(t *testing.T) {
	e := newStateEnv(t)
	ctx := context.Background()
	if err := MigrateRiver(ctx, e.pool, nil); err != nil {
		t.Fatal(err)
	}
	d := e.w.d
	hc := netsafe.NewClient(netsafe.Options{})
	d.HTTP = hc
	d.Images = &imgproxy.Service{DB: e.pool, Dir: t.TempDir(), Client: hc}
	if _, err := NewClientWith(d, map[string]int{QueueThumbs: 1}); err != nil {
		t.Fatal(err)
	}
	items := func(prefix string) []collect.RawItem {
		var out []collect.RawItem
		for i := range 3 {
			it := newsItem(i)
			it.NativeID = fmt.Sprintf("%s-%d", prefix, i)
			it.URL = fmt.Sprintf("https://kompas.com/%s-%d", prefix, i)
			it.ImageURL = fmt.Sprintf("https://asset.kompas.com/%s-%d.jpg", prefix, i)
			out = append(out, it)
		}
		return out
	}
	followups := func() int {
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind IN ('thumbs','enrich_article','linkresolve')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	off := &stubCollector{name: "stub-offline", items: items("off")}
	_, id := e.run(t, off, "antri")
	collect.Override(off.name, offlineStub{off}) // ganti dengan versi bertanda offline
	if err := e.w.Work(ctx, job(id, 1, 3)); err != nil {
		t.Fatal(err)
	}
	if _, _, n := e.state(t, id); n != 3 {
		t.Fatalf("item offline tersimpan %d, mau 3", n)
	}
	if n := followups(); n != 0 {
		t.Fatalf("collector offline memicu %d job lanjutan berjaringan, mau 0", n)
	}
	var nImg int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM img_cache`).Scan(&nImg); err != nil || nImg != 0 {
		t.Fatalf("img_cache %d baris (%v): proksi /img akan mengunduh gambar asli", nImg, err)
	}

	on := &stubCollector{name: "stub-online", items: items("on")}
	_, id = e.run(t, on, "antri")
	if err := e.w.Work(ctx, job(id, 1, 3)); err != nil {
		t.Fatal(err)
	}
	if n := followups(); n != 6 { // 3 thumbs + 3 enrich_article
		t.Fatalf("collector biasa memicu %d job lanjutan, mau 6", n)
	}
}

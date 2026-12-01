package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/opini-riset/opini/internal/web/views"
)

// Interval SSE (variabel agar test bisa mempercepat).
var (
	HeartbeatEvery = 15 * time.Second
	StatsEvery     = 2 * time.Second
)

// sseConn status satu koneksi: set post_pk yang sudah diketahui (per koneksi, tanpa Last-Event-ID).
type sseConn struct {
	w         http.ResponseWriter
	rc        *http.ResponseController
	sent      map[int64]struct{} // semua pk yang sudah diproses koneksi (kartu penuh atau hanya dihitung)
	shown     map[int64]struct{} // pk yang kartunya benar-benar dikirim ke track (target card-update)
	perCh     map[string]int     // jumlah kartu di track per kanal (snapshot + inkremen; maks MaxTrack)
	rec       runItemKey         // kursor rekonsiliasi koneksi (keyset run_items)
	lastStats []byte
	lastProg  []byte
	doneSent  bool
	errSent   map[string]bool
}

// writeEvent menulis satu event SSE; data multi-baris → tiap baris diawali "data: ". Flush tiap event.
func (c *sseConn) writeEvent(name string, data []byte) error {
	var b bytes.Buffer
	b.WriteString("event: ")
	b.WriteString(name)
	b.WriteByte('\n')
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	for _, line := range strings.Split(s, "\n") {
		b.WriteString("data: ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	if _, err := c.w.Write(b.Bytes()); err != nil {
		return err
	}
	return c.rc.Flush()
}

func (c *sseConn) comment(txt string) error {
	if _, err := c.w.Write([]byte(": " + txt + "\n\n")); err != nil {
		return err
	}
	return c.rc.Flush()
}

func renderHTML(ctx context.Context, comps ...templ.Component) ([]byte, error) {
	var b bytes.Buffer
	for _, c := range comps {
		if err := c.Render(ctx, &b); err != nil {
			return nil, err
		}
	}
	return b.Bytes(), nil
}

// progressJSON bentuk event `progress` (dibaca live.js).
type progressJSON struct {
	Status   string         `json:"status"`
	Label    string         `json:"label"`
	Channels []progChanJSON `json:"channels"`
}

type progChanJSON struct {
	Channel string `json:"channel"`
	Count   int    `json:"count"`
	Target  int    `json:"target"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
}

// handleStream GET /api/search/{id}/stream — SSE (PROMPT §5.4C, w2-kontrak).
func (l *Live) handleStream(w http.ResponseWriter, r *http.Request) {
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	if l.Hub == nil {
		l.renderErr(w, r, http.StatusServiceUnavailable, "Stream tidak tersedia.")
		return
	}
	ctx := r.Context()
	shutdown := l.Hub.ShutdownSignal(r) // Shutdown server → koneksi panjang ini berakhir segera
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // tanpa batas tulis untuk koneksi panjang
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	sub := l.Hub.Subscribe(s.ID)
	defer l.Hub.Unsubscribe(sub)
	connStart := time.Now()
	c := &sseConn{w: w, rc: rc, sent: map[int64]struct{}{}, shown: map[int64]struct{}{}, perCh: map[string]int{},
		rec: runItemKey{At: connStart.Add(-5 * time.Second), PK: -1}, errSent: map[string]bool{}}
	v := l.viewer(r, s.ID, s.terms())

	// 1) snapshot per kanal → 2) stats dari cache bila ada (hitung ulang di goroutine hub, event `stats`
	// menyusul) → 3) progress (+ done bila sudah selesai) → inkremen. Stats TIDAK pernah dihitung di
	// goroutine ini (review M1 r2 F/P-10): kartu baru & heartbeat tidak menunggu hitung berat.
	pm, _, err := l.progressMap(ctx, s.ID)
	if err != nil {
		l.Log.Warn("sse: progres awal", "err", err)
		pm = map[string]ChannelProgress{}
	}
	for _, ch := range s.Channels {
		cards, rows, err := TopCards(ctx, l.DB, v, ch, MaxTrack)
		if err != nil {
			l.Log.Warn("sse: snapshot", "kanal", ch, "err", err)
		}
		for _, cr := range rows {
			c.sent[cr.PK] = struct{}{}
			c.shown[cr.PK] = struct{}{}
		}
		c.perCh[ch] = len(rows)
		html, err := renderHTML(ctx, views.TrackCards(channelVM(ch, pm, 0, cards)))
		if err != nil {
			l.Log.Error("sse: render snapshot", "err", err)
			return
		}
		if err := c.writeEvent("snapshot-"+ch, html); err != nil {
			return
		}
	}
	if _, err := l.sendCachedStats(c, s.ID); err != nil {
		return
	}
	l.Hub.RequestStats(s.ID, false, l.statsCompute())
	if err := l.sendProgress(ctx, c, s, true); err != nil {
		return
	}

	hb := time.NewTicker(HeartbeatEvery)
	defer hb.Stop()
	st := time.NewTicker(StatsEvery)
	defer st.Stop()
	statsDirty := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-shutdown:
			return
		case <-hb.C:
			if err := c.comment("hb"); err != nil {
				return
			}
		case <-st.C:
			if statsDirty {
				// non-blocking: hasil datang sebagai Pending.Stats
				statsDirty = false
				l.Hub.RequestStats(s.ID, false, l.statsCompute())
			}
		case <-sub.C:
			p := sub.Take()
			if p.Stats {
				retry, err := l.sendCachedStats(c, s.ID)
				if err != nil {
					return
				}
				// cache masih kotor (throttle/perubahan selama hitung) atau hitung gagal → minta lagi tick berikut
				statsDirty = statsDirty || retry
			}
			if p.Reconcile {
				pks, err := l.reconcilePKs(ctx, c, s.ID)
				if err != nil {
					l.Log.Warn("sse: rekonsiliasi", "err", err)
				}
				p.New = append(p.New, pks...)
			}
			n, err := l.sendNew(ctx, c, v, s.ID, p.New)
			if err != nil {
				return
			}
			if n > 0 {
				statsDirty = true
				if err := l.sendBaru(ctx, c, v); err != nil {
					return
				}
			}
			upd := p.Updated
			if p.RefreshAll {
				upd = make([]int64, 0, len(c.shown))
				for pk := range c.shown {
					upd = append(upd, pk)
				}
			}
			u, err := l.sendUpdates(ctx, c, v, upd)
			if err != nil {
				return
			}
			if u > 0 {
				statsDirty = true
			}
			wasDone := c.doneSent
			if p.Progress || p.Done || p.Reconcile {
				if !c.doneSent || p.Done {
					if err := l.sendProgress(ctx, c, s, false); err != nil {
						return
					}
				}
				if p.Reconcile {
					statsDirty = true
				}
			}
			if p.Done || (!wasDone && c.doneSent) {
				// stats akhir segera setelah done (tanpa throttle 2 s), dihitung di goroutine hub
				l.Hub.RequestStats(s.ID, true, l.statsCompute())
			}
		}
	}
}

// reconcilePKs pk sesi sejak kursor rekonsiliasi koneksi (tumpang-tindih 10 s, berhalaman keyset —
// tidak berhenti di 500) yang belum diproses koneksi ini. Kursor maju ke baris terakhir yang diproses.
func (l *Live) reconcilePKs(ctx context.Context, c *sseConn, sid string) ([]int64, error) {
	var out []int64
	seen := map[int64]bool{}
	from := runItemKey{At: c.rec.At.Add(-pollOverlap), PK: -1}
	last, err := scanRunItems(ctx, l.DB, sid, from, func(k runItemKey) {
		if _, ok := c.sent[k.PK]; ok || seen[k.PK] {
			return
		}
		seen[k.PK] = true
		out = append(out, k.PK)
	})
	if last.after(c.rec) {
		c.rec = last
	}
	return out, err
}

// freshRow pk baru + kanalnya.
type freshRow struct {
	PK       int64
	Platform string
}

// freshPKs memetakan pk ke kanal dengan kueri ringan (tanpa membangun kartu), TERBARU DULU
// (min first_seen_at DESC) dengan kecocokan kuat (keyword_match) didahulukan; pk yang bukan milik sesi dibuang.
func (l *Live) freshPKs(ctx context.Context, sid string, pks []int64) ([]freshRow, error) {
	rows, err := l.DB.Query(ctx, `
SELECT ri.post_pk, p.platform FROM run_items ri
JOIN collection_runs cr ON cr.id = ri.run_id
JOIN posts p ON p.post_pk = ri.post_pk
WHERE cr.search_session_id = $1::uuid AND ri.post_pk = ANY($2)
GROUP BY ri.post_pk, p.platform
ORDER BY bool_or(ri.match_type = 'keyword_match') DESC, min(ri.first_seen_at) DESC, ri.post_pk DESC`, sid, pks)
	if err != nil {
		return nil, fmt.Errorf("kanal pk baru: %w", err)
	}
	defer rows.Close()
	var out []freshRow
	for rows.Next() {
		var f freshRow
		if err := rows.Scan(&f.PK, &f.Platform); err != nil {
			return nil, fmt.Errorf("scan pk baru: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// countStubs penanda kartu yang tidak dikirim karena track kanal sudah penuh: elemen <template>
// kosong ber-id card-{pk} (tidak dirender browser). live.js tidak menyisipkan apa pun ke track
// penuh dan hanya menghitung `id="card-` di pill "+N baru" — tanpa query kartu/dekripsi di server.
func countStubs(pks []int64) []byte {
	var b bytes.Buffer
	for _, pk := range pks {
		b.WriteString(`<template id="card-`)
		b.WriteString(strconv.FormatInt(pk, 10))
		b.WriteString(`" data-count-only></template>`)
	}
	return b.Bytes()
}

// sendNew mengirim kartu baru yang belum diproses, per kanal (`items-<kanal>`), TERBARU DULU (cocok
// dengan hx-swap="afterbegin": kartu terbaru di awal track). Hanya pk yang masih muat di track
// (MaxTrack − kartu yang sudah ada di kanal itu) yang diambil kartunya dan dirender; sisanya dikirim
// sebagai penanda hitung (countStubs). Mengembalikan jumlah pk baru (kartu + penanda).
func (l *Live) sendNew(ctx context.Context, c *sseConn, v Viewer, sid string, pks []int64) (int, error) {
	var fresh []int64
	seen := map[int64]bool{}
	for _, pk := range pks {
		if _, ok := c.sent[pk]; ok || seen[pk] {
			continue
		}
		seen[pk] = true
		fresh = append(fresh, pk)
	}
	if len(fresh) == 0 {
		return 0, nil
	}
	sort.Slice(fresh, func(i, j int) bool { return fresh[i] < fresh[j] })
	frs, err := l.freshPKs(ctx, sid, fresh)
	if err != nil {
		l.Log.Warn("sse: kartu baru", "err", err)
		return 0, nil
	}
	for _, pk := range fresh { // pk di luar sesi pun tidak diproses ulang
		c.sent[pk] = struct{}{}
	}
	type chBatch struct{ full, count []int64 }
	by := map[string]*chBatch{}
	var order []string
	for _, f := range frs {
		ch := f.Platform
		if len(cleanChannels([]string{ch})) == 0 {
			continue
		}
		b := by[ch]
		if b == nil {
			b = &chBatch{}
			by[ch] = b
			order = append(order, ch)
		}
		if c.perCh[ch]+len(b.full) < MaxTrack {
			b.full = append(b.full, f.PK)
		} else {
			b.count = append(b.count, f.PK)
		}
	}
	var want []int64
	for _, ch := range order {
		want = append(want, by[ch].full...)
	}
	cardsByPK := map[int64]views.CardVM{}
	if len(want) > 0 {
		cards, rows, err := CardsByPK(ctx, l.DB, v, want)
		if err != nil {
			l.Log.Warn("sse: kartu baru", "err", err)
		}
		for i, cr := range rows {
			cardsByPK[cr.PK] = cards[i]
		}
	}
	sent := 0
	for _, ch := range order {
		b := by[ch]
		var comps []templ.Component
		var pksShown []int64
		for _, pk := range b.full {
			if cd, ok := cardsByPK[pk]; ok {
				comps = append(comps, views.MediaCard(cd))
				pksShown = append(pksShown, pk)
			}
		}
		if len(comps) > 0 {
			html, err := renderHTML(ctx, comps...)
			if err != nil {
				l.Log.Error("sse: render kartu", "err", err)
			} else {
				if err := c.writeEvent("items-"+ch, html); err != nil {
					return sent, err
				}
				c.perCh[ch] += len(comps)
				for _, pk := range pksShown {
					c.shown[pk] = struct{}{}
				}
			}
		}
		if len(b.count) > 0 {
			if err := c.writeEvent("items-"+ch, countStubs(b.count)); err != nil {
				return sent, err
			}
		}
		sent += len(b.full) + len(b.count)
	}
	return sent, nil
}

// oobAttr menandai kartu sebagai swap out-of-band (outerHTML berdasarkan id card-{pk}).
func oobAttr(html []byte) []byte {
	return bytes.Replace(html, []byte("<article "), []byte(`<article hx-swap-oob="outerHTML" `), 1)
}

// sendUpdates mengirim `card-update` untuk post yang kartunya tampil di koneksi ini.
func (l *Live) sendUpdates(ctx context.Context, c *sseConn, v Viewer, pks []int64) (int, error) {
	var mine []int64
	for _, pk := range pks {
		if _, ok := c.shown[pk]; ok {
			mine = append(mine, pk)
		}
	}
	if len(mine) == 0 {
		return 0, nil
	}
	cards, _, err := CardsByPK(ctx, l.DB, v, mine)
	if err != nil {
		l.Log.Warn("sse: kartu diperbarui", "err", err)
		return 0, nil
	}
	var all []byte
	for _, cd := range cards {
		html, err := renderHTML(ctx, views.MediaCard(cd))
		if err != nil {
			continue
		}
		all = append(all, oobAttr(html)...)
	}
	if len(all) == 0 {
		return 0, nil
	}
	return len(cards), c.writeEvent("card-update", all)
}

// statsComputeOverride pengganti perhitungan stats untuk test (nil = computeStatsJSON).
var statsComputeOverride func(ctx context.Context, sid string) ([]byte, error)

// statsCompute fungsi hitung stats yang dijalankan goroutine hub.
func (l *Live) statsCompute() func(context.Context, string) ([]byte, error) {
	if statsComputeOverride != nil {
		return statsComputeOverride
	}
	return l.computeStatsJSON
}

// sendCachedStats mengirim stats dari cache hub (tanpa menghitung) bila ada dan berubah sejak kiriman
// terakhir. retry = cache kosong atau masih kotor (perlu diminta hitung lagi).
func (l *Live) sendCachedStats(c *sseConn, sid string) (retry bool, err error) {
	b, stale := l.Hub.CachedStats(sid)
	if b == nil {
		return true, nil
	}
	if bytes.Equal(b, c.lastStats) {
		return stale, nil
	}
	c.lastStats = b
	return stale, c.writeEvent("stats", b)
}

// sendBaru memperbarui rail "Baru masuk".
func (l *Live) sendBaru(ctx context.Context, c *sseConn, v Viewer) error {
	items, err := l.recent(ctx, v)
	if err != nil {
		l.Log.Warn("sse: baru masuk", "err", err)
		return nil
	}
	html, err := renderHTML(ctx, views.BaruList(items))
	if err != nil {
		return nil
	}
	return c.writeEvent("baru", html)
}

// sendProgress mengirim `progress` (bila berubah), `channel_error` (sekali per kanal), dan `done`.
func (l *Live) sendProgress(ctx context.Context, c *sseConn, s sessionRow, force bool) error {
	pm, status, err := l.progressMap(ctx, s.ID)
	if err != nil {
		l.Log.Warn("sse: progres", "err", err)
		return nil
	}
	pj := progressJSON{Status: status, Label: statusLabel(status)}
	for _, ch := range s.Channels {
		p := pm[ch]
		st := p.Status
		if st == "" {
			st = "antri"
		}
		pj.Channels = append(pj.Channels, progChanJSON{Channel: ch, Count: p.Found, Target: p.Target, Status: st, Error: p.Error})
	}
	b, err := json.Marshal(pj)
	if err != nil {
		return nil
	}
	if force || !bytes.Equal(b, c.lastProg) {
		c.lastProg = b
		if err := c.writeEvent("progress", b); err != nil {
			return err
		}
	}
	for _, ch := range pj.Channels {
		if (ch.Status == "gagal" || ch.Status == "ratelimit") && !c.errSent[ch.Channel+ch.Status] {
			c.errSent[ch.Channel+ch.Status] = true
			msg := ch.Error
			if msg == "" {
				msg = "Kanal " + channelLabel(ch.Channel) + " " + map[string]string{"gagal": "gagal", "ratelimit": "terkena batas laju"}[ch.Status]
			}
			eb, _ := json.Marshal(map[string]string{"channel": ch.Channel, "status": ch.Status, "message": msg, "title": "Kanal " + channelLabel(ch.Channel)})
			if err := c.writeEvent("channel_error", eb); err != nil {
				return err
			}
		}
	}
	if status != "berjalan" && !c.doneSent {
		c.doneSent = true
		var total int64
		if k, err := sessionKPI(ctx, l.DB, s.ID); err == nil {
			total = k.Total
		}
		db, _ := json.Marshal(map[string]any{"status": status, "total": total})
		if err := c.writeEvent("done", db); err != nil {
			return err
		}
	}
	return nil
}

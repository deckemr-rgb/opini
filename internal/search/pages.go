package search

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/isu"
	"github.com/opini-riset/opini/internal/web"
	"github.com/opini-riset/opini/internal/web/views"
)

const (
	listPage = 100 // baris per halaman keyset
	listMax  = 500 // maks baris di DOM
)

// sessionPKs subquery post_pk sesi ($2 = sid teks, boleh kosong = tanpa sesi). Parameter yang di-cast
// (bukan kolom) sehingga indeks collection_runs_session_idx terpakai; $2::text menjaga tipe $2 tetap
// text agar selaras dengan `$2 = ”` di kueri yang sama.
const sessionPKs = `SELECT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = NULLIF($2::text, '')::uuid`

// statsView bentuk stats (PROMPT §7) yang dipakai halaman; diurai dari JSON agar tidak bergantung
// pada nama field Go di Stats milik agen backend.
type statsView struct {
	Total     float64            `json:"total"`
	ByChannel map[string]float64 `json:"by_channel"`
	Sentiment map[string]float64 `json:"sentiment"`
	// M4 klaster isu
	Issues        []isu.IssueCount `json:"issues"`
	IssuesPending int              `json:"issues_pending"`
	IssuesActive  bool             `json:"issues_active"`
}

// kpiExtra KPI tambahan yang tidak ada di Stats backend (ditambahkan ke JSON stats sebagai "kpi").
type kpiExtra struct {
	Total      int64 `json:"total"`
	Sources    int64 `json:"sources"`
	Engagement int64 `json:"engagement"`
}

func sessionKPI(ctx context.Context, db *pgxpool.Pool, sid string) (kpiExtra, error) {
	var k kpiExtra
	err := db.QueryRow(ctx, `
SELECT count(*),
  count(DISTINCT CASE WHEN p.author_pk IS NOT NULL THEN 'a' || p.author_pk::text
                      WHEN p.outlet IS NOT NULL THEN 'o' || p.outlet END),
  COALESCE(sum(COALESCE((p.metrics->>'like')::bigint, 0) + COALESCE((p.metrics->>'comment')::bigint, 0)
             + COALESCE((p.metrics->>'share')::bigint, 0)), 0)::bigint
FROM posts p WHERE p.post_pk IN (SELECT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
                                 WHERE cr.search_session_id = $1)`, sid).Scan(&k.Total, &k.Sources, &k.Engagement)
	if err != nil {
		return k, fmt.Errorf("kpi sesi: %w", err)
	}
	return k, nil
}

// computeStatsJSON stats backend + "kpi" tambahan, sebagai JSON. Memanggil computeStats langsung
// (tanpa cache 2 s ComputeStats): cache hub satu-satunya lapis cache di jalur live, sehingga hitung
// ulang paksa (mis. saat done) tidak mendapat hasil basi dari lapis kedua.
func (l *Live) computeStatsJSON(ctx context.Context, sid string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	st, err := computeStats(ctx, l.DB, sid)
	if err != nil {
		return nil, fmt.Errorf("hitung stats: %w", err)
	}
	b, err := json.Marshal(st)
	if err != nil {
		return nil, fmt.Errorf("marshal stats: %w", err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("urai stats: %w", err)
	}
	k, err := sessionKPI(ctx, l.DB, sid)
	if err != nil {
		return nil, err
	}
	m["kpi"] = k
	return json.Marshal(m)
}

// statsJSON lewat cache hub (≤ 1 hitung per 2 detik per sesi; force melewati throttle). stale = hasil
// berasal dari cache yang masih kotor.
func (l *Live) statsJSON(ctx context.Context, sid string, force bool) ([]byte, bool, error) {
	if l.Hub == nil {
		b, err := l.computeStatsJSON(ctx, sid)
		return b, false, err
	}
	return l.Hub.StatsJSON(ctx, sid, force, l.computeStatsJSON)
}

// sentFractions normalisasi sentimen: pecahan (PROMPT §7) atau hitungan → persen bulat.
func sentFractions(s map[string]float64) (pos, neu, neg int, ok bool) {
	p, n, g := s["pos"], s["neu"], s["neg"]
	sum := p + n + g
	if sum <= 0 {
		return 0, 0, 0, false
	}
	if sum > 1.5 { // hitungan, bukan pecahan
		p, n, g = p/sum, n/sum, g/sum
	}
	return int(math.Round(p * 100)), int(math.Round(n * 100)), int(math.Round(g * 100)), true
}

func kpiFrom(stats []byte) views.HasilKPIVM {
	var sv statsView
	_ = json.Unmarshal(stats, &sv)
	var extra struct {
		KPI kpiExtra `json:"kpi"`
	}
	_ = json.Unmarshal(stats, &extra)
	k := views.HasilKPIVM{
		Total:      web.FormatRingkas(extra.KPI.Total),
		Sources:    web.FormatRingkas(extra.KPI.Sources),
		Engagement: web.FormatRingkas(extra.KPI.Engagement),
		SentNet:    "menyusul",
	}
	if p, n, g, ok := sentFractions(sv.Sentiment); ok {
		k.Pos, k.Neu, k.Neg = p, n, g
		net := p - g
		if net > 0 {
			k.SentNet = "+" + strconv.Itoa(net)
		} else {
			k.SentNet = strconv.Itoa(net)
		}
	}
	return k
}

// progressMap progres per kanal + status sesi.
func (l *Live) progressMap(ctx context.Context, sid string) (map[string]ChannelProgress, string, error) {
	ps, status, err := Progress(ctx, l.DB, sid)
	if err != nil {
		return nil, "", fmt.Errorf("progres: %w", err)
	}
	m := make(map[string]ChannelProgress, len(ps))
	for _, p := range ps {
		m[p.Channel] = p
	}
	return m, status, nil
}

func statusLabel(s string) string {
	switch s {
	case "selesai":
		return "Selesai"
	case "gagal":
		return "Gagal"
	case "dibatalkan":
		return "Dibatalkan"
	}
	return "Berjalan"
}

func notifsFrom(chs []string, pm map[string]ChannelProgress) []views.NotifVM {
	var out []views.NotifVM
	for _, ch := range chs {
		p, ok := pm[ch]
		if !ok {
			continue
		}
		switch p.Status {
		case "gagal":
			out = append(out, views.NotifVM{ID: "kanal-" + ch, Title: "Kanal " + channelLabel(ch) + " gagal", Body: orDefault(p.Error, "Pengumpulan kanal ini gagal."), Meta: "Pencarian"})
		case "ratelimit":
			out = append(out, views.NotifVM{ID: "kanal-" + ch, Title: "Batas laju " + channelLabel(ch), Body: orDefault(p.Error, "Permintaan ditunda sesuai batas laju; pencarian tetap berjalan."), Meta: "Pencarian"})
		}
	}
	return out
}

func orDefault(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

func channelLabel(ch string) string {
	switch ch {
	case "news":
		return "Berita"
	case "youtube":
		return "YouTube"
	case "telegram":
		return "Telegram"
	case "x":
		return "X"
	case "tiktok":
		return "TikTok"
	case "instagram":
		return "Instagram"
	case "facebook":
		return "Facebook"
	case "threads":
		return "Threads"
	case "kaskus":
		return "Kaskus"
	case "playstore":
		return "Play Store"
	}
	return ch
}

// channelVM gabungan progres + kartu kanal.
func channelVM(ch string, pm map[string]ChannelProgress, total int, cards []views.CardVM) views.HasilChannelVM {
	c := views.HasilChannelVM{Key: ch, Label: channelLabel(ch), Status: "antri", Total: total, Cards: cards}
	if p, ok := pm[ch]; ok {
		c.Status, c.Found, c.Target, c.Error = p.Status, p.Found, p.Target, p.Error
	}
	return c
}

// recent 5 hasil terbaru sesi (rail "Baru masuk").
func (l *Live) recent(ctx context.Context, v Viewer) ([]views.BaruVM, error) {
	rows, err := l.DB.Query(ctx, `
SELECT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
WHERE cr.search_session_id = $1 GROUP BY ri.post_pk ORDER BY max(ri.first_seen_at) DESC, ri.post_pk DESC LIMIT 5`, v.SID)
	if err != nil {
		return nil, fmt.Errorf("baru masuk: %w", err)
	}
	var pks []int64
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			rows.Close()
			return nil, err
		}
		pks = append(pks, pk)
	}
	rows.Close()
	_, crs, err := CardsByPK(ctx, l.DB, v, pks)
	if err != nil {
		return nil, err
	}
	out := make([]views.BaruVM, 0, len(crs))
	for _, r := range crs {
		b := views.BaruVM{PostPK: r.PK, Platform: r.Platform, Title: truncRunes(titleText(r), 110), Source: v.SourceName(r), URL: v.LinkURL(r)}
		if r.FirstSeenAt != nil {
			b.When = web.FormatRelatif(*r.FirstSeenAt, v.Now)
		}
		out = append(out, b)
	}
	return out, nil
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// issueChips stats.issues → chip filter kartu "Klaster isu".
func issueChips(in []isu.IssueCount) []views.IsuChipVM {
	out := make([]views.IsuChipVM, 0, len(in))
	for _, x := range in {
		out = append(out, views.IsuChipVM{ID: x.ID, Label: x.Label, N: x.N})
	}
	return out
}

// handlePage GET /pencarian/{id}: render server-side lengkap dari DB (memulihkan state).
func (l *Live) handlePage(w http.ResponseWriter, r *http.Request) {
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := l.viewer(r, s.ID, s.terms())
	pm, status, err := l.progressMap(ctx, s.ID)
	if err != nil {
		l.Log.Error("halaman hasil: progres", "err", err)
		pm = map[string]ChannelProgress{}
		status = s.Status
	}
	stats, _, err := l.statsJSON(ctx, s.ID, false)
	if err != nil {
		l.Log.Error("halaman hasil: stats", "err", err)
		stats = []byte(`{}`)
	}
	var sv statsView
	_ = json.Unmarshal(stats, &sv)
	vm := views.HasilVM{
		ID: s.ID, Query: s.Query, Variants: s.Variants, Mode: s.Mode, Status: status, StatusLabel: statusLabel(status),
		CreatedAt: web.FormatTanggalBadge(s.CreatedAt), KPI: kpiFrom(stats), Stats: json.RawMessage(stats),
		Notifs:       notifsFrom(s.Channels, pm),
		IssuesActive: sv.IssuesActive, IssuesPending: sv.IssuesPending, Issues: issueChips(sv.Issues),
	}
	for _, ch := range s.Channels {
		cards, _, err := TopCards(ctx, l.DB, v, ch, MaxTrack)
		if err != nil {
			l.Log.Error("halaman hasil: kartu", "kanal", ch, "err", err)
		}
		vm.Channels = append(vm.Channels, channelVM(ch, pm, int(sv.ByChannel[ch]), cards))
	}
	vm.Validasi = l.validasiVM(ctx, Lingkup{SID: s.ID})
	if vm.Baru, err = l.recent(ctx, v); err != nil {
		l.Log.Error("halaman hasil: baru masuk", "err", err)
	}
	// M3: peta provinsi (dari stats.regions, ikut SSE) + entitas teratas; ?prov= memfilter keduanya.
	k := Lingkup{SID: s.ID}
	prov := provParam(r)
	regions, coverage := regionsFrom(stats)
	vm.Peta = l.petaVM(ctx, v, k, regions, coverage, prov)
	vm.Entitas = l.entitasCard(ctx, k, prov)
	p := l.S.Page(r, "Hasil pencarian", "“"+s.Query+"” · mode "+s.Mode+" · "+vm.CreatedAt, "pencarian")
	l.S.Render(w, r, views.HasilPage(p, vm))
}

// listRow baris tabel dari kartu.
func (v Viewer) listRow(r cardRow) views.ListRowVM {
	m := metricsOf(r.Metrics)
	row := views.ListRowVM{
		PostPK: r.PK, Platform: r.Platform, Title: highlightRow(r, v.Terms), Source: v.SourceName(r),
		URL: v.LinkURL(r), Sentiment: normSentiment(r.Sentiment), Weak: r.Weak,
		Engagement: web.FormatRingkas(m["like"] + m["comment"] + m["share"]),
	}
	if r.CreatedAt != nil {
		row.Date = web.FormatTanggalBadge(*r.CreatedAt)
	}
	return row
}

func highlightRow(r cardRow, terms []string) []views.Seg {
	return ingest.Highlight(titleText(r), terms, 160)
}

// pageParams after (keyset post_pk) & n (baris yang sudah tampil).
func pageParams(r *http.Request) (after int64, n int) {
	after, _ = strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	n, _ = strconv.Atoi(r.URL.Query().Get("n"))
	if after < 0 {
		after = 0
	}
	if n < 0 {
		n = 0
	}
	return after, n
}

// buildPage merakit ListPageVM + URL "Muat lagi".
func buildPage(v Viewer, rows []cardRow, n int, base url.Values, path, moreHref string) views.ListPageVM {
	lp := views.ListPageVM{MoreHref: moreHref}
	for _, r := range rows {
		lp.Rows = append(lp.Rows, v.listRow(r))
	}
	shown := n + len(rows)
	if len(rows) == listPage {
		if shown >= listMax {
			lp.Capped = true
		} else {
			q := url.Values{}
			for k, vs := range base {
				q[k] = vs
			}
			q.Set("after", strconv.FormatInt(rows[len(rows)-1].PK, 10))
			q.Set("n", strconv.Itoa(shown))
			lp.NextURL = path + "?" + q.Encode()
		}
	}
	return lp
}

// handleList GET /api/search/{id}/list?after=&n= — fragmen Daftar padat (keyset 100).
func (l *Live) handleList(w http.ResponseWriter, r *http.Request) {
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	v := l.viewer(r, s.ID, s.terms())
	after, n := pageParams(r)
	rows, err := scanCards(r.Context(), l.DB, cardSelect+`
WHERE p.post_pk IN (`+sessionPKs+`) AND ($3::bigint = 0 OR p.post_pk < $3)
ORDER BY p.post_pk DESC LIMIT $4`, scopeOf(s.ID), s.ID, after, listPage)
	if err != nil {
		l.Log.Error("daftar padat", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat daftar.")
		return
	}
	lp := buildPage(v, rows, n, url.Values{}, "/api/search/"+s.ID+"/list", "/explorer?sid="+s.ID)
	l.S.Render(w, r, views.ListRows(lp))
}

// handleTimeline GET /api/search/{id}/timeline — 200 hasil terbaru per hari (WIB).
func (l *Live) handleTimeline(w http.ResponseWriter, r *http.Request) {
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	v := l.viewer(r, s.ID, s.terms())
	rows, err := scanCards(r.Context(), l.DB, cardSelect+`
WHERE p.post_pk IN (`+sessionPKs+`) AND p.created_at IS NOT NULL
ORDER BY p.created_at DESC LIMIT 200`, scopeOf(s.ID), s.ID)
	if err != nil {
		l.Log.Error("timeline", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat timeline.")
		return
	}
	var days []views.TimelineDayVM
	for _, cr := range rows {
		label := web.FormatTanggalBadge(*cr.CreatedAt)
		row := v.listRow(cr)
		row.Date = cr.CreatedAt.In(web.WIB).Format("15.04")
		if len(days) == 0 || days[len(days)-1].Label != label {
			days = append(days, views.TimelineDayVM{Label: label})
		}
		days[len(days)-1].Rows = append(days[len(days)-1].Rows, row)
	}
	l.S.Render(w, r, views.HasilTimeline(days))
}

// handleLinks GET /api/search/{id}/links — fragmen Tautan & Media.
func (l *Live) handleLinks(w http.ResponseWriter, r *http.Request) {
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	v := l.viewer(r, s.ID, s.terms())
	lv, err := l.linksVM(r.Context(), v)
	if err != nil {
		l.Log.Error("tautan & media", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat tautan & media.")
		return
	}
	l.S.Render(w, r, views.HasilLinks(lv))
}

func (l *Live) linksVM(ctx context.Context, v Viewer) (views.LinksVM, error) {
	var out views.LinksVM
	rows, err := l.DB.Query(ctx, `
WITH s AS (SELECT DISTINCT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
           WHERE cr.search_session_id = $1),
l AS (
  SELECT COALESCE(pl.canonical_url, pl.url) AS u, pl.domain AS d, pl.post_pk FROM post_links pl JOIN s USING (post_pk)
  WHERE pl.kind IN ('news', 'other')
  UNION ALL
  SELECT COALESCE(p.canonical_url, p.source_url), COALESCE(p.outlet, ''), p.post_pk FROM posts p JOIN s USING (post_pk)
  WHERE p.platform = 'news' AND p.text_origin <> 'comment'
),
top AS (
  SELECT l.u, max(l.d) AS d, count(DISTINCT l.post_pk)::int AS n FROM l GROUP BY l.u ORDER BY n DESC, l.u LIMIT 12
),
m AS ( -- artikel berita untuk 12 URL teratas: dua equi-join (indeks canonical_url / source_url), bukan OR berkorelasi
  SELECT top.u, p2.post_pk, p2.title, p2.image_hash FROM top JOIN posts p2 ON p2.canonical_url = top.u WHERE p2.platform = 'news' AND p2.text_origin <> 'comment'
  UNION
  SELECT top.u, p2.post_pk, p2.title, p2.image_hash FROM top JOIN posts p2 ON p2.source_url = top.u WHERE p2.platform = 'news' AND p2.text_origin <> 'comment'
)
SELECT top.u, top.d, top.n,
  (array_agg(COALESCE(m.title, '') ORDER BY m.post_pk) FILTER (WHERE m.post_pk IS NOT NULL))[1],
  (array_agg(m.image_hash ORDER BY m.post_pk) FILTER (WHERE m.image_hash IS NOT NULL))[1]
FROM top LEFT JOIN m ON m.u = top.u
GROUP BY top.u, top.d, top.n ORDER BY top.n DESC, top.u`, v.SID)
	if err != nil {
		return out, fmt.Errorf("tautan teratas: %w", err)
	}
	for rows.Next() {
		var k views.LinkVM
		var title, img *string
		if err := rows.Scan(&k.URL, &k.Domain, &k.Shares, &title, &img); err != nil {
			rows.Close()
			return out, err
		}
		k.Title = orDefault(deref(title), k.URL)
		k.Img = ImageURL(img, nil)
		out.Links = append(out.Links, k)
	}
	rows.Close()

	rows, err = l.DB.Query(ctx, `
WITH s AS (SELECT DISTINCT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
           WHERE cr.search_session_id = $1),
v AS (
  SELECT pl.video_id AS id, pl.post_pk FROM post_links pl JOIN s USING (post_pk) WHERE pl.video_id IS NOT NULL
  UNION ALL
  SELECT p.native_id, p.post_pk FROM posts p JOIN s USING (post_pk) WHERE p.platform = 'youtube'
),
top AS (SELECT v.id, count(DISTINCT v.post_pk)::int AS n FROM v GROUP BY v.id ORDER BY n DESC, v.id LIMIT 12)
SELECT top.id, top.n, COALESCE(p2.title, ''), p2.image_hash
FROM top LEFT JOIN posts p2 ON p2.platform = 'youtube' AND p2.native_id = top.id -- UNIQUE(platform, native_id)
ORDER BY top.n DESC, top.id`, v.SID)
	if err != nil {
		return out, fmt.Errorf("video teratas: %w", err)
	}
	for rows.Next() {
		var vv views.VideoVM
		var title, img *string
		if err := rows.Scan(&vv.ID, &vv.Refs, &title, &img); err != nil {
			rows.Close()
			return out, err
		}
		if !validYTID(vv.ID) {
			continue
		}
		vv.Title = orDefault(deref(title), "Video YouTube "+vv.ID)
		vv.URL = "https://www.youtube.com/watch?v=" + vv.ID
		vv.Img = ImageURL(img, nil)
		out.Videos = append(out.Videos, vv)
	}
	rows.Close()

	imgs, err := scanCards(ctx, l.DB, cardSelect+`
WHERE p.post_pk IN (`+sessionPKs+`) AND p.image_hash IS NOT NULL
ORDER BY p.post_pk DESC LIMIT 40`, scopeOf(v.SID), v.SID)
	if err != nil {
		return out, err
	}
	for _, r := range imgs {
		out.Images = append(out.Images, views.ImageVM{PostPK: r.PK, Img: ImageURL(r.ImageHash, r.ImgStatus), Title: truncRunes(titleText(r), 100), URL: v.LinkURL(r)})
	}
	return out, nil
}

// ---- Explorer ----

type exFilter struct {
	Q, Ch, SID string
	After      int64
	N          int
}

func explorerFilter(r *http.Request) exFilter {
	q := r.URL.Query()
	f := exFilter{Q: strings.TrimSpace(q.Get("q")), Ch: q.Get("ch"), SID: q.Get("sid")}
	if len(cleanChannels([]string{f.Ch})) == 0 {
		f.Ch = ""
	}
	if !uuidRe.MatchString(f.SID) {
		f.SID = ""
	}
	if len([]rune(f.Q)) > 200 {
		f.Q = string([]rune(f.Q)[:200])
	}
	f.After, f.N = pageParams(r)
	return f
}

func (f exFilter) values() url.Values {
	v := url.Values{}
	if f.Q != "" {
		v.Set("q", f.Q)
	}
	if f.Ch != "" {
		v.Set("ch", f.Ch)
	}
	if f.SID != "" {
		v.Set("sid", f.SID)
	}
	return v
}

// explorerWhere: $2 sid, $3 q, $4 kanal, $5 after.
const explorerWhere = `
WHERE ($3 = '' OR p.tsv @@ websearch_to_tsquery('simple', $3))
  AND ($4 = '' OR p.platform = $4)
  AND ($2 = '' OR p.post_pk IN (` + sessionPKs + `))
  AND ($5::bigint = 0 OR p.post_pk < $5)`

// ExplorerProbeWindow jumlah post terbaru (post_pk DESC, setelah kursor keyset) yang diperiksa dulu
// oleh kueri kartu Explorer sebelum jatuh ke rencana umum. Lihat explorerRowsSQL dan ADR-015.
const ExplorerProbeWindow = 10000

// ExplorerTotalCap batas hitung total Explorer: total di atas angka ini tampil "lebih dari 10.000"
// (ADR-015). Kueri total menghitung paling banyak ExplorerTotalCap+1 baris.
const ExplorerTotalCap = 10000

// explorerRowsSQL halaman kartu Explorer: $1 scope, $2 sid, $3 q, $4 kanal, $5 after, $6 limit.
//
// Dua tahap dalam satu kueri (M0b(5), ADR-015):
//  1. probe: dari ExplorerProbeWindow post terbaru (indeks posts_pkey mundur, tanpa filter selain
//     kursor keyset) ambil $6 teratas yang cocok. Untuk kata/frasa umum ini berhenti setelah beberapa
//     ratus baris, tanpa bergantung pada estimasi planner (frasa sering diestimasi jauh terlalu kecil
//     sehingga planner memilih bitmap + recheck SEMUA hit hanya untuk 100 kartu).
//  2. Bila probe mendapat $6 baris, itulah $6 hasil teratas keseluruhan: setiap post di luar jendela
//     punya post_pk lebih kecil daripada semua post di dalam jendela. Bila kurang dari $6, cabang
//     kedua (kueri lama, filter persis sama) yang dijalankan; One-Time Filter membuat cabang yang
//     tidak terpakai tidak dieksekusi. Tanpa kata kunci ($3 kosong) probe dilewati (NULLIF mencegah
//     NOTICE "text-search query doesn't contain lexemes" saat planner melipat konstanta).
//
// Kolom kartu diambil lewat `post_pk = ANY (ARRAY(...))` (≤ $6 pencarian indeks posts_pkey), bukan
// IN (subkueri): dengan IN planner bisa memilih Merge Semi Join yang memindai posts_pkey mundur sampai
// hasil terlama, yaitu hampir seluruh tabel untuk kata jarang.
//
// Semantik (filter, urutan post_pk DESC, keyset) identik dengan explorerWhere + ORDER BY post_pk DESC.
var explorerRowsSQL = `
WITH probe AS MATERIALIZED (
  SELECT w.post_pk FROM (
    SELECT p.post_pk, p.platform, p.tsv FROM posts p
    WHERE $3 <> '' AND ($5::bigint = 0 OR p.post_pk < $5)
    ORDER BY p.post_pk DESC LIMIT ` + strconv.Itoa(ExplorerProbeWindow) + `) w
  WHERE w.tsv @@ websearch_to_tsquery('simple', NULLIF($3, ''))
    AND ($4 = '' OR w.platform = $4)
    AND ($2 = '' OR w.post_pk IN (` + sessionPKs + `))
  ORDER BY w.post_pk DESC LIMIT $6
), pick AS (
  SELECT probe.post_pk FROM probe WHERE (SELECT count(*) FROM probe) >= $6
  UNION ALL
  (SELECT p.post_pk FROM posts p` + explorerWhere + `
     AND (SELECT count(*) FROM probe) < $6
   ORDER BY p.post_pk DESC LIMIT $6)
)` + cardSelect + `
WHERE p.post_pk = ANY (ARRAY(SELECT pick.post_pk FROM pick))
ORDER BY p.post_pk DESC LIMIT $6`

// explorerCountSQL total Explorer, dibatasi ExplorerTotalCap+1 baris: $1 = 0 (pengganti after), $2 sid,
// $3 q, $4 kanal. Hasil > ExplorerTotalCap berarti "lebih dari ExplorerTotalCap". count(*) penuh untuk
// kata umum harus me-recheck tsv ratusan ribu post (sebagian di TOAST) dan butuh puluhan detik.
var explorerCountSQL = `SELECT count(*) FROM (SELECT 1 FROM posts p` + strings.ReplaceAll(explorerWhere, "$5", "$1") +
	` LIMIT ` + strconv.Itoa(ExplorerTotalCap+1) + `) s`

// ExplorerSQL mengembalikan kueri Explorer persis seperti dipakai halaman (kartu keyset + total) untuk
// bench FTS M0b(5) (internal/bench), agar angka p50/p95 mengukur kueri yang sama dengan UI.
// Argumen rows: scope, sid, q, kanal, after, limit. Argumen count: 0, sid, q, kanal.
// Halaman menjalankannya dengan ExplorerExecMode sebagai argumen pertama.
func ExplorerSQL() (rows, count string, pageSize int) {
	return explorerRowsSQL, explorerCountSQL, listPage
}

// ExplorerExecMode mode eksekusi pgx untuk kueri Explorer: statement tanpa nama, sehingga PostgreSQL
// selalu membuat rencana khusus untuk nilai $3 (kata kunci) yang sebenarnya. Dengan statement yang
// di-cache, setelah 5 eksekusi PostgreSQL boleh beralih ke rencana generik; untuk kueri berbentuk
// "$3 kosong OR tsv @@ ..." + LIMIT, rencana generik bisa memindai seluruh tabel untuk kata yang jarang.
const ExplorerExecMode = pgx.QueryExecModeExec

func (l *Live) explorerRows(ctx context.Context, f exFilter, limit int) ([]cardRow, error) {
	return scanCards(ctx, l.DB, explorerRowsSQL, ExplorerExecMode, scopeOf(f.SID), f.SID, f.Q, f.Ch, f.After, limit)
}

// explorerTotal teks total Explorer untuk UI: angka persis bila ≤ ExplorerTotalCap, "lebih dari 10.000"
// bila dipotong, "" bila gagal dihitung (UI menulis "Jumlah hasil tidak tersedia", bukan angka palsu).
func (l *Live) explorerTotal(ctx context.Context, f exFilter) string {
	var n int64
	if err := l.DB.QueryRow(ctx, explorerCountSQL, ExplorerExecMode, int64(0), f.SID, f.Q, f.Ch).Scan(&n); err != nil {
		l.Log.Warn("explorer: hitung total", "err", err)
		return ""
	}
	return FormatExplorerTotal(n)
}

// FormatExplorerTotal memformat hasil explorerCountSQL: n > ExplorerTotalCap → "lebih dari 10.000".
func FormatExplorerTotal(n int64) string {
	if n > ExplorerTotalCap {
		return "lebih dari " + web.FormatPenuh(ExplorerTotalCap)
	}
	return web.FormatPenuh(n)
}

func (l *Live) explorerTerms(ctx context.Context, f exFilter) []string {
	var t []string
	if f.Q != "" {
		for _, w := range strings.Fields(strings.NewReplacer(`"`, " ", "-", " ").Replace(f.Q)) {
			if !strings.EqualFold(w, "or") {
				t = append(t, w)
			}
		}
	}
	if f.SID != "" {
		if s, err := loadSession(ctx, l.DB, f.SID); err == nil {
			t = append(t, s.terms()...)
		}
	}
	return t
}

// handleExplorer GET /explorer — FTS + filter kanal/sesi, galeri 24 + tabel keyset.
func (l *Live) handleExplorer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f := explorerFilter(r)
	f.After, f.N = 0, 0
	v := l.viewer(r, f.SID, l.explorerTerms(ctx, f))
	rows, err := l.explorerRows(ctx, f, listPage)
	if err != nil {
		l.Log.Error("explorer", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat Explorer.")
		return
	}
	vm := views.ExplorerVM{Query: f.Q, SID: f.SID, Channel: f.Ch, Total: l.explorerTotal(ctx, f)}
	for _, ch := range []string{"news", "youtube", "x", "tiktok", "instagram", "facebook", "telegram", "kaskus", "playstore", "threads"} {
		vm.Channels = append(vm.Channels, views.ChannelOpt{Key: ch, Label: channelLabel(ch), Enabled: true, Checked: ch == f.Ch})
	}
	for i, cr := range rows {
		if i >= MaxTrack {
			break
		}
		vm.Cards = append(vm.Cards, v.Card(cr))
	}
	vm.List = buildPage(v, rows, 0, f.values(), "/api/posts", "")
	p := l.S.Page(r, "Explorer", "Jelajahi unggahan yang terkumpul", "explorer")
	l.S.Render(w, r, views.ExplorerPage(p, vm))
}

// postJSON bentuk JSON /api/posts (tanpa handle; coder: url_public).
type postJSON struct {
	PostPK    int64  `json:"post_pk"`
	Platform  string `json:"platform"`
	Title     string `json:"title"`
	Source    string `json:"source"`
	Date      string `json:"date"`
	URL       string `json:"url"`
	Sentiment string `json:"sentiment"`
}

// handlePosts GET /api/posts?q=&ch=&sid=&after=&n= — keyset; fragmen baris (default) atau JSON
// (format=json / Accept: application/json).
func (l *Live) handlePosts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f := explorerFilter(r)
	v := l.viewer(r, f.SID, l.explorerTerms(ctx, f))
	rows, err := l.explorerRows(ctx, f, listPage)
	if err != nil {
		l.Log.Error("api posts", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat post.")
		return
	}
	if r.URL.Query().Get("format") == "json" || strings.Contains(r.Header.Get("Accept"), "application/json") {
		out := struct {
			Items []postJSON `json:"items"`
			Next  int64      `json:"next_after,omitempty"`
		}{Items: []postJSON{}}
		for _, cr := range rows {
			lr := v.listRow(cr)
			out.Items = append(out.Items, postJSON{PostPK: cr.PK, Platform: cr.Platform, Title: titleText(cr),
				Source: lr.Source, Date: lr.Date, URL: lr.URL, Sentiment: lr.Sentiment})
		}
		if len(rows) == listPage {
			out.Next = rows[len(rows)-1].PK
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	l.S.Render(w, r, views.ListRows(buildPage(v, rows, f.N, f.values(), "/api/posts", "")))
}

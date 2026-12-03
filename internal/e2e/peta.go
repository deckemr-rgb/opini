package e2e

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/nlp"
)

// M3: peta provinsi aktif + chart entitas teratas di halaman hasil.

// petaInfo keadaan kartu peta di DOM.
type petaInfo struct {
	N       int      `json:"n"`       // jumlah provinsi di SVG
	Aktif   []string `json:"aktif"`   // kode provinsi berwarna (lvl > 0), jumlah menurun
	Cakupan string   `json:"cakupan"` // teks persentase terpetakan
	Entitas string   `json:"entitas"` // data-entitas kartu entitas ("1" tersedia, "0" belum)
}

const petaJS = `(function () {
  var root = document.querySelector('[data-peta]'); if (!root) return {n: 0, aktif: [], cakupan: '', entitas: ''};
  var ps = [].slice.call(root.querySelectorAll('svg [data-prov]'));
  var on = ps.filter(function (a) { return !/\blvl-0\b/.test(a.getAttribute('class') || ''); })
    .sort(function (a, b) { return Number(b.getAttribute('data-n')) - Number(a.getAttribute('data-n')); })
    .map(function (a) { return a.getAttribute('data-prov'); });
  var c = root.querySelector('[data-peta-cakupan]'), en = document.getElementById('entitas-card');
  return {n: ps.length, aktif: on, cakupan: c ? c.textContent.trim() : '', entitas: en ? en.getAttribute('data-entitas') : ''};
})()`

// petaKlikJS klik (event sintetis, sama dengan klik pengguna bagi peta.js) provinsi %q di SVG.
const petaKlikJS = `(function () { var a = document.querySelector('[data-peta] svg [data-prov=%q]'); if (!a) return false;
  a.scrollIntoView({block: 'center'});
  a.dispatchEvent(new MouseEvent('click', {bubbles: true, cancelable: true, button: 0, view: window})); return true; })()`

// panelJS kartu di panel wilayah + data-wilayah-track + prov kartu entitas + URL.
const panelJS = `(function () { var p = document.getElementById('wilayah-panel'); var tr = p && p.querySelector('[data-wilayah-track]');
  var en = document.getElementById('entitas-card');
  return {track: tr ? tr.getAttribute('data-wilayah-track') : '', ids: p ? [].slice.call(p.querySelectorAll('article[id^="card-"]')).map(function (a) { return a.id; }) : [],
    entProv: en ? (en.querySelector('[data-entitas-prov]') ? en.querySelector('[data-entitas-prov]').getAttribute('data-entitas-prov') : '') : 'x',
    search: location.search}; })()`

type panelInfo struct {
	Track   string   `json:"track"`
	IDs     []string `json:"ids"`
	EntProv string   `json:"entProv"`
	Search  string   `json:"search"`
}

// checkPeta peta 38 provinsi aktif, klik provinsi memfilter kartu (cocok dengan post_regions DB) dan
// kartu entitas (oob), lalu data entitas tiruan di DB uji → kartu entitas menampilkan PER/ORG/LOC.
func (e *env) checkPeta(ctx context.Context, t *tab, sid string) {
	r := e.report
	t.setPhase("peta")
	pi, err := evalJS[petaInfo](t.ctx, petaJS, 3*time.Second, false)
	if err != nil {
		r.Add("peta provinsi aktif (38 provinsi, ≥1 berwarna)", false, "", "", err.Error())
		return
	}
	// warna mengikuti stats SSE; beri waktu bila stats terakhir belum diterapkan
	if len(pi.Aktif) == 0 {
		if _, err := waitJS(t.ctx, `!!document.querySelector('[data-peta] svg [data-prov]:not(.lvl-0)')`, 15*time.Second); err == nil {
			pi, _ = evalJS[petaInfo](t.ctx, petaJS, 3*time.Second, false)
		}
	}
	var dbProv []string
	if rows, err := e.pool.Query(ctx, `SELECT left(pr.region_code, 2), count(DISTINCT pr.post_pk) FROM post_regions pr
		WHERE pr.post_pk IN (SELECT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1)
		GROUP BY 1 ORDER BY 2 DESC, 1`, sid); err == nil {
		for rows.Next() {
			var k string
			var n int
			if rows.Scan(&k, &n) == nil {
				dbProv = append(dbProv, k)
			}
		}
		rows.Close()
	}
	r.Add("peta provinsi aktif (38 provinsi, ≥1 berwarna)", pi.N == 38 && len(pi.Aktif) >= 1 && len(pi.Aktif) == len(dbProv),
		fmt.Sprintf("%d provinsi, %d berwarna", pi.N, len(pi.Aktif)), "38, = provinsi di post_regions",
		fmt.Sprintf("DOM %v; DB %v; terpetakan %s", first(pi.Aktif, 5), first(dbProv, 5), pi.Cakupan))
	if len(pi.Aktif) == 0 {
		return
	}

	// --- klik provinsi teratas → panel kartu + entitas terfilter ---
	kode := pi.Aktif[0]
	if ok, err := evalJS[bool](t.ctx, fmt.Sprintf(petaKlikJS, kode), 3*time.Second, false); err != nil || !ok {
		r.Add("klik provinsi memfilter kartu", false, kode, "", "provinsi tidak ditemukan "+errStr(err))
		return
	}
	d, err := waitJS(t.ctx, fmt.Sprintf(`(function(){var p=document.getElementById('wilayah-panel');return !!p && !!p.querySelector('[data-wilayah-track=%q] article[id^="card-"]')})()`, kode), 10*time.Second)
	pn, _ := evalJS[panelInfo](t.ctx, panelJS, 3*time.Second, false)
	var bad []string
	var pks []int64
	for _, id := range pn.IDs {
		pk, perr := strconv.ParseInt(strings.TrimPrefix(id, "card-"), 10, 64)
		if perr != nil {
			bad = append(bad, id)
			continue
		}
		pks = append(pks, pk)
	}
	var cocok, total int
	if len(pks) > 0 {
		_ = e.pool.QueryRow(ctx, `SELECT count(DISTINCT post_pk) FROM post_regions WHERE post_pk = ANY($1) AND left(region_code, 2) = $2`, pks, kode).Scan(&cocok)
	}
	_ = e.pool.QueryRow(ctx, `SELECT count(DISTINCT pr.post_pk) FROM post_regions pr WHERE left(pr.region_code, 2) = $2 AND pr.post_pk IN (
		SELECT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1)`, sid, kode).Scan(&total)
	want := min(total, 24)
	pass := err == nil && len(bad) == 0 && cocok == len(pks) && len(pks) == want && pn.EntProv == kode && strings.Contains(pn.Search, "prov="+kode)
	r.Add("klik provinsi memfilter kartu", pass, fmt.Sprintf("%s: %d kartu (%d cocok DB)", kode, len(pks), cocok),
		fmt.Sprintf("%d kartu, semua di provinsi", want),
		fmt.Sprintf("%s; entitas prov=%q; URL %s %s", fmtDur(d), pn.EntProv, pn.Search, errStr(err)))
	e.axeCheck(t, "axe hasil + filter provinsi (light)")

	// --- chart entitas: belum tersedia → data tiruan (tabel entities DB uji) ---
	r.Add("chart entitas: state awal tanpa NER", pi.Entitas == "0" || pi.Entitas == "1", "data-entitas="+pi.Entitas, "0 (belum tersedia) atau 1", "")
	n, err := e.injectEntities(ctx, sid)
	if err != nil || n == 0 {
		r.Add("chart entitas PER/ORG/LOC (data tiruan)", false, strconv.Itoa(n), "", "suntik entitas: "+errStr(err))
		return
	}
	// hapus filter → wilayah?prov= → kartu entitas (oob) dimuat ulang tanpa filter provinsi
	_, _ = evalJS[bool](t.ctx, `(function(){var b=document.querySelector('[data-peta-hapus]');if(!b)return false;b.click();return true})()`, 3*time.Second, false)
	d, err = waitJS(t.ctx, `(function(){var c=document.getElementById('entitas-card');return !!c && c.getAttribute('data-entitas')==='1' && !c.querySelector('[data-entitas-prov]')
		&& ['PER','ORG','LOC'].every(function(k){return !!c.querySelector('[data-entitas-tipe="'+k+'"] li .entitas-bar i')})})()`, 10*time.Second)
	names, _ := evalJS[string](t.ctx, `(function(){var c=document.getElementById('entitas-card');return c?[].slice.call(c.querySelectorAll('.entitas-row .truncate')).map(function(x){return x.textContent}).join(', '):''})()`, 3*time.Second, false)
	pn, _ = evalJS[panelInfo](t.ctx, panelJS, 3*time.Second, false)
	r.Add("chart entitas PER/ORG/LOC (data tiruan)", err == nil && strings.Contains(names, "Tokoh Uji") && len(pn.IDs) == 0 && !strings.Contains(pn.Search, "prov="),
		names, "3 kelompok berisi, filter terhapus", fmtDur(d)+" "+errStr(err))
}

// injectEntities menulis entitas tiruan (3 tipe) untuk ≤ 5 post sesi di DB uji E2E.
func (e *env) injectEntities(ctx context.Context, sid string) (int, error) {
	tag, err := e.pool.Exec(ctx, `INSERT INTO entities (post_pk, start_pos, end_pos, type, text, norm, score, model_version)
SELECT p.post_pk, v.s, v.s + 5, v.t, v.x, lower(v.x), 0.99, $2
FROM (SELECT DISTINCT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
      WHERE cr.search_session_id = $1 ORDER BY ri.post_pk LIMIT 5) p
CROSS JOIN (VALUES (0, 'PER', 'Tokoh Uji'), (10, 'NOR', 'Lembaga Uji'), (20, 'GPE', 'Kota Uji')) AS v(s, t, x)
ON CONFLICT DO NOTHING`, sid, nlp.NERModelVersion)
	if err != nil {
		return 0, fmt.Errorf("insert entities: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

func fmtDur(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}

// petaShot screenshot 1536×730 dengan kartu entitas + peta di viewport (lalu kembali ke atas).
func (e *env) petaShot(t *tab, name string, shots *[]string) {
	if ok, _ := evalJS[bool](t.ctx, `(function(){var c=document.getElementById('entitas-card');if(!c)return false;c.scrollIntoView({block:'start'});return true})()`, 3*time.Second, false); !ok {
		e.report.Add("screenshot "+name, false, "", "", "kartu entitas tidak ada")
		return
	}
	if err := t.screenshot(e.opt.OutDir, name, 1536, 730); err != nil {
		e.report.Add("screenshot "+name, false, "", "", err.Error())
	} else {
		*shots = append(*shots, name)
	}
	_, _ = evalJS[bool](t.ctx, `(function(){window.scrollTo(0,0);var m=document.querySelector('main');if(m)m.scrollTop=0;return true})()`, 2*time.Second, false)
}

// checkSurveiDasbor survei dari post sesi E2E → /survei/{id}: peta + entitas tampil, klik provinsi
// memfilter, axe gelap & terang, screenshot. Dipanggil dengan tema gelap aktif; tema gelap dipulihkan.
func (e *env) checkSurveiDasbor(ctx context.Context, t *tab, sid string, shots *[]string) {
	r := e.report
	if sid == "" {
		r.Add("dasbor survei: peta + entitas", false, "", "", "tidak ada sesi pencarian")
		return
	}
	t.setPhase("survei")
	if code, err := t.navigate(e.base + "/pencarian/" + sid); err != nil || code != 200 {
		r.Add("promosi sesi menjadi survei", false, fmt.Sprint(code), "200", errStr(err))
		return
	}
	_, err := evalJS[bool](t.ctx, `(() => {const b=document.querySelector('button[hx-post$="/promote"]'); if(!b) return false; b.click(); return true;})()`, 3*time.Second, false)
	if err == nil {
		_, err = waitJS(t.ctx, `!!document.querySelector('#aksi-pesan a[href^="/survei/"]')`, 12*time.Second)
	}
	var id int64
	if err == nil {
		err = e.pool.QueryRow(ctx, "SELECT promoted_survey_id FROM search_sessions WHERE id=$1", sid).Scan(&id)
	}
	r.Add("promosi sesi menjadi survei", err == nil && id > 0, fmt.Sprint(id), "ID survei", errStr(err))
	if err != nil || id == 0 {
		return
	}
	url := fmt.Sprintf("%s/survei/%d", e.base, id)
	if code, err := t.navigate(url); err != nil || code != 200 {
		r.Add("dasbor survei: peta + entitas", false, fmt.Sprint(code), "200", errStr(err))
		return
	}
	gate, gateErr := evalJS[string](t.ctx, `document.querySelector("#validasi-panel")?.dataset.gate || ""`, 3*time.Second, false)
	r.Add("dasbor survei: gerbang validasi tanpa anotasi", gateErr == nil && gate == "belum", gate, "belum", errStr(gateErr))
	pi, err := evalJS[petaInfo](t.ctx, petaJS, 3*time.Second, false)
	ok := err == nil && pi.N == 38 && len(pi.Aktif) >= 1 && pi.Entitas == "1"
	note := ""
	if ok {
		kode := pi.Aktif[0]
		_, _ = evalJS[bool](t.ctx, fmt.Sprintf(petaKlikJS, kode), 3*time.Second, false)
		_, werr := waitJS(t.ctx, fmt.Sprintf(`!!document.querySelector('#wilayah-panel [data-wilayah-track=%q] article[id^="card-"]')`, kode), 10*time.Second)
		ok = werr == nil
		note = "klik " + kode + " " + boolStr(ok, "→ kartu terfilter", "→ panel kosong "+errStr(werr))
	}
	r.Add("dasbor survei: peta + entitas", ok, fmt.Sprintf("%d provinsi, %d berwarna, entitas=%s", pi.N, len(pi.Aktif), pi.Entitas), "38, ≥1, 1", note+" "+errStr(err))
	e.axeCheck(t, "axe dasbor survei + filter (dark)")
	if err := t.screenshot(e.opt.OutDir, "m3-survei-1536-dark.png", 1536, 730); err == nil {
		*shots = append(*shots, "m3-survei-1536-dark.png")
	}
	if err := t.setTheme("terang"); err != nil {
		r.Add("dasbor survei: tema terang", false, "", "", err.Error())
		return
	}
	time.Sleep(700 * time.Millisecond)
	e.axeCheck(t, "axe dasbor survei + filter (light)")
	if err := t.screenshot(e.opt.OutDir, "m3-survei-1536-light.png", 1536, 730); err == nil {
		*shots = append(*shots, "m3-survei-1536-light.png")
	}
	if _, err := evalJS[bool](t.ctx, `(function(){let b=document.querySelector('#snapshot form button'); if(!b)return false;b.click();return true})()`, 3*time.Second, false); err != nil {
		r.Add("buat snapshot dari dasbor", false, "", "manifest SHA-256", err.Error())
	} else {
		_, err := waitJS(t.ctx, `!!document.querySelector('#snapshot code') && /^[0-9a-f]{64}$/.test(document.querySelector('#snapshot code').textContent)`, 10*time.Second)
		r.Add("buat snapshot dari dasbor", err == nil, "", "manifest SHA-256", errStr(err))
	}
	networkURL := fmt.Sprintf("%s/jaringan?survei=%d", e.base, id)
	if code, err := t.navigate(networkURL); err != nil || code != 200 {
		r.Add("graf survei Sigma", false, fmt.Sprint(code), "200", errStr(err))
	} else {
		_, err := waitJS(t.ctx, `document.querySelector("#graf-jaringan")?.dataset.ready==="true" && !!document.querySelector("#graf-jaringan canvas")`, 8*time.Second)
		r.Add("graf survei Sigma", err == nil, "", "WebGL dan tabel", errStr(err))
		e.axeCheck(t, "axe jaringan survei (light)")
		if err := t.screenshot(e.opt.OutDir, "m6-jaringan-light.png", 1536, 730); err == nil {
			*shots = append(*shots, "m6-jaringan-light.png")
		}
	}
	if err := t.setTheme("gelap"); err != nil {
		e.log.Warn("pulihkan tema gelap", "err", err)
	} else if ready, err := evalJS[bool](t.ctx, `!!document.querySelector("#graf-jaringan canvas")`, 3*time.Second, false); err == nil && ready {
		e.axeCheck(t, "axe jaringan survei (dark)")
		if err := t.screenshot(e.opt.OutDir, "m6-jaringan-dark.png", 1536, 730); err == nil {
			*shots = append(*shots, "m6-jaringan-dark.png")
		}
	}
}

package search

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/opini-riset/opini/internal/web"
	"github.com/opini-riset/opini/internal/web/views"
)

// regionsFrom regions + geo_coverage dari JSON stats sesi (bentuk PROMPT §7).
func regionsFrom(stats []byte) (map[string]int, float64) {
	var v struct {
		Regions     map[string]float64 `json:"regions"`
		GeoCoverage float64            `json:"geo_coverage"`
	}
	_ = json.Unmarshal(stats, &v)
	out := make(map[string]int, len(v.Regions))
	for k, n := range v.Regions {
		if reProv.MatchString(k) && n > 0 {
			out[k] = int(n)
		}
	}
	return out, v.GeoCoverage
}

// handleSurvei GET /survei/{id}: dasbor survei — ringkasan, entitas teratas, peta provinsi aktif.
func (l *Live) handleSurvei(w http.ResponseWriter, r *http.Request) {
	s, ok := l.survey(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	k := Lingkup{SurveyID: s.ID}
	v := l.surveyViewer(r)
	prov := provParam(r)
	regions, mapped, total, err := hitungWilayah(ctx, l.DB, k)
	if err != nil {
		l.Log.Error("dasbor survei: wilayah", "survei", s.ID, "err", err)
		regions = map[string]int{}
	}
	var sumber int64
	cte, arg := k.postsCTE()
	if err := l.DB.QueryRow(ctx, `WITH `+cte+`
SELECT count(DISTINCT COALESCE(NULLIF(p.outlet, ''), 'a:' || encode(sa.author_hash, 'hex'), p.platform || ':' || p.native_id))
FROM sp JOIN posts p USING (post_pk)
LEFT JOIN survey_authors sa ON sa.scope_id = $2 AND sa.author_pk = p.author_pk`, arg, k.scope()).Scan(&sumber); err != nil {
		l.Log.Error("dasbor survei: sumber unik", "survei", s.ID, "err", err)
	}
	coverage := 0.0
	if total > 0 {
		coverage = round3(float64(mapped) / float64(total))
	}
	vm := views.SurveiDasborVM{
		ID: s.ID, Judul: s.Title, Deskripsi: s.Description, Kanal: s.Channels,
		Total:      web.FormatRingkas(int64(total)),
		Sumber:     web.FormatRingkas(sumber),
		Terpetakan: strconv.Itoa(int(coverage*100+0.5)) + "%",
		Peta:       l.petaVM(ctx, v, k, regions, coverage, prov),
		Validasi:   l.validasiVM(ctx, k),
		Entitas:    l.entitasCard(ctx, k, prov),
	}
	switch {
	case s.Since != nil && s.Until != nil:
		vm.Periode = web.FormatTanggalBadge(*s.Since) + " – " + web.FormatTanggalBadge(*s.Until)
	case s.Since != nil:
		vm.Periode = "sejak " + web.FormatTanggalBadge(*s.Since)
	}
	p := l.S.Page(r, "Dasbor survei", fmt.Sprintf("Survei #%d · %s", s.ID, s.Title), "survei")
	l.S.Render(w, r, views.SurveiDasbor(p, vm))
}

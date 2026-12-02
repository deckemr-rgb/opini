package search

import (
	"database/sql"
	"errors"
	"fmt"
	"github.com/opini-riset/opini/internal/web/views"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/llm"
)

func opinionRole(w http.ResponseWriter, r *http.Request) bool {
	u, ok := auth.UserFrom(r.Context())
	if !ok || (u.Role != "admin" && u.Role != "peneliti") {
		http.Error(w, "Khusus peneliti atau admin.", http.StatusForbidden)
		return false
	}
	return true
}
func (l *Live) handlePromote(w http.ResponseWriter, r *http.Request) {
	if !opinionRole(w, r) {
		return
	}
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	h := jobs.DefaultOpinionHours
	if raw := r.FormValue("jam_gpu"); raw != "" {
		var e error
		h, e = strconv.ParseFloat(raw, 64)
		if e != nil || jobs.ValidateOpinionHours(h) != nil {
			http.Error(w, "Anggaran GPU tidak valid.", http.StatusBadRequest)
			return
		}
	}
	u, _ := auth.UserFrom(r.Context())
	id, e := jobs.PromoteOpinionSurvey(r.Context(), l.DB, l.keys(), s.ID, u.ID, h)
	if e != nil {
		l.Log.Warn("promosi gagal", "sid", s.ID, "err", e)
		http.Error(w, "Gagal menyimpan survei. Tunggu pengumpulan selesai dan periksa kunci instans.", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `Survei tersimpan. <a href="/survei/%d">Buka dasbor survei</a>.`, id)
}

func (l *Live) opinionScope(w http.ResponseWriter, r *http.Request) (sid string, survey int64, scope, base string, ok bool) {
	if !opinionRole(w, r) {
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/survei/") {
		id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if e != nil || id <= 0 {
			http.NotFound(w, r)
			return
		}
		return "", id, fmt.Sprintf("survey:%d", id), fmt.Sprintf("/api/survei/%d/ai", id), true
	}
	s, valid := l.session(w, r)
	if !valid {
		return
	}
	return s.ID, 0, "session:" + s.ID, "/api/search/" + s.ID + "/ai", true
}
func (l *Live) opinionSummary(w http.ResponseWriter, r *http.Request) {
	sid, sv, scope, base, ok := l.opinionScope(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	page := views.OpinionPage{Base: base, Survey: sv != 0, CSRF: auth.CSRFFrom(ctx)}
	if sv != 0 {
		var hours float64
		e := l.DB.QueryRow(ctx, "SELECT coalesce(gpu_hours_budget,0.25)::float8 FROM surveys WHERE id=$1", sv).Scan(&hours)
		if errors.Is(e, pgx.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if e != nil {
			http.Error(w, "Anggaran tidak terbaca.", http.StatusInternalServerError)
			return
		}
		page.Hours = fmt.Sprintf("%.2f", hours)
	}
	if r.Method == http.MethodPost {
		model := config.DefaultLLMModel
		if l.S.Cfg != nil && l.S.Cfg.LLMModel != "" {
			model = l.S.Cfg.LLMModel
		}
		if _, e := jobs.PlanOpinions(ctx, l.DB, sid, sv, model); e != nil {
			l.Log.Warn("rencana analisis opini gagal", "scope", scope, "err", e)
			http.Error(w, "Sampel belum siap. Periksa isi korpus, anggaran GPU, dan antrean.", http.StatusConflict)
			return
		}
		if sv != 0 {
			http.Redirect(w, r, base, http.StatusSeeOther)
			return
		}
	}
	var rid int64
	e := l.DB.QueryRow(ctx, "SELECT id,model,population FROM llm_opinion_runs WHERE scope=$1 AND prompt_version=$2", scope, llm.OpinionVersion).Scan(&rid, &page.Model, &page.Population)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		http.Error(w, "Hasil belum dapat dibaca.", http.StatusInternalServerError)
		return
	}
	if e == nil {
		page.Started = true
		const eligible = " FROM llm_opinion_inputs WHERE run_id=$1 AND scope=$2"
		const fresh = "completed_at IS NOT NULL AND input_hash IS NOT DISTINCT FROM content_hash"
		if e = l.DB.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE "+fresh+")"+eligible, rid, scope).Scan(&page.Total, &page.Done); e != nil {
			http.Error(w, "Status analisis gagal.", http.StatusInternalServerError)
			return
		}
		if page.Done < page.Total {
			if e = l.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM river_job WHERE kind='opinion_analysis' AND args->>'run'=$1 AND state NOT IN ('completed','cancelled','discarded'))`, strconv.FormatInt(rid, 10)).Scan(&page.Pending); e != nil {
				http.Error(w, "Status antrean gagal.", http.StatusInternalServerError)
				return
			}
			page.Stopped = !page.Pending
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		offset = max(0, min(offset, page.Total))
		rows, e := l.DB.Query(ctx, "SELECT post_pk,stance,claim,demand,reason,sarcasm"+eligible+" AND "+fresh+" ORDER BY batch_no,post_pk LIMIT 50 OFFSET $3", rid, scope, offset)
		if e != nil {
			http.Error(w, "Hasil analisis gagal.", http.StatusInternalServerError)
			return
		}
		page.Rows, e = pgx.CollectRows(rows, pgx.RowToStructByPos[views.OpinionRow])
		if e != nil {
			http.Error(w, "Hasil analisis gagal.", http.StatusInternalServerError)
			return
		}
		groups, err := l.DB.Query(ctx, "SELECT stance,n,post_pk,claim FROM (SELECT DISTINCT ON (stance) stance,count(*) OVER(PARTITION BY stance)::integer n,post_pk,claim"+eligible+" AND "+fresh+" ORDER BY stance,(claim<>'') DESC,post_pk) g ORDER BY n DESC,stance", rid, scope)
		if err != nil {
			http.Error(w, "Ringkasan gagal.", http.StatusInternalServerError)
			return
		}
		page.Groups, err = pgx.CollectRows(groups, pgx.RowToStructByPos[views.OpinionGroup])
		if err != nil {
			http.Error(w, "Ringkasan gagal.", http.StatusInternalServerError)
			return
		}
		if offset > 0 {
			page.Prev = fmt.Sprintf("%s?offset=%d", base, max(0, offset-50))
		}
		if offset+50 < page.Done {
			page.Next = fmt.Sprintf("%s?offset=%d", base, offset+50)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if sv != 0 || r.Header.Get("HX-Request") != "true" {
		l.S.Render(w, r, views.OpinionSurveyPage(l.S.Page(r, "Analisis opini AI", "Hasil analisis sampel survei", "survei"), page))
	} else {
		l.S.Render(w, r, views.OpinionSummary(page))
	}
}
func (l *Live) opinionEvidence(w http.ResponseWriter, r *http.Request) {
	_, _, scope, _, ok := l.opinionScope(w, r)
	if !ok {
		return
	}
	pk, e := strconv.ParseInt(r.PathValue("pk"), 10, 64)
	if e != nil || pk <= 0 {
		http.NotFound(w, r)
		return
	}
	var t sql.NullString
	e = l.DB.QueryRow(r.Context(), `SELECT concat_ws(' ',title,text) FROM llm_opinion_inputs WHERE scope=$1 AND post_pk=$2 AND completed_at IS NOT NULL AND input_hash IS NOT DISTINCT FROM content_hash LIMIT 1`, scope, pk).Scan(&t)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "[p:%d]\n\n%s", pk, llm.OpinionText(t.String))
}

func (l *Live) opinionEstimate(w http.ResponseWriter, r *http.Request) {
	if !opinionRole(w, r) {
		return
	}
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	hours, err := strconv.ParseFloat(r.URL.Query().Get("jam_gpu"), 64)
	if err != nil || jobs.ValidateOpinionHours(hours) != nil {
		http.Error(w, "Anggaran GPU tidak valid.", http.StatusBadRequest)
		return
	}
	var count int
	err = l.DB.QueryRow(r.Context(), `SELECT count(DISTINCT ri.post_pk) FROM collection_runs cr JOIN run_items ri ON ri.run_id=cr.id JOIN posts p USING(post_pk) WHERE cr.search_session_id=$1 AND p.availability='active' AND concat_ws('',p.title,p.text)<>''`, s.ID).Scan(&count)
	if err != nil {
		http.Error(w, "Estimasi gagal.", http.StatusInternalServerError)
		return
	}
	sample := min(count, int(hours*jobs.OpinionRate))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "Hingga %d post dari %d post aktif. Perkiraan hingga %.2f jam GPU pada 6.193 post/jam.", sample, count, float64(sample)/jobs.OpinionRate)
}

// Package isuweb: halaman kurasi isu /isu (M4) — daftar run topik, tabel isu, ubah nama / sembunyikan /
// gabung (admin & peneliti; coder hanya membaca). Setiap perubahan dicatat di audit_log oleh paket isu.
package isuweb

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/isu"
	"github.com/opini-riset/opini/internal/server"
	"github.com/opini-riset/opini/internal/web"
	"github.com/opini-riset/opini/internal/web/views"
)

func init() {
	server.Extras = append(server.Extras, Register)
}

// EditRoles peran yang boleh mengurasi isu.
var EditRoles = []string{"admin", "peneliti"}

type handler struct{ s *server.Server }

// Register memasang rute /isu.
func Register(s *server.Server) {
	h := &handler{s: s}
	m := s.Mux()
	p := func(f http.HandlerFunc) http.Handler { return s.Protected(f) }
	edit := func(f http.HandlerFunc) http.Handler {
		return s.Auth.RequireLogin(s.Auth.RequireRole(EditRoles...)(s.Auth.CSRF(f)))
	}
	m.Handle("GET /isu", p(h.page))
	m.Handle("POST /isu/{id}/nama", edit(h.rename))
	m.Handle("POST /isu/{id}/sembunyikan", edit(h.hide))
	m.Handle("POST /isu/gabung", edit(h.merge))
	m.Handle("POST /isu/run/{id}/aktifkan", edit(h.activate))
}

// flash pesan sukses (kode di URL, bukan teks bebas → tidak bisa disuntik lewat tautan).
var flash = map[string]string{
	"nama":     "Nama isu disimpan.",
	"sembunyi": "Isu disembunyikan dari halaman Pencarian.",
	"tampil":   "Isu ditampilkan kembali.",
	"gabung":   "Isu digabungkan.",
	"aktif":    "Run topik dijadikan aktif. Post baru ditugaskan ke centroid run ini.",
}

func canEdit(r *http.Request) bool {
	u, ok := auth.UserFrom(r.Context())
	if !ok {
		return false
	}
	for _, x := range EditRoles {
		if u.Role == x {
			return true
		}
	}
	return false
}

func actor(r *http.Request) *int64 {
	if u, ok := auth.UserFrom(r.Context()); ok {
		id := u.ID
		return &id
	}
	return nil
}

func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	var runID int64
	if v := r.URL.Query().Get("run"); v != "" {
		runID, _ = strconv.ParseInt(v, 10, 64)
	}
	h.render(w, r, http.StatusOK, runID, flash[r.URL.Query().Get("ok")], "")
}

// BuildVM merakit view-model halaman /isu (diekspor untuk test).
func BuildVM(ctx context.Context, h *server.Server, runID int64, edit bool) (views.IsuPageVM, error) {
	vm := views.IsuPageVM{CanEdit: edit}
	if h.DB == nil {
		return vm, errors.New("db belum dikonfigurasi")
	}
	runs, err := isu.Runs(ctx, h.DB)
	if err != nil {
		return vm, err
	}
	var sel *isu.RunInfo
	for i := range runs {
		if runs[i].ID == runID {
			sel = &runs[i]
		}
	}
	if sel == nil && runID == 0 && len(runs) > 0 {
		sel = &runs[0] // Runs: aktif dulu, lalu terbaru
	}
	for _, ri := range runs {
		vm.Runs = append(vm.Runs, views.IsuRunVM{ID: ri.ID, Label: runLabel(ri), Selected: sel != nil && sel.ID == ri.ID})
	}
	if sel == nil {
		return vm, nil
	}
	vm.Run = &views.IsuRunMetaVM{
		ID: sel.ID, Scope: scopeLabel(*sel), Status: sel.Status, Seed: strconv.FormatInt(sel.Seed, 10),
		SampleN: web.FormatPenuh(int64(sel.SampleN)), Topics: web.FormatPenuh(int64(sel.Topics)),
		Assigned: web.FormatPenuh(int64(sel.Assigned)), Model: sel.ModelID, Method: sel.Method,
		Created: web.FormatTanggalBadge(sel.CreatedAt),
	}
	rows, err := isu.Issues(ctx, h.DB, sel.ID, false)
	if err != nil {
		return vm, err
	}
	for _, it := range rows {
		ts := make([]string, len(it.Topics))
		for i, t := range it.Topics {
			ts[i] = strconv.Itoa(t)
		}
		kw := it.Keywords
		if len(kw) > 8 {
			kw = kw[:8]
		}
		vm.Issues = append(vm.Issues, views.IsuRowVM{ID: it.ID, Judul: it.Judul, Keywords: kw,
			Posts: web.FormatPenuh(int64(it.Posts)), Topics: strings.Join(ts, ", "), Hidden: it.Hidden})
	}
	hist, err := isu.History(ctx, h.DB, sel.ID, 30)
	if err != nil {
		return vm, err
	}
	for _, a := range hist {
		vm.History = append(vm.History, views.IsuHistVM{When: web.FormatTanggalBadge(a.At) + " " + a.At.In(web.WIB).Format("15.04"),
			User: a.User, Text: HistoryText(a)})
	}
	return vm, nil
}

func (h *handler) render(w http.ResponseWriter, r *http.Request, code int, runID int64, ok, errMsg string) {
	vm, err := BuildVM(r.Context(), h.s, runID, canEdit(r))
	if err != nil {
		h.s.Log.Error("halaman isu", "err", err)
		errMsg = "Gagal memuat data isu."
		code = http.StatusInternalServerError
	}
	vm.Flash, vm.Error = ok, errMsg
	p := h.s.Page(r, "Isu", "Klaster isu dari BERTopic: kurasi nama, sembunyikan, gabungkan", "isu")
	vm.CSRF = p.CSRF
	h.s.RenderStatus(w, r, code, views.IsuPage(p, vm))
}

func runLabel(ri isu.RunInfo) string {
	scope := "global"
	if ri.SurveyID != nil {
		scope = "survei " + strconv.FormatInt(*ri.SurveyID, 10)
	}
	return fmt.Sprintf("Run %d · %s · %s", ri.ID, scope, ri.Status)
}

func scopeLabel(ri isu.RunInfo) string {
	if ri.SurveyID == nil {
		return "Global (halaman Pencarian)"
	}
	s := "Survei " + strconv.FormatInt(*ri.SurveyID, 10)
	if ri.Survey != "" {
		s += ": " + ri.Survey
	}
	return s
}

// HistoryText kalimat riwayat kurasi dari satu baris audit_log.
func HistoryText(a isu.AuditRow) string {
	str := func(k string) string {
		if v, ok := a.Detail[k].(string); ok {
			return v
		}
		return ""
	}
	switch a.Action {
	case isu.ActRename:
		return fmt.Sprintf("mengubah nama “%s” → “%s”", str("lama"), str("baru"))
	case isu.ActHide:
		return fmt.Sprintf("menyembunyikan “%s”", str("judul"))
	case isu.ActShow:
		return fmt.Sprintf("menampilkan “%s”", str("judul"))
	case isu.ActMerge:
		var asal []string
		if xs, ok := a.Detail["judul_dari"].([]any); ok {
			for _, x := range xs {
				if s, ok := x.(string); ok {
					asal = append(asal, "“"+s+"”")
				}
			}
		}
		return fmt.Sprintf("menggabungkan %s ke “%s”", strings.Join(asal, ", "), str("judul_ke"))
	case "isu.fit_impor":
		return fmt.Sprintf("mengimpor hasil BERTopic (%v topik, sampel %v, seed %v)", a.Detail["topik"], a.Detail["sampel"], a.Detail["seed"])
	case "isu.run_aktif":
		return "menjadikan run ini aktif"
	}
	return a.Action
}

func formRun(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PostFormValue("run"), 10, 64)
	return id
}

// done PRG: redirect ke /isu?run=N&ok=kode, atau render ulang dengan pesan galat.
func (h *handler) done(w http.ResponseWriter, r *http.Request, runID int64, ok string, err error) {
	if err == nil {
		q := url.Values{}
		if runID > 0 {
			q.Set("run", strconv.FormatInt(runID, 10))
		}
		q.Set("ok", ok)
		http.Redirect(w, r, "/isu?"+q.Encode(), http.StatusSeeOther)
		return
	}
	switch {
	case errors.Is(err, isu.ErrNotFound):
		h.render(w, r, http.StatusNotFound, runID, "", "Isu atau run tidak ditemukan.")
	case errors.Is(err, isu.ErrInvalid):
		h.render(w, r, http.StatusBadRequest, runID, "", userMsg(err))
	default:
		h.s.Log.Error("kurasi isu", "err", err)
		h.render(w, r, http.StatusInternalServerError, runID, "", "Gagal menyimpan perubahan.")
	}
}

// userMsg bagian pesan setelah prefiks ErrInvalid ("permintaan kurasi tidak valid: …").
func userMsg(err error) string {
	m := err.Error()
	if i := strings.Index(m, ": "); i >= 0 && strings.HasPrefix(m, isu.ErrInvalid.Error()) {
		m = m[i+2:]
	}
	if m == "" {
		return "Permintaan tidak valid."
	}
	return strings.ToUpper(m[:1]) + m[1:] + "."
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func (h *handler) rename(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		h.done(w, r, formRun(r), "", isu.ErrNotFound)
		return
	}
	err := isu.Rename(r.Context(), h.s.DB, actor(r), id, r.PostFormValue("judul"))
	h.done(w, r, formRun(r), "nama", err)
}

func (h *handler) hide(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		h.done(w, r, formRun(r), "", isu.ErrNotFound)
		return
	}
	hidden := r.PostFormValue("hidden") != "0"
	err := isu.SetHidden(r.Context(), h.s.DB, actor(r), id, hidden)
	code := "tampil"
	if hidden {
		code = "sembunyi"
	}
	h.done(w, r, formRun(r), code, err)
}

func (h *handler) merge(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.done(w, r, 0, "", fmt.Errorf("%w: formulir tidak terbaca", isu.ErrInvalid))
		return
	}
	into, err := strconv.ParseInt(r.PostForm.Get("ke"), 10, 64)
	if err != nil || into <= 0 {
		h.done(w, r, formRun(r), "", fmt.Errorf("%w: pilih isu tujuan", isu.ErrInvalid))
		return
	}
	var src []int64
	for _, v := range r.PostForm["dari"] {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			h.done(w, r, formRun(r), "", fmt.Errorf("%w: pilihan isu tidak valid", isu.ErrInvalid))
			return
		}
		src = append(src, id)
	}
	err = isu.Merge(r.Context(), h.s.DB, actor(r), into, src)
	h.done(w, r, formRun(r), "gabung", err)
}

func (h *handler) activate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		h.done(w, r, 0, "", isu.ErrNotFound)
		return
	}
	err := isu.Activate(r.Context(), h.s.DB, actor(r), id)
	h.done(w, r, id, "aktif", err)
}

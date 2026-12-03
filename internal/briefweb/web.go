// Package briefweb provides the authenticated brief and evidence pages.
package briefweb

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/brief"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/retention"
	"github.com/opini-riset/opini/internal/server"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type option struct {
	ID    int64
	Label string
}
type handler struct{ s *server.Server }

func init() { server.Extras = append(server.Extras, Register) }
func Register(s *server.Server) {
	h := handler{s}
	m := s.Mux()
	m.Handle("GET /brief", s.ProtectedFunc(h.show))
	for path, f := range map[string]http.HandlerFunc{"GET /brief/{id}": h.show, "GET /brief/{id}/bukti/{seq}": h.proof, "GET /brief/{id}/export/{format}": h.export} {
		m.Handle(path, s.Protected(s.Auth.RequireRole("admin", "peneliti")(f)))
	}
	for path, f := range map[string]http.HandlerFunc{"POST /brief": h.create, "POST /brief/{id}/review": h.review} {
		m.Handle(path, s.Auth.RequireLogin(s.Auth.RequireRole("admin", "peneliti")(s.Auth.CSRF(f))))
	}
}
func value(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }
func (h handler) options(ctx context.Context, sql string) ([]option, error) {
	rows, e := h.s.DB.Query(ctx, sql)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[option])
}
func (h handler) show(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	if u == nil || (u.Role != "admin" && u.Role != "peneliti") {
		h.s.Render(w, r, restricted(h.s.Page(r, "Brief", "", "brief")))
		return
	}
	list, e := h.options(r.Context(), "SELECT id,concat('Brief ',id,' · ',status) FROM briefs ORDER BY id DESC LIMIT 100")
	if e != nil {
		http.Error(w, "Gagal memuat brief", http.StatusInternalServerError)
		return
	}
	snaps, e := h.options(r.Context(), "SELECT id,concat('Snapshot ',id,' · ',post_count,' post') FROM snapshots WHERE filter_spec ? 'format' ORDER BY id DESC LIMIT 100")
	if e != nil {
		http.Error(w, "Gagal memuat snapshot", http.StatusInternalServerError)
		return
	}
	docs, e := h.options(r.Context(), "SELECT id,judul FROM policy_docs WHERE url IS NOT NULL ORDER BY id DESC LIMIT 100")
	if e != nil {
		http.Error(w, "Gagal memuat dokumen", http.StatusInternalServerError)
		return
	}
	var d *brief.Document
	if r.PathValue("id") != "" {
		doc, e := brief.Load(r.Context(), h.s.DB, value(r.PathValue("id")))
		if e != nil {
			http.NotFound(w, r)
			return
		}
		d = &doc
	}
	for i := range docs {
		docs[i].Label = pseudo.Mask(docs[i].Label)
	}
	h.s.Render(w, r, page(h.s.Page(r, "Brief", "Ringkasan temuan", "brief"), list, snaps, docs, d, u != nil && (u.Role == "admin" || u.Role == "peneliti")))
}
func (h handler) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 12000)
	if e := r.ParseForm(); e != nil {
		http.Error(w, "Formulir tidak sah", http.StatusBadRequest)
		return
	}
	var opts []string
	for _, s := range strings.Split(r.FormValue("options"), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			opts = append(opts, s)
		}
	}
	id, e := brief.Create(r.Context(), h.s.DB, value(r.FormValue("snapshot")), value(r.FormValue("doc")), opts, h.s.Cfg.LLMModel, jobs.EnqueueBrief(h.s.DB))
	if e != nil {
		http.Error(w, e.Error(), http.StatusUnprocessableEntity)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/brief/%d", id), http.StatusSeeOther)
}
func (h handler) review(w http.ResponseWriter, r *http.Request) {
	id := value(r.PathValue("id"))
	u, _ := auth.UserFrom(r.Context())
	if u == nil {
		http.Error(w, "Login diperlukan", http.StatusUnauthorized)
		return
	}
	e := brief.Review(r.Context(), h.s.DB, id, u.ID, r.FormValue("final") == "1")
	if e != nil {
		http.Error(w, e.Error(), http.StatusUnprocessableEntity)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/brief/%d", id), http.StatusSeeOther)
}
func (h handler) proof(w http.ResponseWriter, r *http.Request) {
	d, e := brief.Load(r.Context(), h.s.DB, value(r.PathValue("id")))
	if e != nil {
		http.NotFound(w, r)
		return
	}
	n := value(r.PathValue("seq"))
	for _, l := range d.Lines {
		if int64(l.Seq) != n {
			continue
		}
		text, url := "", ""
		if l.Tag == "p" {
			rows, e := brief.Evidence(r.Context(), h.s.DB, d.Snapshot, map[string]bool{l.Ref: true})
			if e != nil {
				http.Error(w, "Gagal memverifikasi snapshot", http.StatusInternalServerError)
				return
			}
			if row, ok := rows[l.Ref]; ok {
				text = row.Text
				url = row.PublicURL
			} else {
				l.Claim = "Bukti ditarik dari sumber."
				l.Quote = ""
			}
		}
		if l.Tag == "d" {
			url = l.Detail
		}
		h.s.Render(w, r, evidence(h.s.Page(r, "Bukti brief", "", "brief"), d, l, text, url))
		return
	}
	http.NotFound(w, r)
}
func (h handler) export(w http.ResponseWriter, r *http.Request) {
	if err := retention.WithLedgerLock(r.Context(), h.s.DB, func() error { h.serveExport(w, r); return nil }); err != nil {
		http.Error(w, "Gagal mengunci ekspor", http.StatusServiceUnavailable)
	}
}
func (h handler) serveExport(w http.ResponseWriter, r *http.Request) {
	d, e := brief.Load(r.Context(), h.s.DB, value(r.PathValue("id")))
	if e != nil {
		http.NotFound(w, r)
		return
	}
	format := r.PathValue("format")
	if format != "pdf" && format != "docx" {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	b, e := brief.Export(ctx, d, format, filepath.Join(h.s.Cfg.DataDir, "tmp"))
	if e != nil {
		if errors.Is(e, context.DeadlineExceeded) {
			http.Error(w, "Waktu ekspor habis", http.StatusServiceUnavailable)
		} else {
			http.Error(w, e.Error(), http.StatusUnprocessableEntity)
		}
		return
	}
	mime := "application/pdf"
	if format == "docx" {
		mime = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=brief-%d.%s", d.ID, format))
	_, _ = w.Write(b)
}

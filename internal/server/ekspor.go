package server

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/collect/external"
	"github.com/opini-riset/opini/internal/ekspor"
	"github.com/opini-riset/opini/internal/retention"
	"github.com/opini-riset/opini/internal/web/views"
)

func (s *Server) exportPage(w http.ResponseWriter, r *http.Request) {
	page := s.Page(r, "Ekspor", "Paket data penelitian per snapshot", "ekspor")
	list := []views.ExportSnapshot{}
	var next int64
	if s.DB != nil && (page.User.Role == "admin" || page.User.Role == "peneliti") {
		before, _ := strconv.ParseInt(r.URL.Query().Get("sebelum"), 10, 64)
		rows, err := s.DB.Query(r.Context(), `SELECT sn.id,sv.title,sn.post_count,sn.codebook_versi FROM snapshots sn JOIN surveys sv ON sv.id=sn.survey_id
 WHERE sn.filter_spec->>'format'='opini/snapshot/v1' AND ($1::bigint<=0 OR sn.id<$1) ORDER BY sn.id DESC LIMIT 26`, before)
		if err != nil {
			http.Error(w, "Daftar snapshot belum dapat dibaca.", 500)
			return
		}
		defer rows.Close()
		for rows.Next() {
			if len(list) == 25 {
				next = list[24].ID
				break
			}
			var item views.ExportSnapshot
			if err := rows.Scan(&item.ID, &item.Title, &item.Count, &item.Codebook); err != nil {
				http.Error(w, "Gagal membaca snapshot.", 500)
				return
			}
			list = append(list, item)
		}
		if err := rows.Err(); err != nil {
			http.Error(w, "Gagal membaca daftar snapshot.", 500)
			return
		}
	}
	s.Render(w, r, views.Ekspor(page, list, next))
}
func (s *Server) exportBundle(w http.ResponseWriter, r *http.Request) {
	if err := retention.WithLedgerLock(r.Context(), s.DB, func() error { s.serveBundle(w, r); return nil }); err != nil {
		http.Error(w, "Gagal mengunci ekspor", http.StatusServiceUnavailable)
	}
}
func (s *Server) serveBundle(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	path, cleanup, err := ekspor.Bundle(r.Context(), s.DB, id, s.Cfg.TmpDir, filepath.Join(external.WorkersDir(), "readstat", "export.py"))
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("buat paket ekspor", "snapshot", id, "err", err)
		http.Error(w, "Paket gagal dibuat. Periksa status worker konversi pada log lokal.", 500)
		return
	}
	defer cleanup()
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="opini-snapshot-%d.zip"`, id))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/retention"
	"github.com/opini-riset/opini/internal/web/views"
)

func (s *Server) registerRetention() {
	s.mux.Handle("GET /pengaturan", s.ProtectedFunc(s.retentionSettings))
	admin := func(h http.HandlerFunc) http.Handler { return s.Protected(s.Auth.RequireRole("admin")(h)) }
	s.mux.Handle("POST /pengaturan/retensi", admin(s.retentionDate))
	s.mux.Handle("POST /pengaturan/musnahkan", admin(s.shredKey))
	s.mux.Handle("GET /arsip/{id}", s.Protected(s.Auth.RequireRole("admin", "peneliti")(http.HandlerFunc(s.localArchive))))
}
func (s *Server) retentionSettings(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	page := s.Page(r, "Pengaturan", "Retensi dan kunci scope", "pengaturan")
	var items []views.RetentionSurvey
	if u != nil && u.Role == "admin" {
		rows, err := s.DB.Query(r.Context(), "SELECT id,title,coalesce(retention_until::text,''),retention_processed_at IS NOT NULL FROM surveys ORDER BY id DESC")
		if err != nil {
			http.Error(w, "Gagal memuat survei", 500)
			return
		}
		items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[views.RetentionSurvey])
		if err != nil {
			http.Error(w, "Gagal memuat survei", 500)
			return
		}
	}
	s.Render(w, r, views.RetentionSettings(page, items, u != nil && u.Role == "admin"))
}
func (s *Server) retentionDate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.FormValue("survey"), 10, 64)
	date := r.FormValue("date")
	if _, e := time.Parse("2006-01-02", date); err != nil || e != nil || id < 1 {
		http.Error(w, "Tanggal atau survei tidak sah", 400)
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		http.Error(w, "Basis data tidak tersedia", 500)
		return
	}
	defer tx.Rollback(r.Context())
	n, err := tx.Exec(r.Context(), "UPDATE surveys SET retention_until=$2::date WHERE id=$1 AND retention_processed_at IS NULL", id, date)
	if err != nil || n.RowsAffected() != 1 {
		http.Error(w, "Survei tidak tersedia untuk perubahan", http.StatusConflict)
		return
	}
	u, _ := auth.UserFrom(r.Context())
	_, err = tx.Exec(r.Context(), "INSERT INTO audit_log(user_id,action,target,detail) VALUES($1,'retention.date',$2,jsonb_build_object('until',$3::text))", u.ID, fmt.Sprint(id), date)
	if err != nil || tx.Commit(r.Context()) != nil {
		http.Error(w, "Gagal mencatat perubahan", 500)
		return
	}
	http.Redirect(w, r, "/pengaturan", http.StatusSeeOther)
}
func (s *Server) shredKey(w http.ResponseWriter, r *http.Request) {
	scope := r.FormValue("scope")
	if scope == "" || scope != r.FormValue("confirm") || r.FormValue("ack") != "yes" {
		http.Error(w, "Ulangi scope dan konfirmasikan pemusnahan", http.StatusUnprocessableEntity)
		return
	}
	if err := retention.Shred(r.Context(), s.DB, s.Cfg.DataDir, scope); err != nil {
		http.Error(w, "Scope tidak tersedia atau pemusnahan gagal", http.StatusUnprocessableEntity)
		return
	}
	if err := retention.Drain(r.Context(), s.DB, s.Cfg.DataDir); err != nil {
		http.Error(w, "Kunci dimusnahkan. Penghapusan salinan terkelola akan diulang oleh worker.", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/pengaturan", http.StatusSeeOther)
}
func (s *Server) localArchive(w http.ResponseWriter, r *http.Request) {
	pk, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || pk <= 0 {
		http.NotFound(w, r)
		return
	}
	data, err := retention.Archive(r.Context(), s.DB, s.Cfg.DataDir, pk)
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Arsip tidak tersedia", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/warc")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=post-%d.warc", pk))
	w.Write(data)
}

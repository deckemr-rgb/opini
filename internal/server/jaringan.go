package server

import (
	"encoding/json"
	"fmt"
	"github.com/opini-riset/opini/internal/jaringan"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/retention"
	"github.com/opini-riset/opini/internal/web/views"
	"net/http"
	"strconv"
)

// Two simultaneous builds keep the bounded working graphs within a laptop memory budget.
var networkBuildSlots = make(chan struct{}, 2)

func (s *Server) networkPage(w http.ResponseWriter, r *http.Request) {
	p := s.Page(r, "Jaringan", "Interaksi dan koordinasi dalam survei", "jaringan")
	var list []views.NetworkSurvey
	var g jaringan.Graph
	w.Header().Set("Cache-Control", "no-store")
	if p.User.Role != "admin" && p.User.Role != "peneliti" {
		s.Render(w, r, views.Jaringan(p, list, 0, "", "", g))
		return
	}
	id, _ := strconv.ParseInt(r.URL.Query().Get("survei"), 10, 64)
	filter := r.URL.Query().Get("filter")
	if filter != "" && filter != "tanpa-sinyal" && filter != "tanpa-teratas" {
		http.Error(w, "Pilihan perbandingan tidak dikenal.", http.StatusBadRequest)
		return
	}
	if s.DB != nil {
		rows, err := s.DB.Query(r.Context(), "SELECT id,title FROM (SELECT id,title FROM surveys ORDER BY id DESC LIMIT 100) s UNION SELECT id,title FROM surveys WHERE id=$1 ORDER BY id DESC", id)
		if err != nil {
			http.Error(w, "Daftar survei gagal dibaca.", http.StatusInternalServerError)
			return
		}
		found := false
		for rows.Next() {
			var item views.NetworkSurvey
			if err = rows.Scan(&item.ID, &item.Title); err != nil {
				break
			}
			item.Title = pseudo.Mask(item.Title)
			list = append(list, item)
			found = found || id == item.ID
		}
		rows.Close()
		if err != nil || rows.Err() != nil {
			http.Error(w, "Gagal membaca survei.", http.StatusInternalServerError)
			return
		}
		if id > 0 {
			if !found {
				http.NotFound(w, r)
				return
			}
			secret, err := s.Cfg.Secret("OPINI_INSTANCE_KEY")
			if err != nil {
				http.Error(w, "Kunci analisis belum tersedia.", http.StatusServiceUnavailable)
				return
			}
			keys, err := pseudo.NewKeys(secret)
			if err != nil {
				http.Error(w, "Kunci analisis tidak valid.", http.StatusServiceUnavailable)
				return
			}
			select {
			case networkBuildSlots <- struct{}{}:
			case <-r.Context().Done():
				return
			}
			defer func() { <-networkBuildSlots }()
			g, err = jaringan.Load(r.Context(), s.DB, id, keys, filter)
			if err != nil {
				http.Error(w, "Analisis jaringan gagal.", http.StatusInternalServerError)
				return
			}
		}
	}
	if r.URL.Path == "/jaringan.gexf" {
		if id <= 0 {
			http.Error(w, "Pilih survei.", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=jaringan-%d.gexf", id))
		if err := jaringan.GEXF(w, g); err != nil {
			s.Log.Warn("tulis GEXF", "err", err)
		}
		return
	}
	raw, _ := json.Marshal(g)
	s.Render(w, r, views.Jaringan(p, list, id, filter, string(raw), g))
}

// Keep the downloadable pseudonymized projection consistent with the withdrawal ledger.
func (s *Server) networkDownload(w http.ResponseWriter, r *http.Request) {
	if s.DB == nil {
		http.Error(w, "Basis data belum tersedia.", http.StatusServiceUnavailable)
		return
	}
	if err := retention.WithLedgerLock(r.Context(), s.DB, func() error { s.networkPage(w, r); return nil }); err != nil {
		http.Error(w, "Unduhan belum tersedia.", http.StatusServiceUnavailable)
	}
}

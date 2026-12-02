package server

import (
	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/web/views"
	"net/http"
	"strconv"
)

func (s *Server) listSurveys(w http.ResponseWriter, r *http.Request) {
	var cursor int64
	if raw := r.URL.Query().Get("sebelum"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 1 {
			s.renderError(w, r, 400, "Batas halaman tidak valid.")
			return
		}
		cursor = v
	}
	rows, err := s.DB.Query(r.Context(), `SELECT id,title,status FROM surveys WHERE ($1::bigint=0 OR id<$1) ORDER BY id DESC LIMIT 51`, cursor)
	if err != nil {
		s.renderError(w, r, 500, "Daftar survei gagal dimuat.")
		return
	}
	links, err := pgx.CollectRows(rows, pgx.RowToStructByPos[views.SurveyLink])
	if err != nil {
		s.renderError(w, r, 500, "Daftar survei gagal dimuat.")
		return
	}
	var next int64
	if len(links) > 50 {
		links = links[:50]
		next = links[49].ID
	}
	s.Render(w, r, views.SurveyDirectory(s.Page(r, "Survei", "Kumpulan data dan snapshot riset", "survei"), links, next))
}

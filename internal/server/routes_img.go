package server

import (
	"github.com/opini-riset/opini/internal/imgproxy"
	"github.com/opini-riset/opini/internal/netsafe"
)

// Proksi thumbnail GET /img/{hash} (wajib login, hanya kunci sha256; PROMPT §5.4C pipeline gambar).
func init() {
	Extras = append(Extras, func(s *Server) {
		if s.DB == nil {
			return
		}
		svc := &imgproxy.Service{
			DB:         s.DB,
			Dir:        s.Cfg.ThumbsDir,
			Client:     netsafe.NewClient(netsafe.Options{}),
			QuotaBytes: s.Cfg.ThumbQuotaBytes,
			Log:        s.Log,
		}
		if svc.Dir == "" {
			s.Log.Warn("ThumbsDir kosong; proksi /img tidak dipasang")
			return
		}
		s.Mux().Handle("GET /img/{hash}", s.Auth.RequireLogin(svc))
	})
}

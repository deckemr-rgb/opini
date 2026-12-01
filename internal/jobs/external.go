package jobs

import (
	"log/slog"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/external"
)

// registerExternal mendaftarkan worker eksternal M2 (x, tiktok, instagram, facebook, threads, playstore) yang
// terpasang di disk (program + skrip ada). Spec bawaan dapat diganti lewat %OPINI_DATA%\config\workers.json.
// Worker yang belum terpasang tidak didaftarkan → run kanalnya gagal 'belum_tersedia' dengan pesan jelas.
// Pool akun dipasang per eksekusi di Deps.collectorFor (butuh DB + kunci instans).
func registerExternal(log *slog.Logger) {
	specs, err := external.LoadSpecs(external.ConfigPath())
	if err != nil {
		log.Warn("spec worker eksternal tidak terbaca, pakai bawaan", "err", err)
		specs = external.DefaultSpecs()
	}
	for _, s := range specs {
		if !s.Installed() {
			continue
		}
		c, err := external.New(s, nil, log)
		if err != nil {
			log.Warn("spec worker eksternal tidak valid", "worker", s.Name, "err", err)
			continue
		}
		collect.Register(c)
	}
}

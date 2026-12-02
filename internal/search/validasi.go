package search

import (
	"context"

	"github.com/opini-riset/opini/internal/analysis/validasi"
	"github.com/opini-riset/opini/internal/web/views"
)

// validasiVM panel "Sentimen terkoreksi" halaman hasil: gerbang + ACC + CI bootstrap per penulis.
// Tanpa anotasi cukup satu kueri EXISTS. Galat tidak pernah ditampilkan sebagai "belum divalidasi"
// yang menyesatkan: badge menyebut bahwa status gagal dihitung.
func (l *Live) validasiVM(ctx context.Context, k Lingkup) views.ValidasiVM {
	r, err := validasi.Hitung(ctx, l.DB, validasi.Scope{SessionID: k.SID, SurveyID: k.SurveyID}, validasi.Opsi{})
	if err != nil {
		l.Log.Error("halaman hasil: validasi", "err", err)
		return views.ValidasiVM{Status: "belum", Label: "Status validasi gagal dihitung",
			Reasons: []string{"Terjadi galat saat menghitung validasi; lihat log server."}}
	}
	return r.VM()
}

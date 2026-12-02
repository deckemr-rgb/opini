package search

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/opini-riset/opini/internal/isu"
	"github.com/opini-riset/opini/internal/web/views"
)

// Filter kartu menurut klaster isu (M4): klik isu di kartu "Klaster isu" halaman hasil.
const (
	isuFilterCards = 48   // kartu yang dirender
	isuFilterMax   = 5000 // batas post_pk yang dihitung untuk total
)

// handleIsuCards GET /api/search/{id}/isu/{issue} — fragmen kartu sesi yang termasuk isu (run global aktif).
func (l *Live) handleIsuCards(w http.ResponseWriter, r *http.Request) {
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("issue"), 10, 64)
	if err != nil || id <= 0 {
		l.renderErr(w, r, http.StatusBadRequest, "Isu tidak valid.")
		return
	}
	ctx := r.Context()
	label, err := isu.IssueTitle(ctx, l.DB, id)
	if errors.Is(err, isu.ErrNotFound) {
		l.renderErr(w, r, http.StatusNotFound, "Isu tidak ditemukan atau disembunyikan.")
		return
	}
	if err != nil {
		l.Log.Error("filter isu: judul", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat isu.")
		return
	}
	pks, err := isu.SessionIssuePKs(ctx, l.DB, s.ID, id, isuFilterMax)
	if err != nil {
		l.Log.Error("filter isu: post", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat kartu isu.")
		return
	}
	vm := views.IsuFilterVM{SID: s.ID, ID: id, Label: label, Total: len(pks)}
	show := pks
	if len(show) > isuFilterCards {
		show = show[:isuFilterCards]
	}
	v := l.viewer(r, s.ID, s.terms())
	if vm.Cards, _, err = CardsByPK(ctx, l.DB, v, show); err != nil {
		l.Log.Error("filter isu: kartu", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat kartu isu.")
		return
	}
	l.S.Render(w, r, views.HasilIsuCards(vm))
}

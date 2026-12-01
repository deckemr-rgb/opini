package search

// Dashboard entitas + peta provinsi aktif (M3) untuk dua lingkup: sesi pencarian dan survei.
//
//   - Peta: hitungan post per provinsi dari post_regions (geo M1; kab/kota digulung ke provinsi).
//     Halaman hasil memakai stats.regions (ikut SSE); dasbor survei menghitung langsung.
//   - Klik provinsi → GET <api>/wilayah?prov=XX: panel kartu post yang menyebut provinsi itu + kartu
//     entitas terfilter provinsi (hx-swap-oob).
//   - Entitas: antarmuka EntitasSumber. Implementasi DB membaca tabel `entities` (diisi job NER);
//     sebelum NER terpasang/berjalan hasilnya state kosong "belum tersedia", bukan galat.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/web/views"
)

// Lingkup himpunan post yang dianalisis: sesi pencarian (SID) ATAU survei (SurveyID > 0).
type Lingkup struct {
	SID      string
	SurveyID int64
}

// postsCTE CTE `sp(post_pk)` lingkup dengan parameter $1 (uuid sesi atau id survei).
func (k Lingkup) postsCTE() (string, any) {
	if k.SurveyID > 0 {
		return `sp AS (SELECT post_pk FROM survey_posts WHERE survey_id = $1::bigint AND inclusion_status <> 'dikecualikan')`, k.SurveyID
	}
	return sessionPosts, k.SID
}

// api basis rute API lingkup.
func (k Lingkup) api() string {
	if k.SurveyID > 0 {
		return "/api/survei/" + strconv.FormatInt(k.SurveyID, 10)
	}
	return "/api/search/" + k.SID
}

// page URL halaman lingkup (fallback tautan peta tanpa JS).
func (k Lingkup) page() string {
	if k.SurveyID > 0 {
		return "/survei/" + strconv.FormatInt(k.SurveyID, 10)
	}
	return "/pencarian/" + k.SID
}

// scope scope_id author_hash (ADR-001) lingkup.
func (k Lingkup) scope() string {
	if k.SurveyID > 0 {
		return "survey:" + strconv.FormatInt(k.SurveyID, 10)
	}
	return scopeOf(k.SID)
}

var reProv = regexp.MustCompile(`^\d{2}$`)

// provParam kode provinsi valid dari query ?prov= ("" bila kosong/tidak dikenal).
func provParam(r *http.Request) string {
	p := r.URL.Query().Get("prov")
	if !reProv.MatchString(p) {
		return ""
	}
	if _, ok := views.ProvNama(p); !ok {
		return ""
	}
	return p
}

// ---- Entitas ----

// EntitasItem satu entitas teragregasi: nama tampilan & jumlah post berbeda yang menyebutnya.
type EntitasItem struct {
	Nama string
	N    int
}

// EntitasTop entitas teratas per kelompok tipe.
type EntitasTop struct {
	// Tersedia false → kartu menampilkan state kosong "Belum tersedia" dengan Alasan.
	Tersedia bool
	Alasan   string
	// Terpasang true bila infrastruktur NER ada (tabel entity_runs); dipakai untuk polling berkala.
	Terpasang bool
	// Cakupan pecahan post lingkup yang sudah diproses NER (0 bila tidak diketahui).
	Cakupan       float64
	PER, ORG, LOC []EntitasItem
}

// EntitasSumber penyedia agregasi entitas. Implementasi bawaan EntitasDB; test memakai data tiruan.
type EntitasSumber interface {
	TopEntitas(ctx context.Context, k Lingkup, prov string, n int) (EntitasTop, error)
}

// Alasan state kosong.
const (
	AlasanNERBelumAda = "NER belum terpasang di instans ini; entitas muncul setelah pengayaan GPU (M3)."
	AlasanMenungguNER = "Menunggu NER: post lingkup ini belum dianalisis."
)

// EntitasDB agregasi dari tabel `entities` (00001) + `entity_runs` (penanda NER, migrasi 00009) yang ditulis
// job `ner` (internal/jobs/ner.go): hanya baris versi model NER kini (nlp.NERModelVersion), sama dengan
// stats sesi (stats_entitas.go), sehingga entitas versi lama tidak terhitung ganda setelah model diganti.
// Tipe label NERGrit/OntoNotes model NER dipetakan ke tiga kelompok:
// PER → Orang; ORG, NOR → Organisasi; GPE, LOC, FAC → Lokasi. Tipe lain diabaikan.
type EntitasDB struct{ DB *pgxpool.Pool }

// entitasKelompok ekspresi SQL tipe → kelompok (NULL = diabaikan).
const entitasKelompok = `CASE WHEN e.type IN ('PER', 'PERSON') THEN 'PER'
  WHEN e.type IN ('ORG', 'NOR') THEN 'ORG'
  WHEN e.type IN ('LOC', 'GPE', 'FAC') THEN 'LOC' END`

// TopEntitas n entitas teratas per kelompok di lingkup k (prov != "" → hanya post yang menyebut
// provinsi itu). Digabung per kunci normal (entities.norm; fallback lower(text)), dihitung per post
// berbeda; nama tampilan = bentuk asli tersering.
func (s EntitasDB) TopEntitas(ctx context.Context, k Lingkup, prov string, n int) (EntitasTop, error) {
	var t EntitasTop
	if s.DB == nil {
		t.Alasan = AlasanNERBelumAda
		return t, nil
	}
	var adaEnt, adaRuns bool
	if err := s.DB.QueryRow(ctx, `SELECT to_regclass('entities') IS NOT NULL, to_regclass('entity_runs') IS NOT NULL`).
		Scan(&adaEnt, &adaRuns); err != nil {
		return t, fmt.Errorf("cek tabel entitas: %w", err)
	}
	t.Terpasang = adaRuns
	if !adaEnt {
		t.Alasan = AlasanNERBelumAda
		return t, nil
	}
	cte, arg := k.postsCTE()
	rows, err := s.DB.Query(ctx, `WITH `+cte+`,
f AS (SELECT sp.post_pk FROM sp WHERE $2 = '' OR EXISTS (
        SELECT 1 FROM post_regions pr WHERE pr.post_pk = sp.post_pk AND left(pr.region_code, 2) = $2)),
e AS (SELECT e.post_pk, `+entitasKelompok+` AS k, COALESCE(NULLIF(e.norm, ''), lower(e.text)) AS norm, e.text
      FROM f JOIN entities e USING (post_pk) WHERE e.model_version = $4),
g AS (SELECT k, norm, mode() WITHIN GROUP (ORDER BY text) AS nama, count(DISTINCT post_pk) AS n
      FROM e WHERE k IS NOT NULL GROUP BY k, norm),
r AS (SELECT k, nama, n, row_number() OVER (PARTITION BY k ORDER BY n DESC, norm) AS rn FROM g)
SELECT k, nama, n::int FROM r WHERE rn <= $3 ORDER BY k, rn`, arg, prov, n, nlp.NERModelVersion)
	if err != nil {
		return t, fmt.Errorf("agregasi entitas: %w", err)
	}
	defer rows.Close()
	ada := false
	for rows.Next() {
		var kel string
		var it EntitasItem
		if err := rows.Scan(&kel, &it.Nama, &it.N); err != nil {
			return t, fmt.Errorf("scan entitas: %w", err)
		}
		ada = true
		switch kel {
		case "PER":
			t.PER = append(t.PER, it)
		case "ORG":
			t.ORG = append(t.ORG, it)
		case "LOC":
			t.LOC = append(t.LOC, it)
		}
	}
	if err := rows.Err(); err != nil {
		return t, fmt.Errorf("baris entitas: %w", err)
	}
	// Cakupan NER (hanya bila penanda entity_runs ada): post lingkup yang punya ≥1 baris entity_runs.
	diproses := ada
	if adaRuns {
		var total, done int
		if err := s.DB.QueryRow(ctx, `WITH `+cte+`
SELECT count(*), count(*) FILTER (WHERE EXISTS (SELECT 1 FROM entity_runs r WHERE r.post_pk = sp.post_pk
  AND r.model_version = $2)) FROM sp`, arg, nlp.NERModelVersion).
			Scan(&total, &done); err != nil {
			return t, fmt.Errorf("cakupan NER: %w", err)
		}
		if total > 0 {
			t.Cakupan = round3(float64(done) / float64(total))
		}
		diproses = diproses || done > 0
	}
	switch {
	case diproses:
		t.Tersedia = true
	case adaRuns:
		t.Alasan = AlasanMenungguNER
	default:
		t.Alasan = AlasanNERBelumAda
	}
	return t, nil
}

// entitasN jumlah entitas per kelompok di kartu.
const entitasN = 5

func itemsVM(in []EntitasItem) []views.EntitasItemVM {
	out := make([]views.EntitasItemVM, 0, len(in))
	for _, x := range in {
		out = append(out, views.EntitasItemVM{Nama: x.Nama, N: x.N})
	}
	return out
}

// entitasVM view-model kartu entitas dari hasil sumber.
func entitasVM(k Lingkup, prov string, t EntitasTop) views.EntitasVM {
	vm := views.EntitasVM{API: k.api(), Prov: prov, Tersedia: t.Tersedia, Alasan: t.Alasan, Cakupan: t.Cakupan}
	if prov != "" {
		vm.ProvNama, _ = views.ProvNama(prov)
	}
	if t.Tersedia {
		vm.Grup = views.EntitasGrup(itemsVM(t.PER), itemsVM(t.ORG), itemsVM(t.LOC))
	}
	// perbarui berkala selama NER terpasang dan belum semua post diproses
	vm.Poll = t.Terpasang && t.Cakupan < 1
	return vm
}

// entitasSumber sumber entitas Live (bawaan: DB).
func (l *Live) entitasSumber() EntitasSumber {
	if l.Entitas != nil {
		return l.Entitas
	}
	return EntitasDB{DB: l.DB}
}

// entitasCard memuat kartu entitas; galat dicatat dan diganti state kosong (halaman tetap tampil).
func (l *Live) entitasCard(ctx context.Context, k Lingkup, prov string) views.EntitasVM {
	t, err := l.entitasSumber().TopEntitas(ctx, k, prov, entitasN)
	if err != nil {
		l.Log.Error("entitas teratas", "lingkup", k.api(), "err", err)
		t = EntitasTop{Alasan: "Gagal memuat entitas; coba muat ulang halaman."}
	}
	return entitasVM(k, prov, t)
}

// ---- Wilayah ----

// wilayahCards maksimum kartu di panel filter provinsi.
const wilayahCards = 24

// hitungWilayah jumlah post berbeda per provinsi + jumlah post terpetakan dan total post lingkup.
func hitungWilayah(ctx context.Context, db *pgxpool.Pool, k Lingkup) (map[string]int, int, int, error) {
	cte, arg := k.postsCTE()
	out := map[string]int{}
	rows, err := db.Query(ctx, `WITH `+cte+`,
r AS (SELECT DISTINCT pr.post_pk, left(pr.region_code, 2) AS prov FROM sp JOIN post_regions pr USING (post_pk))
SELECT prov, count(DISTINCT post_pk)::int FROM r GROUP BY GROUPING SETS ((prov), ())`, arg)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("hitung wilayah: %w", err)
	}
	defer rows.Close()
	mapped := 0
	for rows.Next() {
		var prov *string
		var n int
		if err := rows.Scan(&prov, &n); err != nil {
			return nil, 0, 0, fmt.Errorf("scan wilayah: %w", err)
		}
		if prov == nil {
			mapped = n
		} else {
			out[*prov] = n
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, 0, fmt.Errorf("baris wilayah: %w", err)
	}
	var total int
	if err := db.QueryRow(ctx, `WITH `+cte+` SELECT count(*)::int FROM sp`, arg).Scan(&total); err != nil {
		return nil, 0, 0, fmt.Errorf("total lingkup: %w", err)
	}
	return out, mapped, total, nil
}

// kartuWilayah kartu post lingkup yang menyebut provinsi prov (terbaru dulu) + jumlah totalnya.
func kartuWilayah(ctx context.Context, db *pgxpool.Pool, v Viewer, k Lingkup, prov string, limit int) ([]views.CardVM, int, error) {
	// cardSelect: $1 = scope, $2 = sid teks ("" untuk survei); $3 = prov; $4 = limit; $5 = id survei.
	in := `p.post_pk IN (` + sessionPKs + `)`
	args := []any{k.scope(), k.SID, prov, limit}
	if k.SurveyID > 0 {
		in = `p.post_pk IN (SELECT sv.post_pk FROM survey_posts sv WHERE sv.survey_id = $5::bigint AND sv.inclusion_status <> 'dikecualikan')`
		args = append(args, k.SurveyID)
	}
	rows, err := scanCards(ctx, db, cardSelect+`
WHERE `+in+`
  AND EXISTS (SELECT 1 FROM post_regions pr WHERE pr.post_pk = p.post_pk AND left(pr.region_code, 2) = $3)
ORDER BY p.created_at DESC NULLS LAST, p.post_pk DESC LIMIT $4`, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("kartu wilayah: %w", err)
	}
	cards := make([]views.CardVM, 0, len(rows))
	for _, r := range rows {
		cards = append(cards, v.Card(r))
	}
	cte, arg := k.postsCTE()
	var total int
	if err := db.QueryRow(ctx, `WITH `+cte+`
SELECT count(*)::int FROM sp WHERE EXISTS (
  SELECT 1 FROM post_regions pr WHERE pr.post_pk = sp.post_pk AND left(pr.region_code, 2) = $2)`, arg, prov).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("jumlah kartu wilayah: %w", err)
	}
	return cards, total, nil
}

// wilayahVM panel filter provinsi (+ kartu entitas terfilter untuk oob).
func (l *Live) wilayahVM(ctx context.Context, v Viewer, k Lingkup, prov string) (views.WilayahVM, error) {
	ent := l.entitasCard(ctx, k, prov)
	vm := views.WilayahVM{API: k.api(), Kode: prov, Entitas: &ent}
	if prov == "" {
		return vm, nil
	}
	vm.Nama, _ = views.ProvNama(prov)
	cards, total, err := kartuWilayah(ctx, l.DB, v, k, prov, wilayahCards)
	if err != nil {
		return vm, err
	}
	vm.Cards, vm.Total = cards, total
	return vm, nil
}

// petaVM kartu peta; aktif != "" → panel terfilter ikut dirender (fallback tanpa JS / muat ulang).
func (l *Live) petaVM(ctx context.Context, v Viewer, k Lingkup, counts map[string]int, coverage float64, aktif string) views.PetaVM {
	vm := views.PetaVM{API: k.api(), PageHref: k.page(), Counts: counts, Coverage: coverage, Aktif: aktif}
	if aktif != "" {
		w, err := l.wilayahVM(ctx, v, k, aktif)
		if err != nil {
			l.Log.Error("panel wilayah", "lingkup", k.api(), "err", err)
		}
		w.Entitas = nil // kartu entitas halaman sudah terfilter; tanpa oob di render awal
		vm.Panel = &w
	}
	return vm
}

// handleWilayah GET <api>/wilayah?prov=XX — panel kartu terfilter + oob kartu entitas.
func (l *Live) handleWilayah(w http.ResponseWriter, r *http.Request, k Lingkup, v Viewer) {
	prov := provParam(r)
	if r.URL.Query().Get("prov") != "" && prov == "" {
		l.renderErr(w, r, http.StatusBadRequest, "Kode provinsi tidak dikenal.")
		return
	}
	vm, err := l.wilayahVM(r.Context(), v, k, prov)
	if err != nil {
		l.Log.Error("panel wilayah", "lingkup", k.api(), "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat kartu wilayah.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	l.S.Render(w, r, views.WilayahPanel(vm))
}

// handleEntitas GET <api>/entitas?prov=XX — kartu entitas (polling htmx, outerHTML).
func (l *Live) handleEntitas(w http.ResponseWriter, r *http.Request, k Lingkup) {
	prov := provParam(r)
	if r.URL.Query().Get("prov") != "" && prov == "" {
		l.renderErr(w, r, http.StatusBadRequest, "Kode provinsi tidak dikenal.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	l.S.Render(w, r, views.EntitasCard(l.entitasCard(r.Context(), k, prov)))
}

func (l *Live) handleSearchWilayah(w http.ResponseWriter, r *http.Request) {
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	l.handleWilayah(w, r, Lingkup{SID: s.ID}, l.viewer(r, s.ID, s.terms()))
}

func (l *Live) handleSearchEntitas(w http.ResponseWriter, r *http.Request) {
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	l.handleEntitas(w, r, Lingkup{SID: s.ID})
}

// ---- Survei ----

var errNoSurvey = errors.New("survei tidak ditemukan")

type surveyRow struct {
	ID          int64
	Title       string
	Description string
	Channels    []string
	Since       *time.Time
	Until       *time.Time
}

// survey memuat survei dari path {id}; menulis 404 bila tidak ada.
func (l *Live) survey(w http.ResponseWriter, r *http.Request) (surveyRow, bool) {
	var s surveyRow
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		l.renderErr(w, r, http.StatusNotFound, "Survei tidak ditemukan.")
		return s, false
	}
	err = l.DB.QueryRow(r.Context(), `SELECT id, title, description, channels, since, until FROM surveys WHERE id = $1`, id).
		Scan(&s.ID, &s.Title, &s.Description, &s.Channels, &s.Since, &s.Until)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = errNoSurvey
		}
		if errors.Is(err, errNoSurvey) {
			l.renderErr(w, r, http.StatusNotFound, "Survei tidak ditemukan.")
		} else {
			l.Log.Error("muat survei", "err", err)
			l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat survei.")
		}
		return s, false
	}
	s.Channels = cleanChannels(s.Channels)
	return s, true
}

// surveyViewer Viewer untuk survei: tanpa sesi (tanpa highlight/weak match); peran dari pengguna.
func (l *Live) surveyViewer(r *http.Request) Viewer {
	return l.viewer(r, "", nil)
}

func (l *Live) handleSurveiWilayah(w http.ResponseWriter, r *http.Request) {
	s, ok := l.survey(w, r)
	if !ok {
		return
	}
	l.handleWilayah(w, r, Lingkup{SurveyID: s.ID}, l.surveyViewer(r))
}

func (l *Live) handleSurveiEntitas(w http.ResponseWriter, r *http.Request) {
	s, ok := l.survey(w, r)
	if !ok {
		return
	}
	l.handleEntitas(w, r, Lingkup{SurveyID: s.ID})
}

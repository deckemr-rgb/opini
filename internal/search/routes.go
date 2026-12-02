package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/server"
	"github.com/opini-riset/opini/internal/web/views"
)

func init() {
	server.Extras = append(server.Extras, Register)
}

// Live state fitur pencarian live untuk satu Server: hub SSE, klien River insert-only, kunci instans.
type Live struct {
	S   *server.Server
	DB  *pgxpool.Pool
	Log *slog.Logger
	Hub *Hub

	// Keys kunci instans untuk dekripsi nama penulis (hanya admin). nil → dimuat dari config.
	Keys     *pseudo.Keys
	keysOnce sync.Once

	// Entitas sumber agregasi entitas (kartu "Entitas teratas"); nil → EntitasDB (tabel entities).
	Entitas EntitasSumber

	rcOnce sync.Once
	rc     *river.Client[pgx.Tx]
	rcErr  error
}

var lives sync.Map // *server.Server → *Live

// LiveOf mengembalikan Live yang terpasang pada server (nil bila belum).
func LiveOf(s *server.Server) *Live {
	if v, ok := lives.Load(s); ok {
		return v.(*Live)
	}
	return nil
}

// Register memasang semua rute pencarian live ke server (dipanggil lewat server.Extras).
func Register(s *server.Server) {
	l := &Live{S: s, DB: s.DB, Log: s.Log}
	if s.Cfg != nil {
		// status emosi di stats: model multihead dicari di <models>/onnx/indobertweet-multihead
		SetEmotionModelsDir(s.Cfg.ModelsDir)
	}
	if l.Log == nil {
		l.Log = slog.Default()
	}
	if s.DB != nil {
		l.Hub = NewHub(s.DB, l.Log)
		l.Hub.Start(context.Background())
	}
	lives.Store(s, l)

	m := s.Mux()
	p := func(h http.HandlerFunc) http.Handler { return s.Protected(h) }
	m.Handle("POST /api/search", p(l.handleCreate))
	m.Handle("GET /pencarian/{id}", p(l.handlePage))
	m.Handle("GET /api/search/{id}/stream", p(l.handleStream))
	m.Handle("GET /api/survei/{id}/ai", p(l.opinionSummary))
	m.Handle("POST /api/survei/{id}/ai", p(l.opinionSummary))
	m.Handle("GET /api/survei/{id}/ai/{pk}", p(l.opinionEvidence))
	m.Handle("POST /api/search/{id}/ai", p(l.opinionSummary))
	m.Handle("GET /api/search/{id}/ai-estimasi", p(l.opinionEstimate))
	m.Handle("GET /api/search/{id}/ai", p(l.opinionSummary))
	m.Handle("GET /api/search/{id}/ai/{pk}", p(l.opinionEvidence))
	m.Handle("POST /api/search/{id}/promote", p(l.handlePromote))
	m.Handle("GET /api/search/{id}/export.csv", p(l.handleExport))
	m.Handle("GET /api/search/{id}/list", p(l.handleList))
	m.Handle("GET /api/search/{id}/links", p(l.handleLinks))
	m.Handle("GET /api/search/{id}/timeline", p(l.handleTimeline))
	m.Handle("GET /api/search/{id}/isu/{issue}", p(l.handleIsuCards))
	m.Handle("GET /api/posts", p(l.handlePosts))
	// M3: peta provinsi aktif + entitas teratas (sesi pencarian & dasbor survei)
	m.Handle("GET /api/search/{id}/wilayah", p(l.handleSearchWilayah))
	m.Handle("GET /api/search/{id}/entitas", p(l.handleSearchEntitas))
	m.Handle("POST /survei/{id}/snapshot", s.Auth.RequireLogin(s.Auth.RequireRole("admin", "peneliti")(s.Auth.CSRF(http.HandlerFunc(l.handleFreeze)))))
	m.Handle("GET /survei/{id}", p(l.handleSurvei))
	m.Handle("GET /api/survei/{id}/wilayah", p(l.handleSurveiWilayah))
	m.Handle("GET /api/survei/{id}/entitas", p(l.handleSurveiEntitas))
	registerExplorer(s, p(l.handleExplorer))
}

// registerExplorer memasang GET /explorer. Selama placeholder inti masih mendaftarkan pola yang sama
// (internal/server/handlers.go), pendaftaran ganda akan panic; maka jatuh ke /explorer/ dan dicatat.
func registerExplorer(s *server.Server, h http.Handler) {
	defer func() {
		if rec := recover(); rec != nil {
			s.Log.Warn("rute /explorer sudah dipakai placeholder; Explorer live dipasang di /explorer/ (hapus placeholder di handlers.go)")
			s.Mux().Handle("GET /explorer/{$}", h)
		}
	}()
	s.Mux().Handle("GET /explorer", h)
}

// keys memuat kunci instans sekali (gagal → nil: nama asli tidak didekripsi).
func (l *Live) keys() *pseudo.Keys {
	l.keysOnce.Do(func() {
		if l.Keys != nil || l.S == nil || l.S.Cfg == nil || l.S.Cfg.SecretsDir == "" {
			return
		}
		v, err := l.S.Cfg.Secret("OPINI_INSTANCE_KEY")
		if err != nil {
			l.Log.Warn("kunci instans tidak tersedia; nama penulis ditampilkan sebagai pseudonim", "err", err)
			return
		}
		k, err := pseudo.NewKeys(v)
		if err != nil {
			l.Log.Warn("kunci instans tidak valid", "err", err)
			return
		}
		l.Keys = k
	})
	return l.Keys
}

// river klien River insert-only (tanpa worker) untuk CreateSession.
func (l *Live) river() (*river.Client[pgx.Tx], error) {
	l.rcOnce.Do(func() {
		l.rc, l.rcErr = river.NewClient(riverpgxv5.New(l.DB), &river.Config{Logger: l.Log})
		if l.rcErr != nil {
			l.rcErr = fmt.Errorf("klien river: %w", l.rcErr)
		}
	})
	return l.rc, l.rcErr
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// sessionRow baris search_sessions.
type sessionRow struct {
	ID        string
	Query     string
	Variants  []string
	Channels  []string
	Mode      string
	Status    string
	CreatedAt time.Time
}

var errNoSession = errors.New("sesi pencarian tidak ditemukan")

func loadSession(ctx context.Context, db *pgxpool.Pool, sid string) (sessionRow, error) {
	var s sessionRow
	if !uuidRe.MatchString(sid) {
		return s, errNoSession
	}
	err := db.QueryRow(ctx, `SELECT id::text, query, variants, channels, mode, status, created_at
		FROM search_sessions WHERE id = $1`, sid).Scan(&s.ID, &s.Query, &s.Variants, &s.Channels, &s.Mode, &s.Status, &s.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, errNoSession
	}
	if err != nil {
		return s, fmt.Errorf("muat sesi: %w", err)
	}
	s.Channels = cleanChannels(s.Channels)
	return s, nil
}

// cleanChannels hanya kunci kanal yang dikenal (dipakai di nama event & id elemen).
func cleanChannels(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range in {
		switch c {
		case "news", "youtube", "x", "threads", "tiktok", "instagram", "facebook", "telegram", "kaskus", "playstore":
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

func (s sessionRow) terms() []string {
	t := []string{s.Query}
	for _, v := range s.Variants {
		if strings.TrimSpace(v) != "" {
			t = append(t, v)
		}
	}
	return t
}

// viewer membangun Viewer dari pengguna yang login. Kunci instans hanya dimuat untuk admin; setiap
// permintaan/koneksi yang benar-benar mendekripsi identitas penulis menulis SATU baris audit_log
// (action 'lihat_identitas'), bukan satu per kartu.
func (l *Live) viewer(r *http.Request, sid string, terms []string) Viewer {
	v := Viewer{Role: "coder", SID: sid, Terms: terms, Now: time.Now()}
	u, ok := auth.UserFrom(r.Context())
	if ok {
		v.Role = u.Role
	}
	if !v.canSeeAuthorIdentity() {
		return v
	}
	v.Keys = l.keys()
	if v.Keys == nil {
		return v
	}
	var uid *int64
	if ok && u.ID != 0 {
		id := u.ID
		uid = &id
	}
	path := r.URL.Path
	ctx := context.WithoutCancel(r.Context())
	v.audit = &identityAudit{fn: func() { l.auditIdentity(ctx, uid, path, sid) }}
	return v
}

// auditIdentity mencatat akses ke identitas asli penulis (authors_private) ke audit_log.
func (l *Live) auditIdentity(ctx context.Context, uid *int64, path, sid string) {
	if l.DB == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	detail := map[string]string{"path": path}
	target := path
	if sid != "" {
		detail["sid"] = sid
		target = "session:" + sid
	}
	d, err := json.Marshal(detail)
	if err != nil {
		d = []byte("{}")
	}
	if _, err := l.DB.Exec(ctx, `INSERT INTO audit_log (user_id, action, target, detail) VALUES ($1, 'lihat_identitas', $2, $3)`,
		uid, target, d); err != nil {
		l.Log.Warn("audit lihat_identitas gagal", "err", err)
	}
}

// session memuat sesi dari path {id}; menulis 404 bila tidak ada.
func (l *Live) session(w http.ResponseWriter, r *http.Request) (sessionRow, bool) {
	s, err := loadSession(r.Context(), l.DB, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, errNoSession) {
			l.renderErr(w, r, http.StatusNotFound, "Sesi pencarian tidak ditemukan.")
		} else {
			l.Log.Error("muat sesi gagal", "err", err)
			l.renderErr(w, r, http.StatusInternalServerError, "Gagal memuat sesi pencarian.")
		}
		return s, false
	}
	return s, true
}

func (l *Live) renderErr(w http.ResponseWriter, r *http.Request, code int, msg string) {
	if r.Header.Get("HX-Request") == "true" || strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(msg))
		return
	}
	l.S.RenderStatus(w, r, code, views.ErrorPage(l.S.Page(r, "Galat", "", ""), code, msg))
}

// handleCreate POST /api/search → sesi + run + job → 303 /pencarian/{id} (htmx: HX-Redirect; JSON: 201).
func (l *Live) handleCreate(w http.ResponseWriter, r *http.Request) {
	req, err := ParseCreateForm(r)
	if err != nil {
		l.renderErr(w, r, http.StatusBadRequest, "Permintaan pencarian tidak valid: "+err.Error())
		return
	}
	rc, err := l.river()
	if err != nil {
		l.Log.Error("klien river", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Antrean pekerjaan tidak tersedia.")
		return
	}
	var uid int64
	if u, ok := auth.UserFrom(r.Context()); ok {
		uid = u.ID
	}
	id, err := CreateSession(r.Context(), l.DB, rc, uid, req)
	if err != nil {
		l.Log.Error("buat sesi pencarian gagal", "err", err)
		l.renderErr(w, r, http.StatusInternalServerError, "Gagal memulai pencarian. Coba lagi.")
		return
	}
	loc := "/pencarian/" + id
	switch {
	case r.Header.Get("HX-Request") == "true":
		w.Header().Set("HX-Redirect", loc)
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(r.Header.Get("Content-Type"), "application/json"):
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Location", loc)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"session_id": id})
	default:
		http.Redirect(w, r, loc, http.StatusSeeOther)
	}
}

// handleExport GET /api/search/{id}/export.csv (tanpa handle, url_public, masking — oleh ExportCSV).
func (l *Live) handleExport(w http.ResponseWriter, r *http.Request) {
	if !opinionRole(w, r) {
		return
	}
	s, ok := l.session(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="pencarian-`+s.ID[:8]+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := ExportCSV(r.Context(), l.DB, s.ID, w); err != nil {
		l.Log.Error("ekspor CSV gagal", "sid", s.ID, "err", err)
	}
}

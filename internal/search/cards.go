package search

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/web"
	"github.com/opini-riset/opini/internal/web/views"
)

// MaxTrack jumlah kartu maksimal per carousel (snapshot & DOM).
const MaxTrack = 24

// Viewer konteks penampil: peran menentukan apakah URL asli & nama penulis boleh terlihat.
type Viewer struct {
	Role  string       // admin|peneliti|coder
	Keys  *pseudo.Keys // nil → nama asli tidak bisa didekripsi (pakai pseudonim); hanya diisi untuk admin
	Terms []string     // kata kunci sesi untuk highlight
	SID   string       // sesi (untuk scope author_hash & match_type); "" = lintas sesi
	Now   time.Time

	// audit dipanggil SEKALI per Viewer (= satu permintaan halaman / satu koneksi SSE) saat identitas
	// asli penulis pertama kali berhasil didekripsi. nil → tidak dicatat (mis. test unit).
	audit *identityAudit
}

// identityAudit pencatat audit_log 'lihat_identitas' satu kali per permintaan/koneksi.
type identityAudit struct {
	once sync.Once
	fn   func()
}

func (a *identityAudit) note() {
	if a == nil || a.fn == nil {
		return
	}
	a.once.Do(a.fn)
}

// canSeeSourceURL admin & peneliti boleh melihat source_url (KONSEP-GO §peran); coder hanya url_public.
func (v Viewer) canSeeSourceURL() bool { return v.Role == "admin" || v.Role == "peneliti" }

// canSeeAuthorIdentity hanya admin yang boleh melihat nama/handle asli hasil dekripsi authors_private
// (PROMPT §2.6: "Identitas asli dienkripsi dan hanya bisa dilihat admin").
func (v Viewer) canSeeAuthorIdentity() bool { return v.Role == "admin" }

// cardRow kolom mentah satu post untuk kartu.
type cardRow struct {
	HasArchive  bool
	PK          int64
	Platform    string
	NativeID    string
	SourceURL   string
	URLPublic   string
	Outlet      *string
	Title       *string
	Text        string
	CreatedAt   *time.Time
	ImageHash   *string
	ImgStatus   *string
	DurationS   *int32
	Metrics     []byte
	Collector   string
	Avail       string
	NameEnc     []byte
	HandleEnc   []byte
	AuthorHash  []byte
	AuthorPK    *int64
	Sentiment   *string
	Weak        bool
	FirstSeenAt *time.Time
}

// cardSelect kolom + join bersama. $1 = scope_id ("session:<sid>" atau kosong), $2 = sid sebagai TEXT
// (kosong = tanpa sesi). Filter sesi: kolom uuid dibandingkan dengan NULLIF($2::text, <teks kosong>)::uuid (cast di sisi
// parameter agar indeks collection_runs_session_idx terpakai); kueri lain yang menyambung cardSelect dan
// memakai $2 harus memakai bentuk yang sama (tipe $2 = text) agar tidak terjadi "inconsistent types deduced".
const cardSelect = `
SELECT p.post_pk, p.platform, p.native_id, p.source_url, p.url_public, p.outlet, p.title, p.text, p.created_at,
  p.image_hash, ic.status, p.duration_s, p.metrics, p.collector, p.availability,EXISTS(SELECT 1 FROM archives a WHERE a.post_pk=p.post_pk AND a.file_key IS NOT NULL),
  ap.display_name_enc, ap.handle_enc,
  (SELECT sa.author_hash FROM survey_authors sa WHERE sa.scope_id = $1 AND sa.author_pk = p.author_pk),
  p.author_pk,
  (SELECT l.label FROM labels l WHERE l.post_pk = p.post_pk AND l.task = 'sentiment' ORDER BY l.created_at DESC LIMIT 1),
  COALESCE((SELECT bool_and(ri.match_type = 'weak_match') FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
            WHERE ri.post_pk = p.post_pk AND cr.search_session_id = NULLIF($2::text, '')::uuid), false),
  (SELECT min(ri.first_seen_at) FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
            WHERE ri.post_pk = p.post_pk AND cr.search_session_id = NULLIF($2::text, '')::uuid)
FROM posts p
LEFT JOIN authors_private ap ON ap.author_pk = p.author_pk
LEFT JOIN img_cache ic ON ic.hash = p.image_hash`

func scopeOf(sid string) string {
	if sid == "" {
		return ""
	}
	return "session:" + sid
}

func scanCards(ctx context.Context, db *pgxpool.Pool, sql string, args ...any) ([]cardRow, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query kartu: %w", err)
	}
	defer rows.Close()
	var out []cardRow
	for rows.Next() {
		var c cardRow
		if err := rows.Scan(&c.PK, &c.Platform, &c.NativeID, &c.SourceURL, &c.URLPublic, &c.Outlet, &c.Title, &c.Text,
			&c.CreatedAt, &c.ImageHash, &c.ImgStatus, &c.DurationS, &c.Metrics, &c.Collector, &c.Avail, &c.HasArchive,
			&c.NameEnc, &c.HandleEnc, &c.AuthorHash, &c.AuthorPK, &c.Sentiment, &c.Weak, &c.FirstSeenAt); err != nil {
			return nil, fmt.Errorf("scan kartu: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CardsByPK mengambil kartu untuk daftar post_pk (urutan mengikuti pks).
func CardsByPK(ctx context.Context, db *pgxpool.Pool, v Viewer, pks []int64) ([]views.CardVM, []cardRow, error) {
	if len(pks) == 0 {
		return nil, nil, nil
	}
	rows, err := scanCards(ctx, db, cardSelect+` WHERE p.post_pk = ANY($3)`, scopeOf(v.SID), v.SID, pks)
	if err != nil {
		return nil, nil, err
	}
	byPK := make(map[int64]cardRow, len(rows))
	for _, r := range rows {
		byPK[r.PK] = r
	}
	out := make([]views.CardVM, 0, len(rows))
	ordered := make([]cardRow, 0, len(rows))
	for _, pk := range pks {
		if r, ok := byPK[pk]; ok {
			out = append(out, v.Card(r))
			ordered = append(ordered, r)
		}
	}
	return out, ordered, nil
}

// collectorRank prioritas tampilan kartu berita: portal > gdelt > gnews > lainnya.
const collectorRank = `CASE WHEN p.collector LIKE 'portal%' THEN 0 WHEN p.collector = 'gdelt' THEN 1 WHEN p.collector = 'gnews' THEN 2 ELSE 3 END`

// TopCards kartu teratas satu kanal di sesi (snapshot & render awal), maks limit.
func TopCards(ctx context.Context, db *pgxpool.Pool, v Viewer, channel string, limit int) ([]views.CardVM, []cardRow, error) {
	sql := cardSelect + `
WHERE p.post_pk IN (SELECT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
                    WHERE cr.search_session_id = NULLIF($2::text, '')::uuid)
  AND p.platform = $3
ORDER BY EXISTS (SELECT 1 FROM run_items rk JOIN collection_runs ck ON ck.id = rk.run_id
                WHERE rk.post_pk = p.post_pk AND ck.search_session_id = NULLIF($2::text, '')::uuid
                  AND rk.match_type = 'keyword_match') DESC,
  ` + collectorRank + `, p.created_at DESC NULLS LAST, p.post_pk DESC
LIMIT $4`
	rows, err := scanCards(ctx, db, sql, scopeOf(v.SID), v.SID, channel, limit)
	if err != nil {
		return nil, nil, err
	}
	out := make([]views.CardVM, 0, len(rows))
	for _, r := range rows {
		out = append(out, v.Card(r))
	}
	return out, rows, nil
}

// SessionPKsSince post_pk sesi dengan first_seen_at >= since (rekonsiliasi per koneksi).
func SessionPKsSince(ctx context.Context, db *pgxpool.Pool, sid string, since time.Time, limit int) ([]int64, error) {
	rows, err := db.Query(ctx, `
SELECT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
WHERE cr.search_session_id = $1 AND ri.first_seen_at >= $2
GROUP BY ri.post_pk ORDER BY min(ri.first_seen_at) LIMIT $3`, sid, since, limit)
	if err != nil {
		return nil, fmt.Errorf("rekonsiliasi pk: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			return nil, err
		}
		out = append(out, pk)
	}
	return out, rows.Err()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// normSentiment memetakan label model ke pos|neu|neg; kosong → pending.
func normSentiment(s *string) string {
	switch strings.ToLower(strings.TrimSpace(deref(s))) {
	case "pos", "positif", "positive", "label_2":
		return "pos"
	case "neg", "negatif", "negative", "label_0":
		return "neg"
	case "neu", "netral", "neutral", "label_1":
		return "neu"
	}
	return "pending"
}

func metricsOf(b []byte) map[string]int64 {
	m := map[string]int64{}
	if len(b) > 0 {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// SourceName nama sumber sesuai peran: berita = outlet; lainnya = nama asli (HANYA admin, bila kunci
// instans tersedia; dekripsi pertama per permintaan dicatat ke audit_log) atau pseudonim
// "Akun #<8 hex author_hash>".
func (v Viewer) SourceName(r cardRow) string {
	if r.Platform == "news" {
		if o := deref(r.Outlet); o != "" {
			return o
		}
		return ingest.DomainOf(r.SourceURL)
	}
	if v.canSeeAuthorIdentity() && v.Keys != nil {
		for _, enc := range [][]byte{r.NameEnc, r.HandleEnc} {
			if len(enc) == 0 {
				continue
			}
			if b, err := v.Keys.Open(enc); err == nil && strings.TrimSpace(string(b)) != "" {
				v.audit.note()
				return strings.TrimSpace(string(b))
			}
		}
	}
	return pseudonym(r)
}

func pseudonym(r cardRow) string {
	if len(r.AuthorHash) >= 4 {
		return "Akun #" + hex.EncodeToString(r.AuthorHash[:4])
	}
	if r.Platform == "youtube" && r.AuthorPK == nil {
		return "Kanal YouTube"
	}
	return "Akun anonim"
}

// LinkURL URL tujuan tombol: admin/peneliti source_url; coder hanya url_public.
func (v Viewer) LinkURL(r cardRow) string {
	if v.canSeeSourceURL() && r.SourceURL != "" {
		return r.SourceURL
	}
	return r.URLPublic
}

// ImageURL /img/{hash} (+?v=1 bila gambar sudah siap agar cache placeholder terlewati).
func ImageURL(hash, status *string) string {
	h := deref(hash)
	if h == "" {
		return ""
	}
	if deref(status) == "ok" {
		return "/img/" + h + "?v=1"
	}
	return "/img/" + h
}

func titleText(r cardRow) string {
	t := strings.TrimSpace(deref(r.Title))
	if t == "" {
		t = strings.TrimSpace(r.Text)
	}
	return strings.Join(strings.Fields(t), " ")
}

func kindOf(r cardRow) string {
	switch r.Platform {
	case "youtube", "tiktok":
		return "video"
	case "news":
		return "article"
	case "playstore":
		return "review"
	}
	if r.DurationS != nil && *r.DurationS > 0 {
		return "video"
	}
	return "post"
}

func verticalOf(r cardRow) bool {
	if r.Platform == "tiktok" {
		return true
	}
	u := strings.ToLower(r.SourceURL + " " + r.URLPublic)
	return strings.Contains(u, "/shorts/") || strings.Contains(u, "/reel/") || strings.Contains(u, "/reels/")
}

// Card mengubah baris post menjadi CardVM (semua string mentah; template meng-escape).
func (v Viewer) Card(r cardRow) views.CardVM {
	if r.Avail != "" && r.Avail != "active" {
		return views.CardVM{PostPK: r.PK, Platform: r.Platform, Kind: kindOf(r), Width: 480, Height: 270, Unavailable: true, HasArchive: r.HasArchive && v.canSeeSourceURL()}
	}
	now := v.Now
	if now.IsZero() {
		now = time.Now()
	}
	m := metricsOf(r.Metrics)
	c := views.CardVM{
		PostPK:      r.PK,
		Platform:    r.Platform,
		Kind:        kindOf(r),
		Vertical:    verticalOf(r),
		ImageURL:    ImageURL(r.ImageHash, r.ImgStatus),
		SourceName:  v.SourceName(r),
		Title:       ingest.Highlight(titleText(r), v.Terms, 180),
		Sentiment:   normSentiment(r.Sentiment),
		WeakMatch:   r.Weak,
		Unavailable: r.Avail != "active",
		URL:         v.LinkURL(r),
	}
	if c.Vertical {
		c.Width, c.Height = 270, 480
	} else {
		c.Width, c.Height = 480, 270
	}
	if r.CreatedAt != nil && !r.CreatedAt.IsZero() {
		c.DateBadge = web.FormatTanggalBadge(*r.CreatedAt)
		c.RelTime = web.FormatRelatif(*r.CreatedAt, now)
	}
	if n, ok := m["view"]; ok && n > 0 {
		c.Views = web.FormatRingkas(n)
	}
	if n := m["like"]; n > 0 {
		c.Likes = web.FormatRingkas(n)
	}
	if n := m["comment"]; n > 0 {
		c.Comments = web.FormatRingkas(n)
	}
	if n := m["rating_x10"]; n > 0 {
		c.Rating = strings.Replace(fmt.Sprintf("%.1f", float64(n)/10), ".", ",", 1)
	}
	if r.DurationS != nil && *r.DurationS > 0 {
		c.Duration = web.FormatDurasi(int64(*r.DurationS))
	}
	if r.Platform == "youtube" {
		if id := ingest.YouTubeID(r.URLPublic); id != "" {
			c.YouTubeID = id
		} else if id := ingest.YouTubeID(r.SourceURL); id != "" {
			c.YouTubeID = id
		} else if validYTID(r.NativeID) {
			c.YouTubeID = r.NativeID
		}
	}
	if c.URL == "" {
		c.Unavailable = true
	}
	return c
}

func validYTID(s string) bool {
	if len(s) < 6 || len(s) > 20 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

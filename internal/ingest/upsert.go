package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/geo"
	"github.com/opini-riset/opini/internal/lang"
	"github.com/opini-riset/opini/internal/pseudo"
)

// Result hasil Upsert satu item.
type Result struct {
	PostPK int64
	IsNew  bool
}

// ErrInvalidItem item ditolak validasi (native_id/url kosong, platform tak dikenal).
var ErrInvalidItem = errors.New("item tidak valid")

var knownPlatforms = map[string]bool{
	collect.News: true, collect.YouTube: true, collect.X: true, collect.TikTok: true,
	collect.Instagram: true, collect.Facebook: true, collect.Telegram: true, collect.Kaskus: true,
	collect.PlayStore: true, collect.Threads: true,
}

var textOrigins = map[string]bool{"post": true, "article": true, "transcript": true, "subtitle": true, "review": true, "comment": true}
var precisions = map[string]bool{"exact": true, "relative": true, "day": true, "unknown": true}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func sha(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// ImageHash = hex sha256(url), kunci img_cache / imgproxy.
func ImageHash(u string) string {
	if u == "" {
		return ""
	}
	return hex.EncodeToString(sha(u))
}

// FollowersBucket mengelompokkan jumlah pengikut (tidak menyimpan angka persis).
func FollowersBucket(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 100:
		return "<100"
	case n < 1000:
		return "100-1rb"
	case n < 10000:
		return "1rb-10rb"
	case n < 100000:
		return "10rb-100rb"
	case n < 1000000:
		return "100rb-1jt"
	default:
		return ">1jt"
	}
}

// queryAllow parameter query yang boleh dipertahankan per platform sosial (allowlist). Parameter lain
// dibuang semua: share-param TikTok/IG dan profile.php?id= Facebook bisa memuat id pengguna.
var queryAllow = map[string]map[string]bool{
	collect.PlayStore: {"id": true},           // play.google.com/store/apps/details?id=<paket aplikasi>
	collect.YouTube:   {"v": true, "t": true}, // youtube.com/watch?v=<id video> (tanpa ini tautan video rusak)
}

// profilePaths segmen pertama path yang menandakan URL profil/akun (bukan URL konten).
var profilePaths = map[string]bool{
	"profile.php": true, "people": true, "profile": true, "user": true, "users": true, "u": true,
	"member": true, "members": true, "channel": true, "c": true,
}

// parseSocialURL mengurai URL sosial; URL tanpa skema ("tiktok.com/@x/video/1") dicoba dengan https://.
func parseSocialURL(raw string) (*url.URL, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err == nil && u.Host == "" && u.Scheme == "" && !strings.HasPrefix(raw, "/") {
		u, err = url.Parse("https://" + raw)
	}
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, false
	}
	return u, true
}

// stripHandle gagal-tertutup: membuang segmen path berupa @handle atau sama dengan handle penulis, seluruh
// query kecuali allowlist platform, serta fragmen. Mengembalikan "" bila URL tak bisa diurai, tanpa host,
// atau berupa URL profil (setelah pembuangan tidak tersisa path konten).
func stripHandle(platform, raw, handle string) string {
	u, ok := parseSocialURL(raw)
	if !ok {
		return ""
	}
	h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
	parts := strings.Split(u.Path, "/")
	kept := parts[:0]
	for _, p := range parts {
		lp := strings.ToLower(p)
		// "@_" placeholder handle (pola yt-dlp, URL kanonik TikTok) bukan identitas: dipertahankan agar
		// tautan tetap bisa dibuka.
		if p != "@_" && (strings.HasPrefix(p, "@") || (h != "" && (lp == h || lp == "@"+h))) {
			continue
		}
		kept = append(kept, p)
	}
	var segs []string
	for _, p := range kept {
		if p != "" {
			segs = append(segs, p)
		}
	}
	if len(segs) == 0 || profilePaths[strings.ToLower(segs[0])] {
		return "" // URL profil/akun: tidak ada URL konten yang aman
	}
	u.Path = "/" + strings.Join(segs, "/")
	u.RawPath = ""
	u.Fragment = ""
	u.RawFragment = ""
	u.User = nil
	if u.RawQuery != "" {
		allow := queryAllow[platform]
		q := u.Query()
		for k := range q {
			if !allow[k] {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
	}
	u.Scheme = "https"
	u.Host = strings.ToLower(u.Host)
	return u.String()
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// isShortcode kode pos Instagram (huruf, angka, _ dan -).
func isShortcode(s string) bool {
	if len(s) < 5 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// fbPostID id post Facebook: angka, atau <id halaman>_<id post>.
func isFBPostID(s string) bool {
	a, b, found := strings.Cut(s, "_")
	if !found {
		return allDigits(s)
	}
	return allDigits(a) && allDigits(b)
}

// canonicalByID URL kanonik platform dari native_id (tidak memuat identitas penulis); "" bila platform
// tidak punya bentuk kanonik atau native_id tidak sesuai pola.
func canonicalByID(platform, id string) string {
	id = strings.TrimSpace(id)
	switch platform {
	case collect.X:
		if id != "" {
			return "https://x.com/i/status/" + url.PathEscape(id)
		}
	case collect.TikTok:
		if allDigits(id) {
			return "https://www.tiktok.com/@_/video/" + id // pola yt-dlp; "@_" bukan handle valid
		}
	case collect.Instagram:
		// native_id berupa pk media (angka, mis. importer 4CAT/Zeeschuimer & instagrapi) bukan shortcode:
		// /p/<pk>/ adalah tautan rusak, maka jatuh ke url_public/URL tanpa handle.
		if isShortcode(id) && !allDigits(id) {
			return "https://www.instagram.com/p/" + id + "/"
		}
	case collect.Facebook:
		if isFBPostID(id) {
			return "https://www.facebook.com/" + id
		}
	}
	return ""
}

// PublicURL URL tanpa handle untuk coder/ekspor (gagal-tertutup): X/TikTok/Instagram/Facebook → URL
// kanonik dari native_id; YouTube → https://www.youtube.com/watch?v=<id>; berita → URL artikel kanonik;
// lainnya → URL tanpa segmen handle & tanpa query non-allowlist. "" bila tidak ada bentuk yang aman
// (kartu lalu tampil "tidak tersedia" — lebih baik daripada membocorkan handle).
func PublicURL(it collect.RawItem) string {
	switch it.Platform {
	case collect.YouTube:
		id := YouTubeID(it.URL)
		if id == "" {
			id = it.NativeID
		}
		return "https://www.youtube.com/watch?v=" + url.QueryEscape(id)
	case collect.News:
		return Canonicalize(it.URL)
	}
	if c := canonicalByID(it.Platform, it.NativeID); c != "" {
		return c
	}
	if it.URLPublic != "" {
		if u := stripHandle(it.Platform, it.URLPublic, it.Author.Handle); u != "" {
			return u
		}
	}
	if it.Platform == collect.Facebook {
		return "" // slug profil FB di path tidak bisa dibedakan dari konten tanpa native_id yang valid
	}
	return stripHandle(it.Platform, Canonicalize(it.URL), it.Author.Handle)
}

// StoredURLs menghitung (source_url, url_public, canonical_url) sebagaimana disimpan Upsert. URL sumber
// sosial sering memuat handle, maka yang disimpan versi tanpa handle (identitas asli hanya terenkripsi);
// X & YouTube memakai URL kanonik dari ID konten (watch?v=<id>) yang tanpa handle dan tetap bisa dibuka.
// Dipakai juga oleh bench muat massal (internal/bench) agar barisnya identik dengan jalur ingest.
func StoredURLs(it collect.RawItem) (sourceURL, publicURL, canonical string) {
	publicURL = PublicURL(it)
	sourceURL = it.URL
	canonical = Canonicalize(it.URL)
	if it.Platform == collect.News {
		return sourceURL, publicURL, canonical
	}
	if (it.Platform == collect.X || it.Platform == collect.YouTube) && publicURL != "" {
		return publicURL, publicURL, publicURL
	}
	handle := it.Author.Handle
	// gagal-tertutup: URL tak aman → pakai URL publik (bisa kosong)
	if sourceURL = stripHandle(it.Platform, it.URL, handle); sourceURL == "" {
		sourceURL = publicURL
	}
	if canonical = stripHandle(it.Platform, canonical, handle); canonical == "" {
		canonical = publicURL
	}
	return sourceURL, publicURL, canonical
}

// ImageOf URL gambar utama item (image_url, atau media image/thumbnail pertama).
func ImageOf(it collect.RawItem) string { return imageOf(it) }

func imageOf(it collect.RawItem) string {
	if it.ImageURL != "" {
		return it.ImageURL
	}
	for _, m := range it.Media {
		if (m.Type == "image" || m.Type == "thumbnail") && m.URL != "" {
			return m.URL
		}
	}
	return ""
}

func accountCreated(s string) any {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t
		}
	}
	return nil
}

// upsertAuthor menyimpan identitas terenkripsi dan mengembalikan author_pk (0 bila tanpa handle).
func upsertAuthor(ctx context.Context, tx pgx.Tx, keys *pseudo.Keys, scopeID string, it collect.RawItem) (int64, error) {
	a := it.Author
	handle := strings.TrimPrefix(strings.TrimSpace(a.Handle), "@")
	if handle == "" {
		return 0, nil
	}
	handleEnc, err := keys.SealString(handle)
	if err != nil {
		return 0, fmt.Errorf("enkripsi handle: %w", err)
	}
	nameEnc, err := keys.SealString(a.Name)
	if err != nil {
		return 0, fmt.Errorf("enkripsi nama: %w", err)
	}
	avatarEnc, err := keys.SealString(a.AvatarURL)
	if err != nil {
		return 0, fmt.Errorf("enkripsi avatar: %w", err)
	}
	profileEnc, err := keys.SealString(a.URL)
	if err != nil {
		return 0, fmt.Errorf("enkripsi url profil: %w", err)
	}
	locEnc, err := keys.SealString(a.Location)
	if err != nil {
		return 0, fmt.Errorf("enkripsi lokasi: %w", err)
	}
	var verified any
	if a.Verified {
		verified = true
	}
	var pk int64
	err = tx.QueryRow(ctx, `
INSERT INTO authors_private (platform, handle_enc, handle_lookup, profile_url_enc, location_text_enc,
  display_name_enc, avatar_url_enc, account_created, followers_bucket, verified)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
ON CONFLICT (platform, handle_lookup) DO UPDATE SET
  last_seen = now(),
  profile_url_enc = COALESCE(EXCLUDED.profile_url_enc, authors_private.profile_url_enc),
  location_text_enc = COALESCE(EXCLUDED.location_text_enc, authors_private.location_text_enc),
  display_name_enc = COALESCE(EXCLUDED.display_name_enc, authors_private.display_name_enc),
  avatar_url_enc = COALESCE(EXCLUDED.avatar_url_enc, authors_private.avatar_url_enc),
  account_created = COALESCE(EXCLUDED.account_created, authors_private.account_created),
  followers_bucket = COALESCE(EXCLUDED.followers_bucket, authors_private.followers_bucket),
  verified = COALESCE(EXCLUDED.verified, authors_private.verified)
RETURNING author_pk`,
		it.Platform, handleEnc, keys.Lookup(it.Platform, handle), profileEnc, locEnc, nameEnc, avatarEnc,
		accountCreated(a.Created), nullStr(FollowersBucket(a.Followers)), verified).Scan(&pk)
	if err != nil {
		return 0, fmt.Errorf("upsert authors_private: %w", err)
	}
	if scopeID != "" {
		sk, err := keys.ScopeKey(ctx, tx, scopeID)
		if err != nil {
			return 0, fmt.Errorf("kunci scope: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO survey_authors (scope_id, author_pk, author_hash) VALUES ($1,$2,$3)
			ON CONFLICT DO NOTHING`, scopeID, pk, pseudo.AuthorHash(sk, it.Platform, handle)); err != nil {
			return 0, fmt.Errorf("upsert survey_authors: %w", err)
		}
	}
	return pk, nil
}

// langRedetect kondisi SQL (ON CONFLICT) kapan bahasa hasil deteksi item baru menggantikan yang tersimpan.
const langRedetect = `(EXCLUDED.lang_method IS NOT NULL AND (posts.lang_method IS NULL OR posts.lang_method = 'sumber'
    OR (EXCLUDED.text <> '' AND EXCLUDED.text <> posts.text)))`

// Upsert memasukkan satu RawItem secara idempoten dalam transaksi tx: penulis terenkripsi + hash scope,
// posts (UPSERT per platform+native_id), post_versions (bila teks berubah), post_metrics (bila metrik
// berubah), post_links, dan run_items (bila runID > 0).
func Upsert(ctx context.Context, tx pgx.Tx, keys *pseudo.Keys, scopeID string, it collect.RawItem,
	runID int64, rank int, matchedVariant string, terms []string) (Result, error) {
	var res Result
	it.NativeID = strings.TrimSpace(it.NativeID)
	it.URL = strings.TrimSpace(it.URL)
	if it.NativeID == "" || it.URL == "" {
		return res, fmt.Errorf("%w: native_id dan url wajib", ErrInvalidItem)
	}
	if !knownPlatforms[it.Platform] {
		return res, fmt.Errorf("%w: platform %q tidak dikenal", ErrInvalidItem, it.Platform)
	}
	if keys == nil {
		return res, errors.New("kunci instans belum dimuat")
	}

	// Serialize takedowns against ingest, while allowing collectors to ingest concurrently.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(641067301)"); err != nil {
		return res, err
	}
	var revoked, destroyed bool
	handle := strings.TrimPrefix(strings.TrimSpace(it.Author.Handle), "@")
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM revoked_posts WHERE digest=sha256(convert_to($1||':'||$2,'UTF8'))) OR EXISTS(SELECT 1 FROM revoked_authors WHERE platform=$1 AND lookup=$3)  , EXISTS(SELECT 1 FROM scope_keys WHERE scope_id=$4 AND destroyed_at IS NOT NULL)`, it.Platform, it.NativeID, keys.Lookup(it.Platform, handle), scopeID).Scan(&revoked, &destroyed); err != nil {
		return res, err
	}
	if destroyed {
		return res, pseudo.ErrScopeDestroyed
	}
	if revoked {
		return res, fmt.Errorf("%w: retensi atau penarikan", ErrInvalidItem)
	}
	authorPK, err := upsertAuthor(ctx, tx, keys, scopeID, it)
	if err != nil {
		return res, err
	}

	var createdAt any
	precision := it.CreatedAtPrecision
	if !precisions[precision] {
		precision = "exact"
	}
	if it.CreatedAt.IsZero() {
		precision = "unknown"
	} else {
		createdAt = it.CreatedAt
	}
	origin := it.TextOrigin
	if !textOrigins[origin] {
		origin = "post"
	}
	resolved := true
	if it.URLResolved != nil {
		resolved = *it.URLResolved
	}
	textNorm := NormalizeText(it.Text)
	var contentHash []byte
	var minhash []int64
	if textNorm != "" {
		contentHash = sha(textNorm)
		minhash = Signature(textNorm)
	}
	outlet := it.Outlet
	if outlet == "" && it.Platform == collect.News {
		outlet = DomainOf(it.URL)
	}
	sourceURL, publicURL, canonical := StoredURLs(it)
	img := imageOf(it)
	ld := lang.Detect(it.Title, it.Text, it.Lang)
	var langArg, langConf, langMethod any
	if ld.Lang != "" {
		langArg, langMethod = ld.Lang, ld.Method
		if ld.Conf > 0 {
			langConf = ld.Conf
		}
	}
	metrics := []byte("{}")
	if len(it.Metrics) > 0 {
		if metrics, err = json.Marshal(it.Metrics); err != nil {
			return res, fmt.Errorf("marshal metrik: %w", err)
		}
	}
	var authorArg, durArg any
	if authorPK > 0 {
		authorArg = authorPK
	}
	if it.DurationS > 0 {
		durArg = it.DurationS
	}

	err = tx.QueryRow(ctx, `
INSERT INTO posts (platform, native_id, source_url, url_public, canonical_url, url_resolved, author_pk, outlet,
  title, text, text_norm, text_origin, lang, created_at, created_at_precision, parent_pk, content_hash, minhash,
  image_url, image_hash, duration_s, metrics, collector, lang_conf, lang_method, lang_pending)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,
  (SELECT p.post_pk FROM posts p WHERE p.platform = $1 AND p.native_id = $16 AND $16 <> ''),
  $17,$18,$19,$20,$21,$22::jsonb,$23,$24,$25,$26)
ON CONFLICT (platform, native_id) DO UPDATE SET
  title = COALESCE(EXCLUDED.title, posts.title),
  text = CASE WHEN EXCLUDED.text <> '' THEN EXCLUDED.text ELSE posts.text END,
  text_norm = CASE WHEN EXCLUDED.text <> '' THEN EXCLUDED.text_norm ELSE posts.text_norm END,
  content_hash = COALESCE(EXCLUDED.content_hash, posts.content_hash),
  minhash = COALESCE(EXCLUDED.minhash, posts.minhash),
  metrics = CASE WHEN EXCLUDED.metrics <> '{}'::jsonb THEN EXCLUDED.metrics ELSE posts.metrics END,
  image_url = COALESCE(EXCLUDED.image_url, posts.image_url),
  image_hash = COALESCE(EXCLUDED.image_hash, posts.image_hash),
  duration_s = COALESCE(EXCLUDED.duration_s, posts.duration_s),
  author_pk = COALESCE(posts.author_pk, EXCLUDED.author_pk),
  parent_pk = COALESCE(posts.parent_pk, EXCLUDED.parent_pk),
  -- bahasa dideteksi ulang hanya bila belum pernah dideteksi, masih dari metadata sumber, atau teks berganti
  -- (hasil GlotLID untuk teks yang sama tidak ditimpa prefilter).
  lang = CASE WHEN `+langRedetect+` THEN EXCLUDED.lang ELSE COALESCE(posts.lang, EXCLUDED.lang) END,
  lang_conf = CASE WHEN `+langRedetect+` THEN EXCLUDED.lang_conf ELSE posts.lang_conf END,
  lang_method = CASE WHEN `+langRedetect+` THEN EXCLUDED.lang_method ELSE posts.lang_method END,
  lang_pending = CASE WHEN `+langRedetect+` THEN EXCLUDED.lang_pending ELSE posts.lang_pending END,
  outlet = COALESCE(posts.outlet, EXCLUDED.outlet),
  created_at = COALESCE(posts.created_at, EXCLUDED.created_at),
  created_at_precision = CASE WHEN posts.created_at IS NULL THEN EXCLUDED.created_at_precision ELSE posts.created_at_precision END
RETURNING post_pk, (xmax = 0)`,
		it.Platform, it.NativeID, sourceURL, publicURL, nullStr(canonical), resolved, authorArg, nullStr(outlet),
		nullStr(strings.TrimSpace(it.Title)), it.Text, textNorm, origin, langArg, createdAt, precision,
		strings.TrimSpace(it.ParentID), contentHash, minhash, nullStr(img), nullStr(ImageHash(img)), durArg,
		string(metrics), it.Collector, langConf, langMethod, ld.Pending).Scan(&res.PostPK, &res.IsNew)
	if err != nil {
		return res, fmt.Errorf("upsert posts %s/%s: %w", it.Platform, it.NativeID, err)
	}

	if it.Text != "" {
		tag, err := tx.Exec(ctx, `INSERT INTO post_versions (post_pk, text_hash, text, run_id) VALUES ($1,$2,$3,$4)
			ON CONFLICT (post_pk, text_hash) DO NOTHING`, res.PostPK, sha(it.Text), it.Text, nullRun(runID))
		if err != nil {
			return res, fmt.Errorf("post_versions: %w", err)
		}
		// teks post lama berganti (versi baru): embedding lama basi → dihapus agar job embed berikutnya
		// (Unembedded) membuatnya ulang dari teks baru.
		if !res.IsNew && tag.RowsAffected() > 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM embeddings WHERE post_pk = $1`, res.PostPK); err != nil {
				return res, fmt.Errorf("hapus embedding basi: %w", err)
			}
		}
	}
	if len(it.Metrics) > 0 {
		if _, err := tx.Exec(ctx, `
INSERT INTO post_metrics (post_pk, observed_at, metrics)
SELECT $1, clock_timestamp(), $2::jsonb
WHERE NOT EXISTS (
  SELECT 1 FROM (SELECT metrics FROM post_metrics WHERE post_pk = $1 ORDER BY observed_at DESC LIMIT 1) last
  WHERE last.metrics = $2::jsonb)
ON CONFLICT DO NOTHING`, res.PostPK, string(metrics)); err != nil {
			return res, fmt.Errorf("post_metrics: %w", err)
		}
	}
	for _, l := range ExtractLinks(it.Text) {
		if _, err := tx.Exec(ctx, `INSERT INTO post_links (post_pk, url, canonical_url, domain, kind, video_id, resolved)
			VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (post_pk, url) DO NOTHING`,
			res.PostPK, l.URL, nullStr(l.Canonical), l.Domain, l.Kind, nullStr(l.VideoID), l.Resolved); err != nil {
			return res, fmt.Errorf("post_links: %w", err)
		}
	}
	switch {
	case res.IsNew:
		if err := upsertRegions(ctx, tx, res.PostPK, it.Title+" . "+it.Text, true); err != nil {
			return res, err
		}
	case it.Text != "" || strings.TrimSpace(it.Title) != "":
		// update: judul/teks yang kosong di item dipertahankan dari baris tersimpan (COALESCE di atas),
		// jadi geoparse dari judul+teks sebagaimana tersimpan, bukan dari item.
		if err := RefreshRegions(ctx, tx, res.PostPK); err != nil {
			return res, err
		}
	}
	if runID > 0 {
		mt := "keyword_match"
		switch {
		case it.MatchType == "reply_context":
			mt = "reply_context"
		case WeakMatch(it.Text, it.Title, terms):
			mt = "weak_match"
		case it.MatchType == "keyword_match" || it.MatchType == "weak_match":
			mt = it.MatchType
		}
		var rankArg any
		if rank > 0 {
			rankArg = rank
		}
		if _, err := tx.Exec(ctx, `INSERT INTO run_items (run_id, post_pk, rank, match_type, matched_variant)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT (run_id, post_pk) DO NOTHING`,
			runID, res.PostPK, rankArg, mt, nullStr(matchedVariant)); err != nil {
			return res, fmt.Errorf("run_items: %w", err)
		}
	}
	return res, nil
}

// upsertRegions geoparse judul+teks (gazetteer cahyadsn/wilayah) → post_regions metode 'teks'. Baris
// 'teks' lama yang tidak lagi disebut teks terbaru dihapus; metode lain ('profil'/'outlet') tidak disentuh.
// Dipanggil hanya saat post baru atau judul/teks diganti (update tanpa judul & teks mempertahankan
// wilayah lama). Update dan jalur lain yang mengganti teks post (mis. enrich artikel di
// internal/jobs/media.go) lewat RefreshRegions dalam transaksi yang sama.
func upsertRegions(ctx context.Context, tx pgx.Tx, postPK int64, text string, isNew bool) error {
	ms := geo.Default().Find(text)
	if len(ms) == 0 && isNew {
		return nil
	}
	codes := make([]string, len(ms))
	confs := make([]float32, len(ms))
	for i, m := range ms {
		codes[i], confs[i] = m.Code, m.Confidence
	}
	if _, err := tx.Exec(ctx, `WITH del AS (
  DELETE FROM post_regions WHERE post_pk = $1 AND metode = 'teks' AND region_code <> ALL($2::text[]))
INSERT INTO post_regions (post_pk, region_code, metode, confidence)
SELECT $1, u.c, 'teks', u.f FROM unnest($2::text[], $3::real[]) AS u(c, f)
ON CONFLICT (post_pk, region_code, metode) DO UPDATE SET confidence = EXCLUDED.confidence`,
		postPK, codes, confs); err != nil {
		return fmt.Errorf("post_regions: %w", err)
	}
	return nil
}

// RefreshRegions geoparse ulang judul+teks post postPK sebagaimana tersimpan di tx (dipanggil setelah
// UPDATE teks, mis. enrich artikel) dan mengganti wilayah metode 'teks'-nya.
func RefreshRegions(ctx context.Context, tx pgx.Tx, postPK int64) error {
	var text string
	if err := tx.QueryRow(ctx, `SELECT coalesce(title, '') || ' . ' || text FROM posts WHERE post_pk = $1`,
		postPK).Scan(&text); err != nil {
		return fmt.Errorf("muat teks post %d: %w", postPK, err)
	}
	return upsertRegions(ctx, tx, postPK, text, false)
}

func nullRun(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

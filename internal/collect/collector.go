// Package collect: kontrak collector (KONSEP §5). File ini KONTRAK — ubah hanya lewat orkestrator.
package collect

import (
	"context"
	"encoding/json"
	"time"
)

// Platform kunci kanal (sama dengan posts.platform dan nama event SSE items-<platform>).
const (
	News      = "news"
	YouTube   = "youtube"
	X         = "x"
	TikTok    = "tiktok"
	Instagram = "instagram"
	Facebook  = "facebook"
	Telegram  = "telegram"
	Kaskus    = "kaskus"
	PlayStore = "playstore"
	Threads   = "threads"
)

type Caps struct {
	DateFilter  bool
	SortModes   []string
	MaxPerQuery int
}

type AccountLease struct {
	ID     int64
	Label  string
	Secret []byte // didekripsi hanya di memori; dikirim ke worker lewat stdin, bukan argumen
}

type Request struct {
	RunID, SurveyID, QueryID int64
	SessionID                string // search_session uuid (bila pencarian)
	Query, Variant           string
	Since, Until             time.Time
	SortMode                 string // latest|top|relevance
	Limit                    int
	Cursor                   string
	// Deep = kedalaman mode Riset (paging dalam portal, pencarian YouTube berfilter tanggal). Ditentukan
	// oleh mode sesi (ADR-013), BUKAN oleh besarnya Limit: mode Cepat dengan target besar tetap dangkal.
	Deep    bool
	Account *AccountLease `json:"-"`
}

type Author struct {
	Handle    string `json:"handle"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Created   string `json:"created,omitempty"`
	Followers int64  `json:"followers,omitempty"`
	Verified  bool   `json:"verified,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Location  string `json:"location,omitempty"`
	URL       string `json:"url,omitempty"`
}

type Media struct {
	Type string `json:"type"` // image|video|audio|thumbnail
	URL  string `json:"url"`
}

// RawItem = baris {"type":"item",...} kontrak JSONL, juga dipakai collector Go.
type RawItem struct {
	Platform           string           `json:"platform,omitempty"`
	NativeID           string           `json:"native_id"`
	URL                string           `json:"url"`
	URLPublic          string           `json:"url_public,omitempty"`
	URLResolved        *bool            `json:"url_resolved,omitempty"` // nil = true
	Author             Author           `json:"author"`
	Outlet             string           `json:"outlet,omitempty"` // domain berita
	Title              string           `json:"title,omitempty"`
	Text               string           `json:"text"`
	TextOrigin         string           `json:"text_origin,omitempty"`
	CreatedAt          time.Time        `json:"created_at"`
	CreatedAtPrecision string           `json:"created_at_precision,omitempty"` // exact|relative|day|unknown
	ParentID           string           `json:"parent_id,omitempty"`
	MatchType          string           `json:"match_type,omitempty"` // keyword_match|reply_context
	Metrics            map[string]int64 `json:"metrics,omitempty"`    // like|comment|view|share|rating_x10
	Media              []Media          `json:"media,omitempty"`
	ImageURL           string           `json:"image_url,omitempty"` // gambar utama kartu (og:image/thumbnail/cover)
	DurationS          int              `json:"duration_s,omitempty"`
	Lang               string           `json:"lang,omitempty"`
	Collector          string           `json:"collector,omitempty"` // gdelt|gnews|portal:<n>|ytdlp|...
	Raw                json.RawMessage  `json:"raw,omitempty"`
}

// Collector mengirim item ke out sampai selesai/limit/ctx batal. Kembalikan cursor lanjutan.
type Collector interface {
	Platform() string
	Name() string // nilai kolom collector
	Capabilities() Caps
	Collect(ctx context.Context, req Request, out chan<- RawItem) (nextCursor string, err error)
}

// Kode keluar worker eksternal (KONSEP §5).
const (
	ExitOK          = 0
	ExitRateLimited = 10
	ExitBanned      = 11
	ExitPlatform    = 12
	ExitBadInput    = 13
	ExitEmpty       = 14
)

// ErrKind klasifikasi galat collector untuk keputusan retry/backoff.
type ErrKind int

const (
	ErrRetry ErrKind = iota
	ErrRateLimit
	ErrBanned
	ErrPlatformChanged
	ErrPermanent
	ErrEmptyResponse
)

type Error struct {
	Kind ErrKind
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

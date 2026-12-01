package external

import (
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

// ContractVersion versi kontrak JSONL worker (docs/KONTRAK-WORKER.md).
const ContractVersion = 1

// WireRequest baris pertama stdin worker. SATU-SATUNYA jalur rahasia akun ke worker (bukan argumen/env).
type WireRequest struct {
	Type      string       `json:"type"` // "request"
	Contract  int          `json:"contract"`
	Platform  string       `json:"platform"`
	Collector string       `json:"collector"`
	RunID     int64        `json:"run_id"`
	SessionID string       `json:"session_id,omitempty"`
	Query     string       `json:"query"`
	Variant   string       `json:"variant,omitempty"`
	Since     *time.Time   `json:"since,omitempty"`
	Until     *time.Time   `json:"until,omitempty"`
	SortMode  string       `json:"sort_mode,omitempty"`
	Limit     int          `json:"limit"`
	Cursor    string       `json:"cursor,omitempty"`
	Deep      bool         `json:"deep,omitempty"`
	TmpDir    string       `json:"tmp_dir"`
	Account   *WireAccount `json:"account,omitempty"`
}

// WireAccount akun pinjaman: secret = teks sesi/cookie apa adanya dari `opini account add`.
type WireAccount struct {
	ID     int64  `json:"id"`
	Label  string `json:"label"`
	Secret string `json:"secret"`
}

// wireCancel baris kontrol pembatalan di stdin.
var wireCancel = []byte(`{"type":"cancel"}` + "\n")

func buildWire(spec Spec, req collect.Request, cursor, tmp string) WireRequest {
	w := WireRequest{Type: "request", Contract: ContractVersion, Platform: spec.Platform, Collector: spec.Name,
		RunID: req.RunID, SessionID: req.SessionID, Query: req.Query, Variant: req.Variant, SortMode: req.SortMode,
		Limit: req.Limit, Cursor: cursor, Deep: req.Deep, TmpDir: tmp}
	if w.Limit <= 0 {
		w.Limit = 100
	}
	if !req.Since.IsZero() {
		t := req.Since.UTC()
		w.Since = &t
	}
	if !req.Until.IsZero() {
		t := req.Until.UTC()
		w.Until = &t
	}
	return w
}

// Nilai sah match_type & created_at_precision (KONSEP §5).
var (
	validMatch     = map[string]bool{"keyword_match": true, "reply_context": true}
	validPrecision = map[string]bool{"exact": true, "relative": true, "day": true, "unknown": true}
)

package collect

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// MaxJSONLErrors batas baris rusak sebelum ReadJSONL berhenti.
const MaxJSONLErrors = 100

// Handlers callback per jenis baris kontrak JSONL (KONSEP §5). Field nil diabaikan.
type Handlers struct {
	OnItem       func(RawItem) error // galat dari OnItem menghentikan pembacaan
	OnCheckpoint func(cursor string)
	OnDone       func(count int, truncated bool)
	OnLog        func(msg string)
}

// Stats ringkasan pembacaan.
type Stats struct {
	Lines       int // baris non-kosong
	Items       int
	Checkpoints int
	Logs        int
	Done        bool
	DoneCount   int
	Truncated   bool
	BadLines    int
	LastCursor  string
	Errors      []string // pesan galat per baris (maks MaxJSONLErrors), mis. "baris 12: ..."
}

type jsonlEnvelope struct {
	Type      string `json:"type"`
	Cursor    string `json:"cursor"`
	Count     int    `json:"count"`
	Truncated bool   `json:"truncated"`
	Msg       string `json:"msg"`
	Message   string `json:"message"`
	Level     string `json:"level"`
}

// ErrTooManyBadLines dikembalikan bila baris rusak melebihi MaxJSONLErrors.
var ErrTooManyBadLines = errors.New("terlalu banyak baris JSONL rusak")

// ReadJSONL membaca stdout worker baris demi baris (bufio.Reader, baris boleh > 64 KB), memangkas `\r`,
// mengabaikan baris kosong. Baris rusak dicatat dengan nomor barisnya tanpa berhenti; berhenti bila
// lebih dari MaxJSONLErrors baris rusak.
func ReadJSONL(r io.Reader, h Handlers) (Stats, error) {
	var st Stats
	br := bufio.NewReaderSize(r, 64*1024)
	lineNo := 0
	bad := func(msg string) error {
		st.BadLines++
		full := fmt.Sprintf("baris %d: %s", lineNo, msg)
		if len(st.Errors) < MaxJSONLErrors {
			st.Errors = append(st.Errors, full)
		}
		if h.OnLog != nil {
			h.OnLog("jsonl " + full)
		}
		if st.BadLines > MaxJSONLErrors {
			return fmt.Errorf("%w (%d), terakhir %s", ErrTooManyBadLines, st.BadLines, full)
		}
		return nil
	}
	for {
		line, rerr := br.ReadBytes('\n')
		if len(line) > 0 {
			lineNo++
			line = bytes.TrimRight(line, "\r\n")
			line = bytes.TrimSpace(line)
			line = bytes.TrimPrefix(line, []byte("\xef\xbb\xbf")) // BOM pada baris pertama
			if len(line) > 0 {
				st.Lines++
				if err := handleLine(line, h, &st, bad); err != nil {
					return st, err
				}
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return st, nil
			}
			return st, fmt.Errorf("baca JSONL baris %d: %w", lineNo+1, rerr)
		}
	}
}

func handleLine(line []byte, h Handlers, st *Stats, bad func(string) error) error {
	var env jsonlEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return bad("JSON tidak valid: " + err.Error())
	}
	switch env.Type {
	case "item":
		var it RawItem
		if err := json.Unmarshal(line, &it); err != nil {
			return bad("item tidak valid: " + err.Error())
		}
		if it.NativeID == "" || it.URL == "" {
			return bad("item tanpa native_id/url")
		}
		st.Items++
		if h.OnItem != nil {
			if err := h.OnItem(it); err != nil {
				return fmt.Errorf("proses item %s: %w", it.NativeID, err)
			}
		}
	case "checkpoint":
		st.Checkpoints++
		st.LastCursor = env.Cursor
		if h.OnCheckpoint != nil {
			h.OnCheckpoint(env.Cursor)
		}
	case "done":
		st.Done = true
		st.DoneCount = env.Count
		st.Truncated = env.Truncated
		if h.OnDone != nil {
			h.OnDone(env.Count, env.Truncated)
		}
	case "log":
		st.Logs++
		msg := env.Msg
		if msg == "" {
			msg = env.Message
		}
		if env.Level != "" {
			msg = env.Level + ": " + msg
		}
		if h.OnLog != nil {
			h.OnLog(msg)
		}
	case "":
		return bad("field type kosong")
	default:
		return bad("type tidak dikenal: " + env.Type)
	}
	return nil
}

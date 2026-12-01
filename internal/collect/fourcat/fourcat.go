// Package fourcat: importer NDJSON 4CAT/Zeeschuimer (cadangan kanal sosial, KONSEP §5/§6, PROMPT §M2).
//
// Dua bentuk berkas yang diterima:
//
//   - Zeeschuimer (ekspor ".ndjson (original)" ekstensi browser, popup/interface.js get_ndjson_blob): satu
//     objek per baris {"nav_index","item_id","timestamp_collected","last_updated","source_platform",
//     "source_platform_url","source_url","user_agent","data":{…respons asli platform…}}. source_platform =
//     ID modul: twitter.com, tiktok.com, tiktok-comments, instagram.com, threads.net, dst.
//   - 4CAT (berkas .ndjson dataset): baris berupa objek asli platform. Dataset hasil impor Zeeschuimer
//     menyimpan {...data, "__import_meta": {…field Zeeschuimer selain data…}} (common/lib/helpers.py
//     format_import_item). Baris hasil map_item 4CAT (id, body, author, timestamp, …) juga diterima sebagai
//     bentuk generik.
//
// Pemetaan per platform mengikuti map_item 4CAT (datasources/twitter-import, tiktok, tiktok_comments,
// instagram, threads) agar struktur yang dibaca sama dengan yang dipakai proyek aslinya. Hasilnya item
// kontrak JSONL (collect.RawItem) yang lalu di-ingest seperti keluaran worker.
package fourcat

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/opini-riset/opini/internal/collect"
)

// Format berkas masukan.
type Format string

const (
	Auto        Format = "auto"
	FourCAT     Format = "4cat"
	Zeeschuimer Format = "zeeschuimer"
)

// ParseFormat membaca nilai --format.
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto":
		return Auto, nil
	case "4cat", "fourcat":
		return FourCAT, nil
	case "zeeschuimer", "zs":
		return Zeeschuimer, nil
	}
	return "", fmt.Errorf("format %q tidak dikenal (pilih 4cat, zeeschuimer, atau auto)", s)
}

// Options pengaturan pembacaan.
type Options struct {
	Format Format
	// Platform memaksa platform untuk baris hasil map_item 4CAT (bentuk generik) yang tidak bisa ditebak
	// dari URL-nya. Tidak dipakai untuk baris berstruktur asli platform.
	Platform string
}

// MaxErrors batas pesan galat per baris yang disimpan di Stats.
const MaxErrors = 100

// Stats ringkasan pembacaan.
type Stats struct {
	Lines       int            // baris non-kosong
	Items       int            // item kontrak yang dihasilkan
	Bad         int            // baris rusak/tidak bisa dipetakan
	Ads         int            // iklan yang dilewati
	Unsupported map[string]int // modul/platform yang tidak didukung Opini → jumlah baris
	PerPlatform map[string]int
	Errors      []string
}

// ErrUnsupported baris dari modul yang tidak punya kanal di Opini (9gag, imgur, douyin, linkedin, …).
var ErrUnsupported = errors.New("platform tidak didukung")

// errAd baris iklan (Instagram) — dilewati, bukan galat.
var errAd = errors.New("iklan")

// MaxLine batas panjang satu baris (respons X/Instagram bisa ratusan KB); var agar bisa diuji.
var MaxLine = 64 << 20

// Read membaca NDJSON baris demi baris, memetakan setiap baris ke item kontrak, dan memanggil fn. Baris
// rusak dicatat lalu dilewati; galat dari fn menghentikan pembacaan.
func Read(r io.Reader, opt Options, fn func(Item) error) (Stats, error) {
	st := Stats{Unsupported: map[string]int{}, PerPlatform: map[string]int{}}
	br := bufio.NewReaderSize(r, 1<<20)
	lineNo := 0
	for {
		line, rerr := readLine(br)
		if len(line) > 0 || rerr == nil {
			lineNo++
		}
		line = bytes.TrimSpace(bytes.TrimPrefix(line, []byte("\xef\xbb\xbf")))
		if len(line) > 0 {
			st.Lines++
			it, err := MapLine(line, opt)
			switch {
			case err == nil:
				st.Items++
				st.PerPlatform[it.Platform]++
				if fn != nil {
					if ferr := fn(it); ferr != nil {
						return st, fmt.Errorf("baris %d: %w", lineNo, ferr)
					}
				}
			case errors.Is(err, errAd):
				st.Ads++
			case errors.Is(err, ErrUnsupported):
				var ue *unsupportedError
				if errors.As(err, &ue) {
					st.Unsupported[ue.module]++
				} else {
					st.Unsupported["?"]++
				}
			default:
				st.Bad++
				if len(st.Errors) < MaxErrors {
					st.Errors = append(st.Errors, fmt.Sprintf("baris %d: %v", lineNo, err))
				}
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return st, nil
			}
			return st, fmt.Errorf("baca baris %d: %w", lineNo+1, rerr)
		}
	}
}

// readLine membaca satu baris utuh (tanpa batas 64 KB bufio.Scanner) sampai MaxLine.
func readLine(br *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := br.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > MaxLine {
			// buang sisa baris agar baris berikutnya tetap terbaca
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = br.ReadSlice('\n')
			}
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
			return []byte(`{"__opini_too_long":true}`), err
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return buf, err
	}
}

type unsupportedError struct{ module string }

func (e *unsupportedError) Error() string { return "platform tidak didukung: " + e.module }
func (e *unsupportedError) Unwrap() error { return ErrUnsupported }

// Item item kontrak hasil pemetaan.
type Item = collect.RawItem

// MapLine memetakan satu baris NDJSON ke item kontrak.
func MapLine(line []byte, opt Options) (Item, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber() // ID 64-bit (X, Instagram) tidak boleh lewat float64
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return Item{}, fmt.Errorf("JSON tidak valid: %w", err)
	}
	if m == nil {
		return Item{}, errors.New("baris bukan objek JSON")
	}
	if b, _ := m["__opini_too_long"].(bool); b {
		return Item{}, fmt.Errorf("baris lebih dari %d MB", MaxLine>>20)
	}
	collector := string(FourCAT)
	var meta map[string]any
	data := m
	_, hasData := m["data"].(map[string]any)
	_, hasSP := m["source_platform"].(string)
	switch {
	case hasData && hasSP:
		// amplop Zeeschuimer dicatat sebagai zeeschuimer walau --format 4cat (4CAT menerima berkas yang sama)
		collector = string(Zeeschuimer)
		data = m["data"].(map[string]any)
		meta = m
	case opt.Format == Zeeschuimer:
		return Item{}, errors.New("bukan baris Zeeschuimer (tanpa field data/source_platform); pakai --format 4cat")
	default:
		meta, _ = m["__import_meta"].(map[string]any)
	}
	module := str(meta["source_platform"])
	it, err := mapData(module, data, opt)
	if err != nil {
		return Item{}, err
	}
	it.Collector = collector
	raw := map[string]any{"source": collector}
	if module != "" {
		raw["module"] = module
	}
	if v := str(meta["timestamp_collected"]); v != "" {
		raw["timestamp_collected"] = v
	}
	if v := str(meta["item_id"]); v != "" {
		raw["item_id"] = v
	}
	if b, err := json.Marshal(raw); err == nil {
		it.Raw = b
	}
	return it, nil
}

// modul Zeeschuimer → pemeta. Modul lain (9gag.com, imgur.com, douyin.com, linkedin.com, pinterest.com,
// rednote, weibo, truthsocial.com, gab.com, …) tidak punya kanal di Opini.
func mapData(module string, d map[string]any, opt Options) (Item, error) {
	switch strings.ToLower(module) {
	case "twitter.com", "x.com":
		return mapX(d)
	case "tiktok.com":
		return mapTikTok(d)
	case "tiktok-comments":
		return mapTikTokComment(d)
	case "instagram.com":
		return mapInstagram(d)
	case "threads.net", "threads.com":
		return mapThreads(d)
	case "":
		// 4CAT tanpa __import_meta: tebak dari bentuk objek
	default:
		return Item{}, &unsupportedError{module: module}
	}
	switch {
	case has(d, "rest_id") && has(d, "legacy"), str(d["type"]) == "adaptive" && has(d, "legacy"),
		str(d["__typename"]) == "TweetWithVisibilityResults" && has(d, "tweet"):
		return mapX(d)
	case has(d, "cid") && has(d, "aweme_id"):
		return mapTikTokComment(d)
	case has(d, "createTime") && has(d, "video") && has(d, "desc"):
		return mapTikTok(d)
	case has(d, "text_post_app_info"):
		return mapThreads(d)
	case has(d, "shortcode") && has(d, "taken_at_timestamp"),
		has(d, "code") && (has(d, "media_type") || has(d, "taken_at") || has(d, "__typename") || has(d, "image_versions2")):
		return mapInstagram(d)
	case has(d, "body") && has(d, "id") && (has(d, "timestamp") || has(d, "unix_timestamp")):
		return mapGeneric(d, opt.Platform)
	}
	return Item{}, errors.New("struktur baris tidak dikenali (bukan X/TikTok/Instagram/Threads Zeeschuimer maupun item 4CAT)")
}

// ContractWriter menulis item sebagai baris kontrak JSONL v1 ({"type":"item",…} lalu {"type":"done",…}),
// format yang sama dengan keluaran worker (docs/KONTRAK-WORKER.md §3) sehingga bisa diperiksa validator
// runner (collect.ReadJSONL).
type ContractWriter struct {
	enc   *json.Encoder
	count int
}

// NewContractWriter penulis kontrak ke w.
func NewContractWriter(w io.Writer) *ContractWriter {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return &ContractWriter{enc: enc}
}

// Item menulis satu baris item.
func (c *ContractWriter) Item(it Item) error {
	c.count++
	return c.enc.Encode(struct {
		Type string `json:"type"`
		collect.RawItem
	}{"item", it})
}

// Done menulis baris penutup.
func (c *ContractWriter) Done(truncated bool) error {
	return c.enc.Encode(map[string]any{"type": "done", "count": c.count, "truncated": truncated})
}

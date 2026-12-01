package fourcat

import (
	"encoding/json"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func has(m map[string]any, k string) bool {
	if m == nil {
		return false
	}
	v, ok := m[k]
	return ok && v != nil
}

// obj menelusuri objek bersarang; nil bila salah satu kunci tidak ada/bukan objek.
func obj(m map[string]any, keys ...string) map[string]any {
	cur := m
	for _, k := range keys {
		if cur == nil {
			return nil
		}
		next, _ := cur[k].(map[string]any)
		cur = next
	}
	return cur
}

func arr(v any) []any {
	a, _ := v.([]any)
	return a
}

// str nilai sebagai teks (string, json.Number, bool); "" untuk nil/objek.
func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return ""
}

// num bilangan bulat dari angka atau teks angka ("1.2K" tidak didukung); ok=false bila tidak ada.
func num(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, true
		}
		if f, err := x.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return int64(f), true
		}
	case float64:
		return int64(x), true
	case string:
		s := strings.TrimSpace(x)
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return int64(f), true
		}
	}
	return 0, false
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		x = strings.ToLower(strings.TrimSpace(x))
		return x == "yes" || x == "true" || x == "1"
	case json.Number:
		n, _ := x.Int64()
		return n != 0
	}
	return false
}

// firstStr nilai teks pertama yang tidak kosong.
func firstStr(vs ...any) string {
	for _, v := range vs {
		if s := strings.TrimSpace(str(v)); s != "" {
			return s
		}
	}
	return ""
}

// setMetric mengisi metrics[k] dari nilai pertama yang berupa angka.
func setMetric(m map[string]int64, k string, vs ...any) {
	for _, v := range vs {
		if n, ok := num(v); ok && n >= 0 {
			m[k] = n
			return
		}
	}
}

// unixTime waktu dari detik epoch (angka atau teks); detik > 1e12 dianggap milidetik.
func unixTime(v any) (time.Time, bool) {
	n, ok := num(v)
	if !ok || n <= 0 {
		return time.Time{}, false
	}
	if n > 1e12 {
		return time.UnixMilli(n).UTC(), true
	}
	return time.Unix(n, 0).UTC(), true
}

// absURL hanya menerima URL http(s) absolut (kontrak: URL media absolut).
func absURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return s
}

// cleanLang kode bahasa 2–3 huruf; kode semu X (und, qme, zxx, …) dibuang.
func cleanLang(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) < 2 || len(s) > 3 {
		return ""
	}
	for _, r := range s {
		if r < 'a' || r > 'z' {
			return ""
		}
	}
	switch s {
	case "in": // kode lama ISO 639 yang masih dipakai X untuk bahasa Indonesia
		return "id"
	case "iw":
		return "he"
	case "und", "qme", "qht", "qam", "qct", "qst", "zxx", "art", "un":
		return ""
	}
	return s
}

// rfc3339 atribut akun "created": RFC3339 UTC.
func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

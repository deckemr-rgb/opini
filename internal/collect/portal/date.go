package portal

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Zona waktu Indonesia (offset tetap; tidak butuh tzdata).
var (
	WIB  = time.FixedZone("WIB", 7*3600)
	WITA = time.FixedZone("WITA", 8*3600)
	WIT  = time.FixedZone("WIT", 9*3600)
)

// Presisi tanggal (sama dengan RawItem.CreatedAtPrecision).
const (
	PrecExact    = "exact"
	PrecRelative = "relative"
	PrecDay      = "day"
	PrecUnknown  = "unknown"
)

var monthID = map[string]time.Month{
	"januari": time.January, "jan": time.January,
	"februari": time.February, "feb": time.February, "pebruari": time.February, "peb": time.February,
	"maret": time.March, "mar": time.March,
	"april": time.April, "apr": time.April,
	"mei": time.May, "may": time.May,
	"juni": time.June, "jun": time.June,
	"juli": time.July, "jul": time.July,
	"agustus": time.August, "agu": time.August, "agt": time.August, "ags": time.August, "aug": time.August,
	"september": time.September, "sep": time.September, "sept": time.September,
	"oktober": time.October, "okt": time.October, "oct": time.October,
	"november": time.November, "nov": time.November, "nop": time.November,
	"desember": time.December, "des": time.December, "dec": time.December,
}

var (
	reRelative = regexp.MustCompile(`(?i)(\d+|se)\s*(detik|menit|jam|hari|minggu|pekan|bulan|tahun)\s+(?:yang\s+)?lalu`)
	reAbsolute = regexp.MustCompile(`(?i)(\d{1,2})\s+([a-z]+)\.?\s+(\d{4})(?:\D+?(\d{1,2})[:.](\d{2})(?:[:.](\d{2}))?)?`)
	reNumeric  = regexp.MustCompile(`(\d{1,2})[/-](\d{1,2})[/-](\d{4})(?:\D+?(\d{1,2})[:.](\d{2}))?`)
)

// ParseIndoDate mengurai tanggal berformat Indonesia yang lazim di portal berita:
//
//	"Senin, 30 Nov 2026 14:05 WIB", "30 November 2026 - 15:16 WIB", "29 November 2026, 23:00",
//	"26 November 2026" (presisi day), "30/11/2026 14:05", "2 jam yang lalu" / "4 jam lalu" (relative),
//	"baru saja", "kemarin".
//
// now dipakai untuk tanggal relatif. Zona default WIB. ok=false bila tidak dikenali.
func ParseIndoDate(s string, now time.Time) (t time.Time, precision string, ok bool) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return time.Time{}, PrecUnknown, false
	}
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "baru saja") || strings.Contains(low, "barusan"):
		return now, PrecRelative, true
	case strings.HasPrefix(low, "kemarin"):
		return now.Add(-24 * time.Hour), PrecRelative, true
	}
	if m := reRelative.FindStringSubmatch(low); m != nil {
		n := 1
		if m[1] != "se" {
			n, _ = strconv.Atoi(m[1])
		}
		var d time.Duration
		switch m[2] {
		case "detik":
			d = time.Second
		case "menit":
			d = time.Minute
		case "jam":
			d = time.Hour
		case "hari":
			d = 24 * time.Hour
		case "minggu", "pekan":
			d = 7 * 24 * time.Hour
		case "bulan":
			d = 30 * 24 * time.Hour
		case "tahun":
			d = 365 * 24 * time.Hour
		}
		return now.Add(-time.Duration(n) * d), PrecRelative, true
	}
	loc := zoneOf(low)
	if m := reAbsolute.FindStringSubmatch(low); m != nil {
		mon, found := monthID[m[2]]
		if found {
			day, _ := strconv.Atoi(m[1])
			year, _ := strconv.Atoi(m[3])
			if m[4] == "" {
				return time.Date(year, mon, day, 0, 0, 0, 0, loc), PrecDay, true
			}
			hh, _ := strconv.Atoi(m[4])
			mm, _ := strconv.Atoi(m[5])
			ss, _ := strconv.Atoi(m[6])
			return time.Date(year, mon, day, hh, mm, ss, 0, loc), PrecExact, true
		}
	}
	if m := reNumeric.FindStringSubmatch(low); m != nil {
		day, _ := strconv.Atoi(m[1])
		mon, _ := strconv.Atoi(m[2])
		year, _ := strconv.Atoi(m[3])
		if mon >= 1 && mon <= 12 {
			if m[4] == "" {
				return time.Date(year, time.Month(mon), day, 0, 0, 0, 0, loc), PrecDay, true
			}
			hh, _ := strconv.Atoi(m[4])
			mm, _ := strconv.Atoi(m[5])
			return time.Date(year, time.Month(mon), day, hh, mm, 0, 0, loc), PrecExact, true
		}
	}
	return time.Time{}, PrecUnknown, false
}

func zoneOf(low string) *time.Location {
	switch {
	case strings.Contains(low, "wita"):
		return WITA
	case strings.Contains(low, " wit"):
		return WIT
	}
	return WIB
}

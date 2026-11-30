// Package web berisi helper bersama lapisan web. File ini: formatter angka & tanggal Indonesia.
// Port 1:1 ada di web/static/js/format.js; keduanya diuji dengan testdata/format_cases.json.
package web

import (
	"strconv"
	"strings"
	"time"
)

// WIB zona waktu tampilan (UTC+7, tanpa DST).
var WIB = time.FixedZone("WIB", 7*3600)

var namaBulan = [12]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

// FormatRingkas memformat bilangan bulat secara ringkas gaya Indonesia:
//
//	999 → "999", 3400 → "3,4rb", 1_200_000 → "1,2jt", 1_200_000_000 → "1,2M".
//
// Aturan: satu desimal dengan koma, ",0" dibuang. Desimal DIPOTONG (truncate, bukan dibulatkan),
// mis. 3499 → "3,4rb" dan 999_999 → "999,9rb". Karena dipotong, nilai di satu satuan tidak pernah
// mencapai 1000 (batas satuan berikutnya persis di 1e3/1e6/1e9), jadi aturan "naik satuan bila hasil
// mencapai 1000" otomatis terpenuhi oleh pemilihan satuan. Satuan tertinggi adalah "M" (miliar);
// ≥ 1 triliun tetap memakai "M" dengan pemisah ribuan, mis. 1_500_000_000_000 → "1.500M".
// Bilangan negatif diberi awalan "-".
func FormatRingkas(n int64) string {
	if n < 0 {
		if n == -n { // math.MinInt64
			return "-" + FormatRingkas(-(n + 1))
		}
		return "-" + FormatRingkas(-n)
	}
	var unit int64
	var suf string
	switch {
	case n < 1_000:
		return strconv.FormatInt(n, 10)
	case n < 1_000_000:
		unit, suf = 1_000, "rb"
	case n < 1_000_000_000:
		unit, suf = 1_000_000, "jt"
	default:
		unit, suf = 1_000_000_000, "M"
	}
	whole := n / unit
	tenth := (n % unit) / (unit / 10)
	s := FormatPenuh(whole)
	if tenth > 0 {
		s += "," + strconv.FormatInt(tenth, 10)
	}
	return s + suf
}

// FormatPenuh memformat bilangan bulat dengan pemisah ribuan titik: 1834 → "1.834".
func FormatPenuh(n int64) string {
	neg := n < 0
	var u uint64
	if neg {
		u = uint64(-(n + 1)) + 1
	} else {
		u = uint64(n)
	}
	d := strconv.FormatUint(u, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i := 0; i < len(d); i++ {
		if i > 0 && (len(d)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteByte(d[i])
	}
	return b.String()
}

// FormatTanggalBadge → "1 Okt 26" dalam WIB.
func FormatTanggalBadge(t time.Time) string {
	w := t.In(WIB)
	return strconv.Itoa(w.Day()) + " " + namaBulan[w.Month()-1] + " " + pad2(w.Year()%100)
}

// FormatRelatif waktu relatif terhadap now:
// < 1 menit (atau di masa depan) → "baru saja"; < 1 jam → "5 mnt"; < 24 jam → "2 jam";
// selebihnya berdasar selisih hari kalender WIB: 1 → "kemarin", 2–6 → "3 hari",
// ≥ 7 → tanggal badge ("1 Okt 26").
func FormatRelatif(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "baru saja"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " mnt"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " jam"
	}
	days := hariKalender(now) - hariKalender(t)
	switch {
	case days <= 1:
		return "kemarin"
	case days < 7:
		return strconv.FormatInt(days, 10) + " hari"
	}
	return FormatTanggalBadge(t)
}

// hariKalender nomor hari kalender (WIB) sejak epoch.
func hariKalender(t time.Time) int64 {
	sec := t.Unix() + 7*3600
	if sec < 0 {
		return (sec - 86399) / 86400
	}
	return sec / 86400
}

// FormatDurasi detik → "12:03" atau "1:02:03". Negatif dianggap 0.
func FormatDurasi(detik int64) string {
	if detik < 0 {
		detik = 0
	}
	h, m, s := detik/3600, (detik%3600)/60, detik%60
	if h > 0 {
		return strconv.FormatInt(h, 10) + ":" + pad2(int(m)) + ":" + pad2(int(s))
	}
	return strconv.FormatInt(m, 10) + ":" + pad2(int(s))
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

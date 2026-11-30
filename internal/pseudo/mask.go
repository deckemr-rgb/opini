package pseudo

import (
	"regexp"
	"strings"
)

// Pola PII. RE2 tidak punya lookbehind, jadi batas digit dicek manual di replaceBounded.
var (
	reEmail   = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`)
	reNPWPFmt = regexp.MustCompile(`\d{2}\.\d{3}\.\d{3}\.\d-\d{3}\.\d{3}`)
	reDigits  = regexp.MustCompile(`\d{15,16}`)
	rePhone   = regexp.MustCompile(`(?:\+62|62|0)[ .\-]?8\d(?:[ .\-]?\d){6,11}`)
)

func isDigitByte(b byte) bool { return b >= '0' && b <= '9' }

// boundedOK: karakter sebelum & sesudah kecocokan bukan digit, '+', atau pemisah angka yang diapit digit.
func boundedOK(s string, start, end int) bool {
	if start > 0 {
		p := s[start-1]
		if isDigitByte(p) || p == '+' {
			return false
		}
		if (p == '.' || p == ',' || p == '-') && start > 1 && isDigitByte(s[start-2]) {
			return false
		}
	}
	if end < len(s) {
		n := s[end]
		if isDigitByte(n) {
			return false
		}
		if (n == '.' || n == ',' || n == '-') && end+1 < len(s) && isDigitByte(s[end+1]) {
			return false
		}
	}
	return true
}

// replaceBounded mengganti kecocokan yang lolos boundedOK; repl mengembalikan "" untuk melewati.
func replaceBounded(s string, re *regexp.Regexp, repl func(m string) string) string {
	idx := re.FindAllStringIndex(s, -1)
	if len(idx) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range idx {
		if !boundedOK(s, m[0], m[1]) {
			continue
		}
		r := repl(s[m[0]:m[1]])
		if r == "" {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(r)
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func countDigits(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if isDigitByte(s[i]) {
			n++
		}
	}
	return n
}

func phoneLike(m string) bool {
	return strings.HasPrefix(m, "628") || strings.HasPrefix(m, "08")
}

// Mask menyamarkan PII sebelum ekspor/LLM: email → [EMAIL], NPWP (99.999.999.9-999.999 atau 15 digit)
// → [NPWP], NIK 16 digit → [NIK], telepon +62/62/08 (boleh spasi/titik/strip) → [TELEPON].
// Nominal rupiah, tahun, jam, dan persentase tidak disentuh.
func Mask(text string) string {
	if text == "" {
		return text
	}
	s := reEmail.ReplaceAllString(text, "[EMAIL]")
	s = replaceBounded(s, reNPWPFmt, func(string) string { return "[NPWP]" })
	s = replaceBounded(s, reDigits, func(m string) string {
		if phoneLike(m) {
			return "" // nomor 08…/628… diputuskan oleh pola telepon
		}
		if len(m) == 16 {
			return "[NIK]" // NPWP 16 digit (sejak 2024) = NIK
		}
		return "[NPWP]"
	})
	s = replaceBounded(s, rePhone, func(m string) string {
		if d := countDigits(m); d < 10 || d > 15 {
			return ""
		}
		return "[TELEPON]"
	})
	return s
}

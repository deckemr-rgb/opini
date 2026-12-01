package external

import (
	"sort"
	"strings"
)

// minSecretPart panjang minimum potongan rahasia yang diredaksi (nilai cookie/token pendek seperti "1"/"true"
// tidak diredaksi agar log tetap terbaca; token sesi nyata jauh lebih panjang).
const minSecretPart = 12

// redactor menyamarkan rahasia akun beserta potongan nilainya (nilai cookie auth_token/ct0/sessionid, token di
// JSON sesi) dari teks yang keluar dari worker (stderr, baris log, pesan galat). Worker/pustaka sering mencetak
// satu cookie saja (mis. header "Cookie: auth_token=…"), bukan rahasia utuh, jadi pencocokan utuh tidak cukup.
type redactor struct {
	parts []string // terurut dari yang terpanjang
}

func newRedactor(secret string) *redactor {
	if len(secret) < 8 {
		return &redactor{}
	}
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		// nama kunci/cookie & domain (".twitter.com", "expirationDate") tidak diredaksi: hanya potongan yang
		// mirip nilai token (mengandung angka, atau sangat panjang).
		if len(s) >= minSecretPart && (strings.ContainsAny(s, "0123456789") || len(s) >= 24) && !seen[s] {
			seen[s] = true
		}
	}
	seen[strings.TrimSpace(secret)] = true
	for _, f := range strings.FieldsFunc(secret, func(r rune) bool {
		switch r {
		case ';', ',', '=', '"', '\'', ':', '{', '}', '[', ']', '\t', '\n', '\r', ' ', '\\':
			return true
		}
		return false
	}) {
		add(f)
	}
	r := &redactor{parts: make([]string, 0, len(seen))}
	for s := range seen {
		r.parts = append(r.parts, s)
	}
	sort.Slice(r.parts, func(i, j int) bool { return len(r.parts[i]) > len(r.parts[j]) })
	return r
}

func (r *redactor) apply(s string) string {
	if r == nil {
		return s
	}
	for _, p := range r.parts {
		if strings.Contains(s, p) {
			s = strings.ReplaceAll(s, p, "[RAHASIA]")
		}
	}
	return s
}

package views

// orStrip "—" untuk string kosong (sel tabel tanpa nilai).
func orStrip(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

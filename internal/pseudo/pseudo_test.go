package pseudo

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func testKeys(t *testing.T) *Keys {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	k, err := NewKeys(base64.StdEncoding.EncodeToString(b))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestNewKeys(t *testing.T) {
	if _, err := NewKeys("bukan-base64!!"); err == nil {
		t.Fatal("harus galat untuk base64 rusak")
	}
	if _, err := NewKeys(base64.StdEncoding.EncodeToString(make([]byte, 16))); err == nil {
		t.Fatal("harus galat untuk kunci 16 byte")
	}
	if _, err := NewKeys(base64.RawURLEncoding.EncodeToString(make([]byte, 32))); err != nil {
		t.Fatalf("raw url base64 harus diterima: %v", err)
	}
}

func TestSealOpen(t *testing.T) {
	k := testKeys(t)
	plain := []byte("budi_santoso ꦲꦏ꧀ꦱꦫ 😀")
	a, err := k.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := k.Seal(plain)
	if bytes.Equal(a, b) {
		t.Fatal("nonce harus acak: dua ciphertext identik")
	}
	if bytes.Contains(a, plain) {
		t.Fatal("ciphertext memuat plaintext")
	}
	got, err := k.Open(a)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("Open = %q, %v", got, err)
	}
	a[len(a)-1] ^= 1
	if _, err := k.Open(a); err == nil {
		t.Fatal("ciphertext dirusak harus galat")
	}
	if _, err := k.Open([]byte{1, 2}); err == nil {
		t.Fatal("ciphertext pendek harus galat")
	}
	other := testKeys(t)
	if _, err := other.Open(b); err == nil {
		t.Fatal("kunci lain harus gagal membuka")
	}
	if v, err := k.SealString(""); v != nil || err != nil {
		t.Fatal("SealString kosong harus nil")
	}
}

func TestLookupAndAuthorHash(t *testing.T) {
	k := testKeys(t)
	if !bytes.Equal(k.Lookup("x", "Budi"), k.Lookup("x", "budi")) {
		t.Fatal("Lookup harus case-insensitive")
	}
	if bytes.Equal(k.Lookup("x", "budi"), k.Lookup("tiktok", "budi")) {
		t.Fatal("platform harus membedakan")
	}
	if len(k.Lookup("x", "budi")) != 32 {
		t.Fatal("panjang HMAC harus 32")
	}
	s1 := bytes.Repeat([]byte{1}, 32)
	s2 := bytes.Repeat([]byte{2}, 32)
	if bytes.Equal(AuthorHash(s1, "x", "budi"), AuthorHash(s2, "x", "budi")) {
		t.Fatal("scope berbeda harus hash berbeda")
	}
	if !bytes.Equal(AuthorHash(s1, "x", "BUDI"), AuthorHash(s1, "x", "budi")) {
		t.Fatal("AuthorHash harus case-insensitive")
	}
	if bytes.Equal(AuthorHash(k.Instance, "x", "budi"), AuthorHash(s1, "x", "budi")) {
		t.Fatal("kunci berbeda harus hash berbeda")
	}
}

func TestMask(t *testing.T) {
	cases := []struct{ in, want string }{
		{"NIK saya 3201234567890123 ya", "NIK saya [NIK] ya"},
		{"hubungi 081234567890", "hubungi [TELEPON]"},
		{"hubungi 0812-3456-7890.", "hubungi [TELEPON]."},
		{"hubungi 0812 3456 7890 sekarang", "hubungi [TELEPON] sekarang"},
		{"wa +62 812 3456 7890", "wa [TELEPON]"},
		{"wa +6281234567890", "wa [TELEPON]"},
		{"wa 6281234567890", "wa [TELEPON]"},
		{"wa 0812.3456.789", "wa [TELEPON]"},
		{"email budi.s@gmail.com dong", "email [EMAIL] dong"},
		{"mail ke a_b+c@kantor.go.id", "mail ke [EMAIL]"},
		{"NPWP 12.345.678.9-012.345 kantor", "NPWP [NPWP] kantor"},
		{"NPWP 123456789012345", "NPWP [NPWP]"},
		// tidak boleh dimask
		{"harga Rp 1.000.000 saja", "harga Rp 1.000.000 saja"},
		{"Rp1.250.000.000,00", "Rp1.250.000.000,00"},
		{"tahun 2024 dan 2025", "tahun 2024 dan 2025"},
		{"pukul 08.30 WIB, 08:45, 20.00", "pukul 08.30 WIB, 08:45, 20.00"},
		{"naik 62% dari 08 persen", "naik 62% dari 08 persen"},
		{"tanggal 08-12-2024", "tanggal 08-12-2024"},
		{"skor 0,82 dan 0.85", "skor 0,82 dan 0.85"},
		{"angka 12345678901234567890 panjang", "angka 12345678901234567890 panjang"},
		{"", ""},
	}
	for _, c := range cases {
		if got := Mask(c.in); got != c.want {
			t.Errorf("Mask(%q) = %q, mau %q", c.in, got, c.want)
		}
	}
}

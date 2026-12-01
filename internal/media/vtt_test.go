package media

import (
	"os"
	"strings"
	"testing"
)

func parseFile(t *testing.T, name string) string {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := ParseVTT(f)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return s
}

func TestParseVTTOtomatisBergulir(t *testing.T) {
	got := parseFile(t, "auto.id.vtt")
	want := "harga beras naik lagi warga pasar mengeluh & protes pemerintah berjanji turun tangan"
	if got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
}

func TestParseVTTManual(t *testing.T) {
	got := parseFile(t, "manual.id.vtt")
	want := "Selamat malam, pemirsa. Banjir melanda Kecamatan Batangtoru sejak pagi. > Kami butuh bantuan segera."
	if got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	if strings.Contains(got, "redaksi") || strings.Contains(got, "yellow") {
		t.Fatal("blok NOTE/STYLE ikut")
	}
}

func TestParseVTTGalat(t *testing.T) {
	if _, err := ParseVTT(strings.NewReader("")); err == nil {
		t.Fatal("berkas kosong mestinya galat")
	}
	if _, err := ParseVTT(strings.NewReader("1\n00:00:01.000 --> 00:00:02.000\nhalo\n")); err == nil {
		t.Fatal("tanpa header WEBVTT mestinya galat")
	}
	if got := parseFile(t, "bom.vtt"); got != "halo" {
		t.Fatalf("BOM: %q", got)
	}
	s, err := ParseVTT(strings.NewReader("WEBVTT\n\n"))
	if err != nil || s != "" {
		t.Fatalf("tanpa cue: %q %v", s, err)
	}
}

func TestParseVTTBatas(t *testing.T) {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	line := strings.Repeat("kata ", 199) + "akhir"
	for i := 0; i < 400; i++ {
		b.WriteString("00:00:01.000 --> 00:00:02.000\n")
		b.WriteString(line)
		b.WriteString(string(rune('a' + i%26)))
		b.WriteString("\n\n")
	}
	s, err := ParseVTT(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(s)); n > MaxTranscriptRunes || n < MaxTranscriptRunes-2000 {
		t.Fatalf("panjang %d", n)
	}
}

func TestJoinSegments(t *testing.T) {
	got := JoinSegments([]string{" Kecamatan Bat", "angboru,", " Kabupaten\nTapanuli", "", "  Selatan. "})
	if got != "Kecamatan Batangboru, Kabupaten Tapanuli Selatan." {
		t.Fatalf("%q", got)
	}
}

func TestLimitRunes(t *testing.T) {
	if LimitRunes("abc", 5) != "abc" {
		t.Fatal("tidak dipotong")
	}
	if got := LimitRunes("satu dua tiga empat", 12); got != "satu dua" {
		t.Fatalf("%q", got)
	}
}

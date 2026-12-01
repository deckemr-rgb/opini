// Package media: transkrip video (KONSEP §4 `media/`, §7 langkah 7): subtitle yt-dlp dulu, kalau tidak
// ada audio diunduh (yt-dlp -x → ffmpeg WAV 16 kHz mono) lalu ditranskripsi whisper-server yang dinyalakan
// sesuai permintaan oleh WhisperManager. Paket ini tanpa DB; penyimpanan & antrean ada di internal/jobs.
package media

import (
	"bufio"
	"fmt"
	"html"
	"io"
	"regexp"
	"strings"
)

// bom penanda urutan byte UTF-8 di awal berkas.
const bom = string(rune(0xFEFF))

// MaxTranscriptRunes batas panjang teks transkrip yang disimpan (subtitle video berjam-jam).
const MaxTranscriptRunes = 200_000

var (
	// tag inline WebVTT: <00:00:01.234>, <c>, </c>, <c.colorE5E5E5>, <v Nama>, <i>, <b>, <u>, <lang id>, <ruby>…
	vttTag = regexp.MustCompile(`<[^>]*>`)
	// baris waktu cue: "00:00:01.000 --> 00:00:03.000 align:start position:0%"
	vttTiming = regexp.MustCompile(`^\s*(\d+:)?\d{1,2}:\d{2}[.,]\d{3}\s+-->\s+(\d+:)?\d{1,2}:\d{2}[.,]\d{3}`)
	spaces    = regexp.MustCompile(`\s+`)
)

// ParseVTT mengubah WebVTT (subtitle manual atau caption otomatis YouTube) menjadi teks polos.
//   - Header WEBVTT, blok NOTE/STYLE/REGION, nomor/ID cue, dan baris waktu dibuang.
//   - Tag inline (<c>, <00:00:01.000>, <v …>) dibuang dan entitas HTML didekode.
//   - Caption otomatis YouTube "bergulir": setiap cue mengulang baris cue sebelumnya. Baris yang sama
//     dengan baris terakhir yang sudah diambil dilewati, jadi setiap kalimat hanya muncul sekali.
//   - Penanda non-ucapan seperti [Musik] / [Tepuk tangan] dibuang.
//
// Teks dibatasi MaxTranscriptRunes.
func ParseVTT(r io.Reader) (string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	var (
		out      []string
		last     string
		inCue    bool
		skipBlk  bool
		first    = true
		runes    int
		sawCue   bool
		truncate bool
	)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if first {
			first = false
			line = strings.TrimPrefix(line, bom)
			if !strings.HasPrefix(line, "WEBVTT") {
				return "", fmt.Errorf("vtt: header WEBVTT tidak ada")
			}
			skipBlk = true // sisa blok header (Kind:, Language:)
			continue
		}
		// Baris pemisah = baris kosong persis. Caption otomatis YouTube memuat baris berisi satu spasi DI DALAM
		// cue; itu bukan akhir cue.
		if line == "" {
			inCue, skipBlk = false, false
			continue
		}
		if skipBlk {
			continue
		}
		if !inCue {
			t := strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(t, "NOTE"), strings.HasPrefix(t, "STYLE"), strings.HasPrefix(t, "REGION"):
				skipBlk = true
			case vttTiming.MatchString(t):
				inCue, sawCue = true, true
			}
			// selain itu: ID cue (baris sebelum waktu) — dilewati
			continue
		}
		txt := cleanCueLine(line)
		if txt == "" || txt == last {
			continue
		}
		last = txt
		if truncate {
			continue
		}
		n := len([]rune(txt)) + 1
		if runes+n > MaxTranscriptRunes {
			truncate = true
			continue
		}
		runes += n
		out = append(out, txt)
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("vtt: baca: %w", err)
	}
	if first {
		return "", fmt.Errorf("vtt: berkas kosong")
	}
	if !sawCue {
		return "", nil
	}
	return strings.Join(out, " "), nil
}

// cleanCueLine membuang tag, mendekode entitas, membuang penanda [..] non-ucapan, merapikan spasi.
func cleanCueLine(s string) string {
	s = vttTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, " ", " ")
	t := strings.TrimSpace(spaces.ReplaceAllString(s, " "))
	if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && !strings.Contains(t[1:len(t)-1], "[") {
		return ""
	}
	if t == "♪" || t == "♪♪" {
		return ""
	}
	return t
}

// JoinSegments menggabungkan teks segmen whisper. whisper.cpp memberi spasi di awal segmen yang dimulai
// kata baru; segmen tanpa spasi awal adalah lanjutan kata yang terpotong ("Bat" + "angboru"), jadi
// disambung langsung. Spasi/baris baru di dalam teks dirapikan menjadi satu spasi.
func JoinSegments(segs []string) string {
	var b strings.Builder
	for _, s := range segs {
		if s == "" {
			continue
		}
		b.WriteString(s)
	}
	return strings.TrimSpace(spaces.ReplaceAllString(b.String(), " "))
}

// LimitRunes memotong s menjadi paling banyak n rune (di batas spasi terakhir bila ada).
func LimitRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut)
}

// Package ingest: normalisasi teks, MinHash, ekstraksi tautan, highlight, dan upsert item ke DB.
package ingest

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/opini-riset/opini/data"
)

// TeamDictPath lokasi kamus slang tim (opsional), dimuat lewat LoadDict saat startup.
const TeamDictPath = `E:\opini-data\dict\slang_tim.tsv`

var (
	reURL     = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
	reMention = regexp.MustCompile(`@[\p{L}\p{N}_.]+`)
)

var dict = struct {
	sync.RWMutex
	slang map[string]string
	stop  map[string]bool
}{slang: map[string]string{}, stop: map[string]bool{}}

func init() {
	_ = parseSlang(strings.NewReader(data.SlangTSV), dict.slang)
	for _, l := range strings.Split(data.StopwordsTXT, "\n") {
		l = strings.TrimSpace(strings.ToLower(l))
		if l != "" && !strings.HasPrefix(l, "#") {
			dict.stop[l] = true
		}
	}
}

func parseSlang(r io.Reader, into map[string]string) error {
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		l := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, ok := strings.Cut(l, "\t")
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.ToLower(strings.TrimSpace(v))
		if !ok || k == "" || v == "" {
			continue
		}
		into[k] = v
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("baca kamus baris %d: %w", n, err)
	}
	return nil
}

// LoadDict menambahkan kamus slang tim (format sama dengan data/slang_id.tsv) ke kamus aktif.
// Entri tim menimpa entri bawaan. File tidak ada → nil (kamus tim opsional).
func LoadDict(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("buka kamus %s: %w", path, err)
	}
	defer f.Close()
	m := map[string]string{}
	if err := parseSlang(f, m); err != nil {
		return fmt.Errorf("kamus %s: %w", path, err)
	}
	dict.Lock()
	for k, v := range m {
		dict.slang[k] = v
	}
	dict.Unlock()
	return nil
}

// IsStopword true bila w (huruf kecil) stopword.
func IsStopword(w string) bool {
	dict.RLock()
	defer dict.RUnlock()
	return dict.stop[w]
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r)
}

// splitWords memecah teks huruf kecil menjadi kata; tanda hubung di antara huruf dipertahankan (kupu-kupu).
func splitWords(s string) []string {
	rs := []rune(s)
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.Trim(string(cur), "-"))
			cur = cur[:0]
		}
	}
	for i, r := range rs {
		switch {
		case isWordRune(r):
			cur = append(cur, r)
		case r == '-' && len(cur) > 0 && i+1 < len(rs) && isWordRune(rs[i+1]):
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	res := out[:0]
	for _, w := range out {
		if w != "" {
			res = append(res, w)
		}
	}
	return res
}

// NormalizeText menghasilkan text_norm: huruf kecil, URL & @mention dihapus, #tag → tag, tanda baca
// jadi spasi, slang diganti bentuk baku, spasi dirapikan.
func NormalizeText(s string) string {
	if s == "" {
		return ""
	}
	s = reURL.ReplaceAllString(s, " ")
	s = reMention.ReplaceAllString(s, " ")
	s = strings.ToLower(s)
	words := splitWords(s)
	dict.RLock()
	for i, w := range words {
		if v, ok := dict.slang[w]; ok {
			words[i] = v
		}
	}
	dict.RUnlock()
	return strings.Join(words, " ")
}

// Tokens memecah text_norm menjadi token (kata), termasuk stopword.
func Tokens(textNorm string) []string {
	return splitWords(textNorm)
}

func isNumeric(w string) bool {
	for _, r := range w {
		if !unicode.IsNumber(r) && r != '-' {
			return false
		}
	}
	return true
}

func contentWord(w string) bool {
	return len([]rune(w)) >= 2 && !isNumeric(w) && !IsStopword(w)
}

// TermCount frekuensi satu istilah (unigram atau bigram).
type TermCount struct {
	Term  string
	Count int
}

// TopTerms menghitung n istilah teratas (unigram + bigram tanpa stopword) dari kumpulan text_norm.
// Bigram dibentuk dari dua kata konten yang bersebelahan. Urut frekuensi menurun lalu alfabet.
func TopTerms(texts []string, n int) []TermCount {
	counts := map[string]int{}
	for _, t := range texts {
		toks := Tokens(t)
		for i, w := range toks {
			if !contentWord(w) {
				continue
			}
			counts[w]++
			if i+1 < len(toks) && contentWord(toks[i+1]) {
				counts[w+" "+toks[i+1]]++
			}
		}
	}
	out := make([]TermCount, 0, len(counts))
	for k, v := range counts {
		if strings.Contains(k, " ") && v < 2 {
			continue // bigram tunggal = derau
		}
		out = append(out, TermCount{Term: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Term < out[j].Term
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

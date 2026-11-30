package ingest

import (
	"strings"
	"unicode"

	"github.com/opini-riset/opini/internal/web/views"
)

const ellipsis = "…"

func lowerRunes(s string) []rune {
	rs := []rune(s)
	for i, r := range rs {
		rs[i] = unicode.ToLower(r)
	}
	return rs
}

func prepTerms(terms []string) [][]rune {
	var out [][]rune
	for _, t := range terms {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		out = append(out, lowerRunes(t))
	}
	return out
}

func hasPrefixRunes(s []rune, at int, p []rune) bool {
	if at+len(p) > len(s) {
		return false
	}
	for j, r := range p {
		if s[at+j] != r {
			return false
		}
	}
	return true
}

// findMatches mengembalikan rentang [start,end) rune yang cocok (tak tumpang tindih, terpanjang dulu).
func findMatches(low []rune, terms [][]rune) [][2]int {
	var out [][2]int
	for i := 0; i < len(low); {
		best := 0
		for _, t := range terms {
			if len(t) > best && hasPrefixRunes(low, i, t) {
				best = len(t)
			}
		}
		if best > 0 {
			out = append(out, [2]int{i, i + best})
			i += best
			continue
		}
		i++
	}
	return out
}

// Highlight memecah text menjadi segmen dengan Mark=true pada kecocokan term (case-insensitive, teks
// asli dipertahankan). Bila lebih panjang dari maxRunes (>0), teks dipotong menjadi jendela ≤maxRunes
// yang memuat kecocokan pertama, ditandai "…" di sisi yang terpotong.
func Highlight(text string, terms []string, maxRunes int) []views.Seg {
	rs := []rune(text)
	if len(rs) == 0 {
		return nil
	}
	low := make([]rune, len(rs))
	for i, r := range rs {
		low[i] = unicode.ToLower(r)
	}
	matches := findMatches(low, prepTerms(terms))

	start, end := 0, len(rs)
	if maxRunes > 0 && len(rs) > maxRunes {
		if len(matches) > 0 && matches[0][1] > maxRunes {
			// geser jendela agar kecocokan pertama terlihat dengan sedikit konteks sebelumnya
			ctx := maxRunes / 4
			start = matches[0][0] - ctx
			if start < 0 {
				start = 0
			}
			if matches[0][1]-start > maxRunes {
				start = matches[0][0]
			}
			// mundur ke awal kata bila memungkinkan
			for k := start; k > 0 && k > start-15 && start > 0; k-- {
				if unicode.IsSpace(rs[k-1]) {
					start = k
					break
				}
			}
			if matches[0][1]-start > maxRunes {
				start = matches[0][0]
			}
		}
		end = start + maxRunes
		if end > len(rs) {
			end = len(rs)
			start = end - maxRunes
		}
	}

	var segs []views.Seg
	add := func(s string, mark bool) {
		if s == "" {
			return
		}
		if n := len(segs); n > 0 && segs[n-1].Mark == mark {
			segs[n-1].Text += s
			return
		}
		segs = append(segs, views.Seg{Text: s, Mark: mark})
	}
	if start > 0 {
		add(ellipsis, false)
	}
	pos := start
	for _, m := range matches {
		ms, me := m[0], m[1]
		if me <= start || ms >= end {
			continue
		}
		if ms < start {
			ms = start
		}
		if me > end {
			me = end
		}
		add(string(rs[pos:ms]), false)
		add(string(rs[ms:me]), true)
		pos = me
	}
	add(string(rs[pos:end]), false)
	if end < len(rs) {
		add(ellipsis, false)
	}
	return segs
}

func containsTerm(hay, norm, term string) bool {
	t := strings.ToLower(strings.TrimSpace(term))
	if t == "" {
		return false
	}
	if strings.Contains(hay, t) {
		return true
	}
	tn := NormalizeText(t)
	if tn != "" && strings.Contains(norm, tn) {
		return true
	}
	words := strings.Fields(tn)
	if len(words) < 2 {
		return false
	}
	for _, w := range words {
		if !strings.Contains(norm, w) && !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// WeakMatch true bila tidak satu pun term muncul di teks/judul (case-insensitive; term multi-kata
// dianggap muncul bila frasanya ada atau semua katanya ada). Tanpa term → false.
func WeakMatch(text, title string, terms []string) bool {
	hasTerm := false
	hay := strings.ToLower(title + " \n " + text)
	norm := NormalizeText(title + " \n " + text)
	for _, t := range terms {
		if strings.TrimSpace(t) == "" {
			continue
		}
		hasTerm = true
		if containsTerm(hay, norm, t) {
			return false
		}
	}
	return hasTerm
}

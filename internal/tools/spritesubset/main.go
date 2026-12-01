// Command spritesubset membuat subset sprite Lucide berisi hanya ikon yang dipakai aplikasi.
//
// Sumber: sprite lengkap lucide-static 1.84.0 (sha256 di-pin, disimpan di testdata/ agar tidak ikut
// di-embed). Ikon terpakai = setiap literal string (kutip ganda/tunggal/backtick) di *.templ, *.go,
// dan *.js milik aplikasi yang persis sama dengan id simbol sprite — termasuk nama ikon dinamis
// (platformIcon, Icon: "..." di view-model). Simbol alias (<use href="#lain"/>) ikut menyertakan
// targetnya. Kelebihan (kata biasa yang kebetulan sama dengan nama ikon, mis. "map") aman; kekurangan
// tidak, maka pemindaian sengaja longgar. Keluaran deterministik (urutan simbol = urutan sumber).
//
// Jalankan dari root repo (reproducible, tanpa jaringan):
//
//	go run ./internal/tools/spritesubset
//	go run ./internal/tools/spritesubset -check   # gagal bila berkas ter-commit tidak sama dengan hasil
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	srcPath = "internal/tools/spritesubset/testdata/lucide-sprite-1.84.0.svg"
	srcSHA  = "c6b4c8056a764cc337af02ced91bc2f89d5e9e71504aa985909e472a041335e6"
	// Nama berkas keluaran dipertahankan (dirujuk internal/web/views/helpers.go iconHref).
	outPath = "web/static/vendor/lucide-sprite-1.84.0.svg"
)

var (
	reSymbol  = regexp.MustCompile(`(?s)\n[ \t]*<symbol id="([^"]+)"[^>]*>.*?</symbol>`)
	reUse     = regexp.MustCompile(`<use href="#([^"]+)"`)
	reLiteral = regexp.MustCompile("[\"'`]([a-z0-9]+(?:-[a-z0-9]+)*)[\"'`]")
	// konteks yang pasti nama ikon: dipakai untuk memperingatkan ikon yang tidak ada di sprite
	reIconCtx = regexp.MustCompile(`(?:@Icon\(|Icon:\s*)"([a-z0-9-]+)"`)
)

// roots folder yang dipindai; vendor & aset hasil build dilewati.
var roots = []string{"internal", "cmd", "web"}

func main() {
	check := flag.Bool("check", false, "hanya periksa: keluar 1 bila "+outPath+" berbeda dari hasil subset")
	extra := flag.String("extra", "", "ikon tambahan dipisah koma (mis. untuk nama yang dirangkai saat runtime)")
	flag.Parse()
	if err := run(*check, *extra); err != nil {
		fmt.Fprintln(os.Stderr, "spritesubset:", err)
		os.Exit(1)
	}
}

func run(check bool, extra string) error {
	src, err := os.ReadFile(srcPath)
	if err != nil {
		return fmt.Errorf("baca sprite sumber: %w", err)
	}
	if h := sha256.Sum256(src); hex.EncodeToString(h[:]) != srcSHA {
		return fmt.Errorf("sha256 %s tidak cocok dengan pin %s", srcPath, srcSHA)
	}
	lits, iconCtx, err := scanLiterals()
	if err != nil {
		return err
	}
	for _, e := range strings.Split(extra, ",") {
		if e = strings.TrimSpace(e); e != "" {
			lits[e] = true
		}
	}
	out, kept, total, err := Subset(src, lits)
	if err != nil {
		return err
	}
	var missing []string
	ids := symbolIDs(src)
	for n := range iconCtx {
		if !ids[n] {
			missing = append(missing, n)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		fmt.Fprintf(os.Stderr, "peringatan: kemungkinan nama ikon tanpa simbol di sprite: %s\n", strings.Join(missing, ", "))
	}
	if check {
		cur, err := os.ReadFile(outPath)
		if err != nil {
			return fmt.Errorf("baca %s: %w", outPath, err)
		}
		if !bytes.Equal(cur, out) {
			return fmt.Errorf("%s tidak mutakhir; jalankan: go run ./internal/tools/spritesubset", outPath)
		}
		fmt.Printf("ok: %s mutakhir (%d/%d simbol, %d B)\n", outPath, len(kept), total, len(out))
		return nil
	}
	if err := os.WriteFile(outPath, out, 0o644); err != nil {
		return fmt.Errorf("tulis %s: %w", outPath, err)
	}
	fmt.Printf("%s: %d/%d simbol, %d B → %d B\nikon: %s\n", outPath, len(kept), total, len(src), len(out), strings.Join(kept, " "))
	return nil
}

// scanLiterals literal string kandidat dari kode aplikasi + literal dalam konteks ikon pasti.
func scanLiterals() (map[string]bool, map[string]bool, error) {
	lits, ctx := map[string]bool{}, map[string]bool{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			slash := filepath.ToSlash(p)
			if d.IsDir() {
				if d.Name() == "vendor" || d.Name() == "testdata" || d.Name() == "node_modules" || slash == "internal/tools/spritesubset" {
					return filepath.SkipDir
				}
				return nil
			}
			ext := filepath.Ext(p)
			if ext != ".go" && ext != ".templ" && ext != ".js" {
				return nil
			}
			if strings.HasSuffix(p, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return fmt.Errorf("baca %s: %w", p, err)
			}
			for _, m := range reLiteral.FindAllSubmatch(b, -1) {
				lits[string(m[1])] = true
			}
			if ext != ".js" && !strings.HasSuffix(p, "_templ.go") {
				for _, m := range reIconCtx.FindAllSubmatch(b, -1) {
					ctx[string(m[1])] = true
				}
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, nil, fmt.Errorf("pindai %s: %w", root, err)
		}
	}
	return lits, ctx, nil
}

func symbolIDs(src []byte) map[string]bool {
	ids := map[string]bool{}
	for _, m := range reSymbol.FindAllSubmatch(src, -1) {
		ids[string(m[1])] = true
	}
	return ids
}

// Subset menyisakan simbol yang id-nya ada di want (plus target alias secara transitif). Kepala
// (lisensi, <svg>, <defs>) dan ekor dipertahankan apa adanya.
func Subset(src []byte, want map[string]bool) (out []byte, kept []string, total int, err error) {
	locs := reSymbol.FindAllSubmatchIndex(src, -1)
	if len(locs) == 0 {
		return nil, nil, 0, errors.New("tidak ada <symbol> di sprite sumber")
	}
	body := map[string][]byte{}
	for _, l := range locs {
		body[string(src[l[2]:l[3]])] = src[l[0]:l[1]]
	}
	keep := map[string]bool{}
	var add func(id string)
	add = func(id string) {
		if keep[id] || body[id] == nil {
			return
		}
		keep[id] = true
		for _, m := range reUse.FindAllSubmatch(body[id], -1) {
			add(string(m[1]))
		}
	}
	for id := range want {
		add(id)
	}
	var b bytes.Buffer
	b.Write(src[:locs[0][0]])
	for _, l := range locs {
		id := string(src[l[2]:l[3]])
		if keep[id] {
			b.Write(src[l[0]:l[1]])
			kept = append(kept, id)
		}
	}
	b.Write(src[locs[len(locs)-1][1]:])
	return b.Bytes(), kept, len(locs), nil
}

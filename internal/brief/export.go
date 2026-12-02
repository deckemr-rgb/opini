package brief

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// literal escapes Markdown structure, Quarto shortcodes and Pandoc math.
func literal(s string) string {
	var b strings.Builder
	for _, r := range strings.Join(strings.Fields(s), " ") {
		if r < 128 && (unicode.IsPunct(r) || unicode.IsSymbol(r)) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
func renderText(d Document) string {
	var b strings.Builder
	b.WriteString("---\ntitle: Policy brief Opini\nlang: id\nexecute:\n  enabled: false\n---\n\n")
	fmt.Fprintf(&b, "%s\n\nSnapshot %d. Status %s.\n\n", literal(d.SurveyTitle), d.Snapshot, literal(d.Status))
	section := ""
	for _, l := range d.Lines {
		if section != l.Section {
			section = l.Section
			fmt.Fprintf(&b, "## %s\n\n", literal(section))
		}
		fmt.Fprintf(&b, "%s [%s](#ev-%d)\n\n", literal(l.Claim), literal(l.Citation()), l.Seq)
	}
	b.WriteString("## Keterbatasan dan metode\n\nContoh dipilih per kanal. Kesamaan antarkutipan tidak mengukur konsensus atau keterbelahan seluruh populasi.\n\nWacana daring hanya mencakup sumber yang terjangkau. Kanal tanpa filter tanggal merupakan sampel algoritmik.\n\n")
	failed, attempts := d.Rejected()
	fmt.Fprintf(&b, "Pemeriksaan menolak %d dari %d percobaan (%.1f%%). Manifest %s. Prompt %s. Model %s. NLI %s.\n\n", failed, attempts, float64(failed)*100/float64(max(attempts, 1)), d.SHA, literal(d.Method.Prompt), literal(d.Method.Model), literal(d.Method.NLI))
	if d.Method.Alpha != nil && d.Method.F1 != nil {
		fmt.Fprintf(&b, "Gerbang %s. Alpha %.3f. Macro-F1 %.3f.\n\n", literal(d.Method.Gate), *d.Method.Alpha, *d.Method.F1)
	}
	b.WriteString("## Bukti\n\n")
	for _, l := range d.Lines {
		fmt.Fprintf(&b, "### %s {#ev-%d}\n\n", literal(l.Citation()), l.Seq)
		switch l.Tag {
		case "p":
			fmt.Fprintf(&b, "%s\n\n%s\n\n", literal(l.Quote), literal(l.Reason))
		case "r":
			b.WriteString("Rekomendasi tim. " + literal(l.Reason) + "\n\n")
		default:
			b.WriteString(literal(l.Detail) + "\n\n")
		}
	}
	return b.String()
}
func Export(ctx context.Context, d Document, format, tmp string) ([]byte, error) {
	if d.Status != "final" {
		return nil, errors.New("ekspor tersedia setelah persetujuan final")
	}
	if format != "pdf" && format != "docx" {
		return nil, errors.New("format harus pdf atau docx")
	}
	dir, err := os.MkdirTemp(tmp, "brief-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "brief.qmd")
	if err := os.WriteFile(src, []byte(renderText(d)), 0600); err != nil {
		return nil, err
	}
	quarto, err := exec.LookPath("quarto")
	if err != nil {
		quarto = filepath.Join(filepath.Dir(tmp), "tools", "quarto-1.11.9", "bin", "quarto.exe")
		if _, err = os.Stat(quarto); err != nil {
			return nil, errors.New("program Quarto belum terpasang")
		}
	}
	target := format
	if format == "pdf" {
		target = "typst"
	}
	cmd := exec.CommandContext(ctx, quarto, "render", "brief.qmd", "--to", target, "--output", "brief."+format)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TMPDIR="+dir, "TEMP="+dir, "TMP="+dir, "XDG_CACHE_HOME="+dir, "DENO_DIR="+filepath.Join(dir, "deno"))
	if _, err := cmd.Output(); err != nil {
		return nil, fmt.Errorf("render Quarto brief %s: %w", strconv.FormatInt(d.ID, 10), err)
	}
	return os.ReadFile(filepath.Join(dir, "brief."+format))
}

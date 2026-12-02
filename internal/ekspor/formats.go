package ekspor

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

const dictionary = `# Kamus data

| Variabel | Definisi |
|---|---|
| post_id | Kunci post dalam snapshot, disimpan sebagai teks. |
| kanal | Platform asal. |
| bahasa | Kode bahasa pada saat snapshot dibuat. |
| author_hash | Pseudonim penulis dalam survei ini. Kosong bila tidak tersedia atau post ditarik. |
| teks | Teks yang telah disamarkan. Kosong untuk post ditarik. |
| url_public | Tautan publik dari snapshot. Kosong bila tautan tidak tersedia atau post ditarik. |
| sentimen | Kode kelas model menurut kodebuku. |
| model | Versi model sentimen pada snapshot. |
| waktu_utc | Waktu asli post dalam UTC, format RFC 3339. Kosong bila tidak diketahui. |
| ditarik | Status ketersediaan pada saat ekspor. |
`
const codebook = `Sentimen memakai 0 untuk belum tersedia, 1 untuk negatif, 2 untuk netral, dan 3 untuk positif. Kode 0 juga mencakup kelas model di luar ketiga kelas tersebut. Status ditarik memakai 0 untuk aktif dan 1 untuk ditarik. Berkas SPSS dan Stata menyimpan kode beserta label nilainya.
`
const method = `Unit observasi adalah satu post pada snapshot. Wacana daring yang terkumpul menggambarkan kanal yang diamati. Pemilihan kanal, jangkauan kolektor, waktu, dan status ketersediaan memengaruhi cakupan. Laporkan hasil per kanal. Label sentimen berasal dari model dan memerlukan validasi coder sebelum digunakan untuk klaim penelitian.

Penulis dipseudonimkan per survei. Data yang telah ditarik tetap dihitung, dengan teks, tautan, dan pseudonim dikosongkan. Hash merujuk pada manifest snapshot saat pembekuan. Proyeksi publik dapat berubah karena penarikan.

CSV memakai UTF-8 dengan BOM. Apostrof awal melindungi sel yang dapat dibaca sebagai formula. Parquet menyimpan data bertipe. NVivo memakai satu baris per post atau bagian teks, dengan kolom bagian mulai dari 1. Gabungkan baris berdasarkan post_id dan bagian. Lembar berikutnya dibuat saat batas baris Excel tercapai. SPSS/Stata dibagi per bagian hingga 10.000 post dengan target masukan 16 MiB dan kolom teks panjang dilanjutkan pada kolom bernomor _2, _3, dan seterusnya. Gabungkan bagian secara berurutan.

GEXF merekam relasi teramati dari post menuju kanal dan pseudonim penulis bila tersedia. Jumlah sisi tidak menunjukkan koordinasi atau dukungan antarpengguna.
`

type workbook struct {
	file       *excelize.File
	stream     *excelize.StreamWriter
	sheet, row int
}

func newWorkbook(dir string) (*workbook, error) {
	w := &workbook{file: excelize.NewFile(excelize.Options{TmpDir: dir})}
	if err := w.next(); err != nil {
		w.file.Close()
		return nil, err
	}
	return w, nil
}
func (w *workbook) next() error {
	if w.stream != nil {
		if err := w.stream.Flush(); err != nil {
			return err
		}
	}
	w.sheet++
	name := "Post" + strconv.Itoa(w.sheet)
	var err error
	if w.sheet == 1 {
		err = w.file.SetSheetName("Sheet1", name)
	} else {
		_, err = w.file.NewSheet(name)
	}
	if err != nil {
		return err
	}
	w.stream, err = w.file.NewStreamWriter(name)
	if err != nil {
		return err
	}
	header := make([]interface{}, 0, len(columns)+1)
	for _, col := range columns {
		header = append(header, col)
	}
	w.row = 1
	return w.stream.SetRow("A1", append(header, "bagian"))
}
func (w *workbook) add(cells []string) error {
	// Excel limits cells to 32767 characters. A 30000-byte UTF-8 window
	// also fits its UTF-16 limit and never splits a rune.
	part := 1
	remaining := append([]string(nil), cells...)
	for {
		if w.row >= 1048576 {
			if err := w.next(); err != nil {
				return err
			}
		}
		values := make([]interface{}, 0, len(columns)+1)
		more := false
		for i, s := range remaining {
			n := min(len(s), 30000)
			for n < len(s) && !utf8.RuneStart(s[n]) {
				n--
			}
			value := s[:n]
			remaining[i] = s[n:]
			if i != 4 && part > 1 && len(cells[i]) <= 30000 {
				value = cells[i]
			}
			values = append(values, value)
			more = more || remaining[i] != ""
		}
		w.row++
		if err := w.stream.SetRow("A"+strconv.Itoa(w.row), append(values, part)); err != nil {
			return err
		}
		if !more {
			return nil
		}
		part++
	}
}
func (w *workbook) save(path string) error {
	if err := w.stream.Flush(); err != nil {
		return err
	}
	return w.file.SaveAs(path)
}

// Separate streams permit writing valid GEXF (all nodes precede edges)
// without retaining the per-post graph in RAM.
type graph struct {
	nodes, edges *os.File
	n, e         *bufio.Writer
	seen         map[string]bool
}

func newGraph(dir string) (*graph, error) {
	n, err := os.Create(filepath.Join(dir, "nodes.xml"))
	if err != nil {
		return nil, err
	}
	e, err := os.Create(filepath.Join(dir, "edges.xml"))
	if err != nil {
		n.Close()
		return nil, err
	}
	return &graph{n, e, bufio.NewWriter(n), bufio.NewWriter(e), map[string]bool{}}, nil
}
func (g *graph) close() { g.nodes.Close(); g.edges.Close() }
func (g *graph) add(v record) error {
	id := "p:" + v.ID
	node := func(key, label string) error {
		return xml.NewEncoder(g.n).Encode(struct {
			XMLName xml.Name `xml:"node"`
			ID      string   `xml:"id,attr"`
			Label   string   `xml:"label,attr"`
		}{ID: key, Label: label})
	}
	if err := node(id, v.ID); err != nil {
		return err
	}
	for i, target := range []string{"kanal:" + v.Channel, "penulis:" + v.Author} {
		if i == 1 && v.Author == "" {
			continue
		}
		if !g.seen[target] {
			if err := node(target, target); err != nil {
				return err
			}
			g.seen[target] = true
		}
		if err := xml.NewEncoder(g.e).Encode(struct {
			XMLName xml.Name `xml:"edge"`
			ID      string   `xml:"id,attr"`
			Source  string   `xml:"source,attr"`
			Target  string   `xml:"target,attr"`
		}{ID: fmt.Sprintf("%s-%d", v.ID, i), Source: id, Target: target}); err != nil {
			return err
		}
	}
	return nil
}
func (g *graph) save(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	for i, part := range []*os.File{g.nodes, g.edges} {
		start := `<?xml version="1.0" encoding="UTF-8"?><gexf xmlns="http://gexf.net/1.3" version="1.3"><graph defaultedgetype="directed"><nodes>`
		if i == 1 {
			start = "</nodes><edges>"
		}
		if _, err = f.WriteString(start); err != nil {
			return err
		}
		if err = []*bufio.Writer{g.n, g.e}[i].Flush(); err != nil {
			return err
		}
		if _, err = part.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, err = io.Copy(f, part); err != nil {
			return err
		}
	}
	if _, err = f.WriteString("</edges></graph></gexf>"); err != nil {
		return err
	}
	return f.Close()
}

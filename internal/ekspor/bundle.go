// Package ekspor writes a public research bundle from a verified snapshot.
package ekspor

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/collect/external"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/snapshot"
	parquet "github.com/parquet-go/parquet-go"
)

// Post IDs are strings across all formats so spreadsheet and statistical
// software cannot round large database keys.
type record struct {
	ID        string `parquet:"post_id"`
	Channel   string `parquet:"kanal,dict"`
	Language  string `parquet:"bahasa,dict"`
	Author    string `parquet:"author_hash"`
	Text      string `parquet:"teks"`
	URL       string `parquet:"url_public"`
	Sentiment int32  `parquet:"sentimen"`
	Model     string `parquet:"model,dict"`
	Time      string `parquet:"waktu_utc"`
	Withdrawn int32  `parquet:"ditarik"`
}

var columns = []string{"post_id", "kanal", "bahasa", "author_hash", "teks", "url_public", "sentimen", "model", "waktu_utc", "ditarik"}

func project(r snapshot.Row) record {
	v := record{ID: strconv.FormatInt(r.PostID, 10), Channel: r.Channel, Language: r.Language, Author: r.AuthorHash,
		Text: pseudo.Mask(r.Text), URL: pseudo.ExportURL(r.PublicURL), Model: r.ModelVersion}
	switch strings.ToLower(r.Sentiment) {
	case "neg", "negative", "negatif":
		v.Sentiment = 1
	case "neu", "neutral", "netral":
		v.Sentiment = 2
	case "pos", "positive", "positif":
		v.Sentiment = 3
	}
	if r.CreatedAt != nil {
		v.Time = r.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	if r.Withdrawn {
		v.Withdrawn = 1
		v.Text, v.URL, v.Author = "", "", ""
	}
	return v
}
func (r record) cells() []string {
	return []string{r.ID, r.Channel, r.Language, r.Author, r.Text, r.URL, strconv.Itoa(int(r.Sentiment)), r.Model, r.Time, strconv.Itoa(int(r.Withdrawn))}
}

// Bundle returns a closed ZIP in a unique temporary directory. Call cleanup
// after successfully copying the archive. No raw database rows go to disk.
func Bundle(ctx context.Context, db *pgxpool.Pool, id int64, tmp, script string) (string, func(), error) {
	m, err := snapshot.Get(ctx, db, id)
	if err != nil {
		return "", nil, err
	}
	if err = os.MkdirAll(tmp, 0700); err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp(tmp, "ekspor-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	path, err := generate(ctx, dir, script, m, func(visit func(snapshot.Row) error) error { return snapshot.Walk(ctx, db, id, visit) })
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}

func generate(ctx context.Context, dir, script string, m snapshot.Manifest, walk func(func(snapshot.Row) error) error) (string, error) {
	output := filepath.Join(dir, "paket")
	if err := os.Mkdir(output, 0700); err != nil {
		return "", err
	}
	cf, err := os.Create(filepath.Join(output, "data.csv"))
	if err != nil {
		return "", err
	}
	defer cf.Close()
	if _, err = cf.WriteString("\uFEFF"); err != nil {
		return "", err
	}
	cw := csv.NewWriter(cf)
	if err = cw.Write(columns); err != nil {
		return "", err
	}
	pf, err := os.Create(filepath.Join(output, "data.parquet"))
	if err != nil {
		return "", err
	}
	defer pf.Close()
	pw := parquet.NewGenericWriter[record](pf, parquet.MaxRowsPerRowGroup(8192))
	jsonFile, err := os.CreateTemp(dir, "readstat-*.jsonl")
	if err != nil {
		return "", err
	}
	defer jsonFile.Close()
	buffer := bufio.NewWriter(jsonFile)
	enc := json.NewEncoder(buffer)
	x, err := newWorkbook(dir)
	if err != nil {
		return "", err
	}
	defer x.file.Close()
	g, err := newGraph(dir)
	if err != nil {
		return "", err
	}
	defer g.close()
	count := 0
	err = walk(func(row snapshot.Row) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		v := project(row)
		cells := v.cells()
		if err := enc.Encode(cells); err != nil {
			return err
		}
		if _, err := pw.Write([]record{v}); err != nil {
			return err
		}
		if err := x.add(cells); err != nil {
			return err
		}
		if err := g.add(v); err != nil {
			return err
		}
		for i, s := range cells {
			cells[i] = pseudo.CSVCell(s)
		}
		count++
		return cw.Write(cells)
	})
	if err != nil {
		return "", err
	}
	if count != m.Count {
		return "", fmt.Errorf("snapshot memuat %d baris, manifest %d", count, m.Count)
	}
	cw.Flush()
	if err = cw.Error(); err != nil {
		return "", err
	}
	if err = pw.Close(); err != nil {
		return "", err
	}
	if err = x.save(filepath.Join(output, "nvivo.xlsx")); err != nil {
		return "", err
	}
	if err = g.save(filepath.Join(output, "jaringan.gexf")); err != nil {
		return "", err
	}
	if err = buffer.Flush(); err != nil {
		return "", err
	}
	if _, err = jsonFile.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	cmd := exec.Command("uv", "run", "--locked", "--script", script, output)
	cmd.Stdin = jsonFile
	var result bytes.Buffer
	cmd.Stdout = &result
	err = external.RunBatch(ctx, cmd)
	if err != nil {
		return "", fmt.Errorf("konversi SPSS/Stata gagal (periksa lingkungan uv dan workers/readstat): %w", err)
	}
	var done struct {
		Type        string
		Rows, Parts int
	}
	if err = json.Unmarshal(result.Bytes(), &done); err != nil || done.Type != "done" || done.Rows != count || done.Parts < max(1, (count+9999)/10000) {
		return "", fmt.Errorf("ringkasan konversi SPSS/Stata tidak cocok")
	}
	meta, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	docs := map[string]string{"manifest.json": string(meta) + "\n", "kamus-data.md": dictionary, "kodebuku.md": fmt.Sprintf("# Kodebuku %s\n\n%s", m.Codebook, codebook),
		"metodologi.md": fmt.Sprintf("# Metodologi\n\nSurvei %d, snapshot %d, %d post. SHA-256 manifest sumber `%s`.\n\n%s", m.SurveyID, m.ID, count, m.SHA256, method)}
	for name, body := range docs {
		if err = os.WriteFile(filepath.Join(output, name), []byte(body), 0600); err != nil {
			return "", err
		}
	}
	path := filepath.Join(dir, fmt.Sprintf("opini-snapshot-%d.zip", m.ID))
	dest, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer dest.Close()
	z := zip.NewWriter(dest)
	if err = z.AddFS(os.DirFS(output)); err != nil {
		return "", err
	}
	if err = z.Close(); err != nil {
		return "", err
	}
	if err = dest.Close(); err != nil {
		return "", err
	}
	return path, nil
}

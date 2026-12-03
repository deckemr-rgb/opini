package retention

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/labelstudio"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Drain removes only managed files under their designated root. Entries remain
// pending on any error and must be drained before exposing a restored database.
func Drain(ctx context.Context, p *pgxpool.Pool, dir string) error {
	rows, err := p.Query(ctx, "SELECT kind,name FROM removal_queue ORDER BY kind,name")
	if err != nil {
		return err
	}
	type item struct{ Kind, Name string }
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
	if err != nil {
		return err
	}
	var failed int
	for _, it := range items {
		var err error
		switch it.Kind {
		case "ls":
			err = deleteLSTasks(ctx, dir, it.Name)
		case "archive", "thumbs", "raw", "media", "exports":
			base := filepath.Join(dir, it.Kind)
			name := filepath.FromSlash(it.Name)
			if filepath.IsAbs(name) {
				name, err = filepath.Rel(base, name)
			}
			if err == nil && (!filepath.IsLocal(name) || name == ".") {
				err = errors.New("jalur salinan di luar direktori terkelola")
			}
			if err == nil {
				var root *os.Root
				root, err = os.OpenRoot(base)
				if err == nil {
					info, statErr := root.Lstat(name)
					err = statErr
					if err == nil && !info.Mode().IsRegular() {
						err = errors.New("salinan bukan berkas biasa")
					}
					if err == nil {
						err = root.Remove(name)
					}
					root.Close()
				}
				if errors.Is(err, os.ErrNotExist) {
					err = nil
				}
			}
		default:
			err = errors.New("jenis salinan tidak dikenal")
		}
		if err != nil {
			failed++
			continue
		}
		if _, err = p.Exec(ctx, "DELETE FROM removal_queue WHERE kind=$1 AND name=$2", it.Kind, it.Name); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d salinan masih menunggu penghapusan; periksa removal_queue dan koneksi Label Studio", failed)
	}
	return nil
}

func deleteLSTasks(ctx context.Context, dir, name string) error {
	token, err := labelstudio.LoadToken(filepath.Join(dir, "secrets"))
	if err != nil {
		return err
	}
	client, err := labelstudio.New(labelstudio.URLFromEnv(), token, labelstudio.Options{})
	if err != nil {
		return err
	}
	parts := strings.Split(name, "/")
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || id <= 0 {
		return errors.New("id tugas tidak sah")
	}
	if len(parts) == 1 {
		return client.DeleteTask(ctx, id)
	}
	if len(parts) != 3 {
		return errors.New("referensi tugas tidak sah")
	}
	tasks, err := client.Export(ctx, id, true)
	var api *labelstudio.APIError
	if errors.As(err, &api) && api.Status == 404 {
		return nil
	}
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if fmt.Sprint(task.Data["batch_id"]) == parts[1] && fmt.Sprint(task.Data["post_pk"]) == parts[2] {
			if err := client.DeleteTask(ctx, task.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func managedDigest(dir, kind, name string) (string, error) {
	switch kind {
	case "raw", "thumbs", "media", "archive", "exports":
	default:
		return "", errors.New("jenis salinan tidak sah")
	}
	base := filepath.Join(dir, kind)
	name = filepath.FromSlash(name)
	if filepath.IsAbs(name) {
		var err error
		name, err = filepath.Rel(base, name)
		if err != nil {
			return "", err
		}
	}
	if !filepath.IsLocal(name) || name == "." {
		return "", errors.New("lokasi salinan di luar direktori terkelola")
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return "", err
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("salinan terkelola bukan berkas biasa")
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

package retention

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/labelstudio"
	"os"
	"path/filepath"
	"strconv"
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
			var id int64
			id, err = strconv.ParseInt(it.Name, 10, 64)
			if err == nil {
				var token string
				token, err = labelstudio.LoadToken(filepath.Join(dir, "secrets"))
				if err == nil {
					var c *labelstudio.Client
					c, err = labelstudio.New(labelstudio.URLFromEnv(), token, labelstudio.Options{})
					if err == nil {
						err = c.DeleteTask(ctx, id)
					}
				}
			}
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
					err = root.Remove(name)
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

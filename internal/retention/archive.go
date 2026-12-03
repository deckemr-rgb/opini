package retention

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/pseudo"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// An archive is scoped to a citation whose frozen proof has not been purged.
const validCitation = `EXISTS(SELECT 1 FROM brief_lines l JOIN briefs b ON b.id=l.brief_id
 JOIN snapshot_records sr ON sr.snapshot_id=b.snapshot_id AND sr.post_pk=p.post_pk
 WHERE l.tag='p' AND l.ref=p.post_pk::text AND sr.public_sha256 IS NULL AND NOT coalesce((sr.payload->>'withdrawn')::bool,false))`

func archiveName(pk int64) string { return strconv.FormatInt(pk, 10) + ".warc.gcm" }
func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Capture stores the masked text Opini actually collected, as a WARC resource.
// It never executes remote JavaScript or fetches an authenticated page.
func Capture(ctx context.Context, p *pgxpool.Pool, dir string, pk int64) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var text string
	err = tx.QueryRow(ctx, `SELECT coalesce(nullif(text,''),title,'') FROM posts p WHERE post_pk=$1 AND availability='active' AND
 `+validCitation+` FOR UPDATE`, pk).Scan(&text)
	if err != nil {
		return err
	}
	var existing bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM archives WHERE post_pk=$1 AND file_key IS NOT NULL)", pk).Scan(&existing); err != nil || existing {
		return err
	}
	if text == "" {
		return errors.New("tidak ada teks untuk arsip")
	}
	payload := []byte(pseudo.Mask(text))
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	id[6] = id[6]&15 | 64
	id[8] = id[8]&63 | 128
	var record bytes.Buffer
	fmt.Fprintf(&record, "WARC/1.1\r\nWARC-Type: resource\r\nWARC-Record-ID: <urn:uuid:%x-%x-%x-%x-%x>\r\nWARC-Date: %s\r\nWARC-Target-URI: urn:opini:post:%d\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\n\r\n", id[:4], id[4:6], id[6:8], id[8:10], id[10:], time.Now().UTC().Format(time.RFC3339), pk, len(payload))
	record.Write(payload)
	record.WriteString("\r\n\r\n")
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	a, err := gcm(key)
	if err != nil {
		return err
	}
	name := archiveName(pk)
	ct := a.Seal(nil, nil, record.Bytes(), []byte(name))
	archiveDir := filepath.Join(dir, "archive")
	if err := os.MkdirAll(archiveDir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(archiveDir, ".warc-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(ct); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if _, err = tx.Exec(ctx, "INSERT INTO archives(post_pk,local_path,file_key) VALUES($1,$2,$3)", pk, name, key); err != nil {
		return err
	}
	if err = os.Rename(tmp, filepath.Join(archiveDir, name)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func Archive(ctx context.Context, p *pgxpool.Pool, dir string, pk int64) ([]byte, error) {
	var key []byte
	if err := p.QueryRow(ctx, "SELECT a.file_key FROM archives a JOIN posts p USING(post_pk) WHERE a.post_pk=$1 AND a.local_path=$2 AND a.file_key IS NOT NULL AND "+validCitation+" ORDER BY a.captured_at DESC LIMIT 1", pk, archiveName(pk)).Scan(&key); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Join(dir, "archive"))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := archiveName(pk)
	ct, err := root.ReadFile(name)
	if err != nil {
		return nil, err
	}
	a, err := gcm(key)
	if err != nil {
		return nil, err
	}
	return a.Open(nil, nil, ct, []byte(name))
}

func CheckLinks(ctx context.Context, p *pgxpool.Pool, client *http.Client, limit int) error {
	if limit < 1 || limit > 100 {
		return errors.New("batas linkcheck 1 sampai 100")
	}
	if client == nil {
		client = netsafe.NewClient(netsafe.Options{})
	}
	// Claim rows without holding locks across the network. Unknown statuses (including
	// rate limits, consent prompts, and timeouts) leave the previous status intact.
	rows, err := p.Query(ctx, `WITH due AS(SELECT post_pk FROM posts WHERE source_url<>'' AND
 (availability_checked_at IS NULL OR availability_checked_at<now()-interval '7 days')
 ORDER BY availability_checked_at NULLS FIRST,post_pk LIMIT $1 FOR UPDATE SKIP LOCKED)
 UPDATE posts p SET availability_checked_at=now() FROM due WHERE due.post_pk=p.post_pk RETURNING p.post_pk,p.source_url`, limit)
	if err != nil {
		return err
	}
	links, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
		PK  int64
		URL string
	}])
	if err != nil {
		return err
	}
	for _, l := range links {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, l.URL, nil)
		if err != nil {
			continue
		}
		res, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		res.Body.Close()
		state := ""
		switch res.StatusCode {
		case 404, 410:
			state = "deleted"
		case 200, 204:
			state = "active"
		}
		if state != "" {
			if _, err = p.Exec(ctx, "UPDATE posts SET availability=$2 WHERE post_pk=$1 AND source_url=$3", l.PK, state, l.URL); err != nil {
				return err
			}
		}
	}
	return nil
}
func CaptureCited(ctx context.Context, p *pgxpool.Pool, dir string) error {
	rows, err := p.Query(ctx, `SELECT p.post_pk FROM posts p WHERE p.availability='active' AND `+validCitation+` AND coalesce(nullif(p.text,''),p.title,'')<>'' AND NOT EXISTS(SELECT 1 FROM archives a WHERE a.post_pk=p.post_pk AND file_key IS NOT NULL) ORDER BY 1 LIMIT 25`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := Capture(ctx, p, dir, id); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	return nil
}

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
	// Lock one row at a time. Other workers skip in-flight checks; cancellation
	// leaves every unvisited row immediately eligible.
	attempted := make([]int64, 0, limit)
	for len(attempted) < limit {
		id, err := checkNextLink(ctx, p, client, attempted)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		attempted = append(attempted, id)
	}
	return nil
}

func checkNextLink(ctx context.Context, p *pgxpool.Pool, client *http.Client, attempted []int64) (int64, error) {
	tx, err := p.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var id int64
	var source string
	// Portal widgets share the article URL. Fragments are never sent in a HEAD.
	// An orphan comment also lacks the parent needed to establish a distinct URL.
	err = tx.QueryRow(ctx, `SELECT p.post_pk,p.source_url FROM posts p
 WHERE p.source_url<>'' AND p.post_pk<>ALL($1::bigint[]) AND
 (p.availability_checked_at IS NULL OR p.availability_checked_at<now()-interval '7 days')
 AND (p.text_origin<>'comment' OR (p.collector NOT LIKE 'comments:%' AND EXISTS(
 SELECT 1 FROM posts parent WHERE parent.post_pk=p.parent_pk AND
 split_part(parent.source_url,'#',1)<>split_part(p.source_url,'#',1))))
 ORDER BY p.availability_checked_at NULLS FIRST,p.post_pk LIMIT 1 FOR UPDATE OF p SKIP LOCKED`, attempted).Scan(&id, &source)
	if err != nil {
		return 0, err
	}
	check, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(check, http.MethodHead, source, nil)
	if err != nil {
		return id, nil
	}
	res, err := client.Do(req)
	if ctx.Err() != nil {
		if res != nil {
			res.Body.Close()
		}
		return id, ctx.Err()
	}
	state := ""
	if err == nil {
		res.Body.Close()
		switch res.StatusCode {
		case 404, 410:
			state = "deleted"
		case 200, 204:
			state = "active"
		}
	}
	if _, err = tx.Exec(ctx, "UPDATE posts SET availability_checked_at=now(), availability=coalesce(nullif($2,''),availability) WHERE post_pk=$1", id, state); err != nil {
		return id, err
	}
	return id, tx.Commit(ctx)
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

package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/retention"
)

// Restore only writes into a new, unpublished directory and a separately
// provisioned empty database. The caller provides the authoritative ledger
// independently of the snapshot, which may predate a withdrawal.
func (s Service) Restore(ctx context.Context, dest, dsn, id string) (err error) {
	if err = s.validate(); err != nil {
		return err
	}
	if !localPath(dest) || within(s.Data, dest) || within(dest, s.Data) || within(s.Repo, dest) || within(dest, s.Repo) {
		return errors.New("target harus direktori E: baru di luar sumber dan repositori")
	}
	if dsn == "" || dsn == s.DBURL {
		return errors.New("OPINI_RESTORE_DB_URL wajib menunjuk basis data kosong yang terpisah")
	}
	active := filepath.Join(s.Data, "secrets", ledgerName)
	ledger, err := os.ReadFile(active)
	if err != nil {
		return fmt.Errorf("ledger aktif wajib tersedia: %w", err)
	}
	// Use a plain pgx connection pool before restoring the vector extension.
	target, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return errors.New("koneksi basis data target tidak valid")
	}
	defer target.Close()
	var empty bool
	err = target.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname NOT IN('information_schema','pg_catalog') AND n.nspname NOT LIKE 'pg_toast%' AND n.nspname NOT LIKE 'pg_temp%')`).Scan(&empty)
	if err != nil {
		return fmt.Errorf("periksa basis data target: %w", err)
	}
	if !empty {
		return errors.New("basis data target harus kosong")
	}
	snaps, err := s.snapshots(ctx)
	if err != nil {
		return err
	}
	if id == "latest" && len(snaps) > 0 {
		id = snaps[len(snaps)-1].ID
	}
	found := false
	for _, snap := range snaps {
		if snap.ID == id {
			found = true
			break
		}
	}
	if !found {
		return errors.New("ID snapshot Opini tidak ditemukan")
	}
	if _, e := os.Lstat(dest); !errors.Is(e, os.ErrNotExist) {
		return errors.New("direktori pemulihan sudah ada atau tidak dapat diakses")
	}
	stage, e := os.MkdirTemp(filepath.Dir(dest), ".opini-restore-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	// The old snapshot is never exposed in the target database. Replay into
	// a randomly named private database before a single-transaction publication.
	u, e := url.Parse(dsn)
	if e != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return errors.New("URL target PostgreSQL tidak valid")
	}
	nonce := make([]byte, 12)
	if _, e = rand.Read(nonce); e != nil {
		return e
	}
	name := "opini_restore_" + hex.EncodeToString(nonce)
	if _, e = target.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template0"); e != nil {
		return e
	}
	cleaned := false
	defer func() {
		if cleaned {
			return
		}
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_, e := target.Exec(clean, "DROP DATABASE "+name)
		if e != nil {
			err = errors.Join(err, fmt.Errorf("bersihkan DB staging %s: %w", name, e))
		}
	}()
	if _, e = target.Exec(ctx, "REVOKE CONNECT ON DATABASE "+name+" FROM PUBLIC"); e != nil {
		return e
	}
	u.Path = "/" + name
	stageDSN := u.String()
	private, e := pgxpool.New(ctx, stageDSN)
	if e != nil {
		return e
	}
	defer private.Close()

	if _, err = s.restic(ctx, "restore", id, "--target", stage, "--verify"); err != nil {
		return err
	}
	dumpPath := filepath.Join(stage, "secrets", ".opini-backup-stage", "database.dump")
	f, err := os.Open(dumpPath)
	if err != nil {
		return err
	}
	err = pgtool(ctx, stageDSN, f, io.Discard, "pg_restore", "--exit-on-error", "--single-transaction", "--no-owner", "--no-privileges", "--dbname", name)
	f.Close()
	if err != nil {
		return err
	}
	if err = os.RemoveAll(filepath.Dir(dumpPath)); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Join(stage, "secrets"), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(stage, "secrets", ledgerName), ledger, 0600); err != nil {
		return err
	}
	if err = retention.Replay(ctx, private, stage); err != nil {
		return err
	}
	if _, err = retention.Expire(ctx, private, stage); err != nil {
		return err
	}
	var ls bool
	if err = private.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM removal_queue WHERE kind='ls')").Scan(&ls); err != nil {
		return err
	}
	if ls && strings.TrimSpace(os.Getenv("OPINI_RESTORE_LS_URL")) == "" {
		return errors.New("tugas Label Studio harus dipulihkan pada instans terisolasi sebelum drain")
	}
	if ls {
		// Drain uses the configured URL. Never silently inherit the live endpoint.
		if os.Getenv("OPINI_RESTORE_LS_URL") != os.Getenv("OPINI_LABELSTUDIO_URL") {
			return errors.New("endpoint Label Studio terisolasi harus sama dengan konfigurasi drain")
		}
	}
	if err = retention.Drain(ctx, private, stage); err != nil {
		return err
	}
	dump, err := os.CreateTemp(filepath.Dir(stage), ".opini-scrubbed-*.dump")
	if err != nil {
		return err
	}
	defer os.Remove(dump.Name())
	defer dump.Close()
	if err = pgtool(ctx, stageDSN, nil, dump, "pg_dump", "--format=custom", "--no-owner", "--no-acl"); err != nil {
		return err
	}
	if _, err = dump.Seek(0, 0); err != nil {
		return err
	}
	private.Close()
	if _, err = target.Exec(ctx, "DROP DATABASE "+name); err != nil {
		return fmt.Errorf("bersihkan DB staging sebelum publikasi: %w", err)
	}
	cleaned = true
	publish := func() error {
		latest, e := os.ReadFile(active)
		if e != nil || !bytes.Equal(latest, ledger) {
			return errors.New("ledger berubah selama pemulihan, ulangi dengan ledger terbaru")
		}
		if e = os.Rename(stage, dest); e != nil {
			return e
		}
		e = pgtool(ctx, dsn, dump, io.Discard, "pg_restore", "--exit-on-error", "--single-transaction", "--no-owner", "--no-privileges", "--dbname", target.Config().ConnConfig.Database)
		if e != nil {
			os.RemoveAll(dest)
		}
		return e
	}
	if s.OfflineRestore {
		return publish()
	}
	source, e := pgxpool.New(ctx, s.DBURL)
	if e != nil {
		return e
	}
	defer source.Close()
	return retention.WithLedgerLock(ctx, source, publish)
}

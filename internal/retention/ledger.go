package retention

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Ledger lives outside database backups. Entries contain keyed author identifiers,
// database IDs and native-ID digests, never author names, URLs or post text.
type copyRef struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}
type entry struct {
	Copies   []copyRef `json:"copies,omitempty"`
	Shred    bool      `json:"shred,omitempty"`
	Version  int       `json:"version"`
	Scope    string    `json:"scope,omitempty"`
	Survey   int64     `json:"survey,omitempty"`
	Platform string    `json:"platform,omitempty"`
	Lookup   string    `json:"lookup,omitempty"`
	Posts    []int64   `json:"posts,omitempty"`
	Digests  []string  `json:"digests,omitempty"`
}

func ledgerPath(dir string) string { return filepath.Join(dir, "secrets", "revocations.jsonl") }
func EnsureLedger(dir string) error {
	if dir == "" {
		return errors.New("direktori data wajib")
	}
	if err := os.MkdirAll(filepath.Dir(ledgerPath(dir)), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(ledgerPath(dir), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
func (e entry) validate() error {
	if e.Version != 1 {
		return errors.New("versi ledger tidak dikenal")
	}
	if e.Shred {
		if !validScope(e.Scope) || e.Platform != "" || e.Survey != 0 || len(e.Posts) != 0 || len(e.Digests) != 0 {
			return errors.New("scope ledger rusak")
		}
		return nil
	}
	if (e.Survey > 0) == (e.Platform != "") {
		return errors.New("entri pencabutan ambigu")
	}
	if e.Survey > 0 && e.Scope != fmt.Sprintf("survey:%d", e.Survey) {
		return errors.New("scope ledger rusak")
	}
	if e.Platform != "" {
		b, err := hex.DecodeString(e.Lookup)
		if err != nil || len(b) != 32 {
			return errors.New("lookup ledger rusak")
		}
	}
	if len(e.Posts) != len(e.Digests) {
		return errors.New("daftar post ledger rusak")
	}
	for i, pk := range e.Posts {
		b, err := hex.DecodeString(e.Digests[i])
		if pk < 1 || err != nil || len(b) != 32 {
			return errors.New("identitas post ledger rusak")
		}
	}
	return nil
}
func record(dir string, e entry) error {
	if err := e.validate(); err != nil {
		return err
	}
	if err := EnsureLedger(dir); err != nil {
		return err
	}
	f, err := os.OpenFile(ledgerPath(dir), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err = f.Write(append(line, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

const lockID int64 = 641067301

func locked(ctx context.Context, p *pgxpool.Pool) (pgx.Tx, error) {
	tx, err := p.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", lockID); err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

// WithLedgerLock keeps backup/export publication from racing a withdrawal.
func WithLedgerLock(ctx context.Context, p *pgxpool.Pool, fn func() error) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1)", lockID); err != nil {
		return err
	}
	return fn()
}

func eventFingerprint(e entry) ([]byte, error) {
	line, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(line)
	return sum[:], nil
}

func markApplied(ctx context.Context, tx pgx.Tx, e entry) error {
	digest, err := eventFingerprint(e)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO applied_revocations VALUES($1) ON CONFLICT DO NOTHING", digest)
	return err
}
func saveEvent(ctx context.Context, tx pgx.Tx, dir string, e entry) error {
	if err := EnsureLedger(dir); err != nil {
		return err
	}
	if err := scanLedger(ctx, tx, dir, false); err != nil {
		return err
	}
	if err := apply(ctx, tx, e); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT kind,name FROM removal_queue ORDER BY kind,name")
	if err != nil {
		return err
	}
	e.Copies, err = pgx.CollectRows(rows, pgx.RowToStructByPos[copyRef])
	if err != nil {
		return err
	}
	if err := record(dir, e); err != nil {
		return err
	}
	return markApplied(ctx, tx, e)
}

// CheckLedger checks fingerprints known by the DB against the current independent ledger.
func CheckLedger(ctx context.Context, p *pgxpool.Pool, dir string) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1)", lockID); err != nil {
		return err
	}
	return scanLedger(ctx, tx, dir, false)
}

func Replay(ctx context.Context, p *pgxpool.Pool, dir string) error {
	tx, err := locked(ctx, p)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = scanLedger(ctx, tx, dir, true); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func scanLedger(ctx context.Context, tx pgx.Tx, dir string, replay bool) error {
	f, err := os.Open(ledgerPath(dir))
	if err != nil {
		return err
	}
	defer f.Close()
	rows, err := tx.Query(ctx, "SELECT encode(digest,'hex') FROM applied_revocations")
	if err != nil {
		return err
	}
	known, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	missing := map[string]bool{}
	for _, k := range known {
		missing[k] = true
	}
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) && len(line) == 0 {
			break
		}
		if err != nil {
			return fmt.Errorf("ledger terpotong: %w", err)
		}
		var e entry
		if err = json.Unmarshal(line, &e); err != nil {
			return err
		}
		if err = e.validate(); err != nil {
			return err
		}
		digest, err := eventFingerprint(e)
		if err != nil {
			return err
		}
		key := hex.EncodeToString(digest)
		applied := missing[key]
		delete(missing, key)
		if replay {
			if err := apply(ctx, tx, e); err != nil {
				return err
			}
			for _, f := range e.Copies {
				if _, err := tx.Exec(ctx, "INSERT INTO removal_queue VALUES($1,$2) ON CONFLICT DO NOTHING", f.Kind, f.Name); err != nil {
					return err
				}
			}
			if err := markApplied(ctx, tx, e); err != nil {
				return err
			}
		} else if !applied {
			return errors.New("ledger memuat pencabutan yang belum diterapkan; jalankan replay sebelum melanjutkan")
		}
	}
	if len(missing) > 0 {
		return errors.New("ledger kehilangan entri pencabutan yang telah diterapkan")
	}
	return nil
}

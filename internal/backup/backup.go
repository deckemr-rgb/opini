package backup

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/retention"
)

// Service reads a dedicated local restic repository. PostgreSQL utilities run
// inside the project's pinned pgvector image, so version 17 is used on Windows too.
type Service struct {
	Data, Repo, PasswordFile, Restic, DBURL string
	OfflineRestore                          bool
}
type snapshot struct {
	ID   string   `json:"id"`
	Tags []string `json:"tags"`
}

const repositoryTag = "opini-nightly-v1"
const ledgerName = "revocations.jsonl"

func localPath(s string) bool {
	return filepath.IsAbs(s) && (runtime.GOOS != "windows" || strings.EqualFold(filepath.VolumeName(s), "E:"))
}
func within(parent, child string) bool {
	r, e := filepath.Rel(parent, child)
	return e == nil && (r == "." || filepath.IsLocal(r))
}
func (s Service) validate() error {
	for _, p := range []string{s.Data, s.Repo, s.PasswordFile} {
		if !localPath(p) {
			return errors.New("data, repositori dan file sandi harus berupa jalur absolut lokal pada drive E")
		}
	}
	if within(s.Repo, s.PasswordFile) || (!strings.EqualFold(filepath.Dir(s.PasswordFile), filepath.Join(s.Data, "secrets")) || !strings.HasPrefix(strings.ToLower(filepath.Base(s.PasswordFile)), "restic.")) {
		return errors.New("simpan sandi di direktori secrets dengan nama restic.password atau restic.*")
	}
	if within(s.Repo, s.Data) {
		return errors.New("repositori harus terpisah dari sumber")
	}
	for _, d := range sourceDirs {
		if within(filepath.Join(s.Data, d), s.Repo) {
			return errors.New("repositori di dalam direktori yang dicadangkan")
		}
	}
	if st, e := os.Lstat(s.PasswordFile); e != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return errors.New("file sandi restic tidak tersedia atau kosong")
	}
	return nil
}

var sourceDirs = []string{"secrets", "raw", "archive", "media", "thumbs", "exports"}

func (s Service) restic(ctx context.Context, args ...string) ([]byte, error) {
	name := s.Restic
	if name == "" {
		name = "restic"
	}
	opts := []string{"--repo", s.Repo, "--password-file", s.PasswordFile, "--no-cache"}
	cmd := exec.CommandContext(ctx, name, append(opts, args...)...)
	cmd.Dir = s.Data
	tmp := filepath.Join(s.Data, "tmp")
	if err := os.MkdirAll(tmp, 0700); err != nil {
		return nil, err
	}
	cmd.Env = append(os.Environ(), "TEMP="+tmp, "TMP="+tmp, "TMPDIR="+tmp)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("restic %s: %w", args[0], err)
	}
	return out, nil
}
func (s Service) Init(ctx context.Context, pool *pgxpool.Pool) error {
	if err := s.validate(); err != nil {
		return err
	}
	if err := retention.EnsureLedger(s.Data); err != nil {
		return err
	}
	if err := retention.CheckLedger(ctx, pool, s.Data); err != nil {
		return err
	}
	_, err := s.restic(ctx, "init", "--repository-version", "2")
	return err
}
func pgtool(ctx context.Context, dsn string, input io.Reader, output io.Writer, tool string, args ...string) error {
	c, err := pgx.ParseConfig(dsn)
	if err != nil {
		return errors.New("koneksi PostgreSQL tidak valid")
	}
	if c.Host != "localhost" && !net.ParseIP(c.Host).IsLoopback() {
		return errors.New("utilitas cadangan memerlukan PostgreSQL lokal")
	}
	rnd := make([]byte, 8)
	if _, err = rand.Read(rnd); err != nil {
		return err
	}
	ca := []string{"run", "--rm", "-i", "--name", "opini-test-pgtool-" + hex.EncodeToString(rnd), "--add-host", "host.docker.internal:host-gateway", "-e", "PGPASSWORD", "-e", "PGHOST=host.docker.internal", "-e", "PGPORT=" + strconv.Itoa(int(c.Port)), "-e", "PGDATABASE=" + c.Database, "-e", "PGUSER=" + c.User, "pgvector/pgvector:pg17", tool}
	cmd := exec.CommandContext(ctx, "docker", append(ca, args...)...)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+c.Password)
	cmd.Stdin = input
	cmd.Stdout = output
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
func (s Service) ledgerTag() (string, error) {
	b, e := os.ReadFile(filepath.Join(s.Data, "secrets", ledgerName))
	if e != nil {
		return "", e
	}
	return fmt.Sprintf("ledger-%x", sha256.Sum256(b)), nil
}
func (s Service) snapshots(ctx context.Context) ([]snapshot, error) {
	b, e := s.restic(ctx, "snapshots", "--tag", repositoryTag, "--json")
	if e != nil {
		return nil, e
	}
	var snaps []snapshot
	e = json.Unmarshal(b, &snaps)
	return snaps, e
}
func (s Service) forgetRevoked(ctx context.Context, ledger string) error {
	snaps, e := s.snapshots(ctx)
	if e != nil {
		return e
	}
	args := []string{"forget", "--prune"}
	for _, snap := range snaps {
		if !slices.Contains(snap.Tags, ledger) {
			args = append(args, snap.ID)
		}
	}
	if len(args) > 2 {
		_, e = s.restic(ctx, args...)
	}
	return e
}
func (s Service) Run(ctx context.Context, pool *pgxpool.Pool) error {
	if e := s.validate(); e != nil {
		return e
	}
	lock, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer lock.Close(context.Background())
	var acquired bool
	if err = lock.QueryRow(ctx, "SELECT pg_try_advisory_lock(641067303)").Scan(&acquired); err != nil {
		return err
	}
	if !acquired {
		return errors.New("pencadangan lain sedang berjalan")
	}
	if e := retention.CheckLedger(ctx, pool, s.Data); e != nil {
		return e
	}
	if _, e := retention.Expire(ctx, pool, s.Data); e != nil {
		return e
	}
	if e := retention.Drain(ctx, pool, s.Data); e != nil {
		return e
	}
	return retention.WithLedgerLock(ctx, pool, func() error {
		if err := retention.CheckLedger(ctx, pool, s.Data); err != nil {
			return err
		}
		var pending bool
		if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM removal_queue)").Scan(&pending); err != nil {
			return err
		}
		if pending {
			return errors.New("penarikan baru masih diproses, ulangi pencadangan")
		}
		ledger, e := s.ledgerTag()
		if e != nil {
			return e
		}

		// Inherit the secrets directory ACL, including on Windows. Under the
		// exclusive backup lock we can also remove the known file left by a
		// hard process kill without touching any other files.
		dir := filepath.Join(s.Data, "secrets", ".opini-backup-stage")
		if e = os.Mkdir(dir, 0700); e != nil && !errors.Is(e, os.ErrExist) {
			return e
		}
		info, e := os.Lstat(dir)
		if e != nil || !info.IsDir() {
			return errors.New("direktori staging backup tidak valid")
		}
		name := filepath.Join(dir, "database.dump")
		if e = os.Remove(name); e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
		defer os.Remove(dir)
		f, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		defer os.Remove(name)

		runErr := pgtool(ctx, s.DBURL, nil, f, "pg_dump", "--format=custom", "--no-owner", "--no-acl")
		if err := f.Close(); err != nil {
			return err
		}
		if runErr != nil {
			return runErr
		}
		args := []string{"backup", "--tag", repositoryTag, "--tag", ledger, "--iexclude", "**/" + ledgerName, "--iexclude", "**/secrets/restic.*"}
		for _, d := range sourceDirs {
			st, e := os.Lstat(filepath.Join(s.Data, d))
			if errors.Is(e, os.ErrNotExist) {
				continue
			}
			if e != nil {
				return e
			}
			if !st.IsDir() {
				return fmt.Errorf("sumber %s bukan direktori biasa", d)
			}
			args = append(args, d)
		}
		if _, e = s.restic(ctx, args...); e != nil {
			return e
		}
		// Keep the last recoverable copy until its replacement is readable.
		// Restore always applies the independent current withdrawal ledger.
		if _, e = s.restic(ctx, "check"); e != nil {
			return e
		}
		if e = s.forgetRevoked(ctx, ledger); e != nil {
			return e
		}
		// Group runs across ledger tags.
		_, e = s.restic(ctx, "forget", "--tag", repositoryTag, "--group-by", "host", "--keep-last", "7", "--keep-weekly", "4", "--prune")
		return e
	})
}

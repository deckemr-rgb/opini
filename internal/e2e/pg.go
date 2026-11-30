package e2e

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/opini-riset/opini/internal/store"
)

// pgImage sama dengan testpg.Image (tidak diimpor agar paket testing tidak ikut ke biner).
const pgImage = "pgvector/pgvector:pg17"

// PG Postgres uji sekali-pakai (container opini-test-pg-*, data di tmpfs). Versi non-testing dari testpg.
type PG struct {
	Name string
	URL  string
}

// StartPG menyalakan container, menunggu siap, lalu menjalankan migrasi. Panggil Close setelah selesai.
func StartPG(ctx context.Context) (*PG, error) {
	if err := exec.CommandContext(ctx, "docker", "info").Run(); err != nil {
		return nil, fmt.Errorf("docker tidak tersedia: %w", err)
	}
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("acak nama container: %w", err)
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	pg := &PG{Name: "opini-test-pg-" + hex.EncodeToString(b)}
	out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--name", pg.Name,
		"-e", "POSTGRES_PASSWORD=test", "-e", "POSTGRES_USER=opini", "-e", "POSTGRES_DB=opini",
		"-p", fmt.Sprintf("127.0.0.1:%d:5432", port), "--tmpfs", "/var/lib/postgresql/data", pgImage).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("docker run %s: %w: %s", pg.Name, err, strings.TrimSpace(string(out)))
	}
	pg.URL = fmt.Sprintf("postgres://opini:test@127.0.0.1:%d/opini?sslmode=disable", port)
	if err := waitPG(ctx, pg.URL, 90*time.Second); err != nil {
		logs, _ := exec.Command("docker", "logs", pg.Name).CombinedOutput()
		pg.Close()
		return nil, fmt.Errorf("postgres uji tidak siap: %w\n%s", err, strings.TrimSpace(string(logs)))
	}
	mctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if err := store.MigrateUp(mctx, pg.URL); err != nil {
		pg.Close()
		return nil, fmt.Errorf("migrasi db uji: %w", err)
	}
	return pg, nil
}

// Close menghapus container (data ikut hilang karena tmpfs).
func (p *PG) Close() {
	if p == nil || p.Name == "" {
		return
	}
	_ = exec.Command("docker", "rm", "-f", p.Name).Run()
}

func waitPG(ctx context.Context, url string, max time.Duration) error {
	deadline := time.Now().Add(max)
	var last error
	for time.Now().Before(deadline) {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		c, err := pgx.Connect(cctx, url)
		if err == nil {
			err = c.Ping(cctx)
			_ = c.Close(cctx)
		}
		cancel()
		if err == nil {
			return nil
		}
		last = err
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return last
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("cari port bebas: %w", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

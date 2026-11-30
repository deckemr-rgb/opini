// Package testpg menyalakan Postgres uji sekali-pakai bernama opini-test-pg-<acak> (CLAUDE.md §8:
// test selalu di container opini-test-*). Butuh Docker. Test dilewati bila Docker tidak tersedia.
package testpg

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/store"
)

const Image = "pgvector/pgvector:pg17"

// Start mengembalikan URL DB uji yang sudah dimigrasi. Container dihapus di t.Cleanup.
func Start(t testing.TB) string {
	t.Helper()
	url := StartRaw(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := store.MigrateUp(ctx, url); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	return url
}

// StartRaw seperti Start tanpa migrasi.
func StartRaw(t testing.TB) string {
	t.Helper()
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("Docker tidak tersedia: ", err)
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	name := "opini-test-pg-" + hex.EncodeToString(b)
	port := freePort(t)
	out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name,
		"-e", "POSTGRES_PASSWORD=test", "-e", "POSTGRES_USER=opini", "-e", "POSTGRES_DB=opini",
		"-p", fmt.Sprintf("127.0.0.1:%d:5432", port), "--tmpfs", "/var/lib/postgresql/data", Image).CombinedOutput()
	if err != nil {
		t.Fatalf("docker run %s: %v: %s", name, err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	url := fmt.Sprintf("postgres://opini:test@127.0.0.1:%d/opini?sslmode=disable", port)
	deadline := time.Now().Add(60 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		c, err := pgx.Connect(ctx, url)
		if err == nil {
			err = c.Ping(ctx)
			c.Close(ctx)
		}
		cancel()
		if err == nil {
			return url
		}
		if time.Now().After(deadline) {
			logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
			t.Fatalf("postgres uji tidak siap: %v\n%s", err, strings.TrimSpace(string(logs)))
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func freePort(t testing.TB) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

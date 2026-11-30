package jobs

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// HeartbeatInterval jarak detak; header menganggap proses hidup bila detak < 3× interval.
const HeartbeatInterval = 15 * time.Second

// RunHeartbeat menulis worker_heartbeat(name) segera lalu tiap HeartbeatInterval sampai ctx selesai.
// Idempoten (UPSERT); galat hanya dicatat — detak tidak boleh menghentikan worker.
func RunHeartbeat(ctx context.Context, pool *pgxpool.Pool, name string, log *slog.Logger) {
	host, _ := os.Hostname()
	beat := func() {
		bctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(bctx, `INSERT INTO worker_heartbeat (name, host, seen_at) VALUES ($1, $2, now())
			ON CONFLICT (name) DO UPDATE SET host = EXCLUDED.host, seen_at = now()`, name, host); err != nil && ctx.Err() == nil && log != nil {
			log.Warn("detak worker gagal", "nama", name, "err", err)
		}
	}
	beat()
	t := time.NewTicker(HeartbeatInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			beat()
		}
	}
}

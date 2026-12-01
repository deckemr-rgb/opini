package search

import (
	"context"
	"log/slog"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/jobs"
)

// tgReadiness kesiapan kanal Telegram saat sesi dibuat. Nilai nol = belum siap (pesan jobs.MsgTelegram).
type tgReadiness struct {
	ready bool
	msg   string
}

func (r tgReadiness) message() string {
	if r.msg != "" {
		return r.msg
	}
	return jobs.MsgTelegram
}

// telegramReadiness: Telegram menjadi run nyata bila ada akun telegram aktif + ≥1 kanal kurasi aktif.
// Dipanggil di luar transaksi sesi agar galat kueri tidak membatalkan transaksi.
func telegramReadiness(ctx context.Context, db accounts.DB) tgReadiness {
	ready, msg, err := accounts.TelegramReadiness(ctx, db)
	if err != nil {
		slog.Warn("cek kesiapan telegram gagal", "err", err)
	}
	return tgReadiness{ready: ready, msg: msg}
}

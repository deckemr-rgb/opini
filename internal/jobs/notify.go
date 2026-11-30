package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// Kanal NOTIFY (w2-kontrak).
const (
	ChanSearchEvents = "search_events"
	ChanPostUpdates  = "post_updates"
	// notifyChunk jumlah pk per payload agar payload < 8000 byte (pk ≤ 19 digit + koma).
	notifyChunk = 300
)

// Execer antarmuka minimal (pgx.Tx, *pgx.Conn, *pgxpool.Pool).
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// SearchEvent payload search_events. Type kosong = item baru (Ch + PKs).
type SearchEvent struct {
	SID  string  `json:"sid"`
	Type string  `json:"type,omitempty"` // ""|progress|done|channel_error
	Ch   string  `json:"ch,omitempty"`
	PKs  []int64 `json:"pks,omitempty"`
}

func pgNotify(ctx context.Context, db Execer, channel string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal notify: %w", err)
	}
	if len(b) >= 8000 {
		return fmt.Errorf("payload notify %s terlalu besar (%d byte)", channel, len(b))
	}
	if _, err := db.Exec(ctx, `SELECT pg_notify($1, $2)`, channel, string(b)); err != nil {
		return fmt.Errorf("pg_notify %s: %w", channel, err)
	}
	return nil
}

// NotifyItems mengirim {"sid","ch","pks"} (dipecah per notifyChunk).
func NotifyItems(ctx context.Context, db Execer, sid, ch string, pks []int64) error {
	for i := 0; i < len(pks); i += notifyChunk {
		j := min(i+notifyChunk, len(pks))
		if err := pgNotify(ctx, db, ChanSearchEvents, SearchEvent{SID: sid, Ch: ch, PKs: pks[i:j]}); err != nil {
			return err
		}
	}
	return nil
}

// NotifyType mengirim {"sid","type"[,"ch"]} — progress/done/channel_error.
func NotifyType(ctx context.Context, db Execer, sid, typ, ch string) error {
	return pgNotify(ctx, db, ChanSearchEvents, SearchEvent{SID: sid, Type: typ, Ch: ch})
}

// NotifyPostUpdates mengirim {"pks":[..]} ke post_updates (dipecah).
func NotifyPostUpdates(ctx context.Context, db Execer, pks []int64) error {
	for i := 0; i < len(pks); i += notifyChunk {
		j := min(i+notifyChunk, len(pks))
		if err := pgNotify(ctx, db, ChanPostUpdates, struct {
			PKs []int64 `json:"pks"`
		}{pks[i:j]}); err != nil {
			return err
		}
	}
	return nil
}

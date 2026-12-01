package telegram

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// FloodError FLOOD_WAIT yang terlalu lama untuk ditunggu di dalam job: akun di-cooldown, run di-snooze.
type FloodError struct {
	Wait time.Duration
	Err  error
}

func (e *FloodError) Error() string { return fmt.Sprintf("FLOOD_WAIT %s: %v", e.Wait, e.Err) }
func (e *FloodError) Unwrap() error { return e.Err }

// floodLimiter middleware gotd: (1) jeda minimal antarpermintaan (rate limit sederhana), (2) FLOOD_WAIT
// pendek ditunggu lalu diulang (maks maxRetries), FLOOD_WAIT panjang dikembalikan sebagai *FloodError.
type floodLimiter struct {
	minGap     time.Duration
	maxWait    time.Duration
	maxRetries int
	sleep      func(ctx context.Context, d time.Duration) error

	mu   sync.Mutex
	next time.Time
}

func newFloodLimiter() *floodLimiter {
	return &floodLimiter{minGap: 700 * time.Millisecond, maxWait: 30 * time.Second, maxRetries: 2, sleep: sleepCtx}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// pace menunggu giliran sesuai minGap.
func (f *floodLimiter) pace(ctx context.Context) error {
	f.mu.Lock()
	now := time.Now()
	at := f.next
	if at.Before(now) {
		at = now
	}
	f.next = at.Add(f.minGap)
	f.mu.Unlock()
	return f.sleep(ctx, time.Until(at))
}

// Handle implementasi telegram.Middleware.
func (f *floodLimiter) Handle(next tg.Invoker) telegram.InvokeFunc {
	return func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		for attempt := 0; ; attempt++ {
			if err := f.pace(ctx); err != nil {
				return err
			}
			err := next.Invoke(ctx, input, output)
			d, ok := tgerr.AsFloodWait(err)
			if !ok {
				return err
			}
			if d > f.maxWait || attempt >= f.maxRetries {
				return &FloodError{Wait: max(d, time.Second), Err: err}
			}
			if err := f.sleep(ctx, d+time.Second); err != nil {
				return err
			}
		}
	}
}

// Galat RPC yang berarti sesi/akun tidak lagi sah.
var authErrTypes = []string{"AUTH_KEY_UNREGISTERED", "AUTH_KEY_INVALID", "AUTH_KEY_DUPLICATED", "SESSION_REVOKED",
	"SESSION_EXPIRED", "USER_DEACTIVATED", "USER_DEACTIVATED_BAN", "PHONE_NUMBER_BANNED"}

func isAuthError(err error) bool {
	return tgerr.Is(err, authErrTypes...) || tgerr.IsCode(err, 401)
}

func isBanError(err error) bool {
	return tgerr.Is(err, "USER_DEACTIVATED_BAN", "PHONE_NUMBER_BANNED", "USER_DEACTIVATED")
}

// isChannelError galat khusus satu kanal (kanal dilewati, kanal lain tetap jalan).
func isChannelError(err error) bool {
	return tgerr.Is(err, "USERNAME_NOT_OCCUPIED", "USERNAME_INVALID", "CHANNEL_PRIVATE", "CHANNEL_INVALID",
		"CHANNEL_PUBLIC_GROUP_NA", "CHAT_ADMIN_REQUIRED", "CHAT_FORBIDDEN") || errorsIsNotChannel(err)
}

// isStalePeer access_hash tersimpan tidak berlaku lagi.
func isStalePeer(err error) bool {
	return tgerr.Is(err, "CHANNEL_INVALID", "PEER_ID_INVALID")
}

// RetryAfter durasi tunggu FLOOD_WAIT (paket jobs membacanya lewat errors.As untuk snooze sampai jeda usai).
func (e *FloodError) RetryAfter() time.Duration { return e.Wait }

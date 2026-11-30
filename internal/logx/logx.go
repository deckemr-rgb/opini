// Package logx menyiapkan slog JSON ke E:\opini-data\logs\<nama>-YYYYMMDD.log + stderr (teks ringkas).
package logx

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// Setup membuka file log harian dan memasang slog default. Kembalikan closer.
func Setup(logDir, name string, debug bool) (*slog.Logger, io.Closer, error) {
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("buat log dir: %w", err)
	}
	p := filepath.Join(logDir, fmt.Sprintf("%s-%s.log", name, time.Now().Format("20060102")))
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, nil, fmt.Errorf("buka log %s: %w", p, err)
	}
	lvl := slog.LevelInfo
	if debug {
		lvl = slog.LevelDebug
	}
	jsonH := slog.NewJSONHandler(f, &slog.HandlerOptions{Level: lvl})
	textH := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})
	l := slog.New(fanout{jsonH, textH})
	slog.SetDefault(l)
	return l, f, nil
}

type fanout []slog.Handler

func (h fanout) Enabled(ctx context.Context, l slog.Level) bool {
	for _, x := range h {
		if x.Enabled(ctx, l) {
			return true
		}
	}
	return false
}
func (h fanout) Handle(ctx context.Context, r slog.Record) error {
	var first error
	for _, x := range h {
		if x.Enabled(ctx, r.Level) {
			if err := x.Handle(ctx, r.Clone()); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}
func (h fanout) WithAttrs(a []slog.Attr) slog.Handler {
	out := make(fanout, len(h))
	for i, x := range h {
		out[i] = x.WithAttrs(a)
	}
	return out
}
func (h fanout) WithGroup(n string) slog.Handler {
	out := make(fanout, len(h))
	for i, x := range h {
		out[i] = x.WithGroup(n)
	}
	return out
}

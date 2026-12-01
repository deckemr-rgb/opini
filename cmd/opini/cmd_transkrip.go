package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/media"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{
		Name:  "transkrip antre",
		Usage: "antrekan job transkrip: --post <pk>[,<pk>…] | --backfill <N> (video YouTube/TikTok tanpa transkrip, terbaru dulu)",
		Run:   runTranskripAntre,
	})
	cli.Register(&cli.Command{
		Name:  "transkrip uji",
		Usage: "transkripsi satu URL video tanpa DB (subtitle dulu, lalu whisper-server on-demand): --url <URL> [--max-min 20]",
		Run:   runTranskripUji,
	})
}

func parsePKs(s string) ([]int64, error) {
	var out []int64
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		var pk int64
		if _, err := fmt.Sscan(f, &pk); err != nil || pk <= 0 {
			return nil, fmt.Errorf("post_pk tidak valid: %q", f)
		}
		out = append(out, pk)
	}
	return out, nil
}

func runTranskripAntre(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("transkrip antre", flag.ContinueOnError)
	posts := fs.String("post", "", "daftar post_pk dipisah koma")
	backfill := fs.Int("backfill", 0, "antrekan N video terbaru yang belum punya transkrip final")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pks, err := parsePKs(*posts)
	if err != nil {
		return err
	}
	if len(pks) == 0 && *backfill <= 0 {
		return errors.New("isi --post atau --backfill")
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("muat konfigurasi: %w", err)
	}
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("buka db: %w", err)
	}
	defer pool.Close()
	if err := jobs.MigrateRiver(ctx, pool, nil); err != nil {
		return err
	}
	if *backfill > 0 {
		more, err := jobs.PendingTranscriptPosts(ctx, pool, *backfill)
		if err != nil {
			return err
		}
		pks = append(pks, more...)
	}
	n, err := jobs.EnqueueTranscripts(ctx, pool, pks)
	if err != nil {
		return err
	}
	fmt.Printf("job transkrip diantrekan: %d baru dari %d post (sisanya sudah antre)\n", n, len(pks))
	return nil
}

func runTranskripUji(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("transkrip uji", flag.ContinueOnError)
	url := fs.String("url", "", "URL video (YouTube/TikTok)")
	maxMin := fs.Int("max-min", 20, "batas durasi video untuk jalur whisper (menit)")
	noSub := fs.Bool("paksa-whisper", false, "abaikan subtitle (uji jalur whisper)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !strings.HasPrefix(*url, "https://") {
		return errors.New("--url https://… wajib")
	}
	cfg, err := config.Load()
	if err != nil && cfg == nil {
		return fmt.Errorf("muat konfigurasi: %w", err)
	}
	t := jobs.NewTranscriber(cfg, nil, nil)
	defer t.Close()
	if err := os.MkdirAll(t.WorkDir, 0o755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(t.WorkDir, "uji-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	start := time.Now()
	info, sub, ok, err := t.Fetch.Probe(ctx, *url, dir)
	if err != nil {
		return err
	}
	fmt.Printf("durasi=%.0fs bahasa=%q live=%v subtitle=%v (%s %s) probe=%s\n", info.Duration, info.Language,
		info.Live(), ok, sub.Source, sub.Lang, time.Since(start).Round(time.Millisecond))
	if ok && !*noSub {
		f, err := os.Open(sub.Path)
		if err != nil {
			return err
		}
		defer f.Close()
		text, err := media.ParseVTT(f)
		if err != nil {
			return err
		}
		return printTranscript(sub.Source, text)
	}
	if info.Duration > float64(*maxMin*60) {
		return fmt.Errorf("durasi %.0f s > batas %d menit: whisper dilewati", info.Duration, *maxMin)
	}
	free, err := t.FreeVRAM(ctx)
	if err != nil {
		return fmt.Errorf("cek VRAM: %w", err)
	}
	if !t.Whisper.Running() && free < t.VRAMNeedMB+jobs.VRAMReserveMB {
		return fmt.Errorf("VRAM bebas %d MB < %d + %d MB: whisper ditunda", free, t.VRAMNeedMB, jobs.VRAMReserveMB)
	}
	a := time.Now()
	wav, err := t.Fetch.DownloadAudio(ctx, *url, dir, *maxMin*60)
	if err != nil {
		return err
	}
	fmt.Printf("audio WAV 16 kHz mono siap dalam %s\n", time.Since(a).Round(time.Millisecond))
	w := time.Now()
	c, release, err := t.Whisper.Acquire(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("whisper-server siap dalam %s\n", time.Since(w).Round(time.Millisecond))
	w = time.Now()
	res, err := c.Transcribe(ctx, wav)
	release(true)
	if err != nil {
		return err
	}
	fmt.Printf("whisper %s (bahasa %q, model %s)\n", time.Since(w).Round(time.Millisecond), res.Language, t.WhisperModel)
	return printTranscript(media.SourceWhisper, res.Text)
}

func printTranscript(source, text string) error {
	r := []rune(text)
	head := text
	if len(r) > 400 {
		head = string(r[:400]) + "…"
	}
	_, err := fmt.Printf("sumber=%s karakter=%d\n%s\n", source, len(r), head)
	return err
}

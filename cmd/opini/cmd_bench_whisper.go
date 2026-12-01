package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/opini-riset/opini/internal/bench"
	"github.com/opini-riset/opini/internal/cli"
)

func init() {
	cli.Register(&cli.Command{
		Name:  "bench whisper",
		Usage: "ukur kelipatan real-time whisper-server: --server URL --clips DIR [--limit 1] [--runs 1] [--json]",
		Run:   runBenchWhisper,
	})
}

func defaultClipsDir() string {
	if v := os.Getenv("OPINI_DATA"); v != "" {
		return filepath.Join(v, "tmp", "whisper-clips")
	}
	return `E:\opini-data\tmp\whisper-clips`
}

func runBenchWhisper(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench whisper", flag.ContinueOnError)
	server := fs.String("server", "http://127.0.0.1:8178", "URL dasar whisper-server (endpoint /inference)")
	clipsDir := fs.String("clips", defaultClipsDir(), "folder berkas .wav (16 kHz mono disarankan)")
	lang := fs.String("lang", "id", "kode bahasa untuk whisper (kosong = deteksi otomatis)")
	runs := fs.Int("runs", 1, "putaran terukur per klip")
	limit := fs.Int("limit", 0, "pakai hanya N klip pertama (0 = semua)")
	warmup := fs.Bool("warmup", true, "kirim klip pertama sekali tanpa diukur (memuat kernel CUDA)")
	wait := fs.Duration("wait", 2*time.Minute, "batas tunggu /health sebelum mulai")
	timeout := fs.Duration("timeout", 10*time.Minute, "batas waktu per permintaan /inference")
	transcript := fs.Bool("transcript", false, "sertakan transkrip di keluaran")
	asJSON := fs.Bool("json", false, "keluaran JSON satu baris")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench whisper: %w", err)
	}
	base, err := bench.NormalizeServerURL(*server)
	if err != nil {
		return err
	}
	clips, err := bench.ListClips(*clipsDir)
	if err != nil {
		return err
	}
	if *limit > 0 && *limit < len(clips) {
		clips = clips[:*limit]
	}
	c := &bench.WhisperClient{BaseURL: base, Language: *lang, HTTP: &http.Client{Timeout: *timeout}}
	if err := c.WaitHealthy(ctx, *wait); err != nil {
		return fmt.Errorf("bench whisper: %w", err)
	}
	s, err := bench.RunWhisper(ctx, c, bench.WhisperParams{Clips: clips, Runs: *runs, Warmup: *warmup, Transcript: *transcript})
	if err != nil {
		return err
	}
	s.Server = base
	s.Language = *lang
	return printWhisperBench(os.Stdout, s, *asJSON)
}

func printWhisperBench(w io.Writer, s bench.WhisperSummary, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(s)
	}
	for _, r := range s.Results {
		if _, err := fmt.Fprintf(w, "klip=%s run=%d audio=%.1fs proses=%.2fs x_realtime=%.1f kata=%d\n",
			r.Clip, r.Run, r.AudioSec, r.WallSec, r.XRealtime, r.Words); err != nil {
			return err
		}
		if r.Transcript != "" {
			if _, err := fmt.Fprintf(w, "  transkrip: %s\n", r.Transcript); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintf(w, "BENCH whisper server=%s lang=%s klip=%d runs=%d audio=%.1fs proses=%.2fs x_realtime=%.1f (min %.1f, maks %.1f) pemanasan=%.2fs\n",
		s.Server, s.Language, s.Clips, s.Runs, s.AudioSec, s.WallSec, s.XRealtime, s.MinXRealtime, s.MaxXRealtime, s.WarmupWallSec)
	return err
}

package isu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ExitInvalid kode keluar bertopic_fit.py untuk masukan tidak valid (KONSEP §5: 13 = gagal permanen).
const ExitInvalid = 13

// Dim dimensi embedding e5-small (halfvec(384)).
const Dim = 384

// FitOpts parameter `opini isu fit`.
type FitOpts struct {
	Export       ExportOpts
	TmpDir       string   // folder berkas sementara (E:\opini-data\tmp\isu)
	Script       string   // path ml/bertopic_fit.py
	UV           string   // path uv (default "uv" di PATH)
	ExtraArgs    []string // argumen tambahan untuk skrip (mis. --min-topic-size 20)
	Actor        *int64
	NoActivate   bool
	KeepFiles    bool
	Timeout      time.Duration // default 2 jam
	Stderr       io.Writer     // log skrip (default os.Stderr)
	MinTopicSize int           // 0 = default skrip
	// Command pembuat proses (test: skrip palsu). nil → uv run --script <Script> --in <in> --out <out> ...
	Command func(ctx context.Context, in, out string, args []string) *exec.Cmd
}

// FitResult ringkasan fit yang tersimpan.
type FitResult struct {
	RunID   int64
	Topics  int
	SampleN int
	ModelID string
	Seed    int64
}

// ErrScriptInvalid skrip menolak masukan (exit 13), mis. post ber-embedding terlalu sedikit.
var ErrScriptInvalid = errors.New("bertopic_fit.py menolak masukan")

// RunFit: ekspor sampel → jalankan ml/bertopic_fit.py → impor run (aktif kecuali NoActivate).
// Berat (BERTopic 6–10 GB RAM untuk 200 rb post, KONSEP §8): dijalankan manual lewat CLI, bukan job.
func RunFit(ctx context.Context, pool *pgxpool.Pool, o FitOpts) (FitResult, error) {
	res := FitResult{Seed: o.Export.Seed}
	if o.TmpDir == "" {
		return res, errors.New("TmpDir wajib")
	}
	if err := os.MkdirAll(o.TmpDir, 0o755); err != nil {
		return res, fmt.Errorf("buat folder sementara: %w", err)
	}
	stamp := time.Now().Format("20060102-150405")
	in := filepath.Join(o.TmpDir, "sampel-"+stamp+".jsonl")
	out := filepath.Join(o.TmpDir, "topik-"+stamp+".jsonl")
	if !o.KeepFiles {
		defer os.Remove(in)
		defer os.Remove(out)
	}
	f, err := os.Create(in)
	if err != nil {
		return res, fmt.Errorf("buat berkas sampel: %w", err)
	}
	n, model, err := ExportSample(ctx, pool, f, o.Export)
	if cerr := f.Close(); err == nil && cerr != nil {
		err = fmt.Errorf("tutup berkas sampel: %w", cerr)
	}
	if err != nil {
		return res, err
	}
	res.ModelID = model

	args := []string{"--seed", strconv.FormatInt(o.Export.Seed, 10), "--sample-max", strconv.Itoa(max(n, 1))}
	if o.MinTopicSize > 0 {
		args = append(args, "--min-topic-size", strconv.Itoa(o.MinTopicSize))
	}
	args = append(args, o.ExtraArgs...)
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Hour
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var cmd *exec.Cmd
	if o.Command != nil {
		cmd = o.Command(cctx, in, out, args)
	} else {
		uv := o.UV
		if uv == "" {
			uv = "uv"
		}
		full := append([]string{"run", "--script", o.Script, "--in", in, "--out", out}, args...)
		cmd = exec.CommandContext(cctx, uv, full...)
		cmd.Env = append(os.Environ(), "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8")
	}
	var tail bytes.Buffer
	stderr := o.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	cmd.Stderr = io.MultiWriter(stderr, &limitedTail{b: &tail, max: 4096})
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == ExitInvalid {
			return res, fmt.Errorf("%w: %s", ErrScriptInvalid, bytes.TrimSpace(tail.Bytes()))
		}
		return res, fmt.Errorf("jalankan bertopic_fit.py: %w: %s", err, bytes.TrimSpace(tail.Bytes()))
	}
	rf, err := os.Open(out)
	if err != nil {
		return res, fmt.Errorf("buka keluaran fit: %w", err)
	}
	defer rf.Close()
	fo, err := ParseFit(rf, Dim)
	if err != nil {
		return res, err
	}
	runID, err := ImportFit(ctx, pool, fo, ImportOpts{SurveyID: o.Export.SurveyID, ModelID: model, Actor: o.Actor, Activate: !o.NoActivate})
	if err != nil {
		return res, err
	}
	res.RunID, res.Topics, res.SampleN = runID, len(fo.Topics), fo.Meta.SampleN
	return res, nil
}

// limitedTail menyimpan maks `max` byte terakhir stderr (untuk pesan galat).
type limitedTail struct {
	b   *bytes.Buffer
	max int
}

func (l *limitedTail) Write(p []byte) (int, error) {
	l.b.Write(p)
	if over := l.b.Len() - l.max; over > 0 {
		l.b.Next(over)
	}
	return len(p), nil
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/pseudo"
)

// Survei dari CLI (M3 uji terima): buat survei, promosikan sesi pencarian/riset menjadi anggotanya,
// enqueue analisis batch, dan laporkan cakupan pengayaan. DB dari OPINI_DB_URL / secrets (seperti
// `opini embed backfill`).
func init() {
	cli.Register(&cli.Command{Name: "survei buat", Usage: "buat survei aktif: --judul T [--deskripsi D] (mencetak id)", Run: runSurveiBuat})
	cli.Register(&cli.Command{Name: "survei tambah", Usage: "masukkan post hasil sesi ke survei: --survey ID --sesi uuid1,uuid2 [--platform news,x]", Run: runSurveiTambah})
	cli.Register(&cli.Command{Name: "survei analisis", Usage: "enqueue sentimen/NER/embedding/transkrip yang belum ada untuk anggota survei: --survey ID [--prioritas 4] [--tanpa-transkrip]", Run: runSurveiAnalisis})
	cli.Register(&cli.Command{Name: "survei status", Usage: "cakupan pengayaan anggota survei: --survey ID [--json]", Run: runSurveiStatus})
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func runSurveiBuat(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("survei buat", flag.ContinueOnError)
	judul := fs.String("judul", "", "judul survei")
	desk := fs.String("deskripsi", "", "deskripsi")
	hours := fs.Float64("jam-gpu", jobs.DefaultOpinionHours, "anggaran analisis LLM dalam jam GPU")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, _, pool, done, err := cmdEnv(ctx, "survei")
	if err != nil {
		return err
	}
	defer done()
	id, err := jobs.CreateBudgetSurvey(ctx, pool, *judul, *desk, *hours)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Anggaran %.2f jam GPU, perkiraan hingga %d post sampel.\n", *hours, int(*hours*jobs.OpinionRate))
	fmt.Println(id)
	return nil
}

func runSurveiTambah(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("survei tambah", flag.ContinueOnError)
	id := fs.Int64("survey", 0, "id survei")
	sesi := fs.String("sesi", "", "id sesi pencarian/riset dipisah koma")
	plat := fs.String("platform", "", "hanya platform ini (dipisah koma; kosong = semua)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id <= 0 {
		return errors.New("--survey wajib")
	}
	sids := splitList(*sesi)
	if len(sids) == 0 {
		return errors.New("--sesi wajib")
	}
	cfg, _, pool, done, err := cmdEnv(ctx, "survei")
	if err != nil {
		return err
	}
	defer done()
	sec, err := cfg.Secret("OPINI_INSTANCE_KEY")
	if err != nil {
		return err
	}
	keys, err := pseudo.NewKeys(sec)
	if err != nil {
		return err
	}
	n, err := jobs.AddSessionsToSurvey(ctx, pool, keys, *id, sids, splitList(*plat))
	if err != nil {
		return err
	}
	fmt.Printf("survei %d: %d post baru dari %d sesi\n", *id, n, len(sids))
	return nil
}

func runSurveiAnalisis(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("survei analisis", flag.ContinueOnError)
	id := fs.Int64("survey", 0, "id survei")
	prio := fs.Int("prioritas", jobs.PriorityBackfill, "priority River job batch (1 = sesi live; jangan dipakai)")
	noTr := fs.Bool("tanpa-transkrip", false, "jangan enqueue job transkrip video")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id <= 0 {
		return errors.New("--survey wajib")
	}
	if *prio < 2 || *prio > 4 {
		return fmt.Errorf("--prioritas %d: harus 2–4 (1 khusus sesi live)", *prio)
	}
	cfg, _, pool, done, err := cmdEnv(ctx, "survei")
	if err != nil {
		return err
	}
	defer done()
	res, err := jobs.EnqueueSurveyAnalysis(ctx, pool, *id, *prio, jobs.MultiheadInstalled(cfg.ModelsDir), !*noTr)
	if err != nil {
		return err
	}
	fmt.Printf("survei %d: anggota %d (+%d post transkrip); enqueue sentimen %d, NER %d, embedding %d, transkrip %d (priority %d)\n",
		*id, res.Members, res.TranscriptChildren, res.Sentiment, res.NER, res.Embed, res.Transcripts, *prio)
	return nil
}

func runSurveiStatus(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("survei status", flag.ContinueOnError)
	id := fs.Int64("survey", 0, "id survei")
	asJSON := fs.Bool("json", false, "keluaran JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id <= 0 {
		return errors.New("--survey wajib")
	}
	_, _, pool, done, err := cmdEnv(ctx, "survei")
	if err != nil {
		return err
	}
	defer done()
	c, err := jobs.SurveyCoverageOf(ctx, pool, *id)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(c)
	}
	printSurveyCoverage(os.Stdout, c)
	return nil
}

func pct(a, b int64) string {
	if b == 0 {
		return "-"
	}
	return strconv.FormatFloat(100*float64(a)/float64(b), 'f', 1, 64) + "%"
}

func printSurveyCoverage(w io.Writer, c jobs.SurveyCoverage) {
	plats := make([]string, 0, len(c.ByPlatform))
	for p := range c.ByPlatform {
		plats = append(plats, p)
	}
	sort.Strings(plats)
	parts := make([]string, 0, len(plats))
	for _, p := range plats {
		parts = append(parts, fmt.Sprintf("%s=%d", p, c.ByPlatform[p]))
	}
	fmt.Fprintf(w, "survei %d: anggota %d (bertext %d) — %s\n", c.SurveyID, c.Members, c.WithText, strings.Join(parts, " "))
	fmt.Fprintf(w, "bahasa final     %d/%d (%s), ragu %d\n", c.LangFinal, c.Members, pct(c.LangFinal, c.Members), c.LangPending)
	fmt.Fprintf(w, "sentimen         %d/%d layak-id (%s)\n", c.SentLabeled, c.SentEligible, pct(c.SentLabeled, c.SentEligible))
	fmt.Fprintf(w, "NER              %d/%d (%s)\n", c.NERDone, c.Members, pct(c.NERDone, c.Members))
	fmt.Fprintf(w, "embedding e5     %d/%d bertext (%s)\n", c.Embedded, c.WithText, pct(c.Embedded, c.WithText))
	fmt.Fprintf(w, "wilayah          %d post bersebut-wilayah (%s)\n", c.WithRegion, pct(c.WithRegion, c.Members))
	fmt.Fprintf(w, "transkrip video  %d/%d final (ok %d, whisper %d, terlalu panjang %d)\n", c.TranscriptFinal, c.Videos,
		c.TranscriptOK, c.TranscriptWhisper, c.TranscriptTooLong)
	fmt.Fprintf(w, "TERANALISIS PENUH %d/%d bertext (%s)\n", c.Full, c.WithText, pct(c.Full, c.WithText))
}

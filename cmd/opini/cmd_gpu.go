package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{
		Name:  "gpu status",
		Usage: "pemilik GPU kini (encoder/llm/whisper), penunggu, sesi live, dan VRAM (nvidia-smi)",
		Run:   runGPUStatus,
	})
}

func runGPUStatus(ctx context.Context, _ []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("muat config: %w", err)
	}
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("buka db: %w", err)
	}
	defer pool.Close()
	if ok, err := gpuown.Ready(ctx, pool); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("tabel gpu_lease belum ada: jalankan `opini migrate up`")
	}
	st, err := gpuown.ReadStatus(ctx, pool, nil)
	if err != nil {
		return err
	}
	v, verr := gpuown.NvidiaSMI(ctx)
	fmt.Print(formatGPUStatus(st, v, verr, gpuown.BudgetFromEnv()))
	return nil
}

// formatGPUStatus teks status untuk terminal.
func formatGPUStatus(st gpuown.Status, v gpuown.VRAM, verr error, budget int) string {
	var b strings.Builder
	if st.Live {
		fmt.Fprintf(&b, "Pemilik GPU : %s (%s), priority %d, lease berlaku %s lagi\n", st.Holder, st.Instance,
			st.Priority, (time.Duration(st.ExpiresInMS) * time.Millisecond).Round(100*time.Millisecond))
	} else {
		b.WriteString("Pemilik GPU : tidak ada (GPU bebas)\n")
	}
	switch {
	case st.SessionErr != "":
		fmt.Fprintf(&b, "Sesi live   : tidak terbaca (%s) — LLM/whisper ditunda\n", st.SessionErr)
	case st.SessionActive:
		b.WriteString("Sesi live   : AKTIF — LLM/whisper ditunda 60 s\n")
	default:
		b.WriteString("Sesi live   : tidak ada\n")
	}
	if len(st.Waiters) == 0 {
		b.WriteString("Penunggu    : tidak ada\n")
	}
	for i, w := range st.Waiters {
		label := "Penunggu    :"
		if i > 0 {
			label = "             "
		}
		fmt.Fprintf(&b, "%s %s (%s), priority %d, menunggu %s\n", label, w.Kind, w.Instance, w.Priority,
			(time.Duration(w.WaitMS) * time.Millisecond).Round(time.Second))
	}
	if verr != nil {
		fmt.Fprintf(&b, "VRAM        : tidak diketahui (%v) — job GPU ditunda (fail-closed)\n", verr)
	} else {
		fmt.Fprintf(&b, "VRAM        : terpakai %d / %d MiB, bebas %d MiB (anggaran %d MiB, cadangan %d MiB)\n",
			v.UsedMB, v.TotalMB, v.FreeMB, budget, gpuown.DefaultReserveMB)
	}
	return b.String()
}

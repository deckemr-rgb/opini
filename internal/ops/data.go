package ops

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/external"
	"github.com/opini-riset/opini/internal/collect/tiktokresearch"
	"github.com/opini-riset/opini/internal/web"
	"github.com/opini-riset/opini/internal/web/views"
)

// SpecSource mengembalikan spec worker eksternal beserta status terpasangnya.
type SpecSource func() []WorkerSpec

// WorkerSpec ringkasan spec worker untuk halaman (tanpa command/args: path lokal tidak perlu ditampilkan).
type WorkerSpec struct {
	Name         string
	Platform     string
	NeedsAccount bool
	Installed    bool
}

// defaultSpecs spec dari %OPINI_DATA%\config\workers.json (atau bawaan), satu per collector bawaan kanal M2.
func defaultSpecs() []WorkerSpec {
	specs, err := external.LoadSpecs(external.ConfigPath())
	if err != nil {
		specs = external.DefaultSpecs()
	}
	out := make([]WorkerSpec, 0, len(specs))
	for _, s := range specs {
		if s.Platform == collect.TikTok {
			if _, configured := collect.Get(tiktokresearch.Name); configured {
				out = append(out, WorkerSpec{Name: tiktokresearch.Name, Platform: collect.TikTok, Installed: true})
				continue
			}
		}
		out = append(out, WorkerSpec{Name: s.Name, Platform: s.Platform, NeedsAccount: s.NeedsAccount,
			Installed: s.Installed()})
	}
	return out
}

// platformOrder urutan kanal di tabel.
var platformOrder = map[string]int{"x": 0, "tiktok": 1, "instagram": 2, "facebook": 3, "threads": 4, "playstore": 5}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// wib zona tampilan jam.
var wib = time.FixedZone("WIB", 7*3600)

func jam(t time.Time) string { return t.In(wib).Format("15.04") }

// relLalu "baru saja" / "5 menit lalu" / "2 jam lalu" / "3 hari lalu" / tanggal.
func relLalu(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "baru saja"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " menit lalu"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " jam lalu"
	case d < 30*24*time.Hour:
		return strconv.Itoa(int(d/(24*time.Hour))) + " hari lalu"
	}
	return web.FormatTanggalBadge(t)
}

// accountStat ringkasan pool per platform.
type accountStat struct {
	Usable   int       // aktif/cooldown (bukan banned/checkpoint/nonaktif)
	Ready    int       // bisa dipinjam sekarang
	NextFree time.Time // kapan akun berikutnya bebas (bila Ready == 0)
}

// lastRun run terakhir satu collector.
type lastRun struct {
	Status, Code, Msg string
	At                time.Time
}

// runCount jumlah run 24 jam.
type runCount struct{ Total, Failed int }

// workerInput masukan derivasi status worker.
type workerInput struct {
	PauseUntil time.Time
	Spec       WorkerSpec
	Acc        accountStat
	Last       *lastRun
	Count      runCount
	Now        time.Time
}

const maxErrLen = 160

// secretLike pasangan nama=nilai yang mirip cookie/token sesi di pesan galat worker (stderr/baris error). Runner hanya
// meredaksi rahasia utuh; nilai cookie tunggal yang dicetak pustaka worker bisa lolos, padahal pesan ini tampil juga
// untuk peneliti. Pertahanan berlapis: nilainya diganti [RAHASIA] sebelum dirender.
var secretLike = regexp.MustCompile(`(?i)(\b(?:auth_token|ct0|sessionid(?:_ss)?|sid_tt|sid_guard|c_user|xs|datr|csrftoken|` +
	`ds_user_id|ttwid|mstoken|cookie|authorization|password|passwd|secret|value)['"]?\s*[:=]\s*['"]?(?:bearer\s+)?|\bbearer\s+)` +
	`([^\s;,'"}\]]{4,})`)

// scrubSecrets meredaksi nilai mirip rahasia di pesan galat.
func scrubSecrets(s string) string {
	return secretLike.ReplaceAllString(s, "${1}[RAHASIA]")
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

var runStatusLabel = map[string]string{"antri": "antri", "berjalan": "berjalan", "selesai": "selesai",
	"gagal": "gagal", "ratelimit": "rate limit", "jeda": "jeda"}

// deriveWorker status satu worker (fungsi murni, diuji tabel).
func deriveWorker(in workerInput) views.OpsWorkerVM {
	s := in.Spec
	w := views.OpsWorkerVM{Platform: s.Platform, Collector: s.Name, Runs24: "—", LastRun: "belum pernah"}
	if in.Count.Total > 0 {
		w.Runs24 = strconv.Itoa(in.Count.Total) + " run · " + strconv.Itoa(in.Count.Failed) + " gagal"
	}
	if !s.NeedsAccount {
		w.Accounts = "tanpa akun"
	} else {
		w.Accounts = strconv.Itoa(in.Acc.Ready) + " siap dari " + strconv.Itoa(in.Acc.Usable)
	}
	if l := in.Last; l != nil {
		lbl := runStatusLabel[l.Status]
		if lbl == "" {
			lbl = l.Status
		}
		w.LastRun = lbl + " · " + relLalu(in.Now, l.At)
		if l.Status == "gagal" || l.Status == "ratelimit" {
			msg := l.Msg
			if msg == "" {
				msg = l.Code
			}
			w.LastError = clip(scrubSecrets(msg), maxErrLen)
		}
	}
	set := func(state, label, detail string) { w.State, w.StateLabel, w.Detail = state, label, detail }
	switch l := in.Last; {
	case !s.Installed:
		set("belum_terpasang", "Belum terpasang", "Pasang worker "+s.Name+" (workers/, lihat docs/KONTRAK-WORKER.md)")
	case in.Now.Before(in.PauseUntil):
		set("jeda", "Dijeda", "Platform berubah; kanal dijeda sampai "+jam(in.PauseUntil)+". Perbarui pustaka worker.")
	case s.NeedsAccount && in.Acc.Usable == 0:
		set("butuh_akun", "Butuh akun", "Tambahkan akun "+s.Platform+" di Pool akun")
	case s.NeedsAccount && in.Acc.Ready == 0:
		d := "Semua akun sedang jeda/dipinjam"
		if !in.Acc.NextFree.IsZero() {
			d += "; tersedia lagi " + jam(in.Acc.NextFree)
		}
		set("akun_jeda", "Akun jeda", d)
	case l != nil && l.Status == "ratelimit" && in.Now.Sub(l.At) < time.Hour:
		set("ratelimit", "Rate limit", "Run terakhir dibatasi platform")
	case l != nil && l.Status == "gagal" && in.Now.Sub(l.At) < 6*time.Hour:
		set("galat", "Galat terakhir", "Siap, tetapi run terakhir gagal")
	default:
		set("siap", "Siap", "")
	}
	return w
}

func (o *Ops) channelPauses(ctx context.Context) (map[string]time.Time, error) {
	rows, err := o.S.DB.Query(ctx, `SELECT platform, paused_until FROM channel_pauses WHERE paused_until > now()`)
	if err != nil {
		return nil, err
	}
	pauses := make(map[string]time.Time)
	var platform string
	var until time.Time
	_, err = pgx.ForEachRow(rows, []any{&platform, &until}, func() error { pauses[platform] = until; return nil })
	return pauses, err
}

// live mengumpulkan bagian halaman yang diperbarui berkala. Galat sebagian hanya mengosongkan bagiannya.
func (o *Ops) live(ctx context.Context) views.OpsLiveVM {
	now := o.now()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	src := o.Specs
	if src == nil {
		src = defaultSpecs
	}
	specs := src()
	sortSpecs(specs)

	var (
		pauses map[string]time.Time
		accs   map[string]accountStat
		lasts  map[string]*lastRun
		counts map[string]runCount
		queues []views.OpsQueueVM
		qerr   error
		hb     map[string]time.Time
		dbOK   bool
	)
	if o.S.DB != nil {
		dbOK = o.S.DB.Ping(ctx) == nil
	}
	if dbOK {
		var err error
		if pauses, err = o.channelPauses(ctx); err != nil {
			o.Log.Warn("operasional: jeda kanal", "err", err)
		}
		if accs, err = o.accountStats(ctx); err != nil {
			o.Log.Warn("operasional: statistik akun", "err", err)
		}
		names := make([]string, 0, len(specs))
		for _, s := range specs {
			names = append(names, s.Name)
		}
		if lasts, counts, err = o.runStats(ctx, names); err != nil {
			o.Log.Warn("operasional: statistik run", "err", err)
		}
		queues, qerr = o.queues(ctx)
		if hb, err = o.heartbeats(ctx); err != nil {
			o.Log.Warn("operasional: detak worker", "err", err)
		}
	}

	v := views.OpsLiveVM{UpdatedAt: now.In(wib).Format("15.04.05")}
	installed, ready, failed := 0, 0, 0
	for _, s := range specs {
		in := workerInput{Spec: s, PauseUntil: pauses[s.Platform], Acc: accs[s.Platform], Last: lasts[s.Name], Count: counts[s.Name], Now: now}
		if s.Name == tiktokresearch.Name {
			in.PauseUntil = time.Time{}
		}
		v.Workers = append(v.Workers, deriveWorker(in))
		if s.Installed {
			installed++
		}
		failed += in.Count.Failed
	}
	seen := map[string]bool{}
	for _, s := range specs {
		if s.NeedsAccount && !seen[s.Platform] {
			seen[s.Platform] = true
			ready += accs[s.Platform].Ready
		}
	}
	waiting := 0
	for _, q := range queues {
		waiting += atoiSafe(q.Available) + atoiSafe(q.Retryable) + atoiSafe(q.Scheduled)
	}
	v.Queues = queues
	v.KPI = []views.KpiVM{
		{ID: "ops-kpi-worker", Icon: "bot", Tone: "red", Label: "Worker terpasang", Value: strconv.Itoa(installed) + "/" + strconv.Itoa(len(specs))},
		{ID: "ops-kpi-akun", Icon: "users", Tone: "blue", Label: "Akun siap", Value: web.FormatPenuh(int64(ready))},
		{ID: "ops-kpi-antre", Icon: "layers", Tone: "amber", Label: "Job menunggu", Value: web.FormatPenuh(int64(waiting))},
		{ID: "ops-kpi-gagal", Icon: "circle-alert", Tone: "pink", Label: "Run gagal 24 jam", Value: web.FormatPenuh(int64(failed))},
	}
	sys := o.Sys
	if sys == nil {
		sys = sysInfo
	}
	v.Health = healthRows(now, dbOK, hb, qerr, sys())
	return v
}

func atoiSafe(s string) int {
	n, _ := strconv.Atoi(strings.ReplaceAll(s, ".", ""))
	return n
}

func sortSpecs(specs []WorkerSpec) {
	rank := func(s WorkerSpec) int {
		if r, ok := platformOrder[s.Platform]; ok {
			return r
		}
		return len(platformOrder)
	}
	for i := 1; i < len(specs); i++ {
		for j := i; j > 0; j-- {
			a, b := specs[j-1], specs[j]
			if rank(a) < rank(b) || rank(a) == rank(b) && a.Name <= b.Name {
				break
			}
			specs[j-1], specs[j] = b, a
		}
	}
}

// SysInfo memori & disk host.
type SysInfo struct {
	RAMTotal, RAMAvail uint64 // byte; 0 = tidak terbaca
	Disks              []DiskInfo
}

// DiskInfo ruang kosong satu drive.
type DiskInfo struct {
	Root      string // "C:\\"
	Free      uint64
	WarnBelow uint64
	Readable  bool
}

func gb(b uint64) string {
	return strings.Replace(strconv.FormatFloat(float64(b)/(1<<30), 'f', 1, 64), ".", ",", 1) + " GB"
}

// healthRows baris kesehatan runner (fungsi murni).
func healthRows(now time.Time, dbOK bool, hb map[string]time.Time, qerr error, sys SysInfo) []views.OpsHealthVM {
	ok := func(icon, label, detail string) views.OpsHealthVM {
		return views.OpsHealthVM{Icon: icon, Label: label, Detail: detail, State: "ok", StateLabel: "Aktif"}
	}
	bad := func(icon, label, detail, st string) views.OpsHealthVM {
		return views.OpsHealthVM{Icon: icon, Label: label, Detail: detail, State: "bad", StateLabel: st}
	}
	warn := func(icon, label, detail, st string) views.OpsHealthVM {
		return views.OpsHealthVM{Icon: icon, Label: label, Detail: detail, State: "warn", StateLabel: st}
	}
	var rows []views.OpsHealthVM
	if dbOK {
		rows = append(rows, ok("database", "Basis data", "PostgreSQL"))
	} else {
		rows = append(rows, bad("database", "Basis data", "ping gagal", "Mati"))
	}
	beat := func(name, icon, label, hint string) {
		t, seen := hb[name]
		switch {
		case seen && now.Sub(t) < 45*time.Second:
			rows = append(rows, ok(icon, label, "detak "+relLalu(now, t)))
		case seen:
			rows = append(rows, bad(icon, label, "detak terakhir "+relLalu(now, t), "Mati"))
		default:
			rows = append(rows, bad(icon, label, hint, "Mati"))
		}
	}
	beat("worker", "server", "Runner worker", "jalankan opini worker / serve --with-worker")
	beat("gpu", "gpu", "Worker GPU", "container opini-gpu belum berdetak")
	switch {
	case !dbOK:
	case qerr != nil:
		rows = append(rows, warn("layers", "Antrean River", "skema belum dimigrasi", "Belum ada"))
	default:
		rows = append(rows, ok("layers", "Antrean River", "terbaca"))
	}
	if sys.RAMTotal > 0 {
		d := gb(sys.RAMAvail) + " bebas dari " + gb(sys.RAMTotal)
		if sys.RAMAvail < 1<<30 {
			rows = append(rows, warn("cpu", "RAM", d, "Rendah"))
		} else {
			rows = append(rows, views.OpsHealthVM{Icon: "cpu", Label: "RAM", Detail: d, State: "ok", StateLabel: "Cukup"})
		}
	}
	for _, dk := range sys.Disks {
		label := "Disk " + strings.TrimSuffix(dk.Root, `\`)
		switch {
		case !dk.Readable:
			rows = append(rows, warn("archive", label, "tidak terbaca", "?"))
		case dk.Free < dk.WarnBelow:
			rows = append(rows, warn("archive", label, gb(dk.Free)+" kosong", "Rendah"))
		default:
			rows = append(rows, views.OpsHealthVM{Icon: "archive", Label: label, Detail: gb(dk.Free) + " kosong", State: "ok", StateLabel: "Cukup"})
		}
	}
	return rows
}

// ---- query ----

const leasableNow = `status IN ('aktif','cooldown') AND (cooldown_until IS NULL OR cooldown_until <= now())
	AND (leased_until IS NULL OR leased_until <= now())`

func (o *Ops) accountStats(ctx context.Context) (map[string]accountStat, error) {
	rows, err := o.S.DB.Query(ctx, `SELECT platform,
		  count(*) FILTER (WHERE status IN ('aktif','cooldown')),
		  count(*) FILTER (WHERE `+leasableNow+`),
		  min(GREATEST(COALESCE(cooldown_until, now()), COALESCE(leased_until, now()))) FILTER (WHERE status IN ('aktif','cooldown'))
		FROM accounts GROUP BY platform`)
	if err != nil {
		return nil, fmt.Errorf("statistik akun: %w", err)
	}
	defer rows.Close()
	out := map[string]accountStat{}
	for rows.Next() {
		var p string
		var a accountStat
		var next *time.Time
		if err := rows.Scan(&p, &a.Usable, &a.Ready, &next); err != nil {
			return nil, fmt.Errorf("baca statistik akun: %w", err)
		}
		if next != nil {
			a.NextFree = *next
		}
		out[p] = a
	}
	return out, rows.Err()
}

func (o *Ops) runStats(ctx context.Context, names []string) (map[string]*lastRun, map[string]runCount, error) {
	lasts := map[string]*lastRun{}
	counts := map[string]runCount{}
	if len(names) == 0 {
		return lasts, counts, nil
	}
	rows, err := o.S.DB.Query(ctx, `SELECT DISTINCT ON (collector) collector, status, COALESCE(error_code, ''),
		  COALESCE(error_msg, ''), COALESCE(finished_at, started_at)
		FROM collection_runs
		WHERE collector = ANY($1) AND started_at > now() - interval '7 days'
		ORDER BY collector, COALESCE(finished_at, started_at) DESC`, names)
	if err != nil {
		return nil, nil, fmt.Errorf("run terakhir: %w", err)
	}
	for rows.Next() {
		var n string
		var l lastRun
		if err := rows.Scan(&n, &l.Status, &l.Code, &l.Msg, &l.At); err != nil {
			rows.Close()
			return nil, nil, fmt.Errorf("baca run terakhir: %w", err)
		}
		lasts[n] = &l
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("run terakhir: %w", err)
	}
	rows, err = o.S.DB.Query(ctx, `SELECT collector, count(*), count(*) FILTER (WHERE status = 'gagal')
		FROM collection_runs WHERE collector = ANY($1) AND started_at > now() - interval '24 hours'
		GROUP BY collector`, names)
	if err != nil {
		return nil, nil, fmt.Errorf("jumlah run: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		var c runCount
		if err := rows.Scan(&n, &c.Total, &c.Failed); err != nil {
			return nil, nil, fmt.Errorf("baca jumlah run: %w", err)
		}
		counts[n] = c
	}
	return lasts, counts, rows.Err()
}

func (o *Ops) queues(ctx context.Context) ([]views.OpsQueueVM, error) {
	var exists bool
	if err := o.S.DB.QueryRow(ctx, `SELECT to_regclass('river_job') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, fmt.Errorf("cek river_job: %w", err)
	}
	if !exists {
		return nil, errors.New("tabel river_job belum ada")
	}
	rows, err := o.S.DB.Query(ctx, `SELECT queue,
		  count(*) FILTER (WHERE state = 'available'), count(*) FILTER (WHERE state = 'running'),
		  count(*) FILTER (WHERE state = 'retryable'), count(*) FILTER (WHERE state = 'scheduled')
		FROM river_job WHERE state IN ('available','running','retryable','scheduled')
		GROUP BY queue ORDER BY queue`)
	if err != nil {
		return nil, fmt.Errorf("antrean river: %w", err)
	}
	defer rows.Close()
	var out []views.OpsQueueVM
	for rows.Next() {
		var q string
		var a, r, re, s int64
		if err := rows.Scan(&q, &a, &r, &re, &s); err != nil {
			return nil, fmt.Errorf("baca antrean: %w", err)
		}
		out = append(out, views.OpsQueueVM{Queue: q, Available: web.FormatPenuh(a), Running: web.FormatPenuh(r),
			Retryable: web.FormatPenuh(re), Scheduled: web.FormatPenuh(s)})
	}
	return out, rows.Err()
}

func (o *Ops) heartbeats(ctx context.Context) (map[string]time.Time, error) {
	rows, err := o.S.DB.Query(ctx, `SELECT name, seen_at FROM worker_heartbeat`)
	if err != nil {
		return nil, fmt.Errorf("detak worker: %w", err)
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var n string
		var t time.Time
		if err := rows.Scan(&n, &t); err != nil {
			return nil, fmt.Errorf("baca detak: %w", err)
		}
		out[n] = t
	}
	return out, rows.Err()
}

var accountStatusLabel = map[string]string{"aktif": "Aktif", "cooldown": "Cooldown", "banned": "Diblokir",
	"checkpoint": "Checkpoint", "nonaktif": "Nonaktif"}

// accounts daftar akun TANPA secret_enc (kolom rahasia tidak pernah di-SELECT di paket ini).
func (o *Ops) accounts(ctx context.Context) ([]views.OpsAkunVM, error) {
	if o.S.DB == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	now := o.now()
	rows, err := o.S.DB.Query(ctx, `SELECT id, platform, label, status, cooldown_until, last_used_at, fail_count,
		  created_at, COALESCE(leased_until > now(), false)
		FROM accounts ORDER BY platform, label`)
	if err != nil {
		return nil, fmt.Errorf("daftar akun: %w", err)
	}
	defer rows.Close()
	var out []views.OpsAkunVM
	for rows.Next() {
		var a views.OpsAkunVM
		var cd, used *time.Time
		var created time.Time
		if err := rows.Scan(&a.ID, &a.Platform, &a.Label, &a.Status, &cd, &used, &a.FailCount, &created, &a.Leased); err != nil {
			return nil, fmt.Errorf("baca akun: %w", err)
		}
		out = append(out, accountRow(a, cd, used, created, now))
	}
	return out, rows.Err()
}

// accountRow melengkapi label tampilan satu akun (fungsi murni).
func accountRow(a views.OpsAkunVM, cd, used *time.Time, created, now time.Time) views.OpsAkunVM {
	a.StatusLabel = accountStatusLabel[a.Status]
	if a.StatusLabel == "" {
		a.StatusLabel = a.Status
	}
	a.LastUsed = "belum pernah"
	if used != nil {
		a.LastUsed = relLalu(now, *used)
	}
	if cd != nil && cd.After(now) {
		a.Cooldown = "sampai " + jam(*cd)
		if cd.Sub(now) >= 24*time.Hour {
			a.Cooldown = "sampai " + web.FormatTanggalBadge(*cd) + " " + jam(*cd)
		}
	} else if a.Status == "cooldown" {
		a.Cooldown = "usai"
	}
	a.Created = web.FormatTanggalBadge(created)
	return a
}

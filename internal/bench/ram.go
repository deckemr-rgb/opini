package bench

// Sampler RAM/CPU/GPU (M0b(6) puncak RAM, M0b(7) uji berkelanjutan): tiap interval mengambil snapshot
// semua proses (working set, private bytes, waktu CPU) lewat satu panggilan sistem, menjumlahkan proses
// yang dilacak (nama image dan/atau pohon PID), RAM bebas sistem, `docker stats` container terpilih, dan
// `nvidia-smi` (suhu, clock SM, daya, VRAM). Keluaran CSV format panjang (satu baris per seri per sampel)
// agar seri yang datang dengan ritme berbeda (docker stats ±2 s per panggilan) tetap satu berkas.

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ProcInfo satu proses dalam snapshot.
type ProcInfo struct {
	PID, PPID uint32
	Name      string
	Created   int64  // waktu buat (FILETIME 100 ns); 0 = tidak diketahui
	WS        uint64 // working set (byte)
	Private   uint64 // private bytes / commit (byte)
	CPU100ns  uint64 // waktu CPU user+kernel kumulatif (satuan 100 ns)
}

// SysMem memori fisik sistem.
type SysMem struct {
	TotalBytes, AvailBytes uint64
	LoadPct                uint32
}

// ProcSnapshot hasil satu pengambilan.
type ProcSnapshot struct {
	At    time.Time
	Procs []ProcInfo
	Sys   SysMem
}

// errNoSnapshot snapshot proses tidak didukung di OS ini.
var errNoSnapshot = errors.New("snapshot proses hanya didukung di Windows")

// RAMConfig parameter sampler.
type RAMConfig struct {
	Names             []string          // nama image dilacak (tanpa beda huruf besar/kecil, mis. opini.exe, vmmemWSL)
	Trees             map[string]uint32 // label → PID akar: akar + semua turunannya dijumlahkan sebagai seri tree:<label>
	Interval          time.Duration     // jarak sampel proses/sistem/GPU
	Duration          time.Duration     // 0 = sampai ctx selesai (atau semua akar pohon keluar bila StopWhenTreesExit)
	Docker            []string          // prefiks nama container untuk `docker stats` (kosong = tidak)
	GPU               bool              // sampel nvidia-smi
	StopWhenTreesExit bool

	snapshot func() (ProcSnapshot, error) // diganti test
	now      func() time.Time
}

// RAMRow satu baris CSV.
type RAMRow struct {
	At      time.Time
	T       float64 // detik sejak mulai
	Kind    string  // proc | sum | sys | docker | gpu
	Series  string
	PID     uint32
	MemMiB  float64 // proc/sum: working set; sys: RAM tersedia; docker: memori container; gpu: VRAM terpakai
	PrivMiB float64 // proc/sum: private bytes; sys: RAM total
	CPUPct  float64 // proc/sum: % seluruh CPU mesin; docker: CPUPerc docker; gpu: utilisasi; sys: memory load
	TempC   float64
	SMMHz   float64
	PowerW  float64
	Note    string
}

// RAMHeader kolom CSV.
var RAMHeader = []string{"ts", "t_s", "kind", "series", "pid", "mem_mib", "private_mib", "cpu_pct", "temp_c", "sm_mhz", "power_w", "note"}

func (r RAMRow) record() []string {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }
	pid := ""
	if r.PID != 0 {
		pid = strconv.FormatUint(uint64(r.PID), 10)
	}
	return []string{r.At.Format("2006-01-02T15:04:05.000Z07:00"), strconv.FormatFloat(r.T, 'f', 1, 64), r.Kind, r.Series, pid,
		f(r.MemMiB), f(r.PrivMiB), f(r.CPUPct), f(r.TempC), f(r.SMMHz), f(r.PowerW), r.Note}
}

const mib = 1 << 20

// procKey identitas proses yang tahan daur ulang PID.
type procKey struct {
	pid     uint32
	created int64
}

// treeMembers PID akar + seluruh turunannya. Anak hanya diakui bila dibuat tidak lebih awal dari induknya
// (PPID basi yang kebetulan sama dengan PID baru tidak ikut terhitung).
func treeMembers(procs []ProcInfo, root uint32) []ProcInfo {
	byPID := map[uint32]ProcInfo{}
	children := map[uint32][]ProcInfo{}
	for _, p := range procs {
		byPID[p.PID] = p
		if p.PPID != p.PID {
			children[p.PPID] = append(children[p.PPID], p)
		}
	}
	r, ok := byPID[root]
	if !ok {
		return nil
	}
	out := []ProcInfo{r}
	seen := map[uint32]bool{root: true}
	queue := []ProcInfo{r}
	for len(queue) > 0 {
		par := queue[0]
		queue = queue[1:]
		for _, c := range children[par.PID] {
			if seen[c.PID] || (c.Created != 0 && par.Created != 0 && c.Created < par.Created) {
				continue
			}
			seen[c.PID] = true
			out = append(out, c)
			queue = append(queue, c)
		}
	}
	return out
}

// cpuTracker menghitung % CPU (dari seluruh kapasitas mesin) per proses antar dua snapshot.
type cpuTracker struct {
	ncpu int
	last map[procKey]uint64
	at   time.Time
}

func newCPUTracker(ncpu int) *cpuTracker {
	if ncpu < 1 {
		ncpu = 1
	}
	return &cpuTracker{ncpu: ncpu, last: map[procKey]uint64{}}
}

// update mengembalikan % CPU per proses; sampel pertama (atau proses baru) = 0.
func (c *cpuTracker) update(s ProcSnapshot) map[procKey]float64 {
	out := make(map[procKey]float64, len(s.Procs))
	wall := s.At.Sub(c.at).Seconds()
	next := make(map[procKey]uint64, len(s.Procs))
	for _, p := range s.Procs {
		k := procKey{p.PID, p.Created}
		next[k] = p.CPU100ns
		if prev, ok := c.last[k]; ok && wall > 0 && p.CPU100ns >= prev {
			out[k] = float64(p.CPU100ns-prev) / 1e7 / (wall * float64(c.ncpu)) * 100
		}
	}
	c.last, c.at = next, s.At
	return out
}

// rowsFromSnapshot baris proc (per proses dilacak), sum (per nama, per pohon, total gabungan) dan sys.
func (cfg *RAMConfig) rowsFromSnapshot(s ProcSnapshot, t float64, cpu map[procKey]float64) []RAMRow {
	var rows []RAMRow
	tracked := map[procKey]ProcInfo{}
	type agg struct {
		ws, priv, cpu float64
		n             int
	}
	add := func(a *agg, p ProcInfo) {
		a.ws += float64(p.WS) / mib
		a.priv += float64(p.Private) / mib
		a.cpu += cpu[procKey{p.PID, p.Created}]
		a.n++
	}
	sumRow := func(series string, a agg) RAMRow {
		return RAMRow{At: s.At, T: t, Kind: "sum", Series: series, MemMiB: a.ws, PrivMiB: a.priv, CPUPct: a.cpu,
			Note: fmt.Sprintf("proses=%d", a.n)}
	}
	for _, name := range cfg.Names {
		var a agg
		for _, p := range s.Procs {
			if strings.EqualFold(p.Name, name) {
				add(&a, p)
				tracked[procKey{p.PID, p.Created}] = p
			}
		}
		rows = append(rows, sumRow("name:"+name, a))
	}
	labels := make([]string, 0, len(cfg.Trees))
	for l := range cfg.Trees {
		labels = append(labels, l)
	}
	sort.Strings(labels)
	for _, l := range labels {
		var a agg
		for _, p := range treeMembers(s.Procs, cfg.Trees[l]) {
			add(&a, p)
			tracked[procKey{p.PID, p.Created}] = p
		}
		rows = append(rows, sumRow("tree:"+l, a))
	}
	keys := make([]procKey, 0, len(tracked))
	for k := range tracked {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b procKey) int { return int(a.pid) - int(b.pid) })
	var total agg
	for _, k := range keys {
		p := tracked[k]
		add(&total, p)
		rows = append(rows, RAMRow{At: s.At, T: t, Kind: "proc", Series: p.Name, PID: p.PID,
			MemMiB: float64(p.WS) / mib, PrivMiB: float64(p.Private) / mib, CPUPct: cpu[k]})
	}
	rows = append(rows, sumRow("total", total))
	rows = append(rows, RAMRow{At: s.At, T: t, Kind: "sys", Series: "ram_bebas", MemMiB: float64(s.Sys.AvailBytes) / mib,
		PrivMiB: float64(s.Sys.TotalBytes) / mib, CPUPct: float64(s.Sys.LoadPct)})
	return rows
}

// treesAlive true bila minimal satu akar pohon masih ada.
func (cfg *RAMConfig) treesAlive(s ProcSnapshot) bool {
	for _, root := range cfg.Trees {
		for _, p := range s.Procs {
			if p.PID == root {
				return true
			}
		}
	}
	return false
}

// RunRAM menjalankan sampler sampai Duration habis / ctx selesai, menulis CSV ke w. Mengembalikan jumlah baris.
func RunRAM(ctx context.Context, cfg RAMConfig, w io.Writer) (int, error) {
	if cfg.Interval <= 0 {
		cfg.Interval = 2 * time.Second
	}
	if cfg.snapshot == nil {
		cfg.snapshot = TakeProcSnapshot
	}
	if cfg.now == nil {
		cfg.now = time.Now
	}
	if cfg.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Duration)
		defer cancel()
	}
	ctx, stopAll := context.WithCancel(ctx)
	defer stopAll()
	cw := csv.NewWriter(w)
	if err := cw.Write(RAMHeader); err != nil {
		return 0, fmt.Errorf("tulis header csv: %w", err)
	}
	start := cfg.now()
	var mu sync.Mutex
	n := 0
	var werr error
	emit := func(rows []RAMRow) {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range rows {
			if werr == nil {
				werr = cw.Write(r.record())
				n++
			}
		}
		cw.Flush()
		if werr == nil {
			werr = cw.Error()
		}
	}
	var wg sync.WaitGroup
	if len(cfg.Docker) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			loopEvery(ctx, cfg.Interval, func() {
				at := cfg.now()
				rows, err := dockerStats(ctx, cfg.Docker)
				if err != nil {
					if ctx.Err() == nil {
						emit([]RAMRow{{At: at, T: at.Sub(start).Seconds(), Kind: "docker", Series: "galat", Note: oneLine(err.Error())}})
					}
					return
				}
				for i := range rows {
					rows[i].At, rows[i].T = at, at.Sub(start).Seconds()
				}
				emit(rows)
			})
		}()
	}
	if cfg.GPU {
		wg.Add(1)
		go func() {
			defer wg.Done()
			loopEvery(ctx, cfg.Interval, func() {
				at := cfg.now()
				r, err := nvidiaSMI(ctx)
				if err != nil {
					if ctx.Err() == nil {
						emit([]RAMRow{{At: at, T: at.Sub(start).Seconds(), Kind: "gpu", Series: "galat", Note: oneLine(err.Error())}})
					}
					return
				}
				r.At, r.T = at, at.Sub(start).Seconds()
				emit([]RAMRow{r})
			})
		}()
	}
	cpu := newCPUTracker(runtime.NumCPU())
	var serr error
	loopEvery(ctx, cfg.Interval, func() {
		s, err := cfg.snapshot()
		if err != nil {
			serr = err
			stopAll()
			return
		}
		if s.At.IsZero() {
			s.At = cfg.now()
		}
		pct := cpu.update(s)
		emit(cfg.rowsFromSnapshot(s, s.At.Sub(start).Seconds(), pct))
		if cfg.StopWhenTreesExit && len(cfg.Trees) > 0 && !cfg.treesAlive(s) {
			serr = errTreesExited
			stopAll()
		}
	})
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if serr != nil && !errors.Is(serr, errTreesExited) {
		return n, fmt.Errorf("snapshot proses: %w", serr)
	}
	return n, werr
}

var errTreesExited = errors.New("semua akar pohon sudah keluar")

// loopEvery menjalankan f segera lalu setiap interval sampai ctx selesai. f yang lambat tidak menumpuk.
func loopEvery(ctx context.Context, every time.Duration, f func()) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		f()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// dockerStats satu panggilan `docker stats --no-stream`, disaring prefiks nama.
func dockerStats(ctx context.Context, prefixes []string) ([]RAMRow, error) {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "docker", "stats", "--no-stream", "--format", "{{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}").Output()
	if err != nil {
		return nil, fmt.Errorf("docker stats: %w", err)
	}
	return parseDockerStats(string(out), prefixes)
}

// parseDockerStats mengurai keluaran `{{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}`; baris "total-docker" = jumlah
// container yang lolos saring.
func parseDockerStats(out string, prefixes []string) ([]RAMRow, error) {
	var rows []RAMRow
	var total, cpuTotal float64
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		f := strings.Split(strings.TrimSpace(sc.Text()), "\t")
		if len(f) < 3 {
			continue
		}
		name := f[0]
		if !slices.ContainsFunc(prefixes, func(p string) bool { return p == "*" || strings.HasPrefix(name, p) }) {
			continue
		}
		used, limit, _ := strings.Cut(f[1], "/")
		mem, err := parseDockerSize(used)
		if err != nil {
			return nil, fmt.Errorf("memori container %s: %w", name, err)
		}
		cpu, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(f[2]), "%"), 64)
		total += mem
		cpuTotal += cpu
		rows = append(rows, RAMRow{Kind: "docker", Series: name, MemMiB: mem, CPUPct: cpu, Note: "limit=" + strings.TrimSpace(limit)})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	rows = append(rows, RAMRow{Kind: "docker", Series: "total-docker", MemMiB: total, CPUPct: cpuTotal, Note: fmt.Sprintf("container=%d", len(rows))})
	return rows, nil
}

// parseDockerSize "71.82MiB" / "1.2GiB" / "512KiB" / "12B" / "1.5GB" → MiB.
func parseDockerSize(s string) (float64, error) {
	s = strings.TrimSpace(s)
	units := []struct {
		suf string
		mul float64
	}{{"KiB", 1.0 / 1024}, {"MiB", 1}, {"GiB", 1024}, {"TiB", 1024 * 1024}, {"kB", 1e3 / mib}, {"KB", 1e3 / mib},
		{"MB", 1e6 / mib}, {"GB", 1e9 / mib}, {"B", 1.0 / mib}}
	for _, u := range units {
		if v, ok := strings.CutSuffix(s, u.suf); ok {
			x, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if err != nil {
				return 0, fmt.Errorf("ukuran %q: %w", s, err)
			}
			return x * u.mul, nil
		}
	}
	return 0, fmt.Errorf("satuan ukuran tidak dikenal %q", s)
}

// nvidiaSMIQuery kolom yang diminta dari nvidia-smi.
const nvidiaSMIQuery = "temperature.gpu,clocks.sm,power.draw,memory.used,utilization.gpu"

func nvidiaSMI(ctx context.Context) (RAMRow, error) {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "nvidia-smi", "--query-gpu="+nvidiaSMIQuery, "--format=csv,noheader,nounits").Output()
	if err != nil {
		return RAMRow{}, fmt.Errorf("nvidia-smi: %w", err)
	}
	return parseNvidiaSMI(string(out))
}

// parseNvidiaSMI baris pertama "69, 2100, 64.33, 7351, 65" (urutan nvidiaSMIQuery).
func parseNvidiaSMI(out string) (RAMRow, error) {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	f := strings.Split(line, ",")
	if len(f) < 5 {
		return RAMRow{}, fmt.Errorf("keluaran nvidia-smi tidak dikenal: %q", line)
	}
	v := make([]float64, 5)
	for i := range v {
		x, err := strconv.ParseFloat(strings.TrimSpace(f[i]), 64)
		if err != nil {
			x = math.NaN() // mis. "[N/A]"
		}
		v[i] = x
	}
	return RAMRow{Kind: "gpu", Series: "gpu0", TempC: v[0], SMMHz: v[1], PowerW: v[2], MemMiB: v[3], CPUPct: v[4]}, nil
}

// ---- ringkasan CSV ----

// RAMPoint satu titik seri pada menit tertentu.
type RAMPoint struct {
	Minute float64 `json:"minute"`
	Mem    float64 `json:"mem_mib"`
	CPU    float64 `json:"cpu_pct"`
	N      int     `json:"n"` // sampel di jendela ±Window (0 = memakai sampel terdekat)
}

// RAMSeries ringkasan satu seri (kind+series).
type RAMSeries struct {
	Kind, Series string
	N            int
	Points       []RAMPoint
	MemMax       float64
	MemMaxAtMin  float64
	MemMin       float64
	MemMinAtMin  float64
	MemMean      float64
	CPUMean      float64
	CPUMax       float64
	TempMax      float64
	PowerMax     float64
	SMMean       float64
	// SlopeMiBPerMin kemiringan regresi linear mem terhadap waktu dari menit SlopeFrom sampai akhir.
	SlopeMiBPerMin float64
}

// RAMSummaryOpts parameter ringkasan.
type RAMSummaryOpts struct {
	Marks     []float64     // menit titik tabel, mis. 0,5,10,20,30
	Window    time.Duration // rata-rata sampel dalam ±Window di sekitar titik (default 30 s)
	SlopeFrom float64       // menit awal regresi kemiringan (default 5)
	Kinds     []string      // kind yang diringkas (default sum, sys, docker, gpu)
}

type ramSample struct {
	t                         float64
	mem, cpu, temp, sm, power float64
}

// SummarizeRAM membaca CSV RunRAM dan meringkas setiap seri.
func SummarizeRAM(r io.Reader, o RAMSummaryOpts) ([]RAMSeries, error) {
	if o.Window <= 0 {
		o.Window = 30 * time.Second
	}
	if o.SlopeFrom == 0 {
		o.SlopeFrom = 5
	}
	if len(o.Kinds) == 0 {
		o.Kinds = []string{"sum", "sys", "docker", "gpu"}
	}
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	head, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("baca header csv: %w", err)
	}
	col := map[string]int{}
	for i, h := range head {
		col[h] = i
	}
	for _, h := range []string{"t_s", "kind", "series", "mem_mib", "cpu_pct"} {
		if _, ok := col[h]; !ok {
			return nil, fmt.Errorf("kolom %s tidak ada di csv", h)
		}
	}
	type key struct{ kind, series string }
	data := map[key][]ramSample{}
	var order []key
	num := func(rec []string, name string) float64 {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return math.NaN()
		}
		v, err := strconv.ParseFloat(rec[i], 64)
		if err != nil {
			return math.NaN()
		}
		return v
	}
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("baca csv: %w", err)
		}
		k := key{rec[col["kind"]], rec[col["series"]]}
		if !slices.Contains(o.Kinds, k.kind) || k.series == "galat" {
			continue
		}
		if _, ok := data[k]; !ok {
			order = append(order, k)
		}
		data[k] = append(data[k], ramSample{t: num(rec, "t_s"), mem: num(rec, "mem_mib"), cpu: num(rec, "cpu_pct"),
			temp: num(rec, "temp_c"), sm: num(rec, "sm_mhz"), power: num(rec, "power_w")})
	}
	var out []RAMSeries
	for _, k := range order {
		out = append(out, summarizeSeries(k.kind, k.series, data[k], o))
	}
	return out, nil
}

func summarizeSeries(kind, series string, ss []ramSample, o RAMSummaryOpts) RAMSeries {
	sort.SliceStable(ss, func(i, j int) bool { return ss[i].t < ss[j].t })
	s := RAMSeries{Kind: kind, Series: series, N: len(ss), MemMin: math.Inf(1), MemMax: math.Inf(-1)}
	var memSum, cpuSum, smSum float64
	var memN, cpuN, smN int
	for _, x := range ss {
		if !math.IsNaN(x.mem) {
			memSum += x.mem
			memN++
			if x.mem > s.MemMax {
				s.MemMax, s.MemMaxAtMin = x.mem, x.t/60
			}
			if x.mem < s.MemMin {
				s.MemMin, s.MemMinAtMin = x.mem, x.t/60
			}
		}
		if !math.IsNaN(x.cpu) {
			cpuSum += x.cpu
			cpuN++
			s.CPUMax = max(s.CPUMax, x.cpu)
		}
		if !math.IsNaN(x.temp) {
			s.TempMax = max(s.TempMax, x.temp)
		}
		if !math.IsNaN(x.power) {
			s.PowerMax = max(s.PowerMax, x.power)
		}
		if !math.IsNaN(x.sm) && x.sm > 0 {
			smSum += x.sm
			smN++
		}
	}
	if memN == 0 {
		s.MemMin, s.MemMax = 0, 0
	} else {
		s.MemMean = memSum / float64(memN)
	}
	if cpuN > 0 {
		s.CPUMean = cpuSum / float64(cpuN)
	}
	if smN > 0 {
		s.SMMean = smSum / float64(smN)
	}
	w := o.Window.Seconds()
	for _, m := range o.Marks {
		s.Points = append(s.Points, pointAt(ss, m, w))
	}
	s.SlopeMiBPerMin = slope(ss, o.SlopeFrom*60)
	return s
}

// pointAt rata-rata sampel dalam ±w detik dari menit m; bila tidak ada, sampel terdekat (N=0).
func pointAt(ss []ramSample, m, w float64) RAMPoint {
	p := RAMPoint{Minute: m}
	t := m * 60
	var mem, cpu float64
	for _, x := range ss {
		if math.Abs(x.t-t) <= w && !math.IsNaN(x.mem) {
			mem += x.mem
			if !math.IsNaN(x.cpu) {
				cpu += x.cpu
			}
			p.N++
		}
	}
	if p.N > 0 {
		p.Mem, p.CPU = mem/float64(p.N), cpu/float64(p.N)
		return p
	}
	best := -1
	for i, x := range ss {
		if math.IsNaN(x.mem) {
			continue
		}
		if best < 0 || math.Abs(x.t-t) < math.Abs(ss[best].t-t) {
			best = i
		}
	}
	if best >= 0 {
		p.Mem, p.CPU = ss[best].mem, ss[best].cpu
		if math.IsNaN(p.CPU) {
			p.CPU = 0
		}
	}
	return p
}

// slope regresi linear kuadrat terkecil mem (MiB) terhadap waktu (menit) untuk sampel t ≥ from detik.
func slope(ss []ramSample, from float64) float64 {
	var n, sx, sy, sxx, sxy float64
	for _, x := range ss {
		if x.t < from || math.IsNaN(x.mem) {
			continue
		}
		tm := x.t / 60
		n++
		sx += tm
		sy += x.mem
		sxx += tm * tm
		sxy += tm * x.mem
	}
	d := n*sxx - sx*sx
	if n < 2 || d == 0 {
		return 0
	}
	return (n*sxy - sx*sy) / d
}

// WriteRAMMarkdown tabel Markdown ringkasan: titik menit, puncak, minimum, rata-rata, kemiringan.
func WriteRAMMarkdown(w io.Writer, ss []RAMSeries, marks []float64) error {
	var b strings.Builder
	b.WriteString("| Seri |")
	for _, m := range marks {
		fmt.Fprintf(&b, " mnt %g |", m)
	}
	b.WriteString(" Puncak (mnt) | Min (mnt) | Rata-rata | Kemiringan MiB/mnt | CPU rata/maks % |\n|---|")
	for range marks {
		b.WriteString("---|")
	}
	b.WriteString("---|---|---|---|---|\n")
	for _, s := range ss {
		fmt.Fprintf(&b, "| %s:%s |", s.Kind, s.Series)
		for _, p := range s.Points {
			fmt.Fprintf(&b, " %.0f |", p.Mem)
		}
		fmt.Fprintf(&b, " %.0f (%.1f) | %.0f (%.1f) | %.0f | %+.1f | %.1f / %.1f |", s.MemMax, s.MemMaxAtMin, s.MemMin, s.MemMinAtMin,
			s.MemMean, s.SlopeMiBPerMin, s.CPUMean, s.CPUMax)
		if s.Kind == "gpu" {
			fmt.Fprintf(&b, " suhu maks %.0f °C, daya maks %.1f W, SM rata %.0f MHz |", s.TempMax, s.PowerMax, s.SMMean)
		}
		b.WriteString("\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

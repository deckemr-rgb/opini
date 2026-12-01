package bench

import (
	"bytes"
	"context"
	"encoding/csv"
	"math"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestTreeMembersTurunanDanPIDBasi(t *testing.T) {
	procs := []ProcInfo{
		{PID: 10, PPID: 1, Name: "opini.exe", Created: 100},
		{PID: 11, PPID: 10, Name: "yt-dlp.exe", Created: 110},
		{PID: 12, PPID: 11, Name: "python.exe", Created: 120},
		{PID: 13, PPID: 10, Name: "lama.exe", Created: 50}, // PPID basi: dibuat sebelum induk → bukan anak
		{PID: 14, PPID: 13, Name: "cucu-basi.exe", Created: 130},
		{PID: 20, PPID: 1, Name: "lain.exe", Created: 90},
	}
	got := treeMembers(procs, 10)
	var names []string
	for _, p := range got {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "opini.exe,yt-dlp.exe,python.exe" {
		t.Fatalf("anggota pohon = %v", names)
	}
	if treeMembers(procs, 99) != nil {
		t.Fatal("akar tidak ada harus nil")
	}
	// siklus PPID (PID == PPID) tidak boleh berputar
	if n := len(treeMembers([]ProcInfo{{PID: 4, PPID: 4, Name: "System"}}, 4)); n != 1 {
		t.Fatalf("siklus: %d anggota", n)
	}
}

func TestCPUTracker(t *testing.T) {
	c := newCPUTracker(4)
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s1 := ProcSnapshot{At: t0, Procs: []ProcInfo{{PID: 1, Created: 5, CPU100ns: 0}}}
	if got := c.update(s1); got[procKey{1, 5}] != 0 {
		t.Fatalf("sampel pertama harus 0, dapat %v", got)
	}
	// 2 detik dinding × 4 CPU = 8 detik kapasitas; proses memakai 2 detik CPU → 25%
	s2 := ProcSnapshot{At: t0.Add(2 * time.Second), Procs: []ProcInfo{{PID: 1, Created: 5, CPU100ns: 2e7}, {PID: 1, Created: 6, CPU100ns: 9e7}}}
	got := c.update(s2)
	if math.Abs(got[procKey{1, 5}]-25) > 1e-9 {
		t.Fatalf("cpu = %v, mau 25", got[procKey{1, 5}])
	}
	if got[procKey{1, 6}] != 0 {
		t.Fatal("PID daur ulang (waktu buat beda) harus dihitung proses baru")
	}
}

func TestRowsFromSnapshot(t *testing.T) {
	cfg := &RAMConfig{Names: []string{"vmmemWSL", "opini.exe"}, Trees: map[string]uint32{"uji": 10}}
	s := ProcSnapshot{At: time.Now(), Sys: SysMem{TotalBytes: 32 << 30, AvailBytes: 4 << 30, LoadPct: 87}, Procs: []ProcInfo{
		{PID: 10, PPID: 1, Name: "opini.exe", Created: 100, WS: 200 * mib, Private: 300 * mib},
		{PID: 11, PPID: 10, Name: "yt-dlp.exe", Created: 110, WS: 100 * mib, Private: 50 * mib},
		{PID: 30, PPID: 1, Name: "OPINI.EXE", Created: 10, WS: 60 * mib},
		{PID: 40, PPID: 4, Name: "vmmemWSL", Created: 1, WS: 3000 * mib},
	}}
	rows := cfg.rowsFromSnapshot(s, 12, map[procKey]float64{{10, 100}: 5, {11, 110}: 2.5})
	get := func(kind, series string) RAMRow {
		for _, r := range rows {
			if r.Kind == kind && r.Series == series {
				return r
			}
		}
		t.Fatalf("baris %s:%s tidak ada", kind, series)
		return RAMRow{}
	}
	if r := get("sum", "name:opini.exe"); r.MemMiB != 260 || r.Note != "proses=2" {
		t.Fatalf("name:opini.exe = %+v", r)
	}
	if r := get("sum", "tree:uji"); r.MemMiB != 300 || r.PrivMiB != 350 || r.CPUPct != 7.5 {
		t.Fatalf("tree:uji = %+v", r)
	}
	// total: proses unik (10, 11, 30, 40) — PID 10 tidak dihitung dua kali walau cocok nama dan pohon
	if r := get("sum", "total"); r.MemMiB != 3360 || r.Note != "proses=4" {
		t.Fatalf("total = %+v", r)
	}
	if r := get("sys", "ram_bebas"); r.MemMiB != 4096 || r.PrivMiB != 32768 || r.CPUPct != 87 {
		t.Fatalf("sys = %+v", r)
	}
	nproc := 0
	for _, r := range rows {
		if r.Kind == "proc" {
			nproc++
			if r.T != 12 {
				t.Fatalf("t = %v", r.T)
			}
		}
	}
	if nproc != 4 {
		t.Fatalf("baris proc = %d, mau 4", nproc)
	}
}

func TestParseDockerStats(t *testing.T) {
	out := "opini-test-beban\t512.5MiB / 6GiB\t12.50%\nopini-postgres\t1.5GiB / 27.69GiB\t0.10%\nbph-odk-nginx-1\t10MiB / 1GiB\t0.00%\n" +
		"opini-test-gpu\t900kB / 4GiB\t1%\n"
	rows, err := parseDockerStats(out, []string{"opini-test-"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Series != "opini-test-beban" || rows[0].MemMiB != 512.5 || rows[0].CPUPct != 12.5 ||
		rows[0].Note != "limit=6GiB" {
		t.Fatalf("baris = %+v", rows)
	}
	tot := rows[2]
	if tot.Series != "total-docker" || math.Abs(tot.MemMiB-(512.5+900e3/mib)) > 1e-9 || tot.CPUPct != 13.5 {
		t.Fatalf("total = %+v", tot)
	}
	all, _ := parseDockerStats(out, []string{"*"})
	if len(all) != 5 {
		t.Fatalf("* = %d baris", len(all))
	}
	if _, err := parseDockerStats("x\t12XB / 1GiB\t0%\n", []string{"x"}); err == nil {
		t.Fatal("satuan aneh harus galat")
	}
	for in, want := range map[string]float64{"1.5GiB": 1536, "512KiB": 0.5, "2048B": 2048.0 / mib, "1GB": 1e9 / mib, " 3MiB ": 3} {
		got, err := parseDockerSize(in)
		if err != nil || math.Abs(got-want) > 1e-9 {
			t.Fatalf("%q = %v, %v; mau %v", in, got, err, want)
		}
	}
}

func TestParseNvidiaSMI(t *testing.T) {
	r, err := parseNvidiaSMI("69, 2100, 64.33, 7351, 65\n")
	if err != nil {
		t.Fatal(err)
	}
	if r.TempC != 69 || r.SMMHz != 2100 || r.PowerW != 64.33 || r.MemMiB != 7351 || r.CPUPct != 65 || r.Kind != "gpu" {
		t.Fatalf("%+v", r)
	}
	r, err = parseNvidiaSMI("45, 210, [N/A], 2000, 0")
	if err != nil || !math.IsNaN(r.PowerW) {
		t.Fatalf("N/A: %+v %v", r, err)
	}
	if _, err := parseNvidiaSMI("galat"); err == nil {
		t.Fatal("keluaran rusak harus galat")
	}
}

// csvSeri membuat CSV RunRAM sintetis: satu seri sum naik linear 2 MiB/mnt + satu seri sys.
func csvSeri(t *testing.T, minutes int, step time.Duration, grow float64) string {
	t.Helper()
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write(RAMHeader)
	t0 := time.Date(2026, 12, 1, 22, 0, 0, 0, time.Local)
	for el := time.Duration(0); el <= time.Duration(minutes)*time.Minute; el += step {
		m := el.Minutes()
		at := t0.Add(el)
		_ = w.Write(RAMRow{At: at, T: el.Seconds(), Kind: "sum", Series: "tree:uji", MemMiB: 300 + grow*m, CPUPct: 10}.record())
		_ = w.Write(RAMRow{At: at, T: el.Seconds(), Kind: "sys", Series: "ram_bebas", MemMiB: 5000 - 10*m}.record())
		_ = w.Write(RAMRow{At: at, T: el.Seconds(), Kind: "proc", Series: "opini.exe", PID: 1, MemMiB: 1}.record())
	}
	_ = w.Write(RAMRow{At: t0, Kind: "gpu", Series: "galat", Note: "x"}.record())
	_ = w.Write(RAMRow{At: t0, T: 60, Kind: "gpu", Series: "gpu0", MemMiB: 3000, TempC: 70, SMMHz: 2000, PowerW: 40}.record())
	_ = w.Write(RAMRow{At: t0, T: 120, Kind: "gpu", Series: "gpu0", MemMiB: 3500, TempC: 75, SMMHz: 1000, PowerW: math.NaN()}.record())
	w.Flush()
	return b.String()
}

func TestSummarizeRAM(t *testing.T) {
	in := csvSeri(t, 30, 5*time.Second, 2)
	ss, err := SummarizeRAM(strings.NewReader(in), RAMSummaryOpts{Marks: []float64{0, 5, 10, 20, 30}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 3 {
		t.Fatalf("seri = %d (%+v), mau 3 (proc & galat dilewati)", len(ss), ss)
	}
	u := ss[0]
	if u.Kind != "sum" || u.Series != "tree:uji" {
		t.Fatalf("urutan seri: %+v", u)
	}
	// titik menit 10 = rata-rata ±30 s di sekitar 320 → 320
	if p := u.Points[2]; math.Abs(p.Mem-320) > 1e-6 || p.N != 13 || p.CPU != 10 {
		t.Fatalf("titik mnt 10 = %+v", p)
	}
	// titik menit 0 hanya separuh jendela (0..30 s)
	if p := u.Points[0]; p.N != 7 || math.Abs(p.Mem-300.5) > 1e-6 {
		t.Fatalf("titik mnt 0 = %+v", p)
	}
	if u.MemMax != 360 || u.MemMaxAtMin != 30 || u.MemMin != 300 || math.Abs(u.SlopeMiBPerMin-2) > 1e-3 {
		t.Fatalf("puncak/min/kemiringan = %+v", u)
	}
	sys := ss[1]
	if sys.MemMin != 4700 || sys.MemMinAtMin != 30 || math.Abs(sys.SlopeMiBPerMin+10) > 1e-3 {
		t.Fatalf("sys = %+v", sys)
	}
	g := ss[2]
	if g.TempMax != 75 || g.PowerMax != 40 || g.SMMean != 1500 || g.MemMax != 3500 {
		t.Fatalf("gpu = %+v", g)
	}
	// titik di luar data → sampel terdekat (N=0)
	if p := g.Points[4]; p.N != 0 || p.Mem != 3500 {
		t.Fatalf("titik terdekat = %+v", p)
	}
	var md bytes.Buffer
	if err := WriteRAMMarkdown(&md, ss, []float64{0, 5, 10, 20, 30}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md.String(), "| 310 | 320 | 340 |") ||
		!strings.Contains(md.String(), "360 (30.0)") || !strings.Contains(md.String(), "suhu maks 75 °C") {
		t.Fatalf("markdown:\n%s", md.String())
	}
	// datar = kemiringan 0
	flat, _ := SummarizeRAM(strings.NewReader(csvSeri(t, 30, 10*time.Second, 0)), RAMSummaryOpts{Marks: []float64{5, 30}})
	if math.Abs(flat[0].SlopeMiBPerMin) > 1e-9 {
		t.Fatalf("seri datar kemiringan %v", flat[0].SlopeMiBPerMin)
	}
	if _, err := SummarizeRAM(strings.NewReader("a,b\n1,2\n"), RAMSummaryOpts{}); err == nil {
		t.Fatal("kolom kurang harus galat")
	}
}

func TestRunRAMSnapshotPalsu(t *testing.T) {
	var calls int
	t0 := time.Now()
	cfg := RAMConfig{Names: []string{"opini.exe"}, Trees: map[string]uint32{"uji": 7}, Interval: 10 * time.Millisecond,
		StopWhenTreesExit: true,
		snapshot: func() (ProcSnapshot, error) {
			calls++
			s := ProcSnapshot{At: t0.Add(time.Duration(calls) * time.Second), Sys: SysMem{AvailBytes: 1 << 30}}
			if calls <= 3 { // akar keluar setelah sampel ke-3
				s.Procs = []ProcInfo{{PID: 7, Name: "opini.exe", Created: 1, WS: 100 * mib, CPU100ns: uint64(calls) * 1e7}}
			}
			return s, nil
		}}
	var b bytes.Buffer
	n, err := RunRAM(context.Background(), cfg, &b)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("snapshot dipanggil %d kali, mau 4 (berhenti setelah akar keluar)", calls)
	}
	recs, err := csv.NewReader(&b).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs)-1 != n || strings.Join(recs[0], ",") != strings.Join(RAMHeader, ",") {
		t.Fatalf("baris %d vs n %d, header %v", len(recs)-1, n, recs[0])
	}
	if _, err := RunRAM(context.Background(), RAMConfig{Interval: time.Millisecond,
		snapshot: func() (ProcSnapshot, error) { return ProcSnapshot{}, errNoSnapshot }}, &bytes.Buffer{}); err == nil {
		t.Fatal("galat snapshot harus diteruskan")
	}
}

func TestTakeProcSnapshotNyata(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("hanya Windows")
	}
	s, err := TakeProcSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	self := uint32(os.Getpid())
	var me *ProcInfo
	for i := range s.Procs {
		if s.Procs[i].PID == self {
			me = &s.Procs[i]
		}
	}
	if me == nil || me.WS == 0 || me.Created == 0 || !strings.HasSuffix(strings.ToLower(me.Name), ".exe") {
		t.Fatalf("proses sendiri tidak terbaca: %+v (dari %d proses)", me, len(s.Procs))
	}
	if s.Sys.TotalBytes == 0 || s.Sys.AvailBytes == 0 || s.Sys.AvailBytes > s.Sys.TotalBytes {
		t.Fatalf("memori sistem: %+v", s.Sys)
	}
	if len(treeMembers(s.Procs, me.PPID)) < 2 {
		t.Fatal("pohon induk test harus memuat proses test")
	}
}

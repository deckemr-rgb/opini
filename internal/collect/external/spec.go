// Package external menjalankan worker scraper eksternal (Python/Node) sebagai collect.Collector lewat kontrak
// JSONL (KONSEP §5, docs/KONTRAK-WORKER.md): stdin = satu baris Request JSON (lalu baris kontrol cancel),
// stdout = baris item/checkpoint/done/log, stderr = log bebas (dikuras ke berkas log run), exit code
// 0/10/11/12/13. Di Windows setiap proses worker dimasukkan ke Job Object KILL_ON_JOB_CLOSE tepat setelah
// Start sehingga proses cucu (Playwright/Chrome) ikut mati bila worker selesai, dibatalkan, atau opini.exe crash.
package external

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

// Spec konfigurasi satu worker eksternal (satu collector).
type Spec struct {
	// Name nilai collection_runs.collector & kunci registri (mis. "twscrape").
	Name string `json:"name"`
	// Platform kanal (collect.X, collect.TikTok, ...). Item dari worker SELALU diberi platform ini.
	Platform string `json:"platform"`
	// Command program yang dijalankan (path absolut disarankan, mis. E:\opini-data\venv\x\Scripts\python.exe).
	Command string `json:"command"`
	// Args argumen tetap (TIDAK PERNAH berisi rahasia; rahasia hanya lewat stdin).
	Args []string `json:"args"`
	// Dir direktori kerja (kosong = direktori berkas skrip pertama di Args, bila ada).
	Dir string `json:"dir,omitempty"`
	// Env tambahan "KUNCI=nilai" (setelah env bawaan runner).
	Env []string `json:"env,omitempty"`
	// NeedsAccount worker butuh akun dari pool (sesi dikirim di Request.account lewat stdin).
	NeedsAccount bool `json:"needs_account"`
	// Timeout batas total satu proses worker (0 = DefaultTimeout).
	Timeout Duration `json:"timeout,omitempty"`
	// StallTimeout batas diam stdout (tanpa baris apa pun) sebelum worker dianggap macet (0 = DefaultStall).
	StallTimeout Duration `json:"stall_timeout,omitempty"`
	// WaitDelay jeda setelah {"type":"cancel"} sebelum Job Object di-terminate (0 = DefaultWaitDelay).
	WaitDelay Duration `json:"wait_delay,omitempty"`
	// AccountCooldown jeda akun setelah exit 10 (0 = DefaultAccountCooldown).
	AccountCooldown Duration `json:"account_cooldown,omitempty"`
	// AccountRest jeda istirahat akun setelah run sukses (0 = tanpa jeda).
	AccountRest Duration `json:"account_rest,omitempty"`
	// PlatformPause lama kanal dijeda setelah exit 12 (0 = DefaultPlatformPause).
	PlatformPause Duration `json:"platform_pause,omitempty"`
	// MaxAccountSwitch berapa kali run pindah akun setelah exit 11 (0 = DefaultAccountSwitch).
	MaxAccountSwitch int `json:"max_account_switch,omitempty"`
	// TmpDir induk direktori sementara worker (TEMP/TMP); kosong = DefaultTmpDir.
	TmpDir string `json:"tmp_dir,omitempty"`
	// LogDir direktori berkas log stderr per run; kosong = DefaultLogDir.
	LogDir string `json:"log_dir,omitempty"`
	// Caps kemampuan collector (filter tanggal, mode urut, maks per query).
	DateFilter  bool     `json:"date_filter,omitempty"`
	SortModes   []string `json:"sort_modes,omitempty"`
	MaxPerQuery int      `json:"max_per_query,omitempty"`
}

// Nilai bawaan.
const (
	DefaultTimeout         = 7 * time.Minute // di bawah collectTimeout job (8 menit)
	DefaultStall           = 3 * time.Minute
	DefaultWaitDelay       = 10 * time.Second
	DefaultAccountCooldown = 15 * time.Minute
	DefaultPlatformPause   = 30 * time.Minute
	DefaultAccountSwitch   = 2
)

// DefaultTmpDir / DefaultLogDir lokasi bawaan (tidak pernah C:).
var (
	DefaultTmpDir = dataPath("tmp")
	DefaultLogDir = filepath.Join(dataPath("logs"), "workers")
)

func dataPath(sub string) string {
	d := os.Getenv("OPINI_DATA")
	if d == "" {
		d = `E:\opini-data`
	}
	return filepath.Join(d, sub)
}

// Duration time.Duration yang dibaca dari JSON sebagai string ("90s", "5m") atau angka detik.
type Duration time.Duration

// UnmarshalJSON menerima "5m" atau 300.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		v, err := time.ParseDuration(s)
		if err != nil {
			return fmt.Errorf("durasi %q: %w", s, err)
		}
		*d = Duration(v)
		return nil
	}
	var n float64
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("durasi harus string (\"5m\") atau angka detik: %w", err)
	}
	*d = Duration(time.Duration(n * float64(time.Second)))
	return nil
}

// MarshalJSON menulis durasi sebagai string.
func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(time.Duration(d).String()) }

func or(d Duration, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return time.Duration(d)
}

// Validate memeriksa Spec minimal.
func (s Spec) Validate() error {
	switch {
	case strings.TrimSpace(s.Name) == "":
		return errors.New("spec worker: name kosong")
	case strings.TrimSpace(s.Platform) == "":
		return fmt.Errorf("spec worker %s: platform kosong", s.Name)
	case strings.TrimSpace(s.Command) == "":
		return fmt.Errorf("spec worker %s: command kosong", s.Name)
	}
	return nil
}

// Caps kemampuan collector dari Spec.
func (s Spec) Caps() collect.Caps {
	return collect.Caps{DateFilter: s.DateFilter, SortModes: s.SortModes, MaxPerQuery: s.MaxPerQuery}
}

// WorkersDir lokasi folder workers/ repo: env OPINI_WORKERS_DIR, lalu <dir exe>\..\workers, lalu .\workers.
func WorkersDir() string {
	if d := os.Getenv("OPINI_WORKERS_DIR"); d != "" {
		return d
	}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Join(filepath.Dir(filepath.Dir(exe)), "workers")
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	return "workers"
}

// pythonArgs argumen interpreter Python: -I (isolasi: tanpa cwd/PYTHON* di sys.path — skrip menambah
// foldernya sendiri ke sys.path), -X utf8 dan -u (karena -I mengabaikan PYTHONUTF8/PYTHONUNBUFFERED).
func pythonArgs(script string) []string { return []string{"-I", "-X", "utf8", "-u", script} }

// DefaultSpecs worker bawaan M2 (§4 PROMPT). Python memakai venv per kanal E:\opini-data\venv\<kanal>.
func DefaultSpecs() []Spec {
	wd := WorkersDir()
	py := func(kanal string) string { return filepath.Join(dataPath("venv"), kanal, "Scripts", "python.exe") }
	pyScript := func(kanal string) string { return filepath.Join(wd, kanal, kanal+".py") } // workers/<kanal>/<kanal>.py
	mk := func(name, platform, kanal string, acct bool, date bool) Spec {
		return Spec{Name: name, Platform: platform, Command: py(kanal), Args: pythonArgs(pyScript(kanal)),
			NeedsAccount: acct, DateFilter: date, SortModes: []string{"latest", "top"}}
	}
	// TikTok: workers/tiktok/tiktok.py (pyproject + uv.lock sendiri). Hanya urutan relevansi platform; filter
	// tanggal dilakukan worker di sisi klien (date_filter=false karena tidak memperdalam pencarian).
	tiktok := mk("tiktokapi", collect.TikTok, "tiktok", true, false)
	tiktok.Args = pythonArgs(filepath.Join(wd, "tiktok", "tiktok.py"))
	tiktok.SortModes = []string{"relevance"}
	tiktok.MaxPerQuery = 5000
	return []Spec{
		mk("twscrape", collect.X, "x", true, true),
		tiktok,
		instagramSpec(wd, py("instagram")),
		facebookSpec(wd, py("facebook")),
		mk("threads", collect.Threads, "threads", true, false),
		{Name: "gplay", Platform: collect.PlayStore, Command: "node",
			Args: []string{filepath.Join(wd, "playstore", "playstore.mjs")}, SortModes: []string{"latest", "relevance"}},
	}
}

// instagramSpec worker Instagram (workers/instagram, instagrapi; pyproject+uv.lock, venv E:\opini-data\venv\instagram).
// Hashtag/kata kunci tanpa filter tanggal server: since/until disaring di worker. Sort "latest" = tab recent,
// "top" = tab top. Threads TIDAK didukung instagrapi (lihat DECISIONS) — kanal threads tetap belum_tersedia.
func instagramSpec(wd, python string) Spec {
	return Spec{Name: "instagrapi", Platform: collect.Instagram, Command: python,
		Args:         pythonArgs(filepath.Join(wd, "instagram", "instagram.py")),
		NeedsAccount: true, SortModes: []string{"latest", "top"}, AccountRest: Duration(2 * time.Minute)}
}

// facebookSpec worker Facebook (workers/facebook, facebook-gql-scraper; pyproject+uv.lock, venv
// E:\opini-data\venv\facebook). Pencarian post publik lewat SERP GraphQL dengan sesi cookie dari pool.
// Filter tanggal server tidak dijamin, jadi since/until disaring di worker (DateFilter=false). Sort "latest" =
// filter recent_posts, "top" = relevansi. Jeda istirahat akun 3 m untuk menekan risiko checkpoint.
func facebookSpec(wd, python string) Spec {
	return Spec{Name: "fbgql", Platform: collect.Facebook, Command: python,
		Args:         pythonArgs(filepath.Join(wd, "facebook", "facebook.py")),
		NeedsAccount: true, SortModes: []string{"latest", "top"}, AccountRest: Duration(3 * time.Minute)}
}

// ChannelCollector nama collector eksternal bawaan per kanal.
var ChannelCollector = map[string]string{
	collect.X: "twscrape", collect.TikTok: "tiktokapi", collect.Instagram: "instagrapi",
	collect.Facebook: "fbgql", collect.Threads: "threads", collect.PlayStore: "gplay",
}

// ConfigPath berkas override spec: %OPINI_DATA%\config\workers.json (opsional).
func ConfigPath() string { return filepath.Join(dataPath("config"), "workers.json") }

// LoadSpecs DefaultSpecs digabung dengan override dari berkas path (bila ada): entri bernama sama mengganti
// field yang diisi; entri baru ditambahkan. Berkas tidak ada → bawaan saja.
func LoadSpecs(path string) ([]Spec, error) {
	specs := DefaultSpecs()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return specs, nil
	}
	if err != nil {
		return nil, fmt.Errorf("baca %s: %w", path, err)
	}
	var over []json.RawMessage
	if err := json.Unmarshal(b, &over); err != nil {
		return nil, fmt.Errorf("urai %s (harus array spec): %w", path, err)
	}
	idx := map[string]int{}
	for i, s := range specs {
		idx[s.Name] = i
	}
	for _, raw := range over {
		var probe struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(raw, &probe); err != nil || probe.Name == "" {
			return nil, fmt.Errorf("%s: entri tanpa name", path)
		}
		if i, ok := idx[probe.Name]; ok {
			s := specs[i]
			if err := json.Unmarshal(raw, &s); err != nil {
				return nil, fmt.Errorf("%s: spec %s: %w", path, probe.Name, err)
			}
			specs[i] = s
			continue
		}
		var s Spec
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("%s: spec %s: %w", path, probe.Name, err)
		}
		idx[s.Name] = len(specs)
		specs = append(specs, s)
	}
	sort.SliceStable(specs, func(i, j int) bool { return specs[i].Name < specs[j].Name })
	return specs, nil
}

// Installed apakah program (dan skrip pertama di Args yang berakhiran .py/.js/.mjs) ada di disk.
func (s Spec) Installed() bool {
	if _, err := lookPath(s.Command); err != nil {
		return false
	}
	for _, a := range s.Args {
		switch strings.ToLower(filepath.Ext(a)) {
		case ".py", ".js", ".mjs", ".cjs":
			if _, err := os.Stat(a); err != nil {
				return false
			}
			return true
		}
	}
	return true
}

// scriptDir direktori skrip pertama di Args (untuk Dir bawaan).
func (s Spec) scriptDir() string {
	for _, a := range s.Args {
		switch strings.ToLower(filepath.Ext(a)) {
		case ".py", ".js", ".mjs", ".cjs":
			return filepath.Dir(a)
		}
	}
	return ""
}

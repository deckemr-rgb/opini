package doctor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/store"
)

// CurlImage dipakai untuk menguji Ollama dari dalam container (tag di-pin, dicek 2026-12-01).
const CurlImage = "curlimages/curl:8.23.0"

// Options adalah masukan pemeriksaan.
type Options struct {
	DBURL    string // URL Postgres dari config
	DBURLErr error  // galat saat memuat config (mis. rahasia belum ada)
	RepoRoot string // untuk mencari bin\tailwindcss.exe
	SkipSlow bool   // lewati docker run curl (uji cepat)
}

// EnvVarsM0 adalah env var path yang wajib berada di E: (PROMPT M0, ADR-002).
var EnvVarsM0 = []string{"GOPATH", "GOMODCACHE", "GOCACHE", "GOTMPDIR", "UV_CACHE_DIR", "UV_PYTHON_INSTALL_DIR",
	"UV_TOOL_DIR", "UV_TOOL_BIN_DIR", "OLLAMA_MODELS", "HF_HOME", "TORCH_HOME", "XDG_CACHE_HOME",
	"PLAYWRIGHT_BROWSERS_PATH", "npm_config_cache", "OPINI_DATA"}

// extraDirs: lokasi tool standar di E: yang mungkin belum ada di PATH proses.
var extraDirs = []string{`E:\tools\go\bin`, `E:\go\bin`, `E:\uv\bin`, `E:\Ollama`}

// Checks menyusun daftar pemeriksaan standar.
func Checks(o Options) []Check {
	cs := []Check{
		checkEnvPaths,
		checkGoroot,
		checkDisk,
		checkDocker,
		checkVHDX,
		func(ctx context.Context) []Result { return checkPostgres(ctx, o) },
		toolCheck("Go", "go", []string{"version"}, true),
		toolCheck("templ", "templ", []string{"version"}, false),
		func(ctx context.Context) []Result { return checkTailwind(ctx, o.RepoRoot) },
		toolCheck("uv", "uv", []string{"--version"}, true),
		toolCheck("Node", "node", []string{"--version"}, false),
		toolCheck("yt-dlp", "yt-dlp", []string{"--version"}, false),
		toolCheck("ffmpeg", "ffmpeg", []string{"-version"}, false),
		toolCheck("Ollama", "ollama", []string{"--version"}, false),
		checkNvidia,
	}
	if !o.SkipSlow {
		cs = append(cs, checkOllamaFromContainer)
	}
	return cs
}

// lookupEnv: env proses dulu, fallback registry user.
func lookupEnv(name string) (string, string) {
	if v := os.Getenv(name); v != "" {
		return v, "proses"
	}
	if v := userEnv(name); v != "" {
		return v, "registry user"
	}
	return "", ""
}

func checkEnvPaths(context.Context) []Result {
	var rs []Result
	for _, n := range EnvVarsM0 {
		v, src := lookupEnv(n)
		st, d := ClassifyEnvPath(v)
		if src == "registry user" {
			d += " (dari registry; buka terminal baru agar proses memuatnya)"
		}
		r := Result{Group: "path", Name: n, Status: st, Detail: d, Required: true}
		if st != OK {
			r.Fix = `jalankan deploy\setup-e-drive.ps1 (set env user ke E:), lalu buka terminal baru`
		}
		rs = append(rs, r)
	}
	return rs
}

func runCmd(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

// findTool mencari binary di lokasi standar E: dulu (ADR-002), lalu di PATH proses.
func findTool(name string) string {
	for _, d := range extraDirs {
		p := filepath.Join(d, name+".exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	return ""
}

func checkGoroot(ctx context.Context) []Result {
	r := Result{Group: "path", Name: "go env GOROOT", Required: true}
	goBin := findTool("go")
	if goBin == "" {
		r.Status, r.Detail, r.Fix = Fail, "go tidak ditemukan", `pasang Go ke E:\tools\go`
		return []Result{r}
	}
	out, err := runCmd(ctx, 20*time.Second, goBin, "env", "GOROOT")
	if err != nil {
		r.Status, r.Detail = Fail, fmt.Sprintf("go env GOROOT: %v", err)
		return []Result{r}
	}
	v := FirstLine(out)
	r.Status, r.Detail = ClassifyEnvPath(v)
	if r.Status != OK {
		r.Fix = `pakai Go di E:\tools\go (taruh E:\tools\go\bin paling depan di PATH)`
	}
	return []Result{r}
}

func checkDisk(context.Context) []Result {
	type d struct {
		root       string
		warn, fail uint64
		fix        string
	}
	ds := []d{
		{`C:\`, 10e9, 3e9, "kosongkan C: (Disk Cleanup, pindahkan cache ke E:); jangan instal apa pun ke C:"},
		{`E:\`, 50e9, 10e9, `bersihkan E:\opini-data\tmp dan log lama (> 30 hari)`},
	}
	var rs []Result
	for _, x := range ds {
		r := Result{Group: "disk", Name: "ruang kosong " + x.root[:2], Required: true}
		free, err := diskFree(x.root)
		if err != nil {
			r.Status, r.Detail = Fail, err.Error()
		} else {
			r.Status = ClassifyDiskFree(free, x.warn, x.fail)
			r.Detail = fmt.Sprintf("%s kosong (peringatan < %s, gagal < %s)", GB(free), GB(x.warn), GB(x.fail))
		}
		if r.Status != OK {
			r.Fix = x.fix
		}
		rs = append(rs, r)
	}
	return rs
}

func checkDocker(ctx context.Context) []Result {
	r := Result{Group: "docker", Name: "docker info", Required: true}
	out, err := runCmd(ctx, 30*time.Second, "docker", "info", "--format", "{{.ServerVersion}}|{{.MemTotal}}|{{.NCPU}}")
	if err != nil {
		r.Status, r.Detail = Fail, "Docker tidak menjawab: "+FirstLine(out)
		r.Fix = "jalankan Docker Desktop lalu ulangi"
		return []Result{r}
	}
	f := strings.Split(FirstLine(out), "|")
	if len(f) != 3 {
		r.Status, r.Detail = Warn, "format docker info tidak dikenal: "+FirstLine(out)
		return []Result{r}
	}
	r.Status, r.Detail = OK, "server "+f[0]
	mem := Result{Group: "docker", Name: "memori Docker"}
	b, err := strconv.ParseUint(f[1], 10, 64)
	if err != nil {
		mem.Status, mem.Detail = Warn, "MemTotal tidak terbaca: "+f[1]
	} else {
		mem.Detail = fmt.Sprintf("%s, %s CPU", GB(b), f[2])
		mem.Status = OK
		if b < 8e9 {
			mem.Status = Warn
			mem.Fix = `naikkan memori WSL di %USERPROFILE%\.wslconfig (lihat deploy\wslconfig.example), butuh persetujuan pengguna`
		}
	}
	return []Result{r, mem}
}

func checkVHDX(context.Context) []Result {
	r := Result{Group: "docker", Name: "lokasi VHDX", Required: true}
	var dirs []string
	if app := os.Getenv("APPDATA"); app != "" {
		if b, err := os.ReadFile(filepath.Join(app, "Docker", "settings-store.json")); err == nil {
			if d, err := ParseDockerSettings(b); err == nil && d != "" {
				dirs = append(dirs, d)
			}
		}
	}
	dirs = append(dirs, `E:\docker`, `E:\DockerDesktopWSL`)
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		dirs = append(dirs, filepath.Join(la, "Docker", "wsl"))
	}
	var found []string
	for _, d := range dirs {
		_ = filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !e.IsDir() && strings.EqualFold(filepath.Ext(p), ".vhdx") {
				found = append(found, p)
			}
			return nil
		})
	}
	if len(found) == 0 {
		r.Status, r.Detail = Warn, "file *.vhdx tidak ditemukan di "+strings.Join(dirs, ", ")
		r.Fix = "Docker Desktop > Settings > Resources > Advanced > Disk image location = E:\\DockerDesktopWSL (ADR-003)"
		return []Result{r}
	}
	var onC []string
	for _, f := range found {
		if OnC(f) {
			onC = append(onC, f)
		}
	}
	if len(onC) > 0 {
		r.Status, r.Detail = Fail, "VHDX di C:: "+strings.Join(onC, ", ")
		r.Fix = "pindahkan disk image Docker ke E:\\DockerDesktopWSL (Settings > Resources > Advanced), ADR-003"
		return []Result{r}
	}
	r.Status, r.Detail = OK, strings.Join(found, ", ")
	return []Result{r}
}

func checkPostgres(ctx context.Context, o Options) []Result {
	r := Result{Group: "postgres", Name: "koneksi Postgres", Required: true}
	if o.DBURLErr != nil || o.DBURL == "" {
		r.Status, r.Detail = Fail, fmt.Sprintf("config: %v", o.DBURLErr)
		r.Fix = `jalankan .\tasks.ps1 setup (membuat E:\opini-data\secrets\*.env)`
		return []Result{r}
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	c, err := pgx.Connect(cctx, o.DBURL)
	if err != nil {
		r.Status, r.Detail = Fail, "tidak bisa konek ke 127.0.0.1:5433 (detail di log)"
		r.Fix = `docker compose -f deploy/docker-compose.yml --profile core up -d postgres (atau .\tasks.ps1 up)`
		return []Result{r}
	}
	defer c.Close(context.Background())
	var ver string
	if err := c.QueryRow(cctx, "SHOW server_version").Scan(&ver); err != nil {
		r.Status, r.Detail = Fail, "query versi gagal: "+err.Error()
		return []Result{r}
	}
	r.Status, r.Detail = OK, "PostgreSQL "+ver
	rs := []Result{r}

	ext := Result{Group: "postgres", Name: "extension vector", Required: true}
	var ev string
	err = c.QueryRow(cctx, "SELECT extversion FROM pg_extension WHERE extname='vector'").Scan(&ev)
	switch {
	case err == pgx.ErrNoRows:
		ext.Status, ext.Detail, ext.Fix = Fail, "belum dibuat", "opini migrate up"
	case err != nil:
		ext.Status, ext.Detail = Fail, err.Error()
	default:
		ext.Status, ext.Detail = OK, "pgvector "+ev
	}
	rs = append(rs, ext)

	mig := Result{Group: "postgres", Name: "versi migrasi", Required: true}
	v, err := store.Version(ctx, o.DBURL)
	switch {
	case err != nil:
		mig.Status, mig.Detail, mig.Fix = Fail, "tidak terbaca: "+err.Error(), "opini migrate up"
	case v < 1:
		mig.Status, mig.Detail, mig.Fix = Fail, fmt.Sprintf("versi %d", v), "opini migrate up"
	default:
		mig.Status, mig.Detail = OK, fmt.Sprintf("versi %d", v)
	}
	return append(rs, mig)
}

func toolCheck(label, bin string, args []string, required bool) Check {
	return func(ctx context.Context) []Result {
		return []Result{toolResult(ctx, label, findTool(bin), args, required)}
	}
}

func toolResult(ctx context.Context, label, path string, args []string, required bool) Result {
	r := Result{Group: "tool", Name: label, Required: required}
	if path == "" {
		r.Status, r.Detail = Warn, "tidak ditemukan"
		if required {
			r.Status = Fail
		}
		r.Fix = "pasang " + label + " ke E: (lihat docs/SETUP-MANUAL.md)"
		return r
	}
	out, err := runCmd(ctx, 20*time.Second, path, args...)
	ver := FirstLine(out)
	if err != nil {
		r.Status, r.Detail = Warn, fmt.Sprintf("%s gagal dijalankan: %v", path, err)
		if required {
			r.Status = Fail
		}
		return r
	}
	r.Status = ClassifyBinaryPath(path)
	r.Detail = ver + " @ " + path
	if r.Status == Warn {
		r.Fix = "binary di C: (diterima sementara, ADR-004); pindahkan ke E: bila memungkinkan"
	}
	return r
}

func checkTailwind(ctx context.Context, root string) []Result {
	p := filepath.Join(root, "bin", "tailwindcss.exe")
	if _, err := os.Stat(p); err != nil {
		return []Result{{Group: "tool", Name: "tailwindcss", Status: Warn, Detail: "bin\\tailwindcss.exe tidak ada",
			Fix: `.\tasks.ps1 setup`}}
	}
	return []Result{toolResult(ctx, "tailwindcss", p, []string{"--help"}, false)}
}

func checkNvidia(ctx context.Context) []Result {
	r := Result{Group: "gpu", Name: "driver NVIDIA"}
	bin := findTool("nvidia-smi")
	if bin == "" {
		r.Status, r.Detail, r.Fix = Warn, "nvidia-smi tidak ditemukan", "pasang driver NVIDIA terbaru"
		return []Result{r}
	}
	out, err := runCmd(ctx, 20*time.Second, bin, "--query-gpu=name,driver_version,memory.total,memory.used", "--format=csv,noheader")
	if err != nil {
		r.Status, r.Detail = Warn, "nvidia-smi gagal: "+FirstLine(out)
		return []Result{r}
	}
	gs, err := ParseNvidiaSmi(out)
	if err != nil {
		r.Status, r.Detail = Warn, err.Error()
		return []Result{r}
	}
	g := gs[0]
	r.Status = OK
	r.Detail = fmt.Sprintf("%s, driver %s, VRAM %d MiB (terpakai %d MiB)", g.Name, g.Driver, g.MemTotalMiB, g.MemUsedMiB)
	return []Result{r}
}

// OllamaContainerFix adalah saran perbaikan bila Ollama tidak terjangkau dari container.
// OLLAMA_HOST cukup 127.0.0.1: Docker Desktop meneruskan host.docker.internal ke loopback host,
// sedangkan 0.0.0.0 membuka port 11434 ke seluruh LAN (ADR-014).
const OllamaContainerFix = `pasang/jalankan Ollama (E:\Ollama, OLLAMA_MODELS di E:) dengan OLLAMA_HOST=127.0.0.1:11434 ` +
	`(jangan 0.0.0.0: membuka port ke LAN); container menjangkaunya lewat http://host.docker.internal:11434 ` +
	`yang diteruskan Docker Desktop. Cek: docker run --rm ` + CurlImage + ` -s http://host.docker.internal:11434/api/version`

func checkOllamaFromContainer(ctx context.Context) []Result {
	r := Result{Group: "ollama", Name: "Ollama dari container"}
	cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(cctx, "docker", "run", "--rm", CurlImage, "-s", "-m", "3",
		"http://host.docker.internal:11434/api/version")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	line := FirstLine(stdout.String())
	if err != nil || !strings.Contains(line, "version") {
		r.Status = Warn
		r.Detail = "tidak terjangkau dari container"
		if err != nil {
			r.Detail += fmt.Sprintf(" (%v)", err)
		}
		r.Fix = OllamaContainerFix
		return []Result{r}
	}
	r.Status, r.Detail = OK, line
	return []Result{r}
}

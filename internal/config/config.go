// Package config memuat konfigurasi Opini dari env. Semua path data WAJIB di E: (lihat doctor).
package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultOllamaURL: Ollama native di host. Container menjangkaunya lewat host.docker.internal
// (diteruskan Docker Desktop), jadi OLLAMA_HOST cukup 127.0.0.1 (ADR-014).
const DefaultOllamaURL = "http://127.0.0.1:11434"

// DefaultLLMModel adalah model SEA-LION bawaan untuk laptop RTX 4060 8 GB (ADR-014, BENCH M0b(3)).
// Nama lokal hasil `ollama create` dari GGUF aisingapore/Gemma-SEA-LION-v5-E2B-GGUF (lihat VERSIONS.md).
// Ganti lewat env OPINI_LLM_MODEL.
const DefaultLLMModel = "sealion-e2b:q4_k_m"

// Version diisi lewat -ldflags "-X github.com/opini-riset/opini/internal/config.Version=...".
var Version = "0.1.0-dev"

type Config struct {
	DataDir         string // E:\opini-data
	SecretsDir      string // E:\opini-data\secrets
	LogDir          string // E:\opini-data\logs
	TmpDir          string // E:\opini-data\tmp
	ThumbsDir       string // E:\opini-data\thumbs
	ModelsDir       string // E:\opini-data\models
	Listen          string // 127.0.0.1:8080
	DBURL           string // postgres://opini:<pw>@127.0.0.1:5433/opini
	Dev             bool   // OPINI_DEV=1 → /dev/komponen, template reload
	OllamaURL       string
	LLMModel        string // tag model Ollama untuk klasifikasi LLM (OPINI_LLM_MODEL)
	ThumbQuotaBytes int64
}

// Load membaca env + file rahasia E:\opini-data\secrets\opini.env (KEY=VALUE, tidak di-log).
func Load() (*Config, error) {
	return LoadAt(getenv("OPINI_DATA", `E:\opini-data`))
}

// LoadAt resolves secrets and data paths for an explicitly selected installation.
func LoadAt(data string) (*Config, error) {
	c := &Config{
		DataDir:         data,
		SecretsDir:      filepath.Join(data, "secrets"),
		LogDir:          filepath.Join(data, "logs"),
		TmpDir:          filepath.Join(data, "tmp"),
		ThumbsDir:       filepath.Join(data, "thumbs"),
		ModelsDir:       filepath.Join(data, "models"),
		Listen:          getenv("OPINI_LISTEN", "127.0.0.1:8080"),
		Dev:             os.Getenv("OPINI_DEV") == "1",
		OllamaURL:       getenv("OPINI_OLLAMA_URL", DefaultOllamaURL),
		LLMModel:        getenv("OPINI_LLM_MODEL", DefaultLLMModel),
		ThumbQuotaBytes: 5 << 30,
	}
	sec, err := readEnvFile(filepath.Join(c.SecretsDir, "opini.env"))
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("baca secrets/opini.env: %w", err)
	}
	c.DBURL = os.Getenv("OPINI_DB_URL")
	if c.DBURL == "" {
		c.DBURL = sec["OPINI_DB_URL"]
	}
	if c.DBURL == "" {
		pw := sec["POSTGRES_PASSWORD"]
		if pw == "" {
			return c, fmt.Errorf("OPINI_DB_URL/POSTGRES_PASSWORD tidak ada: jalankan .\\tasks.ps1 setup")
		}
		c.DBURL = fmt.Sprintf("postgres://opini:%s@127.0.0.1:5433/opini?sslmode=disable", pw)
	}
	return c, nil
}

// Secret membaca satu nilai dari secrets/opini.env (mis. kunci instans). Tidak pernah di-log.
func (c *Config) Secret(key string) (string, error) {
	m, err := readEnvFile(filepath.Join(c.SecretsDir, "opini.env"))
	if err != nil {
		return "", err
	}
	v, ok := m[key]
	if !ok || v == "" {
		return "", fmt.Errorf("rahasia %s tidak ada di secrets/opini.env", key)
	}
	return v, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func readEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return m, sc.Err()
}

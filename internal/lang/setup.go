package lang

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// GlotLIDURL URL unduhan model pada revisi yang dipin.
func GlotLIDURL() string {
	return "https://huggingface.co/" + GlotLIDModelID + "/resolve/" + GlotLIDRevision + "/" + GlotLIDFile
}

// GlotLIDModelPath lokasi bawaan model di bawah modelsDir (E:\opini-data\models\glotlid\<rev8>\model_v4.ftz).
func GlotLIDModelPath(modelsDir string) string {
	return filepath.Join(modelsDir, "glotlid", GlotLIDRevision[:8], GlotLIDFile)
}

// FileSHA256 sha256 hex berkas.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("baca %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifySHA256 galat bila sha256 berkas ≠ want.
func VerifySHA256(path, want string) error {
	got, err := FileSHA256(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("sha256 %s = %s, ingin %s", path, got, want)
	}
	return nil
}

// Download mengunduh url ke dst lewat berkas sementara di direktori yang sama, memverifikasi sha256,
// lalu rename atomik. dst yang sudah ada dan cocok tidak diunduh ulang.
func Download(ctx context.Context, hc *http.Client, url, dst, want string) error {
	if VerifySHA256(dst, want) == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("buat folder model: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("unduh %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unduh %s: HTTP %d", url, resp.StatusCode)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.part")
	if err != nil {
		return fmt.Errorf("berkas sementara: %w", err)
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), resp.Body); err != nil {
		tmp.Close()
		return fmt.Errorf("unduh %s: %w", url, err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, want) {
		return fmt.Errorf("sha256 unduhan %s = %s, ingin %s", url, got, want)
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return fmt.Errorf("pindahkan model: %w", err)
	}
	return nil
}

// VenvPython path python di venv uv (Scripts\python.exe di Windows, bin/python selain itu).
func VenvPython(venv string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venv, "Scripts", "python.exe")
	}
	return filepath.Join(venv, "bin", "python")
}

// FindWorkerDir mencari folder workers/glotlid: kandidat eksplisit dulu, lalu relatif terhadap binari
// (bin\opini.exe → ..\workers\glotlid) dan direktori kerja.
func FindWorkerDir(explicit string) (string, error) {
	var cands []string
	if explicit != "" {
		cands = append(cands, explicit)
	}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		cands = append(cands, filepath.Join(d, "..", "workers", "glotlid"), filepath.Join(d, "workers", "glotlid"))
	}
	if wd, err := os.Getwd(); err == nil {
		cands = append(cands, filepath.Join(wd, "workers", "glotlid"))
	}
	for _, c := range cands {
		if st, err := os.Stat(filepath.Join(c, "glotlid_worker.py")); err == nil && !st.IsDir() {
			return filepath.Abs(c)
		}
	}
	return "", errors.New("folder workers/glotlid (glotlid_worker.py) tidak ditemukan; pakai --worker-dir")
}

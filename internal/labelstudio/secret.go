package labelstudio

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SecretFile nama berkas rahasia di E:\opini-data\secrets\ yang ditulis `tasks.ps1 annotate-up`.
// Isinya juga dipakai compose (env_file) untuk membuat admin + token lokal Label Studio saat start pertama.
const SecretFile = "labelstudio.env"

// TokenKey kunci token API di SecretFile (nama env yang dibaca label-studio: LABEL_STUDIO_USER_TOKEN).
const TokenKey = "LABEL_STUDIO_USER_TOKEN"

// LoadToken membaca token API lokal dari secretsDir\labelstudio.env. Env OPINI_LABELSTUDIO_TOKEN (bila ada)
// didahulukan. Nilai token tidak pernah dimasukkan ke pesan galat.
func LoadToken(secretsDir string) (string, error) {
	if v := strings.TrimSpace(os.Getenv("OPINI_LABELSTUDIO_TOKEN")); v != "" {
		return v, nil
	}
	path := filepath.Join(secretsDir, SecretFile)
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%s belum ada: jalankan .\\tasks.ps1 annotate-up", path)
		}
		return "", fmt.Errorf("baca %s: %w", SecretFile, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(k) == TokenKey {
			if v = strings.Trim(strings.TrimSpace(v), `"`); v != "" {
				return v, nil
			}
		}
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("baca %s: %w", SecretFile, err)
	}
	return "", fmt.Errorf("%s tidak memuat %s", SecretFile, TokenKey)
}

// URLFromEnv alamat Label Studio: env OPINI_LABELSTUDIO_URL atau DefaultURL.
func URLFromEnv() string {
	if v := strings.TrimSpace(os.Getenv("OPINI_LABELSTUDIO_URL")); v != "" {
		return v
	}
	return DefaultURL
}

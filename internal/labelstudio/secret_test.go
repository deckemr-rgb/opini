package labelstudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadToken(t *testing.T) {
	t.Setenv("OPINI_LABELSTUDIO_TOKEN", "")
	dir := t.TempDir()
	if _, err := LoadToken(dir); err == nil || !strings.Contains(err.Error(), "annotate-up") {
		t.Fatalf("berkas tak ada: %v", err)
	}
	p := filepath.Join(dir, SecretFile)
	if err := os.WriteFile(p, []byte("# rahasia\nLABEL_STUDIO_USERNAME=admin@opini.local\nLABEL_STUDIO_PASSWORD=rahasiaSekali\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadToken(dir)
	if err == nil || strings.Contains(err.Error(), "rahasiaSekali") {
		t.Fatalf("tanpa token: %v", err)
	}
	if err := os.WriteFile(p, []byte("LABEL_STUDIO_USER_TOKEN=\"abc123def456\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tok, err := LoadToken(dir); err != nil || tok != "abc123def456" {
		t.Fatalf("token: %q %v", tok, err)
	}
	t.Setenv("OPINI_LABELSTUDIO_TOKEN", "dariEnv")
	if tok, _ := LoadToken(dir); tok != "dariEnv" {
		t.Fatalf("env harus didahulukan: %q", tok)
	}
}

func TestURLFromEnv(t *testing.T) {
	t.Setenv("OPINI_LABELSTUDIO_URL", "")
	if URLFromEnv() != DefaultURL {
		t.Fatal("bawaan salah")
	}
	t.Setenv("OPINI_LABELSTUDIO_URL", "http://127.0.0.1:9999")
	if URLFromEnv() != "http://127.0.0.1:9999" {
		t.Fatal("env diabaikan")
	}
}

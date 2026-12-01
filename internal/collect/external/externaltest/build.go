// Package externaltest membangun worker palsu (internal/collect/external/testdata/fakeworker) untuk test
// kontrak runner eksternal di paket lain (mis. integrasi pencarian).
package externaltest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Build mengompilasi fakeworker ke dir dan mengembalikan path binarinya.
func Build(dir string) (string, error) {
	_, self, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("lokasi paket externaltest tidak diketahui")
	}
	src := filepath.Join(filepath.Dir(filepath.Dir(self)), "testdata", "fakeworker")
	exe := filepath.Join(dir, "fakeworker")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cmd := exec.Command("go", "build", "-p", "1", "-o", exe, ".")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build fakeworker: %w: %s", err, out)
	}
	return exe, nil
}

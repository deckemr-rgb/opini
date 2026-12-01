package doctor

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestDriveOf(t *testing.T) {
	cases := map[string]string{
		`E:\go`:               "E",
		`e:\go\cache`:         "E",
		`"E:\opini-data"`:     "E",
		`E:/tools/go`:         "E",
		`\\?\C:\Users\x`:      "C",
		`C:\Program Files\Go`: "C",
		`D:\x`:                "D",
		`relative\path`:       "",
		``:                    "",
		`/usr/local/go`:       "",
		`\\server\share\E:`:   "",
	}
	for in, want := range cases {
		if got := DriveOf(in); got != want {
			t.Errorf("DriveOf(%q)=%q, mau %q", in, got, want)
		}
	}
}

func TestClassifyEnvPath(t *testing.T) {
	if s, _ := ClassifyEnvPath(`E:\go`); s != OK {
		t.Errorf("E: harus OK, dapat %v", s)
	}
	if s, _ := ClassifyEnvPath(`C:\Users\x\go`); s != Fail {
		t.Errorf("C: harus Fail, dapat %v", s)
	}
	if s, d := ClassifyEnvPath("  "); s != Fail || d != "belum diset" {
		t.Errorf("kosong harus Fail/belum diset, dapat %v %q", s, d)
	}
}

func TestClassifyBinaryPath(t *testing.T) {
	if ClassifyBinaryPath(`C:\ffmpeg\bin\ffmpeg.exe`) != Warn {
		t.Error("binary di C: harus peringatan (ADR-004)")
	}
	if ClassifyBinaryPath(`E:\uv\bin\yt-dlp.exe`) != OK {
		t.Error("binary di E: harus OK")
	}
}

func TestClassifyDiskFree(t *testing.T) {
	const w, f = 10e9, 3e9
	if ClassifyDiskFree(2e9, w, f) != Fail {
		t.Error("2 GB harus gagal")
	}
	if ClassifyDiskFree(5e9, w, f) != Warn {
		t.Error("5 GB harus peringatan")
	}
	if ClassifyDiskFree(13e9, w, f) != OK {
		t.Error("13 GB harus OK")
	}
}

func TestParseDockerSettings(t *testing.T) {
	js := []byte(`{"AutoStart": false, "CustomWslDistroDir": "E:\\DockerDesktopWSL\\DockerDesktopWSL", "SettingsVersion": 46}`)
	d, err := ParseDockerSettings(js)
	if err != nil {
		t.Fatal(err)
	}
	if d != `E:\DockerDesktopWSL\DockerDesktopWSL` {
		t.Errorf("dir = %q", d)
	}
	d, err = ParseDockerSettings([]byte(`{"SettingsVersion": 46}`))
	if err != nil || d != "" {
		t.Errorf("tanpa kunci: %q %v", d, err)
	}
	if _, err := ParseDockerSettings([]byte(`{rusak`)); err == nil {
		t.Error("JSON rusak harus galat")
	}
}

func TestParseNvidiaSmi(t *testing.T) {
	out := "NVIDIA GeForce RTX 4060 Laptop GPU, 591.66, 8188 MiB, 512 MiB\r\n"
	gs, err := ParseNvidiaSmi(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 1 {
		t.Fatalf("jumlah GPU %d", len(gs))
	}
	g := gs[0]
	if g.Name != "NVIDIA GeForce RTX 4060 Laptop GPU" || g.Driver != "591.66" || g.MemTotalMiB != 8188 || g.MemUsedMiB != 512 {
		t.Errorf("hasil salah: %+v", g)
	}
	if _, err := ParseNvidiaSmi(""); err == nil {
		t.Error("output kosong harus galat")
	}
	if _, err := ParseNvidiaSmi("GPU, 1.0, banyak MiB, 0 MiB"); err == nil {
		t.Error("memori bukan angka harus galat")
	}
	if _, err := ParseNvidiaSmi("NVIDIA-SMI has failed"); err == nil {
		t.Error("baris tak dikenal harus galat")
	}
}

func TestRunHasRequiredFailPrint(t *testing.T) {
	cs := []Check{
		func(context.Context) []Result {
			return []Result{{Group: "a", Name: "satu", Status: OK, Required: true}}
		},
		func(context.Context) []Result {
			return []Result{{Group: "b", Name: "dua", Status: Warn, Fix: "perbaiki dua"}}
		},
	}
	rs := Run(context.Background(), cs)
	if len(rs) != 2 || rs[0].Name != "satu" || rs[1].Name != "dua" {
		t.Fatalf("urutan hasil salah: %+v", rs)
	}
	if HasRequiredFail(rs) {
		t.Error("peringatan non-wajib tidak boleh membuat gagal")
	}
	rs = append(rs, Result{Name: "tiga", Status: Fail, Required: true})
	if !HasRequiredFail(rs) {
		t.Error("[X] wajib harus terdeteksi")
	}
	var buf bytes.Buffer
	Print(&buf, rs)
	s := buf.String()
	for _, want := range []string{"[OK]", "[!]", "[X]", "perbaiki dua", "satu *"} {
		if !strings.Contains(s, want) {
			t.Errorf("output tidak memuat %q:\n%s", want, s)
		}
	}
}

func TestFirstLineANSI(t *testing.T) {
	in := "\n\x1b[3m\x1b[1m\x1b[34m≈\x1b[39m\x1b[22m\x1b[23m tailwindcss \x1b[34mv4.3.5\x1b[39m\nUsage"
	if got := FirstLine(in); got != "≈ tailwindcss v4.3.5" {
		t.Errorf("FirstLine = %q", got)
	}
}

func TestOllamaContainerFixLoopback(t *testing.T) {
	f := OllamaContainerFix
	for _, w := range []string{"OLLAMA_HOST=127.0.0.1:11434", "host.docker.internal:11434"} {
		if !strings.Contains(f, w) {
			t.Errorf("saran perbaikan tidak memuat %q: %s", w, f)
		}
	}
	if strings.Contains(f, "OLLAMA_HOST=0.0.0.0") {
		t.Errorf("saran perbaikan tidak boleh membuka Ollama ke LAN: %s", f)
	}
}

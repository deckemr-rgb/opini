package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Rahasia (api_id, api_hash, nomor, OTP, 2FA, cookie) tidak boleh diterima lewat flag/argumen.
func TestAccountAddMenolakRahasiaLewatFlag(t *testing.T) {
	bad := [][]string{
		{"--platform", "telegram", "--label", "a", "--api-hash", "abc"},
		{"--platform", "telegram", "--label", "a", "--api-id", "123"},
		{"--platform", "telegram", "--label", "a", "--phone", "+62811"},
		{"--platform", "telegram", "--label", "a", "--code", "12345"},
		{"--platform", "telegram", "--label", "a", "--password", "x"},
		{"--platform", "telegram", "--label", "a", "--session", "x"},
		{"--platform", "telegram", "--label", "a", "123456", "abcdef"}, // argumen posisi
		{"--platform", "telegram"},
		{"--platform", "myspace", "--label", "a"},
		{"--platform", "telegram", "--label", "ada spasi"},
		{"--platform", "x", "--label", "a", "--cookie", "auth_token=abc"},
		{"--platform", "x", "--label", "a", "auth_token=abc"},
		{"--platform", "telegram", "--label", "a", "--file", "s.json"},
	}
	for _, args := range bad {
		if _, err := parseAccountAddArgs(args); err == nil {
			t.Errorf("args %v harus ditolak", args)
		} else if strings.Contains(err.Error(), "abc") || strings.Contains(err.Error(), "+62811") || strings.Contains(err.Error(), "12345") {
			t.Errorf("pesan galat membocorkan nilai: %v", err)
		}
	}
	a, err := parseAccountAddArgs([]string{"--platform", "Telegram", "--label", "riset1"})
	if err != nil || a.platform != "telegram" || a.label != "riset1" {
		t.Fatalf("args valid: %+v %v", a, err)
	}
	for _, p := range []string{"x", "tiktok", "instagram", "facebook", "threads"} {
		a, err := parseAccountAddArgs([]string{"--platform", p, "--label", "r1", "--file", `E:\opini-data\tmp\c.json`})
		if err != nil || a.platform != p || a.file == "" {
			t.Fatalf("%s: %+v %v", p, a, err)
		}
	}
}

func TestReadGenericSecret(t *testing.T) {
	noAsk := func(string) (string, error) { return "", errors.New("tidak boleh bertanya") }
	// stdin dipipakan
	b, err := readGenericSecret("", strings.NewReader("\xef\xbb\xbf  auth_token=a; ct0=b \r\n"), false, noAsk)
	if err != nil || string(b) != "auth_token=a; ct0=b" {
		t.Fatalf("stdin: %q %v", b, err)
	}
	// berkas
	p := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(p, []byte(`[{"name":"sessionid","value":"v"}]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err = readGenericSecret(p, strings.NewReader("abaikan"), false, noAsk); err != nil || string(b) != `[{"name":"sessionid","value":"v"}]` {
		t.Fatalf("berkas: %q %v", b, err)
	}
	// terminal → input tersembunyi
	if b, err = readGenericSecret("", nil, true, func(string) (string, error) { return "sessionid=x", nil }); err != nil || string(b) != "sessionid=x" {
		t.Fatalf("terminal: %q %v", b, err)
	}
	if _, err = readGenericSecret(filepath.Join(t.TempDir(), "tidak-ada"), nil, false, noAsk); err == nil {
		t.Fatal("berkas tidak ada mestinya galat")
	}
}

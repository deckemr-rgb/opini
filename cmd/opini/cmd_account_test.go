package main

import (
	"strings"
	"testing"
)

// Rahasia (api_id, api_hash, nomor, OTP, 2FA) tidak boleh diterima lewat flag/argumen.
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
		{"--platform", "x", "--label", "a"},
		{"--platform", "telegram", "--label", "ada spasi"},
	}
	for _, args := range bad {
		if _, _, err := parseAccountAddArgs(args); err == nil {
			t.Errorf("args %v harus ditolak", args)
		} else if strings.Contains(err.Error(), "abc") || strings.Contains(err.Error(), "+62811") || strings.Contains(err.Error(), "12345") {
			t.Errorf("pesan galat membocorkan nilai: %v", err)
		}
	}
	p, l, err := parseAccountAddArgs([]string{"--platform", "Telegram", "--label", "riset1"})
	if err != nil || p != "telegram" || l != "riset1" {
		t.Fatalf("args valid: %s %s %v", p, l, err)
	}
}

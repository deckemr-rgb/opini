//go:build !windows

package doctor

import "errors"

// userEnv: registry hanya ada di Windows.
func userEnv(string) string { return "" }

// diskFree: pemeriksaan disk C:/E: hanya bermakna di Windows.
func diskFree(string) (uint64, error) { return 0, errors.New("pemeriksaan disk hanya di Windows") }

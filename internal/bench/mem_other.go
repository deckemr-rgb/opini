//go:build !windows

package bench

import "errors"

// AvailRAMMiB belum didukung di luar Windows (bench LLM dijalankan native di laptop Windows).
func AvailRAMMiB() (int, error) { return 0, errors.New("AvailRAMMiB hanya untuk Windows") }

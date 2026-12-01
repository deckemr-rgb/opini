//go:build !windows

package bench

// TakeProcSnapshot belum didukung di luar Windows (laptop target Windows 11).
func TakeProcSnapshot() (ProcSnapshot, error) { return ProcSnapshot{}, errNoSnapshot }

//go:build !windows

package ops

// sysInfo: pemantauan RAM/disk hanya di Windows (host opini.exe).
func sysInfo() SysInfo { return SysInfo{} }

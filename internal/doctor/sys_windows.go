//go:build windows

package doctor

import (
	"fmt"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// userEnv membaca env var user dari registry HKCU\Environment (dipakai bila proses belum memuatnya).
func userEnv(name string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return v
}

// diskFree mengembalikan byte kosong yang tersedia bagi pengguna di root (mis. `C:\`).
func diskFree(root string) (uint64, error) {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return 0, fmt.Errorf("path %s: %w", root, err)
	}
	var avail, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &total, &free); err != nil {
		return 0, fmt.Errorf("GetDiskFreeSpaceEx %s: %w", root, err)
	}
	return avail, nil
}

//go:build windows

package ops

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modKernel32              = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatusEx = modKernel32.NewProc("GlobalMemoryStatusEx")
)

// memoryStatusEx MEMORYSTATUSEX (sysinfoapi.h).
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

// sysDisks drive yang dipantau: C: (sistem, ~13 GB kosong; peringatan < 5 GB) dan E: (data; < 20 GB).
var sysDisks = []struct {
	root string
	warn uint64
}{{`C:\`, 5 << 30}, {`E:\`, 20 << 30}}

// sysInfo RAM fisik (GlobalMemoryStatusEx) dan ruang kosong C:/E: (GetDiskFreeSpaceEx).
func sysInfo() SysInfo {
	var s SysInfo
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); r != 0 {
		s.RAMTotal, s.RAMAvail = m.TotalPhys, m.AvailPhys
	}
	for _, d := range sysDisks {
		di := DiskInfo{Root: d.root, WarnBelow: d.warn}
		if p, err := windows.UTF16PtrFromString(d.root); err == nil {
			var avail, total, free uint64
			if err := windows.GetDiskFreeSpaceEx(p, &avail, &total, &free); err == nil {
				di.Free, di.Readable = avail, true
			}
		}
		s.Disks = append(s.Disks, di)
	}
	return s
}

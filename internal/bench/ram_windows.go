//go:build windows

package bench

import (
	"errors"
	"fmt"
	"time"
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

func sysMem() (SysMem, error) {
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	r, _, err := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 {
		return SysMem{}, fmt.Errorf("GlobalMemoryStatusEx: %w", err)
	}
	return SysMem{TotalBytes: m.TotalPhys, AvailBytes: m.AvailPhys, LoadPct: m.MemoryLoad}, nil
}

// TakeProcSnapshot semua proses lewat NtQuerySystemInformation(SystemProcessInformation): working set,
// private bytes, dan waktu CPU tersedia untuk SEMUA proses (termasuk vmmemWSL milik sistem) tanpa membuka
// handle proses, jadi tidak butuh hak admin.
func TakeProcSnapshot() (ProcSnapshot, error) {
	size := uint32(1 << 20)
	var buf []byte
	for range 8 {
		buf = make([]byte, size)
		var ret uint32
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&buf[0]), size, &ret)
		if err == nil {
			buf = buf[:max(ret, 1)]
			break
		}
		if !errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			return ProcSnapshot{}, fmt.Errorf("NtQuerySystemInformation: %w", err)
		}
		size = max(size*2, ret+64<<10)
		buf = nil
	}
	if buf == nil {
		return ProcSnapshot{}, errors.New("NtQuerySystemInformation: buffer terus kurang")
	}
	s := ProcSnapshot{At: time.Now()}
	var off uint32
	for {
		if int(off)+int(unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{})) > len(buf) {
			break
		}
		pi := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&buf[off]))
		name := ""
		if pi.ImageName.Length > 0 && pi.ImageName.Buffer != nil {
			name = windows.UTF16ToString(unsafe.Slice(pi.ImageName.Buffer, int(pi.ImageName.Length/2)))
		}
		s.Procs = append(s.Procs, ProcInfo{
			PID: uint32(pi.UniqueProcessID), PPID: uint32(pi.InheritedFromUniqueProcessID), Name: name,
			Created: pi.CreateTime, WS: uint64(pi.WorkingSetSize), Private: uint64(pi.PrivatePageCount),
			CPU100ns: uint64(pi.UserTime) + uint64(pi.KernelTime),
		})
		if pi.NextEntryOffset == 0 {
			break
		}
		off += pi.NextEntryOffset
	}
	m, err := sysMem()
	if err != nil {
		return s, err
	}
	s.Sys = m
	return s, nil
}

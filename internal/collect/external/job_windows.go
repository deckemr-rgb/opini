//go:build windows

package external

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// procJob Job Object Windows berisi proses worker dan seluruh turunannya. Handle job dipegang opini.exe:
// bila opini.exe mati (crash/kill), kernel menutup handle → KILL_ON_JOB_CLOSE mematikan semua proses di job.
type procJob struct {
	mu sync.Mutex
	h  windows.Handle
}

func lookPath(name string) (string, error) { return exec.LookPath(name) }

// sysProcAttr: jendela konsol tersembunyi untuk worker.
func sysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// attachJob membuat Job Object KILL_ON_JOB_CLOSE dan memasukkan p ke dalamnya. Dipanggil TEPAT setelah Start.
func attachJob(p *os.Process) (*procJob, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("CreateJobObject: %w", err)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	ph, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.Pid))
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("OpenProcess %d: %w", p.Pid, err)
	}
	defer windows.CloseHandle(ph)
	if err := windows.AssignProcessToJobObject(h, ph); err != nil {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	return &procJob{h: h}, nil
}

// terminate mematikan semua proses di job (worker + cucu) dengan exit code code.
func (j *procJob) terminate(code uint32) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.h != 0 {
		_ = windows.TerminateJobObject(j.h, code)
	}
}

// close menutup handle job: KILL_ON_JOB_CLOSE mematikan sisa proses (mis. cucu yatim setelah worker exit).
func (j *procJob) close() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.h != 0 {
		_ = windows.CloseHandle(j.h)
		j.h = 0
	}
}

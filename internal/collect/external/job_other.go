//go:build !windows

package external

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
)

// procJob padanan non-Windows: grup proses (Setpgid) yang dimatikan dengan SIGKILL ke -pgid.
type procJob struct {
	mu   sync.Mutex
	pgid int
}

func lookPath(name string) (string, error) { return exec.LookPath(name) }

func sysProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

func attachJob(p *os.Process) (*procJob, error) { return &procJob{pgid: p.Pid}, nil }

func (j *procJob) terminate(uint32) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.pgid > 0 {
		_ = syscall.Kill(-j.pgid, syscall.SIGKILL)
	}
}

func (j *procJob) close() { j.terminate(0) }

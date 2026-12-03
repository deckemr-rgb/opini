package backup

import (
	"fmt"
	"golang.org/x/sys/windows"
	"runtime"
)

var setExecutionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// Windows tracks this request per OS thread, including its reset.
func KeepAwake() (func(), error) {
	runtime.LockOSThread()
	const continuous = 0x80000000
	state, _, err := setExecutionState.Call(continuous | 0x00000001)
	if state == 0 {
		runtime.UnlockOSThread()
		return nil, fmt.Errorf("menahan tidur: %w", err)
	}
	return func() { setExecutionState.Call(continuous); runtime.UnlockOSThread() }, nil
}

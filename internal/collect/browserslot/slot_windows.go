//go:build windows

package browserslot

import (
	"context"
	"errors"
	"golang.org/x/sys/windows"
	"time"
)

// Presence of each named kernel object reserves one slot across worker
// processes. Its last handle also disappears after a worker crash.
func Acquire(ctx context.Context) (func(), error) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, name := range []string{`Global\OpiniRiset-BrowserSlot-1`, `Global\OpiniRiset-BrowserSlot-2`} {
			p, err := windows.UTF16PtrFromString(name)
			if err != nil {
				return nil, err
			}
			h, err := windows.CreateMutex(nil, false, p)
			if err == nil {
				return func() { windows.CloseHandle(h) }, nil
			}
			if h != 0 {
				windows.CloseHandle(h)
			}
			if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
				return nil, err
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

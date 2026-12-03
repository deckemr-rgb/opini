//go:build !windows

// Package browserslot shares the host-process browser budget across collectors.
package browserslot

import "context"

var slots = make(chan struct{}, 2)

func Acquire(ctx context.Context) (func(), error) {
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

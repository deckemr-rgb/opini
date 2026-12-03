//go:build !windows

package backup

func KeepAwake() (func(), error) { return func() {}, nil }

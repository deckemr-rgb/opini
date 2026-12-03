//go:build !windows

package comments

import "errors"

func startChrome([]string) (func(), error) {
	return nil, errors.New("collector komentar membutuhkan Chrome dalam Windows Job Object")
}

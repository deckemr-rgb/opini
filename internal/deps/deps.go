//go:build tools

// Package deps menahan dependensi yang di-pin orkestrator di go.mod selama pembangunan paralel
// (agen tidak boleh mengubah go.mod). Tidak ikut di-build.
package deps

import (
	_ "github.com/chromedp/chromedp"
	_ "github.com/gocolly/colly/v2"
	_ "github.com/klauspost/compress/zstd"
	_ "github.com/markusmobius/go-trafilatura"
	_ "github.com/riverqueue/river"
	_ "github.com/riverqueue/river/riverdriver/riverpgxv5"
	_ "golang.org/x/crypto/argon2"
	_ "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	_ "golang.org/x/sync/singleflight"
	_ "golang.org/x/sys/windows"
	_ "golang.org/x/term"
)

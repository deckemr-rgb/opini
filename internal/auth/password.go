// Package auth: hash kata sandi argon2id, sesi web, CSRF, rate-limit login, dan manajemen pengguna.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Parameter argon2id (RFC 9106, profil memori moderat).
const (
	argonMemory  uint32 = 64 * 1024 // KiB
	argonTime    uint32 = 3
	argonThreads uint8  = 2
	argonSaltLen        = 16
	argonKeyLen  uint32 = 32
)

// MinPasswordLen panjang minimum kata sandi.
const MinPasswordLen = 12

// ErrHashFormat format PHC tidak valid.
var ErrHashFormat = errors.New("format hash argon2id tidak valid")

var b64 = base64.RawStdEncoding

// Params parameter yang terbaca dari string PHC.
type Params struct {
	Memory  uint32
	Time    uint32
	Threads uint8
	Salt    []byte
	Hash    []byte
}

// HashPassword menghasilkan string PHC `$argon2id$v=19$m=65536,t=3,p=2$<salt>$<hash>`.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("salt acak: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// ParseHash membaca parameter dari string PHC argon2id.
func ParseHash(phc string) (*Params, error) {
	parts := strings.Split(phc, "$")
	// "", "argon2id", "v=19", "m=..,t=..,p=..", salt, hash
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return nil, ErrHashFormat
	}
	var v int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return nil, ErrHashFormat
	}
	p := &Params{}
	var threads uint32
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &threads); err != nil {
		return nil, ErrHashFormat
	}
	if p.Memory == 0 || p.Time == 0 || threads == 0 || threads > 255 || p.Memory > 1<<22 || p.Time > 64 {
		return nil, ErrHashFormat
	}
	p.Threads = uint8(threads)
	var err error
	if p.Salt, err = b64.DecodeString(parts[4]); err != nil || len(p.Salt) < 8 {
		return nil, ErrHashFormat
	}
	if p.Hash, err = b64.DecodeString(parts[5]); err != nil || len(p.Hash) < 16 || len(p.Hash) > 128 {
		return nil, ErrHashFormat
	}
	return p, nil
}

// VerifyPassword membandingkan kata sandi dengan hash PHC secara constant-time.
func VerifyPassword(password, phc string) (bool, error) {
	p, err := ParseHash(phc)
	if err != nil {
		return false, err
	}
	key := argon2.IDKey([]byte(password), p.Salt, p.Time, p.Memory, p.Threads, uint32(len(p.Hash)))
	return subtle.ConstantTimeCompare(key, p.Hash) == 1, nil
}

// dummyHash dipakai saat pengguna tidak ada agar waktu respons setara (mencegah enumerasi).
var dummyHash = func() string {
	h, err := HashPassword("opini-dummy-password-tidak-dipakai")
	if err != nil {
		return ""
	}
	return h
}()

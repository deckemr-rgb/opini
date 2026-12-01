package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
)

// AskFunc meminta satu nilai rahasia dari pengguna (input tersembunyi terminal). Nilai tidak pernah di-log.
type AskFunc func(prompt string) (string, error)

// termAuth auth.UserAuthenticator yang menanyakan nomor, OTP, dan 2FA lewat ask.
type termAuth struct{ ask AskFunc }

func (t termAuth) Phone(context.Context) (string, error) {
	p, err := t.ask("Nomor telepon akun Telegram (format internasional, mis. +628…): ")
	if err != nil {
		return "", err
	}
	p = strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(p))
	if p == "" {
		return "", errors.New("nomor telepon kosong")
	}
	return p, nil
}

func (t termAuth) Code(_ context.Context, _ *tg.AuthSentCode) (string, error) {
	c, err := t.ask("Kode OTP yang dikirim Telegram (cek aplikasi Telegram Anda): ")
	if err != nil {
		return "", err
	}
	c = strings.TrimSpace(c)
	if c == "" {
		return "", errors.New("kode OTP kosong")
	}
	return c, nil
}

func (t termAuth) Password(context.Context) (string, error) {
	p, err := t.ask("Akun memakai verifikasi dua langkah — kata sandi 2FA: ")
	if err != nil {
		return "", err
	}
	if p == "" {
		return "", errors.New("kata sandi 2FA kosong")
	}
	return p, nil
}

func (t termAuth) AcceptTermsOfService(context.Context, tg.HelpTermsOfService) error {
	return errors.New("nomor ini belum terdaftar di Telegram; daftar dulu lewat aplikasi Telegram resmi")
}

func (t termAuth) SignUp(context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, errors.New("nomor ini belum terdaftar di Telegram; daftar dulu lewat aplikasi Telegram resmi")
}

// Login menjalankan alur login interaktif (nomor → OTP → 2FA bila ada) dan mengembalikan data sesi gotd
// untuk disimpan terenkripsi. Tidak ada yang ditulis ke disk.
func Login(ctx context.Context, apiID int, apiHash string, ask AskFunc) ([]byte, error) {
	if apiID <= 0 || strings.TrimSpace(apiHash) == "" {
		return nil, errors.New("api_id/api_hash tidak valid")
	}
	if ask == nil {
		return nil, errors.New("fungsi input nil")
	}
	st := newMemStorage(nil)
	cl := newClient(apiID, apiHash, st)
	err := cl.Run(ctx, func(ctx context.Context) error {
		flow := auth.NewFlow(termAuth{ask: ask}, auth.SendCodeOptions{})
		if err := flow.Run(ctx, cl.Auth()); err != nil {
			return fmt.Errorf("login telegram: %w", err)
		}
		s, err := cl.Auth().Status(ctx)
		if err != nil {
			return fmt.Errorf("cek status login: %w", err)
		}
		if !s.Authorized {
			return errors.New("login telegram belum berhasil (tidak terotorisasi)")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	data, _ := st.snapshot()
	if len(data) == 0 {
		return nil, errors.New("sesi telegram kosong setelah login")
	}
	return data, nil
}

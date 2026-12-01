package accounts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Platform yang memakai pool akun generik (worker eksternal, M2). Rahasianya teks apa adanya dari pengguna
// (ekspor cookie JSON, cookies.txt Netscape, atau JSON sesi pustaka) dan diteruskan utuh ke worker lewat stdin.
var GenericPlatforms = []string{"x", "tiktok", "instagram", "facebook", "threads"}

// IsGeneric apakah platform memakai pool akun generik.
func IsGeneric(platform string) bool {
	for _, p := range GenericPlatforms {
		if p == platform {
			return true
		}
	}
	return false
}

// MaxGenericSecret batas ukuran rahasia generik (cookie/sesi).
const MaxGenericSecret = 1 << 20

// cookieHints nama cookie/kunci yang lazim ada di sesi tiap platform (hanya untuk PERINGATAN, bukan validasi
// keras: format ekspor berbeda-beda antar-alat).
var cookieHints = map[string][]string{
	"x":         {"auth_token", "ct0"},
	"tiktok":    {"sessionid", "msToken"},
	"instagram": {"sessionid"},
	"facebook":  {"c_user", "xs"},
	"threads":   {"sessionid"},
}

// ValidateGenericSecret memeriksa rahasia generik: tidak kosong, ≤ MaxGenericSecret, UTF-8 valid. Mengembalikan
// daftar petunjuk cookie yang TIDAK ditemukan (peringatan saja). Pesan galat tidak pernah memuat isi rahasia.
func ValidateGenericSecret(platform string, secret []byte) (missing []string, err error) {
	if !IsGeneric(platform) {
		return nil, fmt.Errorf("platform %q bukan platform pool akun generik", platform)
	}
	if len(strings.TrimSpace(string(secret))) == 0 {
		return nil, errors.New("rahasia kosong")
	}
	if len(secret) > MaxGenericSecret {
		return nil, fmt.Errorf("rahasia terlalu besar (%d byte, maks %d)", len(secret), MaxGenericSecret)
	}
	if !utf8.Valid(secret) {
		return nil, errors.New("rahasia bukan teks UTF-8 (ekspor cookie sebagai JSON atau cookies.txt)")
	}
	s := string(secret)
	for _, h := range cookieHints[platform] {
		if !strings.Contains(s, h) {
			missing = append(missing, h)
		}
	}
	return missing, nil
}

// Outcome hasil pemakaian akun yang dilaporkan saat lease dilepas.
type Outcome struct {
	// Status baru: "" = status tidak diubah (mis. galat platform yang bukan salah akun), StatusAktif (sukses),
	// StatusCooldown (rate limit / jeda istirahat), StatusBanned, StatusCheckpoint.
	Status string
	// Until akhir jeda untuk StatusCooldown.
	Until time.Time
}

// leasableCond akun boleh dipinjam: aktif/cooldown yang sudah usai, dan tidak sedang dipinjam run lain.
const leasableCond = `status IN ('aktif','cooldown') AND (cooldown_until IS NULL OR cooldown_until <= now())
	AND (leased_until IS NULL OR leased_until <= now())`

func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("token lease: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Lease meminjam satu akun platform secara eksklusif selama ttl (SELECT … FOR UPDATE SKIP LOCKED): akun yang
// paling lama tidak dipakai, bukan yang sedang jeda/dipinjam. Rahasia didekripsi hanya di memori.
// ErrNoAccount bila tidak ada akun yang bisa dipinjam saat ini (lihat NextAvailable untuk membedakan "belum
// ada akun" dari "semua sedang jeda/dipinjam").
func (s *Store) Lease(ctx context.Context, platform string, ttl time.Duration) (*Lease, error) {
	if ttl <= 0 {
		return nil, errors.New("ttl lease harus positif")
	}
	tok, err := newToken()
	if err != nil {
		return nil, err
	}
	var l Lease
	var enc []byte
	err = s.DB.QueryRow(ctx, `UPDATE accounts SET last_used_at = now(), leased_until = now() + make_interval(secs => $2),
		  lease_token = $3, status = 'aktif', cooldown_until = NULL
		WHERE id = (SELECT id FROM accounts WHERE platform = $1 AND `+leasableCond+`
		  ORDER BY last_used_at NULLS FIRST, id LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id, label, secret_enc`, platform, ttl.Seconds(), tok).Scan(&l.ID, &l.Label, &enc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("platform %s: %w", platform, ErrNoAccount)
	}
	if err != nil {
		return nil, fmt.Errorf("pinjam akun %s: %w", platform, err)
	}
	l.Token = tok
	l.Enc = enc
	l.Secret, err = s.Open(enc)
	if err != nil {
		// rahasia tak terbaca (kunci instans diganti?): lepas lease & tandai checkpoint agar tidak dipilih terus
		_ = s.Release(context.WithoutCancel(ctx), &l, Outcome{Status: StatusCheckpoint})
		return nil, fmt.Errorf("akun %d: %w", l.ID, err)
	}
	return &l, nil
}

// Release melepas lease dan mencatat hasilnya. Hanya pemegang token yang bisa melepas (lease kedaluwarsa yang
// sudah dipinjam run lain tidak tersentuh). Status hanya diubah bila secret_enc belum diganti (login ulang di
// tengah run tidak ditimpa status dari sesi lama). Tidak ada baris → nil (lease sudah diambil alih/kedaluwarsa).
func (s *Store) Release(ctx context.Context, l *Lease, o Outcome) error {
	if l == nil || l.Token == "" {
		return errors.New("lease kosong")
	}
	switch o.Status {
	case "", StatusAktif, StatusCooldown, StatusBanned, StatusCheckpoint:
	default:
		return fmt.Errorf("status lepas tidak valid %q", o.Status)
	}
	var until any
	if o.Status == StatusCooldown {
		if o.Until.IsZero() {
			return errors.New("cooldown tanpa waktu akhir")
		}
		until = o.Until
	}
	if _, err := s.DB.Exec(ctx, `UPDATE accounts SET leased_until = NULL, lease_token = NULL,
		  status = CASE WHEN $3 = '' OR secret_enc IS DISTINCT FROM $5 THEN status ELSE $3 END,
		  cooldown_until = CASE WHEN $3 = '' OR secret_enc IS DISTINCT FROM $5 THEN cooldown_until
		    WHEN $3 = 'cooldown' THEN $4::timestamptz ELSE NULL END,
		  fail_count = CASE WHEN $3 = '' OR secret_enc IS DISTINCT FROM $5 THEN fail_count
		    WHEN $3 = 'aktif' THEN 0 ELSE fail_count + 1 END
		WHERE id = $1 AND lease_token = $2`, l.ID, l.Token, o.Status, until, l.Enc); err != nil {
		return fmt.Errorf("lepas akun %d: %w", l.ID, err)
	}
	return nil
}

// NextAvailable kapan akun platform berikutnya bisa dipinjam (jeda/lease terdekat yang usai). ok=false bila
// tidak ada akun aktif/cooldown sama sekali (belum ditambahkan, atau semua banned/checkpoint/nonaktif).
func (s *Store) NextAvailable(ctx context.Context, platform string) (t time.Time, ok bool, err error) {
	var n int
	var at *time.Time
	if err := s.DB.QueryRow(ctx, `SELECT count(*), min(GREATEST(COALESCE(cooldown_until, now()), COALESCE(leased_until, now())))
		FROM accounts WHERE platform = $1 AND status IN ('aktif','cooldown')`, platform).Scan(&n, &at); err != nil {
		return time.Time{}, false, fmt.Errorf("cek ketersediaan akun %s: %w", platform, err)
	}
	if n == 0 || at == nil {
		return time.Time{}, false, nil
	}
	return *at, true, nil
}

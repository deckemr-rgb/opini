// Package accounts menyimpan akun platform (sesi/cookie) terenkripsi AES-256-GCM di tabel accounts
// (kolom secret_enc) memakai kunci instans yang sama dengan pseudo (secrets/opini.env OPINI_INSTANCE_KEY),
// serta daftar kanal Telegram kurasi (tabel telegram_channels).
//
// Rahasia hanya didekripsi di memori, tidak pernah di-log, dan tidak pernah dikembalikan oleh List.
package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/opini-riset/opini/internal/pseudo"
)

// Status akun (CHECK accounts.status).
const (
	StatusAktif      = "aktif"
	StatusCooldown   = "cooldown"
	StatusBanned     = "banned"
	StatusCheckpoint = "checkpoint"
	StatusNonaktif   = "nonaktif"
)

// ErrNoAccount tidak ada akun aktif untuk platform.
var ErrNoAccount = errors.New("tidak ada akun aktif")

// ErrNotFound akun/kanal tidak ditemukan.
var ErrNotFound = errors.New("tidak ditemukan")

// DB antarmuka minimal yang dipenuhi *pgxpool.Pool, pgx.Tx, dan *pgx.Conn.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Store akses tabel accounts & telegram_channels.
type Store struct {
	DB   DB
	Keys *pseudo.Keys
}

// New membuat Store.
func New(db DB, keys *pseudo.Keys) *Store { return &Store{DB: db, Keys: keys} }

// Info ringkasan akun TANPA rahasia (untuk `opini account list`).
type Info struct {
	ID            int64
	Platform      string
	Label         string
	Status        string
	CooldownUntil *time.Time
	LastUsedAt    *time.Time
	FailCount     int
	CreatedAt     time.Time
}

// Lease akun terpilih beserta rahasia terdekripsi (hanya di memori).
type Lease struct {
	ID     int64
	Label  string
	Secret []byte
}

// Seal mengenkripsi rahasia (nonce||ciphertext+tag, AES-256-GCM kunci instans).
func (s *Store) Seal(plain []byte) ([]byte, error) {
	if s == nil || s.Keys == nil {
		return nil, errors.New("kunci instans belum dimuat")
	}
	ct, err := s.Keys.Seal(plain)
	if err != nil {
		return nil, fmt.Errorf("enkripsi rahasia akun: %w", err)
	}
	return ct, nil
}

// Open mendekripsi rahasia.
func (s *Store) Open(ct []byte) ([]byte, error) {
	if s == nil || s.Keys == nil {
		return nil, errors.New("kunci instans belum dimuat")
	}
	pt, err := s.Keys.Open(ct)
	if err != nil {
		return nil, fmt.Errorf("dekripsi rahasia akun: %w", err)
	}
	return pt, nil
}

// Upsert menyimpan akun (platform,label) dengan rahasia terenkripsi. Bila label sudah ada, rahasia diganti dan
// status dipulihkan ke aktif (login ulang). Mengembalikan id dan apakah baris baru.
func (s *Store) Upsert(ctx context.Context, platform, label string, secret []byte) (int64, bool, error) {
	platform, label = strings.TrimSpace(platform), strings.TrimSpace(label)
	if platform == "" || label == "" {
		return 0, false, errors.New("platform dan label wajib diisi")
	}
	enc, err := s.Seal(secret)
	if err != nil {
		return 0, false, err
	}
	var id int64
	var inserted bool
	if err := s.DB.QueryRow(ctx, `INSERT INTO accounts (platform, label, secret_enc) VALUES ($1, $2, $3)
		ON CONFLICT (platform, label) DO UPDATE SET secret_enc = EXCLUDED.secret_enc, status = 'aktif',
		  cooldown_until = NULL, fail_count = 0
		RETURNING id, (xmax = 0)`, platform, label, enc).Scan(&id, &inserted); err != nil {
		return 0, false, fmt.Errorf("simpan akun %s/%s: %w", platform, label, err)
	}
	return id, inserted, nil
}

// Exists apakah akun (platform,label) sudah ada.
func (s *Store) Exists(ctx context.Context, platform, label string) (bool, error) {
	var ok bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE platform = $1 AND label = $2)`,
		platform, label).Scan(&ok); err != nil {
		return false, fmt.Errorf("cek akun: %w", err)
	}
	return ok, nil
}

// List daftar akun tanpa rahasia; platform kosong = semua.
func (s *Store) List(ctx context.Context, platform string) ([]Info, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, platform, label, status, cooldown_until, last_used_at, fail_count, created_at
		FROM accounts WHERE ($1 = '' OR platform = $1) ORDER BY platform, label`, platform)
	if err != nil {
		return nil, fmt.Errorf("daftar akun: %w", err)
	}
	defer rows.Close()
	var out []Info
	for rows.Next() {
		var a Info
		if err := rows.Scan(&a.ID, &a.Platform, &a.Label, &a.Status, &a.CooldownUntil, &a.LastUsedAt, &a.FailCount, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("baca akun: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("daftar akun: %w", err)
	}
	return out, nil
}

// SetStatus mengubah status akun berdasarkan id. until hanya dipakai untuk cooldown.
func (s *Store) SetStatus(ctx context.Context, id int64, status string, until *time.Time) error {
	switch status {
	case StatusAktif, StatusCooldown, StatusBanned, StatusCheckpoint, StatusNonaktif:
	default:
		return fmt.Errorf("status tidak valid %q", status)
	}
	var cd any
	if status == StatusCooldown && until != nil {
		cd = *until
	}
	tag, err := s.DB.Exec(ctx, `UPDATE accounts SET status = $2, cooldown_until = $3,
		fail_count = CASE WHEN $2 IN ('aktif','nonaktif') THEN 0 ELSE fail_count + 1 END WHERE id = $1`, id, status, cd)
	if err != nil {
		return fmt.Errorf("ubah status akun %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("akun %d: %w", id, ErrNotFound)
	}
	return nil
}

// FindID mencari id akun (platform,label).
func (s *Store) FindID(ctx context.Context, platform, label string) (int64, error) {
	var id int64
	err := s.DB.QueryRow(ctx, `SELECT id FROM accounts WHERE platform = $1 AND label = $2`, platform, label).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("akun %s/%s: %w", platform, label, ErrNotFound)
	}
	if err != nil {
		return 0, fmt.Errorf("cari akun: %w", err)
	}
	return id, nil
}

// activeCond akun siap dipakai: aktif, atau cooldown yang sudah lewat.
const activeCond = `(status = 'aktif' OR (status = 'cooldown' AND (cooldown_until IS NULL OR cooldown_until <= now())))`

// HasActive apakah ada ≥1 akun siap dipakai untuk platform.
func (s *Store) HasActive(ctx context.Context, platform string) (bool, error) {
	var ok bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE platform = $1 AND `+activeCond+`)`,
		platform).Scan(&ok); err != nil {
		return false, fmt.Errorf("cek akun aktif: %w", err)
	}
	return ok, nil
}

// Acquire memilih akun siap pakai yang paling lama tidak dipakai, menandai last_used_at, lalu mendekripsi
// rahasianya. ErrNoAccount bila tidak ada.
func (s *Store) Acquire(ctx context.Context, platform string) (*Lease, error) {
	var l Lease
	var enc []byte
	err := s.DB.QueryRow(ctx, `UPDATE accounts SET last_used_at = now(),
		  status = 'aktif', cooldown_until = NULL
		WHERE id = (SELECT id FROM accounts WHERE platform = $1 AND `+activeCond+`
		  ORDER BY last_used_at NULLS FIRST, id LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id, label, secret_enc`, platform).Scan(&l.ID, &l.Label, &enc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("platform %s: %w", platform, ErrNoAccount)
	}
	if err != nil {
		return nil, fmt.Errorf("ambil akun %s: %w", platform, err)
	}
	l.Secret, err = s.Open(enc)
	if err != nil {
		return nil, fmt.Errorf("akun %d: %w", l.ID, err)
	}
	return &l, nil
}

// UpdateSecret mengganti rahasia akun (mis. sesi gotd diperbarui setelah dipakai).
func (s *Store) UpdateSecret(ctx context.Context, id int64, secret []byte) error {
	enc, err := s.Seal(secret)
	if err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, `UPDATE accounts SET secret_enc = $2 WHERE id = $1`, id, enc); err != nil {
		return fmt.Errorf("perbarui rahasia akun %d: %w", id, err)
	}
	return nil
}

// TelegramSecret isi rahasia akun Telegram (JSON, lalu dienkripsi utuh).
type TelegramSecret struct {
	APIID   int    `json:"api_id"`
	APIHash string `json:"api_hash"`
	Session []byte `json:"session,omitempty"` // data sesi gotd (auth key) — sangat sensitif
}

// MarshalTelegram mengubah TelegramSecret ke JSON.
func MarshalTelegram(s TelegramSecret) ([]byte, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("marshal rahasia telegram: %w", err)
	}
	return b, nil
}

// UnmarshalTelegram membaca TelegramSecret dan memvalidasi isinya.
func UnmarshalTelegram(b []byte) (TelegramSecret, error) {
	var s TelegramSecret
	if err := json.Unmarshal(b, &s); err != nil {
		return s, errors.New("rahasia telegram rusak (bukan JSON valid)") // jangan bungkus: bisa memuat isi
	}
	if s.APIID <= 0 || s.APIHash == "" {
		return s, errors.New("rahasia telegram tidak lengkap (api_id/api_hash)")
	}
	return s, nil
}

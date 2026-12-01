package accounts

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Channel kanal Telegram publik yang dikurasi.
type Channel struct {
	ID         int64
	Username   string
	Title      string
	Active     bool
	ChannelID  int64 // 0 = belum di-resolve
	AccessHash int64
	ResolvedBy int64 // id akun yang me-resolve (access_hash berlaku per akun)
	LastError  string
	CreatedAt  time.Time
}

var usernameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{3,31}$`)

// NormalizeUsername menerima "@nama", "nama", "t.me/nama", "https://t.me/s/nama" → "nama" (huruf kecil).
func NormalizeUsername(s string) (string, error) {
	u := strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"https://", "http://"} {
		u = strings.TrimPrefix(u, p)
	}
	for _, p := range []string{"www.t.me/", "t.me/s/", "t.me/", "telegram.me/s/", "telegram.me/"} {
		if strings.HasPrefix(u, p) {
			u = strings.TrimPrefix(u, p)
			break
		}
	}
	u = strings.TrimPrefix(u, "@")
	if i := strings.IndexAny(u, "/?#"); i >= 0 {
		u = u[:i]
	}
	if !usernameRe.MatchString(u) {
		return "", fmt.Errorf("username kanal tidak valid %q (huruf/angka/garis bawah, 4–32 karakter, diawali huruf)", s)
	}
	return u, nil
}

// AddChannel menambah (atau mengaktifkan kembali) kanal kurasi. Mengembalikan true bila baris baru.
func (s *Store) AddChannel(ctx context.Context, username string) (bool, error) {
	u, err := NormalizeUsername(username)
	if err != nil {
		return false, err
	}
	var inserted bool
	if err := s.DB.QueryRow(ctx, `INSERT INTO telegram_channels (username) VALUES ($1)
		ON CONFLICT (username) DO UPDATE SET aktif = true RETURNING (xmax = 0)`, u).Scan(&inserted); err != nil {
		return false, fmt.Errorf("tambah kanal %s: %w", u, err)
	}
	return inserted, nil
}

// RemoveChannel menghapus kanal kurasi.
func (s *Store) RemoveChannel(ctx context.Context, username string) error {
	u, err := NormalizeUsername(username)
	if err != nil {
		return err
	}
	tag, err := s.DB.Exec(ctx, `DELETE FROM telegram_channels WHERE username = $1`, u)
	if err != nil {
		return fmt.Errorf("hapus kanal %s: %w", u, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("kanal %s: %w", u, ErrNotFound)
	}
	return nil
}

// Channels daftar kanal kurasi; onlyActive = hanya yang aktif.
func (s *Store) Channels(ctx context.Context, onlyActive bool) ([]Channel, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, username, title, aktif, COALESCE(channel_id, 0), COALESCE(access_hash, 0),
		COALESCE(resolved_account_id, 0), COALESCE(last_error, ''), created_at
		FROM telegram_channels WHERE (NOT $1 OR aktif) ORDER BY username`, onlyActive)
	if err != nil {
		return nil, fmt.Errorf("daftar kanal telegram: %w", err)
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.Username, &c.Title, &c.Active, &c.ChannelID, &c.AccessHash, &c.ResolvedBy,
			&c.LastError, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("baca kanal telegram: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("daftar kanal telegram: %w", err)
	}
	return out, nil
}

// SaveResolved menyimpan hasil resolve username → (channel_id, access_hash) untuk akun accountID.
func (s *Store) SaveResolved(ctx context.Context, username string, accountID, channelID, accessHash int64, title string) error {
	if _, err := s.DB.Exec(ctx, `UPDATE telegram_channels SET channel_id = $2, access_hash = $3, resolved_account_id = $4,
		title = CASE WHEN $5 = '' THEN title ELSE $5 END, resolved_at = now(), last_error = NULL WHERE username = $1`,
		username, channelID, accessHash, accountID, title); err != nil {
		return fmt.Errorf("simpan resolve kanal %s: %w", username, err)
	}
	return nil
}

// SetChannelError mencatat galat terakhir kanal (mis. USERNAME_NOT_OCCUPIED). msg kosong = bersihkan.
func (s *Store) SetChannelError(ctx context.Context, username, msg string) error {
	var v any
	if msg != "" {
		v = truncate(msg, 300)
	}
	if _, err := s.DB.Exec(ctx, `UPDATE telegram_channels SET last_error = $2 WHERE username = $1`, username, v); err != nil {
		return fmt.Errorf("catat galat kanal %s: %w", username, err)
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// Pesan langkah aktivasi Telegram (ditampilkan di progres kanal bila belum siap).
const (
	MsgTelegramNoAccount  = "Telegram belum aktif: tambahkan akun di terminal — opini account add --platform telegram --label <nama> — lalu daftarkan kanal: opini telegram channel add <username>"
	MsgTelegramNoChannels = "Telegram: belum ada kanal kurasi aktif — opini telegram channel add <username>"
)

// TelegramReadiness memeriksa kesiapan kanal Telegram: ada akun aktif dan ≥1 kanal kurasi aktif.
// Bila belum siap, msg berisi langkah aktivasi.
func TelegramReadiness(ctx context.Context, db DB) (ready bool, msg string, err error) {
	if db == nil {
		return false, MsgTelegramNoAccount, errors.New("db nil")
	}
	var acc, ch bool
	if err := db.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM accounts WHERE platform = 'telegram' AND `+activeCond+`),
		EXISTS (SELECT 1 FROM telegram_channels WHERE aktif)`).Scan(&acc, &ch); err != nil {
		return false, MsgTelegramNoAccount, fmt.Errorf("cek kesiapan telegram: %w", err)
	}
	switch {
	case !acc:
		return false, MsgTelegramNoAccount, nil
	case !ch:
		return false, MsgTelegramNoChannels, nil
	}
	return true, "", nil
}

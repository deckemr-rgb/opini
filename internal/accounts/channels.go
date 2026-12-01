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
	ID        int64
	Username  string
	Title     string
	Active    bool
	ChannelID int64 // 0 = belum pernah di-resolve (access_hash per akun: lihat ChannelPeers)
	LastError string
	CreatedAt time.Time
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

// AddChannel menambah (atau mengaktifkan kembali, sekaligus menghapus last_error) kanal kurasi. Mengembalikan
// true bila baris baru.
func (s *Store) AddChannel(ctx context.Context, username string) (bool, error) {
	u, err := NormalizeUsername(username)
	if err != nil {
		return false, err
	}
	var inserted bool
	if err := s.DB.QueryRow(ctx, `INSERT INTO telegram_channels (username) VALUES ($1)
		ON CONFLICT (username) DO UPDATE SET aktif = true, last_error = NULL RETURNING (xmax = 0)`, u).Scan(&inserted); err != nil {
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
	rows, err := s.DB.Query(ctx, `SELECT id, username, title, aktif, COALESCE(channel_id, 0), COALESCE(last_error, ''), created_at
		FROM telegram_channels WHERE (NOT $1 OR aktif) ORDER BY username`, onlyActive)
	if err != nil {
		return nil, fmt.Errorf("daftar kanal telegram: %w", err)
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.Username, &c.Title, &c.Active, &c.ChannelID, &c.LastError, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("baca kanal telegram: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("daftar kanal telegram: %w", err)
	}
	return out, nil
}

// Peer hasil resolve kanal untuk satu akun (access_hash hanya sah untuk akun yang me-resolve).
type Peer struct {
	ChannelID  int64
	AccessHash int64
}

// SaveResolved menyimpan hasil resolve username → (channel_id, access_hash) untuk akun accountID di
// telegram_channel_peers (cache per (kanal, akun) — akun lain tidak menimpanya). Kolom lama
// telegram_channels.access_hash/resolved_account_id tetap diisi agar binari versi sebelumnya tetap jalan.
func (s *Store) SaveResolved(ctx context.Context, username string, accountID, channelID, accessHash int64, title string) error {
	if _, err := s.DB.Exec(ctx, `WITH ch AS (
		UPDATE telegram_channels SET channel_id = $2, access_hash = $3, resolved_account_id = $4,
		  title = CASE WHEN $5 = '' THEN title ELSE $5 END, resolved_at = now(), last_error = NULL
		WHERE username = $1 RETURNING id)
		INSERT INTO telegram_channel_peers (kanal_id, account_id, channel_id, access_hash)
		SELECT id, $4, $2, $3 FROM ch
		ON CONFLICT (kanal_id, account_id) DO UPDATE SET channel_id = EXCLUDED.channel_id,
		  access_hash = EXCLUDED.access_hash, resolved_at = now()`,
		username, channelID, accessHash, accountID, title); err != nil {
		return fmt.Errorf("simpan resolve kanal %s: %w", username, err)
	}
	return nil
}

// ChannelPeers cache resolve milik akun accountID, dikunci telegram_channels.id (Channel.ID).
func (s *Store) ChannelPeers(ctx context.Context, accountID int64) (map[int64]Peer, error) {
	rows, err := s.DB.Query(ctx, `SELECT kanal_id, channel_id, access_hash FROM telegram_channel_peers WHERE account_id = $1`,
		accountID)
	if err != nil {
		return nil, fmt.Errorf("cache kanal akun %d: %w", accountID, err)
	}
	defer rows.Close()
	out := map[int64]Peer{}
	for rows.Next() {
		var id int64
		var p Peer
		if err := rows.Scan(&id, &p.ChannelID, &p.AccessHash); err != nil {
			return nil, fmt.Errorf("baca cache kanal: %w", err)
		}
		out[id] = p
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cache kanal akun %d: %w", accountID, err)
	}
	return out, nil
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

// DisableChannel menonaktifkan kanal kurasi dan mencatat alasannya di last_error (mis. username ternyata supergrup):
// collector hanya membaca kanal aktif, jadi kanal ini tidak di-resolve ulang setiap run. AddChannel mengaktifkannya lagi.
func (s *Store) DisableChannel(ctx context.Context, username, msg string) error {
	if _, err := s.DB.Exec(ctx, `UPDATE telegram_channels SET aktif = false, last_error = $2 WHERE username = $1`,
		username, truncate(msg, 300)); err != nil {
		return fmt.Errorf("nonaktifkan kanal %s: %w", username, err)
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

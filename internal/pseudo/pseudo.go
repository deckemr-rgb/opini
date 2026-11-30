// Package pseudo: pseudonimisasi penulis (ADR-001). Identitas asli dienkripsi AES-256-GCM dengan kunci
// instans; dedup lewat HMAC kunci instans; hash publik penulis per scope lewat HMAC kunci scope yang bisa
// dimusnahkan (crypto-shredding).
package pseudo

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// KeySize panjang kunci instans dan kunci scope (byte).
const KeySize = 32

// ErrScopeDestroyed dikembalikan ScopeKey bila kunci scope sudah dimusnahkan.
var ErrScopeDestroyed = errors.New("kunci scope sudah dimusnahkan")

// Keys memegang kunci instans (32 byte). Nilainya dibaca PEMANGGIL dari
// config.Secret("OPINI_INSTANCE_KEY"); paket ini tidak pernah membaca rahasia sendiri.
type Keys struct {
	Instance []byte
}

// NewKeys mengurai kunci instans base64 (std atau URL, dengan/tanpa padding) yang harus 32 byte.
func NewKeys(b64 string) (*Keys, error) {
	s := strings.TrimSpace(b64)
	var raw []byte
	var err error
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		raw, err = enc.DecodeString(s)
		if err == nil {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("kunci instans bukan base64 valid: %w", err)
	}
	if len(raw) != KeySize {
		return nil, fmt.Errorf("kunci instans harus %d byte, didapat %d", KeySize, len(raw))
	}
	return &Keys{Instance: raw}, nil
}

func (k *Keys) check() error {
	if k == nil || len(k.Instance) != KeySize {
		return errors.New("kunci instans tidak valid (harus 32 byte)")
	}
	return nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("gcm: %w", err)
	}
	return gcm, nil
}

// Seal mengenkripsi plain dengan AES-256-GCM kunci instans; keluaran = nonce(12) || ciphertext+tag.
func (k *Keys) Seal(plain []byte) ([]byte, error) {
	if err := k.check(); err != nil {
		return nil, err
	}
	gcm, err := newGCM(k.Instance)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("nonce: %w", err)
	}
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

// Open membalik Seal.
func (k *Keys) Open(ct []byte) ([]byte, error) {
	if err := k.check(); err != nil {
		return nil, err
	}
	gcm, err := newGCM(k.Instance)
	if err != nil {
		return nil, err
	}
	if len(ct) < gcm.NonceSize()+gcm.Overhead() {
		return nil, errors.New("ciphertext terlalu pendek")
	}
	plain, err := gcm.Open(nil, ct[:gcm.NonceSize()], ct[gcm.NonceSize():], nil)
	if err != nil {
		return nil, fmt.Errorf("dekripsi gagal: %w", err)
	}
	return plain, nil
}

// SealString Seal untuk string; string kosong → nil (kolom NULL).
func (k *Keys) SealString(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	return k.Seal([]byte(s))
}

func mac(key []byte, platform, handle string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(platform + ":" + strings.ToLower(strings.TrimSpace(handle))))
	return m.Sum(nil)
}

// Lookup = HMAC-SHA256(kunci_instans, platform+":"+lower(handle)), untuk dedup authors_private.
func (k *Keys) Lookup(platform, handle string) []byte {
	if k == nil {
		return nil
	}
	return mac(k.Instance, platform, handle)
}

// AuthorHash = HMAC-SHA256(kunci_scope, platform+":"+lower(handle)).
func AuthorHash(scopeKey []byte, platform, handle string) []byte {
	return mac(scopeKey, platform, handle)
}

// DB antarmuka minimal yang dipenuhi pgx.Tx, *pgx.Conn, dan *pgxpool.Pool.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ScopeKey mengembalikan kunci scope (32 byte) dan membuatnya bila belum ada. Idempoten
// (INSERT ON CONFLICT DO NOTHING lalu SELECT). Galat ErrScopeDestroyed bila kunci sudah dimusnahkan.
func (k *Keys) ScopeKey(ctx context.Context, db DB, scopeID string) ([]byte, error) {
	if err := k.check(); err != nil {
		return nil, err
	}
	if scopeID == "" {
		return nil, errors.New("scope_id kosong")
	}
	fresh := make([]byte, KeySize)
	if _, err := rand.Read(fresh); err != nil {
		return nil, fmt.Errorf("acak kunci scope: %w", err)
	}
	enc, err := k.Seal(fresh)
	if err != nil {
		return nil, fmt.Errorf("seal kunci scope: %w", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO scope_keys (scope_id, key_enc) VALUES ($1, $2) ON CONFLICT (scope_id) DO NOTHING`, scopeID, enc); err != nil {
		return nil, fmt.Errorf("simpan kunci scope %s: %w", scopeID, err)
	}
	var stored []byte
	if err := db.QueryRow(ctx, `SELECT key_enc FROM scope_keys WHERE scope_id = $1`, scopeID).Scan(&stored); err != nil {
		return nil, fmt.Errorf("baca kunci scope %s: %w", scopeID, err)
	}
	if stored == nil {
		return nil, fmt.Errorf("scope %s: %w", scopeID, ErrScopeDestroyed)
	}
	key, err := k.Open(stored)
	if err != nil {
		return nil, fmt.Errorf("buka kunci scope %s: %w", scopeID, err)
	}
	if len(key) != KeySize {
		return nil, fmt.Errorf("kunci scope %s rusak: panjang %d", scopeID, len(key))
	}
	return key, nil
}

// DestroyScope memusnahkan kunci scope (key_enc=NULL, destroyed_at=now()) dan menghapus survey_authors
// scope itu. Setelahnya author_hash lama tidak bisa direproduksi dan ScopeKey berikutnya gagal.
func DestroyScope(ctx context.Context, db DB, scopeID string) error {
	if scopeID == "" {
		return errors.New("scope_id kosong")
	}
	if _, err := db.Exec(ctx, `INSERT INTO scope_keys (scope_id, key_enc, destroyed_at) VALUES ($1, NULL, now())
		ON CONFLICT (scope_id) DO UPDATE SET key_enc = NULL, destroyed_at = COALESCE(scope_keys.destroyed_at, now())`, scopeID); err != nil {
		return fmt.Errorf("musnahkan kunci scope %s: %w", scopeID, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM survey_authors WHERE scope_id = $1`, scopeID); err != nil {
		return fmt.Errorf("hapus survey_authors %s: %w", scopeID, err)
	}
	return nil
}

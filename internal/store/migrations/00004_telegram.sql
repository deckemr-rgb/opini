-- +goose Up
-- Daftar kanal Telegram publik yang dikurasi (collector telegram hanya mencari di kanal ini; tidak pernah
-- bergabung/mengirim pesan). channel_id/access_hash hasil contacts.resolveUsername — access_hash berlaku
-- per akun, maka dicatat akun yang me-resolve.
CREATE TABLE telegram_channels (
  id                  bigserial PRIMARY KEY,
  username            text NOT NULL UNIQUE CHECK (username ~ '^[a-z][a-z0-9_]{3,31}$'),
  title               text NOT NULL DEFAULT '',
  aktif               boolean NOT NULL DEFAULT true,
  channel_id          bigint,
  access_hash         bigint,
  resolved_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
  resolved_at         timestamptz,
  last_error          text,
  created_at          timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS telegram_channels;

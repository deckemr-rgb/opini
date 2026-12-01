-- +goose Up
-- Cache resolve kanal Telegram per (kanal, akun): access_hash hanya sah untuk akun yang me-resolve. Dengan ≥2 akun
-- yang dipakai bergantian, satu kolom resolved_account_id di telegram_channels membuat setiap run me-resolve ulang
-- semua kanal (contacts.resolveUsername, batas paling ketat → FLOOD_WAIT). Kolom lama dibiarkan (kompatibel
-- dengan binari versi sebelumnya) dan isinya disalin sebagai cache awal.
CREATE TABLE telegram_channel_peers (
  kanal_id    bigint NOT NULL REFERENCES telegram_channels(id) ON DELETE CASCADE,
  account_id  bigint NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  channel_id  bigint NOT NULL,
  access_hash bigint NOT NULL,
  resolved_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (kanal_id, account_id)
);
CREATE INDEX telegram_channel_peers_account_idx ON telegram_channel_peers (account_id);

INSERT INTO telegram_channel_peers (kanal_id, account_id, channel_id, access_hash, resolved_at)
SELECT id, resolved_account_id, channel_id, access_hash, COALESCE(resolved_at, now())
FROM telegram_channels
WHERE resolved_account_id IS NOT NULL AND channel_id IS NOT NULL AND access_hash IS NOT NULL;

-- +goose Down
DROP TABLE IF EXISTS telegram_channel_peers;

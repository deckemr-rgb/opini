-- +goose Up
-- Pool akun generik (M2): lease eksklusif per akun untuk worker eksternal (x, tiktok, instagram, facebook,
-- threads). Akun dipinjam lewat SELECT … FOR UPDATE SKIP LOCKED; leased_until membatasi umur lease agar akun
-- tidak tersandera bila proses mati, lease_token mencegah run lama melepas lease run baru.
-- Semula 00007 di cabang wt/m2-runner; dinomori ulang 00006 saat digabung ke main.
ALTER TABLE accounts ADD COLUMN leased_until timestamptz;
ALTER TABLE accounts ADD COLUMN lease_token  text;
CREATE INDEX accounts_platform_pilih ON accounts (platform, last_used_at NULLS FIRST, id)
  WHERE status IN ('aktif', 'cooldown');

-- +goose Down
DROP INDEX IF EXISTS accounts_platform_pilih;
ALTER TABLE accounts DROP COLUMN IF EXISTS lease_token;
ALTER TABLE accounts DROP COLUMN IF EXISTS leased_until;

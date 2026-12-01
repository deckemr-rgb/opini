-- M3: deteksi bahasa (lingua-go prefilter → GlotLID batch) + embedding e5 berversi.
-- posts.lang / lang_conf sudah ada sejak 00001. Kolom baru:
--   lang_method  : 'sumber' (metadata collector) | 'lingua' (prefilter ingest) | 'glotlid' (batch)
--   lang_pending : true = prefilter ragu, menunggu `opini lang glotlid`
-- Semua ADD COLUMN memakai default konstan/stabil (PG ≥ 11: hanya metadata, tanpa rewrite tabel posts).
-- CHECK ditambahkan NOT VALID lalu VALIDATE (kunci SHARE UPDATE EXCLUSIVE, tulis tetap jalan).
-- Indeks parsial lang_pending kecil (hanya post ragu) dan dibuat CONCURRENTLY, jadi migrasi ini di luar
-- transaksi dan setiap langkah idempoten (IF NOT EXISTS / DROP ... IF EXISTS) agar aman diulang.
-- embeddings TETAP tanpa indeks HNSW global (KONSEP §6, ADR-M3-embedding).

-- +goose NO TRANSACTION

-- +goose Up
ALTER TABLE posts ADD COLUMN IF NOT EXISTS lang_method text;
ALTER TABLE posts ADD COLUMN IF NOT EXISTS lang_pending boolean NOT NULL DEFAULT false;

-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'posts_lang_method_check') THEN
    ALTER TABLE posts ADD CONSTRAINT posts_lang_method_check
      CHECK (lang_method IN ('sumber','lingua','glotlid')) NOT VALID;
  END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE posts VALIDATE CONSTRAINT posts_lang_method_check;

DROP INDEX CONCURRENTLY IF EXISTS posts_lang_pending_idx;
CREATE INDEX CONCURRENTLY posts_lang_pending_idx ON posts (post_pk) WHERE lang_pending;

ALTER TABLE embeddings ADD COLUMN IF NOT EXISTS model_version text NOT NULL DEFAULT '';
ALTER TABLE embeddings ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();

-- +goose Down
ALTER TABLE embeddings DROP COLUMN IF EXISTS created_at;
ALTER TABLE embeddings DROP COLUMN IF EXISTS model_version;
DROP INDEX CONCURRENTLY IF EXISTS posts_lang_pending_idx;
ALTER TABLE posts DROP CONSTRAINT IF EXISTS posts_lang_method_check;
ALTER TABLE posts DROP COLUMN IF EXISTS lang_pending;
ALTER TABLE posts DROP COLUMN IF EXISTS lang_method;

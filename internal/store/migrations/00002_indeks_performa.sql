-- Indeks performa hasil review r1 (R19, R21).
-- CONCURRENTLY agar tidak mengunci tulis pada tabel posts yang sudah besar; karena itu migrasi
-- ini berjalan di luar transaksi. Setiap indeks didahului DROP ... IF EXISTS supaya sisa indeks
-- INVALID dari percobaan yang gagal di tengah jalan tidak membuat migrasi ulang "lolos" diam-diam.
-- canonical_url/source_url memakai indeks hash: hanya dipakai untuk pencarian kesamaan (=), dan
-- hash tidak punya batas ukuran entri btree (~2,7 KB) yang bisa membuat INSERT URL panjang gagal.
-- collection_runs(search_session_id) sudah diindeks di 00001 (collection_runs_session_idx).

-- +goose NO TRANSACTION

-- +goose Up
DROP INDEX CONCURRENTLY IF EXISTS posts_image_hash_idx;
CREATE INDEX CONCURRENTLY posts_image_hash_idx ON posts (image_hash) WHERE image_hash IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS posts_canonical_url_hidx;
CREATE INDEX CONCURRENTLY posts_canonical_url_hidx ON posts USING hash (canonical_url) WHERE canonical_url IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS posts_source_url_hidx;
CREATE INDEX CONCURRENTLY posts_source_url_hidx ON posts USING hash (source_url);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS posts_source_url_hidx;
DROP INDEX CONCURRENTLY IF EXISTS posts_canonical_url_hidx;
DROP INDEX CONCURRENTLY IF EXISTS posts_image_hash_idx;

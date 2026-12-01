-- +goose Up
-- M3 NER. Tabel `entities` sudah ada sejak 00001 (post_pk, start_pos, end_pos, type, text, norm, score,
-- model_version). Tambahan:
--  * entity_runs: penanda "post ini sudah diproses NER untuk model_version X" — termasuk post TANPA
--    entitas, agar job `ner` hanya di-enqueue untuk post yang belum diproses (pola enqueue sentimen).
--  * indeks (model_version, norm) untuk agregasi entitas teratas per sesi/survei dan pencarian per nama.
-- start_pos/end_pos = offset KARAKTER pada teks input NER (judul + ". " + teks, lihat jobs.nerText).
CREATE TABLE entity_runs (
  post_pk       bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  model_version text NOT NULL,
  n_entities    integer NOT NULL DEFAULT 0,
  created_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (post_pk, model_version)
);
CREATE INDEX entities_version_norm_idx ON entities (model_version, norm) WHERE norm IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS entities_version_norm_idx;
DROP TABLE IF EXISTS entity_runs;

-- +goose Up
-- M4 Sampling validasi + Label Studio (ADR-M4-sampling-validasi, ADR-M4-label-studio).
-- validation_batches: satu batch = satu desain sampel (acak prevalensi + berstrata kanal × bahasa × kelas) dengan
-- seed tercatat, ringkasan strata (N_h, n_h, π_h), dan proyek Label Studio tempat tugasnya dikirim.
CREATE TABLE validation_batches (
  batch_id        text PRIMARY KEY CHECK (batch_id ~ '^[A-Za-z0-9._-]{1,64}$'),
  survey_id       bigint REFERENCES surveys(id) ON DELETE CASCADE,
  task            text NOT NULL,              -- sentiment|stance|... (kelas strata = label model untuk task ini)
  model_id        text,                       -- sumber kelas; NULL = label terbaru dari model mana pun
  seed            bigint NOT NULL,
  design          jsonb NOT NULL,             -- {acak, mode, per_strata, total, min_per_strata, strata:[{stratum,N,n,prob}]}
  frame_n         integer NOT NULL,           -- ukuran kerangka sampel (post survei berstatus 'masuk')
  guideline_versi text NOT NULL DEFAULT 'v1',
  ls_project_id   bigint,
  status          text NOT NULL DEFAULT 'dibuat' CHECK (status IN ('dibuat','dikirim','beranotasi','selesai')),
  created_by      bigint REFERENCES users(id) ON DELETE SET NULL,
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX validation_batches_survey_idx ON validation_batches(survey_id);

-- Sampel per batch. NOT VALID: baris lama (bila ada) tidak diperiksa ulang, baris baru wajib patuh.
ALTER TABLE validation_samples ADD COLUMN ls_task_id bigint;
ALTER TABLE validation_samples
  ADD CONSTRAINT validation_samples_batch_fk FOREIGN KEY (batch_id)
  REFERENCES validation_batches(batch_id) ON DELETE CASCADE NOT VALID;
ALTER TABLE validation_samples
  ADD CONSTRAINT validation_samples_prob_chk CHECK (inclusion_prob > 0 AND inclusion_prob <= 1) NOT VALID;
CREATE UNIQUE INDEX validation_samples_batch_post_idx ON validation_samples(batch_id, tujuan, post_pk);
CREATE INDEX validation_samples_post_idx ON validation_samples(post_pk);

-- Coder: pengguna peran 'coder' (atau peneliti) yang menganotasi, dipetakan ke akun Label Studio LOKAL
-- (ls_user_id). Adjudikator = coder ke-3; anotasinya disimpan dengan is_adjudicated = true.
CREATE TABLE coders (
  user_id    bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  peran      text NOT NULL DEFAULT 'coder' CHECK (peran IN ('coder','adjudikator')),
  ls_user_id bigint UNIQUE,
  aktif      boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- Anotasi: asal (manual | labelstudio), batch, id anotasi Label Studio (impor ulang idempoten), lama kerja.
ALTER TABLE annotations
  ADD COLUMN batch_id text REFERENCES validation_batches(batch_id) ON DELETE CASCADE,
  ADD COLUMN source text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual','labelstudio')),
  ADD COLUMN ls_annotation_id bigint,
  ADD COLUMN lead_time_s real,
  ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE annotations DROP CONSTRAINT annotations_pkey;
ALTER TABLE annotations ADD CONSTRAINT annotations_batch_coder_key UNIQUE NULLS NOT DISTINCT
  (batch_id, post_pk, task, coder_id, is_adjudicated);
CREATE UNIQUE INDEX annotations_ls_idx ON annotations(ls_annotation_id) WHERE ls_annotation_id IS NOT NULL;
CREATE INDEX annotations_batch_idx ON annotations(batch_id, task);

-- +goose Down
-- PostgreSQL refuses the downgrade if annotations from different batches share the legacy key.
ALTER TABLE annotations DROP CONSTRAINT annotations_batch_coder_key;
ALTER TABLE annotations ADD PRIMARY KEY (post_pk, task, coder_id, is_adjudicated);
DROP INDEX IF EXISTS annotations_batch_idx;
DROP INDEX IF EXISTS annotations_ls_idx;
ALTER TABLE annotations
  DROP COLUMN IF EXISTS updated_at,
  DROP COLUMN IF EXISTS lead_time_s,
  DROP COLUMN IF EXISTS ls_annotation_id,
  DROP COLUMN IF EXISTS source,
  DROP COLUMN IF EXISTS batch_id;
DROP TABLE IF EXISTS coders;
DROP INDEX IF EXISTS validation_samples_post_idx;
DROP INDEX IF EXISTS validation_samples_batch_post_idx;
ALTER TABLE validation_samples DROP CONSTRAINT IF EXISTS validation_samples_prob_chk;
ALTER TABLE validation_samples DROP CONSTRAINT IF EXISTS validation_samples_batch_fk;
ALTER TABLE validation_samples DROP COLUMN IF EXISTS ls_task_id;
DROP TABLE IF EXISTS validation_batches;

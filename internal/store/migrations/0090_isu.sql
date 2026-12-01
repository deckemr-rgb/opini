-- +goose Up
-- M4 Isu: BERTopic (ml/bertopic_fit.py) → topic_runs/topics; penugasan centroid di Go (internal/isu)
-- → post_topics (topic_id -1 = outlier, tetap dicatat agar tidak diproses ulang); kurasi isu
-- (gabung/ubah nama/sembunyikan) dengan audit_log. Satu run 'aktif' per cakupan (survei, atau global
-- bila survey_id NULL — dipakai halaman Pencarian).
ALTER TABLE topic_runs
  ADD COLUMN model_id       text NOT NULL DEFAULT '',
  ADD COLUMN status         text NOT NULL DEFAULT 'arsip' CHECK (status IN ('aktif','arsip')),
  ADD COLUMN tool_versions  jsonb NOT NULL DEFAULT '{}',
  ADD COLUMN created_by     bigint REFERENCES users(id);
CREATE UNIQUE INDEX topic_runs_aktif_idx ON topic_runs (COALESCE(survey_id, 0)) WHERE status = 'aktif';

-- ambang kemiripan per topik (persentil 5% anggota sampel); di bawahnya post = outlier
ALTER TABLE topics ADD COLUMN min_similarity real NOT NULL DEFAULT 0;

CREATE INDEX post_topics_run_topic_idx ON post_topics (topic_run_id, topic_id);

ALTER TABLE issues
  ADD COLUMN topic_run_id bigint REFERENCES topic_runs(id) ON DELETE CASCADE,
  ADD COLUMN hidden       boolean NOT NULL DEFAULT false,
  ADD COLUMN merged_into  bigint REFERENCES issues(id) ON DELETE SET NULL,
  ADD COLUMN updated_at   timestamptz NOT NULL DEFAULT now();
CREATE INDEX issues_run_idx ON issues (topic_run_id) WHERE merged_into IS NULL;
CREATE INDEX issue_topics_topic_idx ON issue_topics (topic_run_id, topic_id);
CREATE INDEX audit_log_target_idx ON audit_log (target, at DESC);

-- +goose Down
DROP INDEX IF EXISTS audit_log_target_idx;
DROP INDEX IF EXISTS issue_topics_topic_idx;
DROP INDEX IF EXISTS issues_run_idx;
ALTER TABLE issues DROP COLUMN IF EXISTS updated_at, DROP COLUMN IF EXISTS merged_into,
  DROP COLUMN IF EXISTS hidden, DROP COLUMN IF EXISTS topic_run_id;
DROP INDEX IF EXISTS post_topics_run_topic_idx;
ALTER TABLE topics DROP COLUMN IF EXISTS min_similarity;
DROP INDEX IF EXISTS topic_runs_aktif_idx;
ALTER TABLE topic_runs DROP COLUMN IF EXISTS created_by, DROP COLUMN IF EXISTS tool_versions,
  DROP COLUMN IF EXISTS status, DROP COLUMN IF EXISTS model_id;

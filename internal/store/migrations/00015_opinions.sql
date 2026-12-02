-- +goose Up
ALTER TABLE surveys ALTER COLUMN gpu_hours_budget SET DEFAULT 0.25;
CREATE TABLE llm_opinion_runs (
 id bigserial PRIMARY KEY, scope text NOT NULL, session_id uuid REFERENCES search_sessions(id) ON DELETE CASCADE,
 survey_id bigint REFERENCES surveys(id) ON DELETE CASCADE, model text NOT NULL, prompt_version text NOT NULL,
 budget_ms bigint NOT NULL CHECK(budget_ms > 0), charged_ms bigint NOT NULL DEFAULT 0 CHECK(charged_ms BETWEEN 0 AND budget_ms),
 population bigint NOT NULL DEFAULT 0, created_at timestamptz NOT NULL DEFAULT now(),
 CHECK(num_nonnulls(session_id,survey_id)=1), UNIQUE(scope,prompt_version)
);
CREATE TABLE llm_opinions (
 run_id bigint NOT NULL REFERENCES llm_opinion_runs ON DELETE CASCADE,
 post_pk bigint NOT NULL REFERENCES posts ON DELETE CASCADE, batch_no integer NOT NULL,
 reason text NOT NULL, stance text, claim text, demand text, sarcasm boolean,
 input_hash bytea, completed_at timestamptz, PRIMARY KEY(run_id,post_pk)
);
CREATE INDEX llm_opinions_batch_idx ON llm_opinions(run_id,batch_no);
-- Satu kerangka aktif untuk input Ollama, penyimpanan keluaran, dan akses bukti.
CREATE VIEW llm_opinion_inputs AS
SELECT o.*, r.scope, p.title, p.text, sha256(convert_to(concat_ws(' ',p.title,p.text),'UTF8')) AS content_hash
FROM llm_opinions o JOIN llm_opinion_runs r ON r.id=o.run_id JOIN posts p USING(post_pk)
WHERE p.availability='active' AND (
  EXISTS (SELECT 1 FROM survey_posts sp WHERE sp.survey_id=r.survey_id AND sp.post_pk=o.post_pk AND sp.inclusion_status='masuk')
  OR EXISTS (SELECT 1 FROM run_items ri JOIN collection_runs cr ON cr.id=ri.run_id
             WHERE cr.search_session_id=r.session_id AND ri.post_pk=o.post_pk)
);
-- +goose Down
DROP VIEW llm_opinion_inputs;
DROP TABLE llm_opinions;
DROP TABLE llm_opinion_runs;
ALTER TABLE surveys ALTER COLUMN gpu_hours_budget DROP DEFAULT;


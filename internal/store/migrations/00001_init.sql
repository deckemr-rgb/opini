-- +goose Up
-- Opini skema v1: KONSEP-GO §6 v2 + ADR-001 (PROMPT §7). post_pk bigserial, UNIQUE(platform,native_id), tanpa partisi.
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS unaccent;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- ===== Pengguna & sesi web =====
CREATE TABLE users (
  id            bigserial PRIMARY KEY,
  username      text NOT NULL UNIQUE,
  display_name  text NOT NULL DEFAULT '',
  role          text NOT NULL CHECK (role IN ('admin','peneliti','coder')),
  password_hash text NOT NULL,              -- argon2id PHC string
  disabled      boolean NOT NULL DEFAULT false,
  created_at    timestamptz NOT NULL DEFAULT now(),
  last_login_at timestamptz
);
CREATE TABLE web_sessions (
  token_hash  bytea PRIMARY KEY,            -- sha256(token); token mentah hanya di cookie
  user_id     bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  csrf_token  text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  user_agent  text NOT NULL DEFAULT ''
);
CREATE INDEX web_sessions_user_idx ON web_sessions(user_id);
CREATE INDEX web_sessions_exp_idx ON web_sessions(expires_at);

-- ===== Kunci scope (HMAC) — materi kunci terenkripsi dengan kunci instans di secrets\ =====
CREATE TABLE scope_keys (
  scope_id    text PRIMARY KEY,             -- 'survey:<id>' | 'session:<uuid>'
  key_enc     bytea,                         -- NULL = sudah dimusnahkan (crypto-shredding)
  created_at  timestamptz NOT NULL DEFAULT now(),
  destroyed_at timestamptz
);

-- ===== Survei & sesi pencarian =====
CREATE TABLE surveys (
  id          bigserial PRIMARY KEY,
  title       text NOT NULL,
  description text NOT NULL DEFAULT '',
  since       timestamptz,
  until       timestamptz,
  channels    text[] NOT NULL DEFAULT '{}',
  targets     jsonb NOT NULL DEFAULT '{}',
  codebook_versi text NOT NULL DEFAULT 'v1',
  retention_until date,
  gpu_hours_budget numeric(8,2),
  status      text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','aktif','jeda','selesai','arsip')),
  created_by  bigint REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE queries (
  id        bigserial PRIMARY KEY,
  survey_id bigint NOT NULL REFERENCES surveys(id) ON DELETE CASCADE,
  teks      text NOT NULL,
  varian    text[] NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE search_sessions (
  id          uuid PRIMARY KEY,
  query       text NOT NULL,
  variants    text[] NOT NULL DEFAULT '{}',
  channels    text[] NOT NULL DEFAULT '{}',
  since       timestamptz,
  until       timestamptz,
  mode        text NOT NULL CHECK (mode IN ('cepat','riset')),
  targets     jsonb NOT NULL DEFAULT '{}',
  status      text NOT NULL DEFAULT 'berjalan' CHECK (status IN ('berjalan','selesai','gagal','dibatalkan')),
  promoted_survey_id bigint REFERENCES surveys(id),
  created_by  bigint REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz
);
CREATE INDEX search_sessions_created_idx ON search_sessions(created_at DESC);

-- ===== Identitas penulis (ADR-001) =====
CREATE TABLE authors_private (
  author_pk        bigserial PRIMARY KEY,
  platform         text NOT NULL,
  handle_enc       bytea NOT NULL,          -- AES-GCM
  handle_lookup    bytea NOT NULL,          -- HMAC kunci instans, untuk dedup
  profile_url_enc  bytea,
  location_text_enc bytea,
  display_name_enc bytea,
  avatar_url_enc   bytea,
  account_created  date,
  followers_bucket text,
  verified         boolean,
  first_seen       timestamptz NOT NULL DEFAULT now(),
  last_seen        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (platform, handle_lookup)
);
CREATE TABLE survey_authors (
  scope_id    text NOT NULL,
  author_pk   bigint NOT NULL REFERENCES authors_private(author_pk) ON DELETE CASCADE,
  author_hash bytea NOT NULL,               -- HMAC-SHA256(kunci_scope, platform:handle)
  PRIMARY KEY (scope_id, author_pk)
);
CREATE UNIQUE INDEX survey_authors_hash_idx ON survey_authors(scope_id, author_hash);

-- ===== Post =====
CREATE TABLE posts (
  post_pk        bigserial PRIMARY KEY,
  platform       text NOT NULL,             -- news|youtube|x|tiktok|instagram|facebook|telegram|kaskus|playstore|threads
  native_id      text NOT NULL,
  source_url     text NOT NULL,
  url_public     text NOT NULL,             -- tanpa handle
  canonical_url  text,
  url_resolved   boolean NOT NULL DEFAULT true,
  author_pk      bigint REFERENCES authors_private(author_pk) ON DELETE SET NULL,
  outlet         text,                      -- domain/nama outlet untuk berita
  title          text,
  text           text NOT NULL DEFAULT '',
  text_norm      text NOT NULL DEFAULT '',
  text_origin    text NOT NULL DEFAULT 'post' CHECK (text_origin IN ('post','article','transcript','subtitle','review','comment')),
  lang           text,
  lang_conf      real,
  created_at     timestamptz,
  created_at_precision text NOT NULL DEFAULT 'exact' CHECK (created_at_precision IN ('exact','relative','day','unknown')),
  first_collected_at timestamptz NOT NULL DEFAULT now(),
  parent_pk      bigint REFERENCES posts(post_pk) ON DELETE SET NULL,
  thread_root_pk bigint REFERENCES posts(post_pk) ON DELETE SET NULL,
  content_hash   bytea,
  minhash        bigint[],
  dup_cluster_id bigint,
  image_url      text,                      -- URL asli gambar/thumbnail (selalu dilayani via /img/{hash})
  image_hash     text,                      -- sha256(image_url) hex = kunci img_cache
  duration_s     integer,
  metrics        jsonb NOT NULL DEFAULT '{}', -- metrik terakhir (like, comment, view, share, rating)
  collector      text NOT NULL DEFAULT '',  -- gdelt|gnews|portal:<nama>|newswatch|ytdlp|...
  availability   text NOT NULL DEFAULT 'active' CHECK (availability IN ('active','deleted','private','unavailable')),
  availability_checked_at timestamptz,
  raw_ref        text,
  tsv            tsvector GENERATED ALWAYS AS (to_tsvector('simple', coalesce(title,'') || ' ' || text_norm)) STORED,
  UNIQUE (platform, native_id)
);
CREATE INDEX posts_created_brin ON posts USING brin(created_at);
CREATE INDEX posts_collected_idx ON posts(first_collected_at DESC);
CREATE INDEX posts_platform_created_idx ON posts(platform, created_at DESC);
CREATE INDEX posts_author_idx ON posts(author_pk);
CREATE INDEX posts_tsv_idx ON posts USING gin(tsv);
CREATE INDEX posts_dup_idx ON posts(dup_cluster_id) WHERE dup_cluster_id IS NOT NULL;
CREATE INDEX posts_title_trgm ON posts USING gin(title gin_trgm_ops);

CREATE TABLE post_versions (
  post_pk     bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  text_hash   bytea NOT NULL,
  text        text NOT NULL,
  observed_at timestamptz NOT NULL DEFAULT now(),
  run_id      bigint,
  PRIMARY KEY (post_pk, text_hash)
);
CREATE TABLE post_metrics (
  post_pk     bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  observed_at timestamptz NOT NULL DEFAULT now(),
  metrics     jsonb NOT NULL,
  PRIMARY KEY (post_pk, observed_at)
);
CREATE TABLE media (
  id          bigserial PRIMARY KEY,
  post_pk     bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  type        text NOT NULL CHECK (type IN ('image','video','audio','thumbnail')),
  url_private text,
  local_path  text,
  sha256      text,
  transcript_post_pk bigint REFERENCES posts(post_pk) ON DELETE SET NULL
);
CREATE INDEX media_post_idx ON media(post_pk);
CREATE TABLE post_regions (
  post_pk     bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  region_code text NOT NULL,                -- kode cahyadsn/wilayah (2 digit provinsi, 5 kab/kota)
  metode      text NOT NULL CHECK (metode IN ('teks','profil','outlet')),
  confidence  real NOT NULL DEFAULT 1,
  PRIMARY KEY (post_pk, region_code, metode)
);
CREATE TABLE post_links (
  post_pk       bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  url           text NOT NULL,
  canonical_url text,
  domain        text NOT NULL,
  kind          text NOT NULL CHECK (kind IN ('news','youtube','tiktok','other')),
  video_id      text,
  resolved      boolean NOT NULL DEFAULT false,
  PRIMARY KEY (post_pk, url)
);
CREATE INDEX post_links_canon_idx ON post_links(canonical_url);
CREATE INDEX post_links_video_idx ON post_links(video_id) WHERE video_id IS NOT NULL;
CREATE TABLE img_cache (
  hash        text PRIMARY KEY,             -- sha256(url) hex
  url         text NOT NULL,
  status      text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','ok','failed')),
  bytes       integer,
  error       text,
  fetched_at  timestamptz,
  last_access timestamptz NOT NULL DEFAULT now(),
  platform    text
);
CREATE INDEX img_cache_access_idx ON img_cache(last_access);

-- ===== Koleksi & cakupan =====
CREATE TABLE collection_runs (
  id                bigserial PRIMARY KEY,
  survey_id         bigint REFERENCES surveys(id) ON DELETE CASCADE,
  search_session_id uuid REFERENCES search_sessions(id) ON DELETE CASCADE,
  query_id          bigint REFERENCES queries(id) ON DELETE SET NULL,
  query_text        text NOT NULL,
  variant           text,
  platform          text NOT NULL,
  since             timestamptz,
  until             timestamptz,
  sort_mode         text,
  date_filter_supported boolean NOT NULL DEFAULT true,
  collector         text NOT NULL,
  collector_version text NOT NULL DEFAULT '',
  account_label     text,
  status            text NOT NULL DEFAULT 'antri' CHECK (status IN ('antri','berjalan','selesai','gagal','ratelimit','jeda')),
  items_found       integer NOT NULL DEFAULT 0,
  items_new         integer NOT NULL DEFAULT 0,
  truncated         boolean NOT NULL DEFAULT false,
  error_code        text,
  error_msg         text,
  cursor            text,
  started_at        timestamptz,
  finished_at       timestamptz,
  CHECK ((survey_id IS NULL) <> (search_session_id IS NULL))
);
CREATE INDEX collection_runs_session_idx ON collection_runs(search_session_id);
CREATE INDEX collection_runs_survey_idx ON collection_runs(survey_id);
CREATE TABLE run_items (
  run_id          bigint NOT NULL REFERENCES collection_runs(id) ON DELETE CASCADE,
  post_pk         bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  rank            integer,
  match_type      text NOT NULL DEFAULT 'keyword_match' CHECK (match_type IN ('keyword_match','reply_context','weak_match')),
  matched_variant text,
  first_seen_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (run_id, post_pk)
);
CREATE INDEX run_items_post_idx ON run_items(post_pk);
CREATE INDEX run_items_seen_idx ON run_items(first_seen_at);
CREATE TABLE survey_posts (
  survey_id        bigint NOT NULL REFERENCES surveys(id) ON DELETE CASCADE,
  post_pk          bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  inclusion_status text NOT NULL DEFAULT 'masuk' CHECK (inclusion_status IN ('masuk','dikecualikan','ragu')),
  relevance_label  text,
  PRIMARY KEY (survey_id, post_pk)
);
CREATE TABLE coverage (
  survey_id bigint NOT NULL REFERENCES surveys(id) ON DELETE CASCADE,
  platform  text NOT NULL,
  day       date NOT NULL,
  target    integer NOT NULL DEFAULT 0,
  collected integer NOT NULL DEFAULT 0,
  status    text NOT NULL DEFAULT 'kosong' CHECK (status IN ('kosong','sebagian','lengkap','gagal')),
  PRIMARY KEY (survey_id, platform, day)
);
CREATE TABLE events (
  id         bigserial PRIMARY KEY,
  survey_id  bigint NOT NULL REFERENCES surveys(id) ON DELETE CASCADE,
  tanggal    date NOT NULL,
  judul      text NOT NULL,
  sumber_url text,
  jenis      text NOT NULL DEFAULT 'kebijakan'
);

-- ===== Analisis (berversi) =====
CREATE TABLE prompts (
  id       bigserial PRIMARY KEY,
  task     text NOT NULL,
  versi    text NOT NULL,
  template text NOT NULL,
  sha256   text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (task, versi)
);
CREATE TABLE labels (
  post_pk       bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  task          text NOT NULL,              -- sentiment|emotion|stance|sarcasm|...
  label         text NOT NULL,
  score         real,
  model_id      text NOT NULL,
  model_version text NOT NULL,
  prompt_id     bigint REFERENCES prompts(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (post_pk, task, model_id, model_version)
);
CREATE INDEX labels_task_idx ON labels(task, label);
CREATE TABLE entities (
  post_pk   bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  start_pos integer NOT NULL,
  end_pos   integer NOT NULL,
  type      text NOT NULL,
  text      text NOT NULL,
  norm      text,
  score     real,
  model_version text NOT NULL,
  PRIMARY KEY (post_pk, start_pos, type, model_version)
);
CREATE INDEX entities_norm_idx ON entities(norm);
CREATE TABLE embeddings (
  post_pk  bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  model_id text NOT NULL,
  vec      halfvec(384) NOT NULL,          -- TANPA indeks HNSW global
  PRIMARY KEY (post_pk, model_id)
);
CREATE TABLE topic_runs (
  id        bigserial PRIMARY KEY,
  survey_id bigint REFERENCES surveys(id) ON DELETE CASCADE,
  params    jsonb NOT NULL DEFAULT '{}',
  seed      bigint NOT NULL,
  sample_n  integer NOT NULL,
  assign_method text NOT NULL DEFAULT 'centroid_cosine',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE topics (
  topic_run_id bigint NOT NULL REFERENCES topic_runs(id) ON DELETE CASCADE,
  topic_id     integer NOT NULL,
  label        text,
  keywords     text[] NOT NULL DEFAULT '{}',
  centroid     halfvec(384),
  size         integer NOT NULL DEFAULT 0,
  PRIMARY KEY (topic_run_id, topic_id)
);
CREATE TABLE post_topics (
  post_pk      bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  topic_run_id bigint NOT NULL REFERENCES topic_runs(id) ON DELETE CASCADE,
  topic_id     integer NOT NULL,
  similarity   real,
  PRIMARY KEY (post_pk, topic_run_id)
);
CREATE TABLE issues (
  id        bigserial PRIMARY KEY,
  survey_id bigint REFERENCES surveys(id) ON DELETE CASCADE,
  judul     text NOT NULL,
  deskripsi text NOT NULL DEFAULT '',
  parent_id bigint REFERENCES issues(id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE issue_topics (
  issue_id     bigint NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  topic_run_id bigint NOT NULL,
  topic_id     integer NOT NULL,
  PRIMARY KEY (issue_id, topic_run_id, topic_id),
  FOREIGN KEY (topic_run_id, topic_id) REFERENCES topics(topic_run_id, topic_id) ON DELETE CASCADE
);
CREATE TABLE claims (
  id        bigserial PRIMARY KEY,
  issue_id  bigint NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  teks      text NOT NULL,
  stance    text,
  jenis     text NOT NULL CHECK (jenis IN ('keluhan','tuntutan','dukungan','usulan','lainnya')),
  model_version text NOT NULL,
  prompt_id bigint REFERENCES prompts(id)
);
CREATE TABLE claim_evidence (
  claim_id bigint NOT NULL REFERENCES claims(id) ON DELETE CASCADE,
  post_pk  bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  peran    text NOT NULL DEFAULT 'pendukung',
  PRIMARY KEY (claim_id, post_pk)
);
CREATE TABLE coordination (
  cluster_id bigserial PRIMARY KEY,
  survey_id  bigint REFERENCES surveys(id) ON DELETE CASCADE,
  metode     text NOT NULL,
  skor       real NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE coordination_members (
  cluster_id  bigint NOT NULL REFERENCES coordination(cluster_id) ON DELETE CASCADE,
  author_hash bytea NOT NULL,
  post_pk     bigint REFERENCES posts(post_pk) ON DELETE CASCADE
);
CREATE INDEX coordination_members_idx ON coordination_members(cluster_id);
CREATE TABLE policy_docs (
  id    bigserial PRIMARY KEY,
  judul text NOT NULL,
  jenis text NOT NULL,                      -- regulasi|data_bps|kajian
  url   text,
  file  text
);

-- ===== Validasi, reproduksi, kolaborasi =====
CREATE TABLE validation_samples (
  sample_id      bigserial PRIMARY KEY,
  batch_id       text NOT NULL,
  post_pk        bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  stratum        text NOT NULL,
  inclusion_prob double precision NOT NULL,
  tujuan         text NOT NULL CHECK (tujuan IN ('prevalensi','strata','kalibrasi'))
);
CREATE TABLE annotations (
  post_pk         bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  task            text NOT NULL,
  coder_id        bigint NOT NULL REFERENCES users(id),
  label           text NOT NULL,
  guideline_versi text NOT NULL,
  is_adjudicated  boolean NOT NULL DEFAULT false,
  created_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (post_pk, task, coder_id, is_adjudicated)
);
CREATE TABLE reliability (
  batch_id    text NOT NULL,
  task        text NOT NULL,
  alpha       double precision NOT NULL,
  n           integer NOT NULL,
  coders      integer NOT NULL,
  computed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (batch_id, task, computed_at)
);
CREATE TABLE model_eval (
  model_version text NOT NULL,
  task      text NOT NULL,
  channel   text NOT NULL,
  lang      text NOT NULL,
  macro_f1  double precision NOT NULL,
  ci_low    double precision,
  ci_high   double precision,
  confusion jsonb,
  computed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (model_version, task, channel, lang)
);
CREATE TABLE snapshots (
  id              bigserial PRIMARY KEY,
  survey_id       bigint NOT NULL REFERENCES surveys(id) ON DELETE CASCADE,
  created_at      timestamptz NOT NULL DEFAULT now(),
  filter_spec     jsonb NOT NULL DEFAULT '{}',
  label_versions  jsonb NOT NULL DEFAULT '{}',
  topic_run_id    bigint REFERENCES topic_runs(id),
  codebook_versi  text NOT NULL,
  post_count      integer NOT NULL,
  manifest_sha256 text NOT NULL
);
CREATE TABLE snapshot_posts (
  snapshot_id bigint NOT NULL REFERENCES snapshots(id) ON DELETE CASCADE,
  post_pk     bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  PRIMARY KEY (snapshot_id, post_pk)
);
CREATE TABLE briefs (
  id          bigserial PRIMARY KEY,
  snapshot_id bigint NOT NULL REFERENCES snapshots(id) ON DELETE CASCADE,
  issue_id    bigint REFERENCES issues(id) ON DELETE SET NULL,
  versi       integer NOT NULL DEFAULT 1,
  markdown    text NOT NULL DEFAULT '',
  status      text NOT NULL DEFAULT 'draf' CHECK (status IN ('draf','tinjau','final')),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE brief_citations (
  brief_id  bigint NOT NULL REFERENCES briefs(id) ON DELETE CASCADE,
  kalimat_no integer NOT NULL,
  tag       text NOT NULL,                  -- p|s|d|r
  ref       text NOT NULL,
  lulus     boolean,
  alasan    text,
  PRIMARY KEY (brief_id, kalimat_no, tag, ref)
);
CREATE TABLE saved_searches (
  id         bigserial PRIMARY KEY,
  user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  nama       text NOT NULL,
  filter     jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE collections (
  id         bigserial PRIMARY KEY,
  user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  nama       text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE collection_posts (
  collection_id bigint NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
  post_pk       bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  added_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (collection_id, post_pk)
);
CREATE TABLE memos (
  id         bigserial PRIMARY KEY,
  user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  post_pk    bigint REFERENCES posts(post_pk) ON DELETE CASCADE,
  survey_id  bigint REFERENCES surveys(id) ON DELETE CASCADE,
  teks       text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE audit_log (
  id        bigserial PRIMARY KEY,
  at        timestamptz NOT NULL DEFAULT now(),
  user_id   bigint REFERENCES users(id),
  action    text NOT NULL,
  target    text,
  detail    jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX audit_log_at_idx ON audit_log(at DESC);
CREATE TABLE accounts (
  id           bigserial PRIMARY KEY,
  platform     text NOT NULL,
  label        text NOT NULL,
  secret_enc   bytea NOT NULL,              -- cookie/sesi AES-GCM; TIDAK PERNAH ditampilkan ulang
  status       text NOT NULL DEFAULT 'aktif' CHECK (status IN ('aktif','cooldown','banned','checkpoint','nonaktif')),
  cooldown_until timestamptz,
  last_used_at timestamptz,
  fail_count   integer NOT NULL DEFAULT 0,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (platform, label)
);
CREATE TABLE archives (
  post_pk     bigint NOT NULL REFERENCES posts(post_pk) ON DELETE CASCADE,
  local_path  text NOT NULL,
  captured_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (post_pk, captured_at)
);

-- +goose Down
DROP TABLE IF EXISTS archives, accounts, audit_log, memos, collection_posts, collections, saved_searches,
  brief_citations, briefs, snapshot_posts, snapshots, model_eval, reliability, annotations, validation_samples,
  policy_docs, coordination_members, coordination, claim_evidence, claims, issue_topics, issues, post_topics,
  topics, topic_runs, embeddings, entities, labels, prompts, events, coverage, survey_posts, run_items,
  collection_runs, img_cache, post_links, post_regions, media, post_metrics, post_versions, posts,
  survey_authors, authors_private, search_sessions, queries, surveys, scope_keys, web_sessions, users CASCADE;

-- +goose Up
ALTER TABLE snapshot_records ADD COLUMN public_sha256 text;
ALTER TABLE surveys ADD COLUMN retention_processed_at timestamptz;
ALTER TABLE archives ADD COLUMN file_key bytea;
CREATE TABLE applied_revocations (digest bytea PRIMARY KEY);
CREATE TABLE revoked_authors (platform text NOT NULL, lookup bytea NOT NULL, PRIMARY KEY(platform,lookup));
CREATE TABLE revoked_posts (digest bytea PRIMARY KEY);
CREATE TABLE removal_queue (
 kind text NOT NULL CHECK (kind IN ('raw','thumbs','archive','media','exports','ls')),
 name text NOT NULL, PRIMARY KEY(kind,name)
);
CREATE INDEX posts_linkcheck_due ON posts(availability_checked_at NULLS FIRST,post_pk);
CREATE INDEX surveys_retention_due ON surveys(retention_until) WHERE retention_processed_at IS NULL;
-- +goose Down
DROP INDEX surveys_retention_due;
DROP INDEX posts_linkcheck_due;
DROP TABLE applied_revocations, removal_queue, revoked_posts, revoked_authors;
ALTER TABLE archives DROP COLUMN file_key;
ALTER TABLE surveys DROP COLUMN retention_processed_at;
ALTER TABLE snapshot_records DROP COLUMN public_sha256;

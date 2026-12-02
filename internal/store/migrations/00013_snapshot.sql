-- +goose Up
-- Frozen public records survive deletion of a source post. Keep the original
-- digest so removal of a quotation does not change historical aggregate counts.
CREATE TABLE snapshot_records (
  snapshot_id bigint NOT NULL REFERENCES snapshots(id) ON DELETE CASCADE,
  post_pk bigint NOT NULL,
  payload jsonb NOT NULL,
  row_sha256 text NOT NULL,
  PRIMARY KEY (snapshot_id, post_pk)
);
CREATE INDEX snapshot_records_post_idx ON snapshot_records(post_pk);

-- +goose Down
DROP TABLE snapshot_records;

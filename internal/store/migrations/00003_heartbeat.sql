-- +goose Up
-- Detak proses worker (opini.exe --with-worker / opini worker) dan opini-gpu; dibaca chip status header.
CREATE TABLE worker_heartbeat (
  name    text PRIMARY KEY,          -- 'worker' | 'gpu'
  host    text NOT NULL DEFAULT '',
  seen_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS worker_heartbeat;

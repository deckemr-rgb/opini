-- +goose Up
-- M3 pemilik tunggal GPU (PROMPT §2.3, ADR-M3-pemilik-gpu). Satu baris lease: siapa yang memegang VRAM
-- (encoder ONNX di opini-gpu, LLM Ollama, atau whisper-server) dan sampai kapan (diperpanjang tiap detik
-- oleh pemiliknya; kedaluwarsa = pemilik mati). gpu_waiters: pemakai yang menunggu, dibaca pemilik
-- untuk memutuskan melepas GPU (penunggu lebih berhak / pemilik menganggur).
CREATE TABLE gpu_lease (
  id          smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  holder      text CHECK (holder IN ('encoder','llm','whisper')),   -- NULL = GPU bebas
  instance    text NOT NULL DEFAULT '',                              -- peran@host#pid pemilik
  priority    smallint NOT NULL DEFAULT 4,                           -- priority River pekerjaan pemilik
  need_mb     integer NOT NULL DEFAULT 0,
  acquired_at timestamptz,
  expires_at  timestamptz
);
INSERT INTO gpu_lease (id) VALUES (1);

CREATE TABLE gpu_waiters (
  kind       text NOT NULL CHECK (kind IN ('encoder','llm','whisper')),
  instance   text NOT NULL,
  priority   smallint NOT NULL,
  need_mb    integer NOT NULL DEFAULT 0,
  first_at   timestamptz NOT NULL DEFAULT now(),
  seen_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (kind, instance)
);

-- +goose Down
DROP TABLE IF EXISTS gpu_waiters;
DROP TABLE IF EXISTS gpu_lease;
